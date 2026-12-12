// Package events is the transport boundary. Only the normalized Signal may be persisted.
package events

import (
	"cloudguard/internal/core"
	"context"
	"encoding/json"
	"errors"
	lambda "github.com/aws/aws-lambda-go/events"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Source interface{ Submit(string, []byte) error }
type Record struct {
	EventVersion, EventID, EventTime, EventName, EventSource, AwsRegion, RecipientAccountID string
	UserIdentity                                                                            struct{ Type, PrincipalID string }
	Resources                                                                               []struct{ ARN, AccountID string }
}

var (
	id         = regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")
	account    = regexp.MustCompile("^[0-9]{12}$")
	region     = regexp.MustCompile("^[a-z]{2}-[a-z]+-[0-9]+$")
	arn        = regexp.MustCompile("^arn:aws:(s3|iam|ec2|cloudtrail):([a-z0-9-]*):([0-9]*):([a-zA-Z0-9./_-]{1,150})$")
	version    = regexp.MustCompile("^1[.][0-9]{1,2}$")
	operations = map[string]string{"PutBucketPublicAccessBlock": "s3", "DeleteBucketPublicAccessBlock": "s3", "CreatePolicyVersion": "iam", "AuthorizeSecurityGroupIngress": "ec2", "StopLogging": "cloudtrail", "UpdateTrail": "cloudtrail", "CreateVolume": "ec2", "CreateTags": "ec2", "PutBucketEncryption": "s3"}
)

func Parse(raw []byte, tenant string) (core.Signal, error) {
	var r Record
	var wrap struct{ Detail json.RawMessage }
	bad := core.Signal{}
	if len(raw) > 65536 || json.Unmarshal(raw, &wrap) != nil {
		return bad, core.ErrInvalid
	}
	if wrap.Detail != nil {
		raw = wrap.Detail
	}
	if json.Unmarshal(raw, &r) != nil || !version.MatchString(r.EventVersion) || !id.MatchString(r.EventID) || !account.MatchString(tenant) || tenant != r.RecipientAccountID || !region.MatchString(r.AwsRegion) || len(r.Resources) != 1 || r.UserIdentity.PrincipalID == "" {
		return bad, core.ErrInvalid
	}
	switch r.UserIdentity.Type {
	case "IAMUser", "AssumedRole", "AWSService", "Root":
	default:
		return bad, core.ErrInvalid
	}
	at, err := time.Parse(time.RFC3339, r.EventTime)
	if err != nil || at.IsZero() {
		return bad, core.ErrInvalid
	}
	ref := r.Resources[0]
	match := arn.FindStringSubmatch(ref.ARN)
	svc, ok := operations[r.EventName]
	if !ok || r.EventSource != svc+".amazonaws.com" || match == nil || match[1] != svc || ref.AccountID != tenant {
		return bad, core.ErrInvalid
	}
	if svc == "s3" {
		if match[2] != "" || match[3] != "" || strings.Contains(match[4], "/") {
			return bad, core.ErrInvalid
		}
	} else if match[3] != tenant || (svc == "iam" && match[2] != "") || (svc != "iam" && match[2] != r.AwsRegion) {
		return bad, core.ErrInvalid
	}
	return core.Signal{Account: tenant, ID: r.EventID, At: at.UTC(), Operation: r.EventName, Resource: ref.ARN, Region: r.AwsRegion, Actor: r.UserIdentity.Type + "#" + core.Hash(r.UserIdentity.PrincipalID)[:12]}, nil
}

type Process func(context.Context, string, []byte) (bool, int, error)

func Handler(e *core.Engine) Process {
	return func(ctx context.Context, a string, b []byte) (bool, int, error) {
		s, err := Parse(b, a)
		if err != nil {
			return false, 0, err
		}
		return e.Ingest(ctx, s)
	}
}
func Batch(ctx context.Context, account string, event lambda.SQSEvent, run Process) lambda.SQSEventResponse {
	out := lambda.SQSEventResponse{BatchItemFailures: []lambda.SQSBatchItemFailure{}}
	for _, m := range event.Records {
		if _, _, err := run(ctx, account, []byte(m.Body)); err != nil {
			out.BatchItemFailures = append(out.BatchItemFailures, lambda.SQSBatchItemFailure{ItemIdentifier: m.MessageId})
		}
	}
	return out
}

type Result struct {
	Attempts, Created int
	Duplicate, Dead   bool
	Reason            string
	Elapsed           time.Duration
}

func Deliver(ctx context.Context, run Process, a string, b []byte, delay time.Duration) (r Result) {
	start := time.Now()
	defer func() { r.Elapsed = time.Since(start) }()
	for r.Attempts < 3 {
		r.Attempts++
		dup, n, err := run(ctx, a, b)
		if err == nil {
			r.Created = n
			r.Duplicate = dup
			r.Reason = ""
			return
		}
		r.Reason = "dependency"
		if errors.Is(err, core.ErrInvalid) {
			r.Reason = "schema"
		} else if errors.Is(err, core.ErrMissing) || errors.Is(err, core.ErrUnknown) {
			r.Reason = "inventory"
		}
		if r.Attempts < 3 {
			select {
			case <-ctx.Done():
				r.Reason = "cancelled"
				return
			case <-time.After(delay * time.Duration(r.Attempts)):
			}
		}
	}
	r.Dead = true
	return
}

type Counters struct {
	Deliveries, Duplicates, Retries, DeadLetters int
	LastFailure                                  string
}
type job struct {
	account string
	raw     []byte
}
type Local struct {
	mu     sync.Mutex
	jobs   chan job
	counts map[string]Counters
	dead   map[string][]Result
}

func NewLocal(ctx context.Context, run Process) *Local {
	q := &Local{jobs: make(chan job, 512), counts: map[string]Counters{}, dead: map[string][]Result{}}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-q.jobs:
				result := Deliver(ctx, run, m.account, m.raw, 80*time.Millisecond)
				q.mu.Lock()
				c := q.counts[m.account]
				c.Deliveries++
				c.Retries += result.Attempts - 1
				if result.Duplicate {
					c.Duplicates++
				}
				if result.Dead {
					c.DeadLetters++
					c.LastFailure = result.Reason
					items := append(q.dead[m.account], result)
					q.dead[m.account] = items[max(0, len(items)-100):]
				}
				q.counts[m.account] = c
				q.mu.Unlock()
			}
		}
	}()
	return q
}
func (q *Local) Submit(a string, b []byte) error {
	if len(b) > 65536 {
		return core.ErrInvalid
	}
	select {
	case q.jobs <- job{a, b}:
		return nil
	default:
		return core.ErrConflict
	}
}
func (q *Local) Stats(a string) Counters { q.mu.Lock(); defer q.mu.Unlock(); return q.counts[a] }

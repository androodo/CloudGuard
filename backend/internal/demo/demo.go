package demo

import (
	"cloudguard/internal/core"
	"cloudguard/internal/events"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const Main = "111111111111"
const Other = "222222222222"

func Bool(b bool) *bool { return &b }
func Resources(a string) []core.Resource {
	region := "us-west-2"
	base := ":" + region + ":" + a + ":"
	rows := []core.Resource{
		{ARN: "arn:aws:s3:::stream-archive-" + a, Kind: "bucket", PublicBlock: Bool(false), Encrypted: Bool(true), Owner: "Media platform"},
		{ARN: "arn:aws:iam::" + a + ":policy/ingest-worker", Kind: "policy", Statements: []core.Statement{{Effect: "Allow", Action: "*", Resource: "*"}}, Owner: "Identity"},
		{ARN: "arn:aws:ec2" + base + "security-group/sg-053ad901", Kind: "group", Ingress: []core.Rule{{CIDR: "0.0.0.0/0", From: 22, To: 22, Protocol: "tcp"}}, Owner: "Edge services"},
		{ARN: "arn:aws:cloudtrail" + base + "trail/control-plane", Kind: "trail", Logging: Bool(false), Owner: "Security"},
		{ARN: "arn:aws:ec2" + base + "volume/vol-0a31bc", Kind: "volume", Encrypted: Bool(false), Owner: "Transcoding"},
		{ARN: "arn:aws:ec2" + base + "volume/vol-9b2dc7", Kind: "volume", Encrypted: Bool(true)},
		{ARN: "arn:aws:s3:::playback-logs-" + a, Kind: "bucket", PublicBlock: Bool(true), Encrypted: Bool(true), Owner: "Playback"},
	}
	for i := range rows {
		rows[i].Region = region
		rows[i].Account = a
		rows[i].InScope = true
	}
	return rows
}
func Ensure(ctx context.Context, s core.FindingStore, r core.Resource) error {
	k := "R#" + r.ARN
	if _, err := s.Get(ctx, r.Account, k); err == nil {
		return nil
	} else if !errors.Is(err, core.ErrMissing) {
		return err
	}
	return s.Commit(ctx, r.Account, []core.Write{core.Put(k, 0, r)})
}
func Event(r core.Resource, n int) []byte {
	op := map[string]string{"bucket": "PutBucketPublicAccessBlock", "policy": "CreatePolicyVersion", "group": "AuthorizeSecurityGroupIngress", "trail": "StopLogging", "volume": "CreateVolume"}[r.Kind]
	svc := strings.Split(r.ARN, ":")[2]
	b, _ := json.Marshal(map[string]any{"eventVersion": "1.09", "eventTime": "2026-01-23T08:41:02Z", "eventID": fmt.Sprintf("5e917fa2-966b-4f93-a3fc-%012x", n), "userIdentity": map[string]string{"type": "AssumedRole", "principalId": "AROADEMO:fixture"}, "eventSource": svc + ".amazonaws.com", "eventName": op, "awsRegion": r.Region, "recipientAccountId": r.Account, "resources": []map[string]string{{"ARN": r.ARN, "accountId": r.Account}}})
	return b
}
func Seed(ctx context.Context, s core.FindingStore, q events.Source, a string) error {
	rows := Resources(a)
	if a == Other {
		rows = rows[:2]
	}
	for i, r := range rows {
		if err := Ensure(ctx, s, r); err != nil {
			return err
		}
		if err := q.Submit(a, Event(r, i+1)); err != nil {
			return err
		}
	}
	if err := q.Submit(a, Event(rows[0], 1)); err != nil {
		return err
	}
	missing := rows[0]
	missing.ARN += "-missing"
	return q.Submit(a, Event(missing, 80))
}

// Run repeatedly picks up persisted approvals, including after a process restart.
func Run(ctx context.Context, e *core.Engine, accounts ...string) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	attempts := map[string]int{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for _, a := range accounts {
				fs, err := e.Findings(ctx, a)
				if err != nil {
					continue
				}
				for _, f := range fs {
					if f.Plan == nil || (f.Status != core.Review && f.Status != core.Approved && f.Status != core.Running) {
						continue
					}
					d := f.Plan.Digest
					if _, err = e.Step(ctx, a, f.ID, d); err == nil {
						delete(attempts, d)
					} else {
						attempts[d]++
						if attempts[d] >= 3 {
							if e.Fail(ctx, a, f.ID, d) == nil {
								delete(attempts, d)
							}
						}
					}
				}
			}
		}
	}
}

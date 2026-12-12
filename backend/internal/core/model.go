package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var (
	ErrMissing   = errors.New("not found")
	ErrConflict  = errors.New("state changed")
	ErrForbidden = errors.New("forbidden")
	ErrInvalid   = errors.New("invalid input")
	ErrUnknown   = errors.New("cannot establish resource state")
)

const (
	Open     = "OPEN"
	Review   = "UNDER_REVIEW"
	Approved = "APPROVED"
	Running  = "REMEDIATING"
	Resolved = "RESOLVED"
	Rejected = "REJECTED"
	Failed   = "FAILED"
	Expired  = "EXPIRED"
)

type Identity struct{ Account, Name, Role string }
type Signal struct {
	Account, ID, Region, Resource, Actor, Operation string
	At                                              time.Time
}
type Resource struct {
	ARN, Account, Region, Kind, Owner string
	InScope                           bool
	// Nil means unknown. Only relevant controls are evaluated for each resource type.
	PublicBlock, Encrypted, Logging *bool
	Statements                      []Statement
	Ingress                         []Rule
}
type Statement struct {
	Effect, Action, Resource string
	Conditional              bool
}
type Rule struct {
	CIDR     string
	From, To int
	Protocol string
}
type Policy struct{ Code, Version, Title, Severity, Action, Recommendation string }
type Finding struct {
	ID, Account, Resource, Region, Owner, Evidence, Status string
	Policy                                                 Policy
	Signal                                                 Signal
	Detected, Updated                                      time.Time
	Plan                                                   *Plan
	Approval                                               *Approval
	Applied                                                bool
	Revision                                               int64
}
type Plan struct {
	Digest, Action, Snapshot    string
	Generation, ResourceVersion int64
	Expires                     time.Time
}
type Approval struct {
	By, Digest  string
	At, Expires time.Time
}
type Audit struct {
	ID, Account, Finding, From, To, Actor, Message, Digest string
	At                                                     time.Time
	Revision                                               int64
	Approval                                               *Approval
}
type Row struct {
	Key     string
	Version int64
	Data    []byte
}
type Write struct {
	Key      string
	Expected int64
	Data     []byte
	Check    bool
}

func Put(key string, expected int64, value any) Write {
	b, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return Write{Key: key, Expected: expected, Data: b}
}
func Guard(key string, v int64) Write { return Write{Key: key, Expected: v, Check: true} }

// Commit checks every expected version and applies every write atomically.
// Version zero requires absence. A check-only write never changes a row.
type FindingStore interface {
	Get(context.Context, string, string) (Row, error)
	List(context.Context, string, string) ([]Row, error)
	Commit(context.Context, string, []Write) error
}
type Inspector interface {
	Inspect(context.Context, string, string) (Resource, int64, error)
}
type Executor interface {
	Correction(Resource, Policy) (Resource, error)
}
type Recorder interface {
	Entry(Finding, string, string, string) Write
}
type Inventory struct{ FindingStore }

func (i Inventory) Inspect(ctx context.Context, a, arn string) (r Resource, v int64, err error) {
	row, err := i.Get(ctx, a, "R#"+arn)
	if err != nil {
		return r, 0, err
	}
	if json.Unmarshal(row.Data, &r) != nil || r.Account != a || r.ARN != arn || !r.InScope {
		return r, 0, ErrUnknown
	}
	return r, row.Version, nil
}

type Journal struct{}

func (Journal) Entry(f Finding, from, actor, message string) Write {
	id := fmt.Sprintf("%s#%012d", f.ID, f.Revision)
	a := Audit{ID: id, Account: f.Account, Finding: f.ID, From: from, To: f.Status, Actor: actor, Message: message, At: f.Updated, Revision: f.Revision, Approval: f.Approval}
	if f.Plan != nil {
		a.Digest = f.Plan.Digest
	}
	return Put("A#"+id, 0, a)
}

type Engine struct {
	Store     FindingStore
	Inspector Inspector
	Executor  Executor
	Audit     Recorder
	Now       func() time.Time
}

func New(s FindingStore) *Engine {
	return &Engine{s, Inventory{s}, Synthetic{}, Journal{}, func() time.Time { return time.Now().UTC() }}
}
func Hash(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:16])
}
func (e *Engine) Find(ctx context.Context, a, id string) (f Finding, err error) {
	row, err := e.Store.Get(ctx, a, "F#"+id)
	if err != nil {
		return f, err
	}
	if json.Unmarshal(row.Data, &f) != nil || f.Account != a || f.ID != id || f.Revision != row.Version {
		return f, ErrUnknown
	}
	return f, nil
}
func (e *Engine) Findings(ctx context.Context, a string) ([]Finding, error) {
	rows, err := e.Store.List(ctx, a, "F#")
	if err != nil {
		return nil, err
	}
	fs := make([]Finding, 0, len(rows))
	for _, row := range rows {
		var f Finding
		if json.Unmarshal(row.Data, &f) != nil || f.Account != a || f.Revision != row.Version {
			return nil, ErrUnknown
		}
		fs = append(fs, f)
	}
	return fs, nil
}
func (e *Engine) History(ctx context.Context, a, id string) ([]Audit, error) {
	if _, err := e.Find(ctx, a, id); err != nil {
		return nil, err
	}
	rows, err := e.Store.List(ctx, a, "A#"+id+"#")
	if err != nil {
		return nil, err
	}
	out := []Audit{}
	for _, r := range rows {
		var v Audit
		if json.Unmarshal(r.Data, &v) != nil || v.Account != a || v.Finding != id {
			return nil, ErrUnknown
		}
		out = append(out, v)
	}
	return out, nil
}
func (e *Engine) change(f *Finding, to, actor, msg string) []Write {
	from := f.Status
	f.Status = to
	f.Updated = e.Now()
	f.Revision++
	return []Write{Put("F#"+f.ID, f.Revision-1, *f), e.Audit.Entry(*f, from, actor, msg)}
}

type Receipt struct {
	Signal    Signal
	Created   int
	Processed time.Time
}

// A replay is acknowledged only when the event receipt is durable.
func (e *Engine) Ingest(ctx context.Context, s Signal) (duplicate bool, created int, err error) {
	key := "E#" + s.ID
	if row, x := e.Store.Get(ctx, s.Account, key); x == nil {
		var p Receipt
		if json.Unmarshal(row.Data, &p) != nil || Hash(p.Signal) != Hash(s) {
			return false, 0, ErrConflict
		}
		return true, 0, nil
	} else if !errors.Is(x, ErrMissing) {
		return false, 0, x
	}
	r, v, err := e.Inspector.Inspect(ctx, s.Account, s.Resource)
	if err != nil {
		return false, 0, err
	}
	if r.Region != s.Region {
		return false, 0, ErrUnknown
	}
	writes := []Write{Guard("R#"+r.ARN, v)}
	for _, p := range Policies {
		evidence, verdict := Evaluate(p, r)
		if verdict != Violation {
			continue
		}
		id := Hash([]string{s.Account, r.ARN, p.Code})
		f, x := e.Find(ctx, s.Account, id)
		if errors.Is(x, ErrMissing) {
			f = Finding{ID: id, Account: s.Account, Resource: r.ARN, Region: r.Region}
		} else if x != nil {
			return false, 0, x
		} else if f.Status != Resolved {
			continue
		}
		f.Owner = r.Owner
		f.Policy = p
		f.Evidence = evidence
		f.Detected = e.Now()
		f.Signal = s
		f.Plan = nil
		f.Approval = nil
		f.Applied = false
		writes = append(writes, e.change(&f, Open, "detector", "Violation confirmed from inventory")...)
		created++
	}
	writes = append(writes, Put(key, 0, Receipt{s, created, e.Now()}))
	if err = e.Store.Commit(ctx, s.Account, writes); err != nil {
		return false, 0, err
	}
	return false, created, nil
}

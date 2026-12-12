package core_test

import (
	"cloudguard/internal/core"
	"cloudguard/internal/demo"
	"cloudguard/internal/store"
	"context"
	"errors"
	"testing"
	"time"
)

func TestPolicyMatrix(t *testing.T) {
	for index, p := range core.Policies {
		t.Run(p.Code, func(t *testing.T) {
			r := demo.Resources(demo.Main)[index]
			if evidence, state := core.Evaluate(p, r); state != core.Violation || evidence == "" {
				t.Fatal(state, evidence)
			}
			fixed, err := (core.Synthetic{}).Correction(r, p)
			if err != nil {
				t.Fatal(err)
			}
			if _, s := core.Evaluate(p, fixed); s != core.Pass {
				t.Fatal(s)
			}
			bad := r
			bad.InScope = false
			if _, err := (core.Synthetic{}).Correction(bad, p); err == nil {
				t.Fatal("scope bypass")
			}
			ambiguous := core.Resource{Kind: r.Kind, Owner: "unknown"}
			if index == 1 {
				ambiguous.Statements = []core.Statement{{Effect: "Allow", Action: "*", Resource: "*", Conditional: true}}
			}
			if index == 2 {
				ambiguous.Ingress = []core.Rule{{CIDR: "bad", Protocol: "tcp"}}
			}
			if _, s := core.Evaluate(p, ambiguous); s != core.Unknown {
				t.Fatal(s)
			}
			p.Version = "future"
			if _, s := core.Evaluate(p, r); s != core.Unsupported {
				t.Fatal(s)
			}
		})
	}
	for _, tc := range []struct {
		cidr   string
		port   int
		expect string
	}{{"::/0", 3389, core.Violation}, {"0.0.0.0/0", 443, core.Pass}, {"10.0.0.0/8", 22, core.Pass}} {
		r := core.Resource{Kind: "group", Ingress: []core.Rule{{Protocol: "tcp", CIDR: tc.cidr, From: tc.port, To: tc.port}}}
		if _, s := core.Evaluate(core.Policies[2], r); s != tc.expect {
			t.Fatal(tc)
		}
	}
}
func TestTransitions(t *testing.T) {
	for _, scenario := range []string{"invalid", "review-expiry", "approval-expiry", "drift", "scope", "reject", "postcondition", "retry-limit"} {
		t.Run(scenario, func(t *testing.T) {
			e, f := sample(t, store.NewMemory())
			now := time.Now().UTC()
			e.Now = func() time.Time { return now }
			decide := func(verb, digest string) error { _, x := e.Decide(ctx, reviewer, f.ID, verb, digest); return x }
			status := func(want string) {
				t.Helper()
				result, x := e.Find(ctx, f.Account, f.ID)
				if x != nil || result.Status != want {
					t.Fatal(result.Status, want, x)
				}
			}
			if decide("approve", "") == nil || decide("reopen", "") == nil {
				t.Fatal("invalid transition")
			}
			review, x := e.Decide(ctx, reviewer, f.ID, "review", "")
			if x != nil {
				t.Fatal(x)
			}
			d := review.Plan.Digest
			step := func() {
				t.Helper()
				if _, err := e.Step(ctx, f.Account, f.ID, d); err != nil {
					t.Fatal(err)
				}
			}
			switch scenario {
			case "invalid":
				if decide("approve", "forged") == nil {
					t.Fatal("bad digest")
				}
				step()
				status(core.Review)
				return
			case "review-expiry":
				now = now.Add(15 * time.Minute)
				if decide("approve", d) == nil {
					t.Fatal("expired plan approved")
				}
				status(core.Expired)
				return
			case "reject":
				if decide("reject", d) != nil {
					t.Fatal("reject")
				}
				step()
				status(core.Rejected)
				if decide("reopen", "") != nil {
					t.Fatal("reopen")
				}
				status(core.Open)
				return
			}
			if decide("approve", d) != nil || decide("approve", d) == nil {
				t.Fatal("approval reuse")
			}
			if scenario == "approval-expiry" {
				now = now.Add(5 * time.Minute)
				step()
				status(core.Expired)
				return
			}
			if scenario == "retry-limit" {
				if err := e.Fail(ctx, f.Account, f.ID, d); err != nil {
					t.Fatal(err)
				}
				status(core.Failed)
				return
			}
			step()
			status(core.Running)
			if scenario == "postcondition" {
				step()
			}
			r, v, x := e.Inspector.Inspect(ctx, f.Account, f.Resource)
			if x != nil {
				t.Fatal(x)
			}
			if scenario == "scope" {
				r.InScope = false
			} else {
				r.Owner = "other"
			}
			if x = e.Store.Commit(ctx, f.Account, []core.Write{core.Put("R#"+r.ARN, v, r)}); x != nil {
				t.Fatal(x)
			}
			step()
			status(core.Failed)
		})
	}
}

type interrupted struct {
	core.FindingStore
	after bool
}

func (s interrupted) Commit(ctx context.Context, a string, w []core.Write) error {
	if s.after {
		if x := s.FindingStore.Commit(ctx, a, w); x != nil {
			return x
		}
	}
	return errors.New("lost connection")
}
func TestAtomicReceipt(t *testing.T) {
	for _, after := range []bool{false, true} {
		s := store.NewMemory()
		r := demo.Resources(demo.Main)[0]
		if err := demo.Ensure(ctx, s, r); err != nil {
			t.Fatal(err)
		}
		sig := core.Signal{ID: "interrupted", Region: r.Region, Resource: r.ARN, Account: r.Account}
		if _, _, err := core.New(interrupted{s, after}).Ingest(ctx, sig); err == nil {
			t.Fatal("acknowledged error")
		}
		e := core.New(s)
		dup, _, err := e.Ingest(ctx, sig)
		if err != nil || dup != after {
			t.Fatal(dup, err)
		}
		fs, err := e.Findings(ctx, r.Account)
		if err != nil || len(fs) != 1 {
			t.Fatal(fs, err)
		}
		sig.Operation = "conflicting"
		if _, _, err = e.Ingest(ctx, sig); !errors.Is(err, core.ErrConflict) {
			t.Fatal(err)
		}
	}
}

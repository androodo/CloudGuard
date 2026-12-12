package core_test

import (
	"cloudguard/internal/core"
	"cloudguard/internal/store"
	"context"
	"testing"
	"time"
)

type slowInventory struct {
	core.Inspector
	delay func()
}

func (s slowInventory) Inspect(ctx context.Context, account, arn string) (core.Resource, int64, error) {
	s.delay()
	return s.Inspector.Inspect(ctx, account, arn)
}
func TestDeadlineDuringInspection(t *testing.T) {
	e, f := sample(t, store.NewMemory())
	now := time.Now().UTC()
	e.Now = func() time.Time { return now }
	plan, x := e.Decide(ctx, reviewer, f.ID, "review", "")
	if x != nil {
		t.Fatal(x)
	}
	e.Inspector = slowInventory{e.Inspector, func() { now = now.Add(16 * time.Minute) }}
	if _, x = e.Decide(ctx, reviewer, f.ID, "approve", plan.Plan.Digest); x == nil {
		t.Fatal("late approval")
	}
	result, x := e.Find(ctx, f.Account, f.ID)
	if x != nil || result.Status != core.Expired || result.Approval != nil {
		t.Fatal(result, x)
	}
}
func TestReplayAfterResolutionAndRecurrence(t *testing.T) {
	e, f := sample(t, store.NewMemory())
	plan, err := e.Decide(ctx, reviewer, f.ID, "review", "")
	if err != nil {
		t.Fatal(err)
	}
	d := plan.Plan.Digest
	if _, err = e.Decide(ctx, reviewer, f.ID, "approve", d); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err = e.Step(ctx, f.Account, f.ID, d); err != nil {
			t.Fatal(err)
		}
	}
	r, v, err := e.Inspector.Inspect(ctx, f.Account, f.Resource)
	if err != nil {
		t.Fatal(err)
	}
	off := false
	r.PublicBlock = &off
	if err = e.Store.Commit(ctx, r.Account, []core.Write{core.Put("R#"+r.ARN, v, r)}); err != nil {
		t.Fatal(err)
	}
	if dup, _, x := e.Ingest(ctx, f.Signal); x != nil || !dup {
		t.Fatal(dup, x)
	}
	unchanged, x := e.Find(ctx, f.Account, f.ID)
	if x != nil || unchanged.Status != core.Resolved {
		t.Fatal(unchanged, x)
	}
	next := f.Signal
	next.ID = "different"
	if dup, n, x := e.Ingest(ctx, next); x != nil || dup || n != 1 {
		t.Fatal(dup, n, x)
	}
	if _, err = e.Step(ctx, f.Account, f.ID, d); err != nil {
		t.Fatal(err)
	}
	fs, x := e.Findings(ctx, f.Account)
	if x != nil || len(fs) != 1 || fs[0].Status != core.Open || fs[0].Approval != nil || fs[0].Plan != nil || fs[0].Applied {
		t.Fatal(fs, x)
	}
}

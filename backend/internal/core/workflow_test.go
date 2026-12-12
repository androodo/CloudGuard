package core_test

import (
	"cloudguard/internal/core"
	"cloudguard/internal/store"
	"context"
	"errors"
	"testing"
)

var ctx = context.Background()
var reviewer = core.Identity{Account: "111111111111", Name: "Mina", Role: "reviewer"}

func sample(t *testing.T, s core.FindingStore) (*core.Engine, core.Finding) {
	t.Helper()
	off := false
	r := core.Resource{ARN: "arn:aws:s3:::cg-demo", Account: reviewer.Account, Region: "us-west-2", Kind: "bucket", Owner: "video", PublicBlock: &off, InScope: true}
	if err := s.Commit(ctx, r.Account, []core.Write{core.Put("R#"+r.ARN, 0, r)}); err != nil {
		t.Fatal(err)
	}
	e := core.New(s)
	event := core.Signal{Account: r.Account, ID: "e", Resource: r.ARN, Region: r.Region}
	if dup, n, err := e.Ingest(ctx, event); err != nil || n != 1 || dup {
		t.Fatal(dup, n, err)
	}
	if dup, n, err := e.Ingest(ctx, event); err != nil || n != 0 || !dup {
		t.Fatal(dup, n, err)
	}
	fs, err := e.Findings(ctx, r.Account)
	if err != nil || len(fs) != 1 {
		t.Fatal(fs, err)
	}
	return e, fs[0]
}
func TestVertical(t *testing.T) {
	e, f := sample(t, store.NewMemory())
	a := f.Account
	f, err := e.Decide(ctx, reviewer, f.ID, "review", "")
	if err != nil {
		t.Fatal(err)
	}
	d := f.Plan.Digest
	denied := reviewer
	denied.Role = "viewer"
	if _, err = e.Decide(ctx, denied, f.ID, "approve", d); !errors.Is(err, core.ErrForbidden) {
		t.Fatal(err)
	}
	if _, err = e.Decide(ctx, reviewer, f.ID, "approve", d); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if _, err = e.Step(ctx, a, f.ID, d); err != nil {
			t.Fatal(err)
		}
	}
	final, err := e.Find(ctx, a, f.ID)
	if err != nil || final.Status != core.Resolved {
		t.Fatal(final, err)
	}
	history, err := e.History(ctx, a, f.ID)
	if err != nil || len(history) != 6 {
		t.Fatal(history, err)
	}
	r, v, err := e.Inspector.Inspect(ctx, a, f.Resource)
	if err != nil || !*r.PublicBlock || v != 2 {
		t.Fatal(r, v, err)
	}
}

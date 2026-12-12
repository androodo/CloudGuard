package core_test

import (
	"cloudguard/internal/core"
	"cloudguard/internal/store"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDynamoLocal(t *testing.T) {
	if os.Getenv("CG_DDB_PORT") == "" {
		t.Skip("set CG_DDB_PORT for DynamoDB Local")
	}
	port, _ := strconv.Atoi(os.Getenv("CG_DDB_PORT"))
	d, err := store.Local(ctx, port, fmt.Sprintf("CloudGuardTest%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatal(err)
	}
	e, f := sample(t, d)
	concurrent(t, e, f)
}
func TestConcurrentMemory(t *testing.T) { e, f := sample(t, store.NewMemory()); concurrent(t, e, f) }
func concurrent(t *testing.T, e *core.Engine, f core.Finding) {
	r, _, err := e.Inspector.Inspect(ctx, f.Account, f.Resource)
	if err != nil {
		t.Fatal(err)
	}
	r.ARN += "-race"
	if err := e.Store.Commit(ctx, f.Account, []core.Write{core.Put("R#"+r.ARN, 0, r)}); err != nil {
		t.Fatal(err)
	}
	sig := f.Signal
	sig.ID = "raced"
	sig.Resource = r.ARN
	var wg sync.WaitGroup
	var wins, dupes atomic.Int32
	for range 12 {
		wg.Go(func() {
			for range 6 {
				dup, n, x := e.Ingest(ctx, sig)
				if errors.Is(x, core.ErrConflict) {
					time.Sleep(time.Millisecond * 10)
					continue
				}
				if x != nil {
					t.Error(x)
					return
				}
				if dup {
					dupes.Add(1)
				}
				wins.Add(int32(n))
				return
			}
			t.Error("no successful delivery")
		})
	}
	wg.Wait()
	if wins.Load() != 1 || dupes.Load() != 11 {
		t.Fatal(wins.Load(), dupes.Load())
	}
	fs, err := e.Findings(ctx, f.Account)
	if err != nil || len(fs) != 2 {
		t.Fatal(fs, err)
	}
	plan, err := e.Decide(ctx, reviewer, f.ID, "review", "")
	if err != nil {
		t.Fatal(err)
	}
	digest := plan.Plan.Digest
	if _, err := e.Decide(ctx, reviewer, f.ID, "approve", digest); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		wg.Go(func() {
			for range 8 {
				state, x := e.Step(ctx, f.Account, f.ID, digest)
				if errors.Is(x, core.ErrConflict) {
					continue
				}
				if x != nil {
					t.Error(x)
					return
				}
				if state == "done" {
					return
				}
			}
		})
	}
	wg.Wait()
	final, err := e.Find(ctx, f.Account, f.ID)
	if err != nil || final.Status != core.Resolved {
		t.Fatal(final, err)
	}
	_, v, err := e.Inspector.Inspect(ctx, f.Account, f.Resource)
	if v != 2 || err != nil {
		t.Fatal(v, err)
	}
	entries, err := e.History(ctx, f.Account, f.ID)
	if err != nil || len(entries) != 6 {
		t.Fatal(entries, err)
	}
	t.Logf("12 concurrent deliveries: %d created, %d replays. 5 runners: resource revision %d, %d audit records", wins.Load(), dupes.Load(), v, len(entries))
}

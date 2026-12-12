package core

import (
	"context"
	"errors"
	"time"
)

func (e *Engine) plan(ctx context.Context, f Finding, generation int64, expiry time.Time) (Plan, Resource, error) {
	r, v, err := e.Inspector.Inspect(ctx, f.Account, f.Resource)
	if err != nil {
		return Plan{}, r, err
	}
	if _, state := Evaluate(f.Policy, r); state != Violation || r.Region != f.Region || !r.InScope {
		return Plan{}, r, ErrUnknown
	}
	p := Plan{Action: f.Policy.Action, Snapshot: Hash(r), Generation: generation, ResourceVersion: v, Expires: expiry}
	p.Digest = Hash([]any{f.ID, f.Policy, p})
	return p, r, nil
}
func (e *Engine) Decide(ctx context.Context, user Identity, id, action, digest string) (Finding, error) {
	if user.Role != "reviewer" || user.Name == "" {
		return Finding{}, ErrForbidden
	}
	f, err := e.Find(ctx, user.Account, id)
	if err != nil {
		return f, err
	}
	var w []Write
	switch action {
	case "review":
		if f.Status != Open {
			return f, ErrConflict
		}
		p, r, err := e.plan(ctx, f, f.Revision+1, e.Now().Add(15*time.Minute))
		if err != nil {
			return f, err
		}
		f.Plan = &p
		f.Owner = r.Owner
		f.Evidence, _ = Evaluate(f.Policy, r)
		w = append(e.change(&f, Review, user.Name, "Plan prepared from current configuration"), Guard("R#"+f.Resource, p.ResourceVersion))
	case "approve", "reject":
		if f.Status != Review || f.Plan == nil || digest != f.Plan.Digest {
			return f, ErrConflict
		}
		if !e.Now().Before(f.Plan.Expires) {
			w = e.change(&f, Expired, "workflow", "Review window elapsed")
		} else if action == "reject" {
			w = e.change(&f, Rejected, user.Name, "Reviewer declined plan")
		} else {
			p, _, err := e.plan(ctx, f, f.Plan.Generation, f.Plan.Expires)
			if err != nil {
				return f, err
			}
			if p != *f.Plan {
				return f, ErrConflict
			}
			now := e.Now()
			if !now.Before(f.Plan.Expires) {
				w = e.change(&f, Expired, "workflow", "Review expired during inspection")
				break
			}
			f.Approval = &Approval{user.Name, digest, now, now.Add(5 * time.Minute)}
			w = append(e.change(&f, Approved, user.Name, "Reviewer approved exact plan"), Guard("R#"+f.Resource, p.ResourceVersion))
		}
	case "reopen":
		switch f.Status {
		case Failed, Rejected, Expired, Resolved:
		default:
			return f, ErrConflict
		}
		snapshot, r, err := e.plan(ctx, f, 0, e.Now())
		if err != nil {
			return f, err
		}
		f.Plan = nil
		f.Approval = nil
		f.Applied = false
		f.Owner = r.Owner
		f.Evidence, _ = Evaluate(f.Policy, r)
		w = append(e.change(&f, Open, user.Name, "Reopened after inspection"), Guard("R#"+f.Resource, snapshot.ResourceVersion))
	default:
		return f, ErrInvalid
	}
	if err := e.Store.Commit(ctx, user.Account, w); err != nil {
		return f, err
	}
	if f.Status == Expired {
		return f, ErrConflict
	}
	return f, nil
}

// Step advances one durable boundary. Only the transaction containing the
// resource write may set Applied. Concurrent runners cannot both commit it.
func (e *Engine) Step(ctx context.Context, account, id, digest string) (string, error) {
	f, err := e.Find(ctx, account, id)
	if err != nil {
		return "", err
	}
	if f.Plan == nil || f.Plan.Digest != digest {
		return "done", nil
	}
	save := func(to, message string, extra ...Write) (string, error) {
		w := append(e.change(&f, to, "workflow", message), extra...)
		if err := e.Store.Commit(ctx, account, w); err != nil {
			return "", err
		}
		if to == Running {
			return "advance", nil
		}
		return "done", nil
	}
	if f.Status == Review {
		if !e.Now().Before(f.Plan.Expires) {
			return save(Expired, "Review window elapsed")
		}
		return "wait", nil
	}
	if f.Status != Approved && f.Status != Running {
		return "done", nil
	}
	if f.Approval == nil || f.Approval.By == "" || f.Approval.Digest != digest {
		return save(Failed, "Approval unavailable")
	}
	if f.Applied {
		r, v, x := e.Inspector.Inspect(ctx, account, f.Resource)
		if x != nil && !errors.Is(x, ErrUnknown) && !errors.Is(x, ErrMissing) {
			return "", x
		}
		if _, s := Evaluate(f.Policy, r); x != nil || s != Pass || v != f.Plan.ResourceVersion+1 {
			return save(Failed, "Postcondition could not be verified")
		}
		return save(Resolved, "Verified corrected configuration", Guard("R#"+f.Resource, v))
	}
	if !e.Now().Before(f.Approval.Expires) {
		return save(Expired, "Approval expired before execution")
	}
	p, r, x := e.plan(ctx, f, f.Plan.Generation, f.Plan.Expires)
	if x != nil && !errors.Is(x, ErrUnknown) && !errors.Is(x, ErrMissing) {
		return "", x
	}
	if x != nil || p != *f.Plan {
		return save(Failed, "Configuration changed or scope uncertain")
	}
	if f.Status == Approved {
		return save(Running, "Approval and snapshot revalidated", Guard("R#"+f.Resource, p.ResourceVersion))
	}
	fixed, err := e.Executor.Correction(r, f.Policy)
	if err != nil || fixed.ARN != r.ARN || fixed.Account != account || !fixed.InScope {
		return save(Failed, "Correction denied")
	}
	if !e.Now().Before(f.Approval.Expires) {
		return save(Expired, "Approval expired before commit")
	}
	f.Applied = true
	return save(Running, "Applied synthetic correction", Put("R#"+f.Resource, p.ResourceVersion, fixed))
}
func (e *Engine) Fail(ctx context.Context, a, id, digest string) error {
	f, err := e.Find(ctx, a, id)
	if err != nil {
		return err
	}
	if f.Plan == nil || digest != f.Plan.Digest || (f.Status != Approved && f.Status != Running && f.Status != Review) {
		return nil
	}
	return e.Store.Commit(ctx, a, e.change(&f, Failed, "workflow", "Dependency retry limit reached"))
}

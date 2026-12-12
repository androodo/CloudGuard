package api

import (
	"cloudguard/internal/core"
	"cloudguard/internal/demo"
	"cloudguard/internal/events"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type API struct {
	Engine *core.Engine
	Auth   func(*http.Request) (core.Identity, bool)
	Queue  *events.Local
}

func LocalAuth(r *http.Request) (core.Identity, bool) {
	switch r.Header.Get("Authorization") {
	case "Bearer demo-reviewer":
		return core.Identity{Account: demo.Main, Name: "Mina Park", Role: "reviewer"}, true
	case "Bearer demo-viewer":
		return core.Identity{Account: demo.Main, Name: "Alex Chen", Role: "viewer"}, true
	case "Bearer demo-west":
		return core.Identity{Account: demo.Other, Name: "Jordan Lee", Role: "reviewer"}, true
	}
	return core.Identity{}, false
}
func send(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
func fail(w http.ResponseWriter, x error) {
	code := 503
	msg := "service temporarily unavailable"
	for err, n := range map[error]int{core.ErrInvalid: 400, core.ErrForbidden: 403, core.ErrMissing: 404, core.ErrConflict: 409, core.ErrUnknown: 409} {
		if errors.Is(x, err) {
			code = n
			msg = err.Error()
			break
		}
	}
	send(w, code, map[string]string{"error": msg})
}

var identifier = regexp.MustCompile("^[0-9a-f]{32}$")

func (a API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	u, ok := a.Auth(r)
	if !ok {
		send(w, 401, map[string]string{"error": "authentication required"})
		return
	}
	ctx := r.Context()
	tenant := u.Account
	e := a.Engine
	q := r.URL.Query()
	if id := q.Get("account"); id != "" && id != tenant {
		fail(w, core.ErrForbidden)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/")
	allowed := map[string]bool{"account": true}
	if path == "findings" {
		for _, k := range []string{"status", "severity", "resource", "limit", "offset"} {
			allowed[k] = true
		}
	} else if path == "resources" {
		allowed["arn"] = true
	}
	for k, v := range q {
		if !allowed[k] || len(v) != 1 || len(v[0]) > 256 {
			fail(w, core.ErrInvalid)
			return
		}
	}
	reply := func(data any, x error) {
		if x != nil {
			fail(w, x)
		} else {
			send(w, 200, data)
		}
	}
	parts := strings.Split(path, "/")
	if r.Method == "GET" {
		switch path {
		case "me":
			reply(map[string]any{"identity": u, "local": a.Queue != nil}, nil)
			return
		case "policies":
			reply(core.Policies, nil)
			return
		case "metrics":
			fs, err := e.Findings(ctx, tenant)
			if err != nil {
				fail(w, err)
				return
			}
			receipts, err := e.Store.List(ctx, tenant, "E#")
			if err != nil {
				fail(w, err)
				return
			}
			severity := map[string]int{}
			states := map[string]int{}
			for _, f := range fs {
				states[f.Status]++
				if f.Status != core.Resolved && f.Status != core.Rejected {
					severity[f.Policy.Severity]++
				}
			}
			metrics := map[string]any{"processed": len(receipts), "severity": severity, "states": states, "total": len(fs)}
			if a.Queue != nil {
				metrics["queue"] = a.Queue.Stats(tenant)
			}
			reply(metrics, nil)
			return
		case "resources":
			arn := q.Get("arn")
			if arn == "" {
				fail(w, core.ErrInvalid)
				return
			}
			resource, v, err := e.Inspector.Inspect(ctx, tenant, arn)
			if err != nil {
				fail(w, err)
				return
			}
			results := map[string]string{}
			for _, p := range core.Policies {
				_, s := core.Evaluate(p, resource)
				if s != core.Unsupported {
					results[p.Code] = s
				}
			}
			reply(map[string]any{"resource": resource, "version": v, "checks": results}, nil)
			return
		case "findings":
			limit, offset := 25, 0
			var err error
			if q.Has("limit") {
				limit, err = strconv.Atoi(q.Get("limit"))
			}
			if err == nil && q.Has("offset") {
				offset, err = strconv.Atoi(q.Get("offset"))
			}
			if err != nil || limit < 1 || limit > 100 || offset < 0 || offset > 1000000 || !one(q.Get("severity"), "CRITICAL HIGH MEDIUM LOW") || !one(q.Get("status"), "OPEN UNDER_REVIEW APPROVED REMEDIATING RESOLVED FAILED EXPIRED REJECTED") {
				fail(w, core.ErrInvalid)
				return
			}
			fs, err := e.Findings(ctx, tenant)
			if err != nil {
				fail(w, err)
				return
			}
			out := []core.Finding{}
			for _, f := range fs {
				if (q.Get("status") == "" || q.Get("status") == f.Status) && (q.Get("severity") == "" || q.Get("severity") == f.Policy.Severity) && strings.Contains(strings.ToLower(f.Resource), strings.ToLower(q.Get("resource"))) {
					out = append(out, f)
				}
			}
			sort.SliceStable(out, func(i, j int) bool { return out[i].Detected.After(out[j].Detected) })
			reply(map[string]any{"items": out[min(offset, len(out)):min(offset+limit, len(out))], "total": len(out)}, nil)
			return
		}
		if len(parts) >= 2 && parts[0] == "findings" && identifier.MatchString(parts[1]) {
			id := parts[1]
			if len(parts) == 2 {
				reply(e.Find(ctx, tenant, id))
				return
			}
			if len(parts) == 3 && parts[2] == "history" {
				reply(e.History(ctx, tenant, id))
				return
			}
		}
	} else if r.Method == "POST" {
		if u.Role != "reviewer" {
			fail(w, core.ErrForbidden)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
		if err != nil {
			fail(w, core.ErrInvalid)
			return
		}
		if path == "seed" && a.Queue != nil && len(body) == 0 {
			if err := demo.Seed(ctx, e.Store, a.Queue, tenant); err != nil {
				fail(w, err)
				return
			}
			send(w, 202, map[string]bool{"queued": true})
			return
		}
		if path == "events" && a.Queue != nil {
			if _, err = events.Parse(body, tenant); err == nil {
				err = a.Queue.Submit(tenant, body)
			}
			if err != nil {
				fail(w, err)
				return
			}
			send(w, 202, map[string]bool{"queued": true})
			return
		}
		if len(parts) == 3 && parts[0] == "findings" && identifier.MatchString(parts[1]) {
			var request struct{ Digest string }
			if len(body) > 0 {
				d := json.NewDecoder(strings.NewReader(string(body)))
				d.DisallowUnknownFields()
				if d.Decode(&request) != nil || d.Decode(new(any)) != io.EOF {
					fail(w, core.ErrInvalid)
					return
				}
			}
			if (parts[2] == "approve" || parts[2] == "reject") && !identifier.MatchString(request.Digest) {
				fail(w, core.ErrInvalid)
				return
			}
			reply(e.Decide(ctx, u, parts[1], parts[2], request.Digest))
			return
		}
	} else {
		send(w, 405, map[string]string{"error": "method not allowed"})
		return
	}
	fail(w, core.ErrMissing)
}
func one(s, choices string) bool {
	if s == "" {
		return true
	}
	for _, c := range strings.Fields(choices) {
		if s == c {
			return true
		}
	}
	return false
}

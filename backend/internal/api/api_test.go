package api_test

import (
	"cloudguard/internal/api"
	"cloudguard/internal/core"
	"cloudguard/internal/demo"
	"cloudguard/internal/events"
	"cloudguard/internal/store"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAccountIsolation(t *testing.T) {
	ctx := t.Context()
	s := store.NewMemory()
	e := core.New(s)
	for i, r := range demo.Resources(demo.Main) {
		if err := demo.Ensure(ctx, s, r); err != nil {
			t.Fatal(err)
		}
		if _, _, err := events.Handler(e)(ctx, demo.Main, demo.Event(r, i)); err != nil {
			t.Fatal(err)
		}
	}
	fs, _ := e.Findings(ctx, demo.Main)
	path := "/api/findings/" + fs[0].ID
	handler := api.API{Engine: e, Auth: api.LocalAuth}
	for _, tc := range []struct {
		who, method, url, body string
		want                   int
	}{
		{"", "GET", "/api/findings", "", 401}, {"demo-west", "GET", path, "", 404}, {"demo-west", "GET", path + "/history", "", 404}, {"demo-west", "POST", path + "/review", "", 404}, {"demo-west", "GET", "/api/metrics?account=" + demo.Main, "", 403},
		{"demo-west", "GET", "/api/resources?arn=" + fs[0].Resource, "", 404}, {"demo-viewer", "POST", path + "/approve", "", 403}, {"demo-reviewer", "POST", path + "/approve", "{}", 400}, {"demo-reviewer", "POST", path + "/review", "{\"admin\":true}", 400},
		{"demo-viewer", "GET", "/api/findings?offset=-1", "", 400}, {"demo-reviewer", "GET", "/api/findings?severity=BAD", "", 400}, {"demo-viewer", "GET", "/api/findings?limit=1&limit=10", "", 400}, {"demo-viewer", "GET", "/api/findings?limit=1&status=OPEN&severity=HIGH", "", 200}, {"demo-west", "GET", "/api/metrics", "", 200},
	} {
		r := httptest.NewRequest(tc.method, tc.url, strings.NewReader(tc.body))
		r.Header.Set("Authorization", "Bearer "+tc.who)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, r)
		if out.Code != tc.want {
			t.Fatal(tc, out.Code, out.Body.String())
		}
		if tc.who == "demo-west" && strings.Contains(out.Body.String(), demo.Main) {
			t.Fatal("cross-account leak")
		}
		if tc.want == 200 && tc.who == "demo-viewer" && (strings.Count(out.Body.String(), "\"Policy\"") != 1 || !strings.Contains(out.Body.String(), "\"total\":2")) {
			t.Fatal(out.Body.String())
		}
	}
}

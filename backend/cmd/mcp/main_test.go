package main

import (
	"cloudguard/internal/api"
	"cloudguard/internal/core"
	"cloudguard/internal/demo"
	"cloudguard/internal/events"
	"cloudguard/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadOnly(t *testing.T) {
	ctx := t.Context()
	s := store.NewMemory()
	e := core.New(s)
	for _, a := range []string{demo.Main, demo.Other} {
		r := demo.Resources(a)[0]
		if err := demo.Ensure(ctx, s, r); err != nil {
			t.Fatal(err)
		}
		if _, _, err := events.Handler(e)(ctx, a, demo.Event(r, 1)); err != nil {
			t.Fatal(err)
		}
	}
	own, _ := e.Findings(ctx, demo.Main)
	other, _ := e.Findings(ctx, demo.Other)
	apiServer := httptest.NewServer(api.API{Engine: e, Auth: api.LocalAuth})
	defer apiServer.Close()
	left, right := mcp.NewInMemoryTransports()
	ss, err := server(apiServer.URL).Connect(ctx, left, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, right, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 3 {
		t.Fatal(list, err)
	}
	for _, tool := range list.Tools {
		if !tool.Annotations.ReadOnlyHint {
			t.Fatal(tool)
		}
	}
	for _, tc := range []struct{ tool, id, want string }{{"findings", "", own[0].ID}, {"history", own[0].ID, "Violation confirmed"}, {"policies", "", "S3-01"}, {"history", other[0].ID, ""}, {"history", "../approve", ""}, {"approve", own[0].ID, ""}} {
		args := map[string]any{}
		if tc.id != "" {
			args["id"] = tc.id
		}
		r, x := session.CallTool(ctx, &mcp.CallToolParams{Name: tc.tool, Arguments: args})
		if tc.want == "" {
			if x == nil && !r.IsError {
				t.Fatal("accepted", tc)
			}
			continue
		}
		if x != nil || r.IsError {
			t.Fatal(tc, x, r)
		}
		text := r.Content[0].(*mcp.TextContent).Text
		if !strings.Contains(text, tc.want) || strings.Contains(text, demo.Other) {
			t.Fatal(tc, text)
		}
	}
}

// CloudGuard's optional stdio server has no write capability or cloud client.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

type query struct {
	ID string `json:"id" jsonschema:"32-character lowercase finding ID"`
}
type page struct {
	Offset int `json:"offset,omitempty" jsonschema:"Zero-based offset, default 0"`
}

var valid = regexp.MustCompile("^[a-f0-9]{32}$")
var unavailable = errors.New("read denied or unavailable")

func server(origin string) *mcp.Server {
	client := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	read := func(ctx context.Context, path string) (*mcp.CallToolResult, any, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/api/"+path, nil)
		if err != nil {
			return nil, nil, unavailable
		}
		req.Header.Set("Authorization", "Bearer demo-viewer")
		resp, err := client.Do(req)
		if err != nil {
			return nil, nil, unavailable
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, nil, unavailable
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
		if err != nil || !json.Valid(data) {
			return nil, nil, unavailable
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "cloudguard-viewer", Version: "1.0.0"}, nil)
	tool := func(name, description string) *mcp.Tool {
		return &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}
	}
	mcp.AddTool(s, tool("findings", "List 25 synthetic findings visible to the media viewer."), func(ctx context.Context, _ *mcp.CallToolRequest, p page) (*mcp.CallToolResult, any, error) {
		if p.Offset < 0 || p.Offset > 1000000 {
			return nil, nil, unavailable
		}
		return read(ctx, "findings?limit=25&offset="+strconv.Itoa(p.Offset))
	})
	mcp.AddTool(s, tool("policies", "Read deterministic policy versions and recommendations."), func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		return read(ctx, "policies")
	})
	mcp.AddTool(s, tool("history", "Read the workflow and review journal for one authorized finding."), func(ctx context.Context, _ *mcp.CallToolRequest, q query) (*mcp.CallToolResult, any, error) {
		if !valid.MatchString(q.ID) {
			return nil, nil, unavailable
		}
		return read(ctx, "findings/"+q.ID+"/history")
	})
	return s
}
func main() {
	if err := server("http://127.0.0.1:8787").Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}

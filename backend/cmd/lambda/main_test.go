package main

import (
	"cloudguard/internal/core"
	"cloudguard/internal/store"
	l "github.com/aws/aws-lambda-go/events"
	"testing"
)

func TestGatewayIdentity(t *testing.T) {
	prefix := "arn:aws:sts::123456789012:assumed-role/reviewer/"
	t.Setenv("REVIEWER_PREFIX", prefix)
	req := l.APIGatewayProxyRequest{HTTPMethod: "GET", Path: "/api/me", Headers: map[string]string{"Authorization": "Bearer demo-reviewer"}}
	for arn, status := range map[string]int{"": 401, prefix: 401, prefix + "session": 200, prefix + "bad/extra": 401, "arn:aws:sts::111111111111:assumed-role/reviewer/session": 401} {
		req.RequestContext.Identity.UserArn = arn
		result := proxy(t.Context(), core.New(store.NewMemory()), req)
		if result.StatusCode != status {
			t.Fatal(arn, result)
		}
	}
}
func TestDuplicateRoleConfigurationFailsClosed(t *testing.T) {
	t.Setenv("REVIEWER_PREFIX", "same/")
	t.Setenv("VIEWER_PREFIX", "same/")
	if _, ok := cloudIdentity("same/session"); ok {
		t.Fatal("ambiguous IAM roles")
	}
}

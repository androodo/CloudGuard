package events_test

import (
	"cloudguard/internal/core"
	"cloudguard/internal/demo"
	"cloudguard/internal/events"
	"cloudguard/internal/store"
	"context"
	"encoding/json"
	"errors"
	lambda "github.com/aws/aws-lambda-go/events"
	"strings"
	"testing"
)

func TestParseAndRedaction(t *testing.T) {
	raw := string(demo.Event(demo.Resources(demo.Main)[0], 1))
	for _, s := range []string{"", "{", "{}", strings.Replace(raw, "us-west-2", "?", 1), strings.Replace(raw, "2026-", "bad-", 1), strings.Replace(raw, "5e917fa2", "bad", 1), strings.Replace(raw, demo.Main, demo.Other, 1), strings.Replace(raw, "s3.amazonaws", "ec2.amazonaws", 1), strings.Replace(raw, "AssumedRole", "Other", 1), strings.Repeat("x", 65537)} {
		if _, err := events.Parse([]byte(s), demo.Main); err == nil {
			t.Fatal(s[:min(100, len(s))])
		}
	}
	wrapped := []byte("{\"detail\":{\"requestParameters\":{\"private\":\"DO_NOT_RETAIN\"}," + raw[1:] + "}")
	sig, err := events.Parse(wrapped, demo.Main)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(sig)
	if strings.Contains(string(b), "DO_NOT_RETAIN") || strings.Contains(string(b), "AROADEMO") {
		t.Fatal("sensitive field retained")
	}
}
func TestPartialBatch(t *testing.T) {
	ctx := context.Background()
	s := store.NewMemory()
	e := core.New(s)
	r := demo.Resources(demo.Main)[0]
	if err := demo.Ensure(ctx, s, r); err != nil {
		t.Fatal(err)
	}
	raw := string(demo.Event(r, 1))
	b := lambda.SQSEvent{Records: []lambda.SQSMessage{{MessageId: "first", Body: raw}, {MessageId: "bad", Body: "{"}, {MessageId: "replay", Body: raw}, {MessageId: "unavailable", Body: string(demo.Event(demo.Resources(demo.Main)[1], 2))}}}
	out := events.Batch(ctx, demo.Main, b, events.Handler(e))
	if len(out.BatchItemFailures) != 2 || out.BatchItemFailures[0].ItemIdentifier != "bad" || out.BatchItemFailures[1].ItemIdentifier != "unavailable" {
		t.Fatal(out)
	}
}
func TestBoundedDelivery(t *testing.T) {
	for _, fail := range []int{0, 1, 2, 3, 10} {
		calls := 0
		r := events.Deliver(context.Background(), func(context.Context, string, []byte) (bool, int, error) {
			calls++
			if calls <= fail {
				return false, 0, errors.New("dependency error")
			}
			return false, 1, nil
		}, demo.Main, nil, 0)
		if r.Dead != (fail >= 3) || calls != min(3, fail+1) || r.Attempts != calls {
			t.Fatal(fail, r)
		}
	}
}

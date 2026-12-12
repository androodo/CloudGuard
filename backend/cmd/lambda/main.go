// The four Lambda entry points share a binary, never credentials or IAM roles.
package main

import (
	"bytes"
	"cloudguard/internal/api"
	"cloudguard/internal/core"
	"cloudguard/internal/demo"
	"cloudguard/internal/events"
	"cloudguard/internal/store"
	"context"
	"encoding/json"
	"errors"
	l "github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sfn"
	st "github.com/aws/aws-sdk-go-v2/service/sfn/types"
	"github.com/aws/smithy-go"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
)

type job struct {
	Account, ID, Digest string
	Fail                bool
}

func main() {
	if os.Getenv("AWS_LAMBDA_FUNCTION_NAME") == "" {
		panic("Lambda runtime required")
	}
	cfg, err := config.LoadDefaultConfig(context.Background(), config.WithRetryMaxAttempts(3))
	if err != nil {
		panic("invalid Lambda configuration")
	}
	db := &store.Dynamo{Client: dynamodb.NewFromConfig(cfg), State: os.Getenv("STATE"), Events: os.Getenv("EVENTS")}
	e := core.New(db)
	switch os.Getenv("HANDLER") {
	case "ingest":
		lambda.Start(func(ctx context.Context, b l.SQSEvent) (l.SQSEventResponse, error) {
			return events.Batch(ctx, demo.Main, b, func(ctx context.Context, a string, raw []byte) (bool, int, error) {
				sig, err := events.Parse(raw, a)
				if err != nil {
					return false, 0, err
				}
				// Only provision known synthetic fixtures. Never adopt user-supplied state.
				for _, r := range demo.Resources(a) {
					if r.ARN == sig.Resource {
						if x := demo.Ensure(ctx, db, r); x != nil {
							return false, 0, x
						}
						return e.Ingest(ctx, sig)
					}
				}
				return false, 0, core.ErrMissing
			}), nil
		})
	case "api":
		lambda.Start(func(ctx context.Context, req l.APIGatewayProxyRequest) (l.APIGatewayProxyResponse, error) {
			return proxy(ctx, e, req), nil
		})
	case "step":
		lambda.Start(func(ctx context.Context, j job) (string, error) {
			if j.Account != demo.Main {
				return "", core.ErrForbidden
			}
			if j.Fail {
				return "done", e.Fail(ctx, j.Account, j.ID, j.Digest)
			}
			return e.Step(ctx, j.Account, j.ID, j.Digest)
		})
	case "dispatch":
		s3c := s3.NewFromConfig(cfg)
		sf := sfn.NewFromConfig(cfg)
		lambda.Start(func(ctx context.Context, b l.DynamoDBEvent) error {
			for _, r := range b.Records {
				if r.EventName != "INSERT" || !strings.HasPrefix(r.Change.Keys["sk"].String(), "A#") {
					continue
				}
				var a core.Audit
				if json.Unmarshal([]byte(r.Change.NewImage["payload"].String()), &a) != nil || a.Account != demo.Main || "A#"+a.ID != r.Change.Keys["sk"].String() {
					return core.ErrInvalid
				}
				if a.To == core.Review {
					payload, _ := json.Marshal(job{a.Account, a.Finding, a.Digest, false})
					_, err := sf.StartExecution(ctx, &sfn.StartExecutionInput{StateMachineArn: aws.String(os.Getenv("MACHINE")), Name: &a.Digest, Input: aws.String(string(payload))})
					var exists *st.ExecutionAlreadyExists
					if err != nil && !errors.As(err, &exists) {
						return err
					}
				}
				data, _ := json.Marshal(a)
				_, err := s3c.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(os.Getenv("AUDIT")), Key: aws.String("audit/" + a.Account + "/" + a.ID + ".json"), Body: bytes.NewReader(data), ContentType: aws.String("application/json"), IfNoneMatch: aws.String("*")})
				var problem smithy.APIError
				if err != nil && (!errors.As(err, &problem) || problem.ErrorCode() != "PreconditionFailed") {
					return err
				}
			}
			return nil
		})
	default:
		panic("unknown handler")
	}
}
func cloudIdentity(arn string) (core.Identity, bool) {
	if os.Getenv("REVIEWER_PREFIX") == os.Getenv("VIEWER_PREFIX") {
		return core.Identity{}, false
	}
	for _, role := range []string{"reviewer", "viewer"} {
		prefix := os.Getenv(strings.ToUpper(role) + "_PREFIX")
		if prefix != "" && strings.HasPrefix(arn, prefix) && len(arn) > len(prefix) && !strings.Contains(arn[len(prefix):], "/") {
			return core.Identity{Account: demo.Main, Role: role, Name: role + "#" + core.Hash(arn)[:12]}, true
		}
	}
	return core.Identity{}, false
}
func proxy(ctx context.Context, e *core.Engine, in l.APIGatewayProxyRequest) l.APIGatewayProxyResponse {
	bad := l.APIGatewayProxyResponse{StatusCode: 400, Body: "{}"}
	if in.IsBase64Encoded || !strings.HasPrefix(in.Path, "/api/") {
		return bad
	}
	q := url.Values(in.MultiValueQueryStringParameters)
	if q == nil {
		q = url.Values{}
		for k, v := range in.QueryStringParameters {
			q.Set(k, v)
		}
	}
	req, err := http.NewRequestWithContext(ctx, in.HTTPMethod, "https://internal"+in.Path+"?"+q.Encode(), strings.NewReader(in.Body))
	if err != nil {
		return bad
	}
	rec := httptest.NewRecorder()
	api.API{Engine: e, Auth: func(*http.Request) (core.Identity, bool) { return cloudIdentity(in.RequestContext.Identity.UserArn) }}.ServeHTTP(rec, req)
	return l.APIGatewayProxyResponse{StatusCode: rec.Code, Body: rec.Body.String(), Headers: map[string]string{"Content-Type": "application/json", "Cache-Control": "no-store"}}
}

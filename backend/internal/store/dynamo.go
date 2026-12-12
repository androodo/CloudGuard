//go:build !js

package store

import (
	"cloudguard/internal/core"
	"context"
	"errors"
	"fmt"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	db "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	t "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Dynamo struct {
	Client        *db.Client
	State, Events string
}

func Local(ctx context.Context, port int, prefix string) (*Dynamo, error) {
	if port < 1024 || port > 65535 || !regexp.MustCompile("^CloudGuard[A-Za-z0-9]+$").MatchString(prefix) {
		return nil, core.ErrInvalid
	}
	// Explicit loopback endpoint and inert credentials. Never load shared AWS config locally.
	c := db.New(db.Options{Region: "us-west-2", BaseEndpoint: aws.String(fmt.Sprintf("http://127.0.0.1:%d", port)), Credentials: credentials.NewStaticCredentialsProvider("local", "synthetic", ""), RetryMaxAttempts: 2})
	d := &Dynamo{c, prefix + "State", prefix + "Events"}
	for _, name := range []string{d.State, d.Events} {
		_, err := c.CreateTable(ctx, &db.CreateTableInput{TableName: &name, BillingMode: t.BillingModePayPerRequest, AttributeDefinitions: []t.AttributeDefinition{{AttributeName: aws.String("pk"), AttributeType: t.ScalarAttributeTypeS}, {AttributeName: aws.String("sk"), AttributeType: t.ScalarAttributeTypeS}}, KeySchema: []t.KeySchemaElement{{AttributeName: aws.String("pk"), KeyType: t.KeyTypeHash}, {AttributeName: aws.String("sk"), KeyType: t.KeyTypeRange}}})
		var exists *t.ResourceInUseException
		if err != nil && !errors.As(err, &exists) {
			return nil, err
		}
		if err := db.NewTableExistsWaiter(c).Wait(ctx, &db.DescribeTableInput{TableName: &name}, 15*time.Second); err != nil {
			return nil, err
		}
	}
	return d, nil
}
func (d *Dynamo) table(k string) *string {
	if strings.HasPrefix(k, "E#") {
		return &d.Events
	}
	return &d.State
}

type item = map[string]t.AttributeValue

func str(v string) t.AttributeValue { return &t.AttributeValueMemberS{Value: v} }
func num(n int64) t.AttributeValue  { return &t.AttributeValueMemberN{Value: strconv.FormatInt(n, 10)} }
func keys(a, k string) item         { return item{"pk": str(a), "sk": str(k)} }
func unpack(m item) (core.Row, error) {
	if len(m) == 0 {
		return core.Row{}, core.ErrMissing
	}
	k, ok := m["sk"].(*t.AttributeValueMemberS)
	v, valid := m["rev"].(*t.AttributeValueMemberN)
	b, found := m["payload"].(*t.AttributeValueMemberS)
	if !ok || !valid || !found {
		return core.Row{}, core.ErrUnknown
	}
	n, err := strconv.ParseInt(v.Value, 10, 64)
	return core.Row{Key: k.Value, Version: n, Data: []byte(b.Value)}, err
}
func (d *Dynamo) Get(ctx context.Context, a, k string) (core.Row, error) {
	out, err := d.Client.GetItem(ctx, &db.GetItemInput{TableName: d.table(k), Key: keys(a, k), ConsistentRead: aws.Bool(true)})
	if err != nil {
		return core.Row{}, err
	}
	return unpack(out.Item)
}
func (d *Dynamo) List(ctx context.Context, a, prefix string) ([]core.Row, error) {
	pages := db.NewQueryPaginator(d.Client, &db.QueryInput{TableName: d.table(prefix), KeyConditionExpression: aws.String("pk = :a AND begins_with(sk, :p)"), ExpressionAttributeValues: item{":a": str(a), ":p": str(prefix)}, ConsistentRead: aws.Bool(true)})
	var rows []core.Row
	for pages.HasMorePages() {
		out, err := pages.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, m := range out.Items {
			r, err := unpack(m)
			if err != nil {
				return nil, err
			}
			rows = append(rows, r)
		}
	}
	return rows, nil
}
func (d *Dynamo) Commit(ctx context.Context, a string, w []core.Write) error {
	tx := make([]t.TransactWriteItem, 0, len(w))
	for _, x := range w {
		expr := "attribute_not_exists(pk)"
		var values item
		if x.Expected != 0 {
			expr = "rev = :v"
			values = item{":v": num(x.Expected)}
		}
		m := keys(a, x.Key)
		op := t.TransactWriteItem{}
		if x.Check {
			op.ConditionCheck = &t.ConditionCheck{TableName: d.table(x.Key), Key: m, ConditionExpression: &expr, ExpressionAttributeValues: values}
		} else {
			m["rev"] = num(x.Expected + 1)
			m["payload"] = str(string(x.Data))
			op.Put = &t.Put{TableName: d.table(x.Key), Item: m, ConditionExpression: &expr, ExpressionAttributeValues: values}
		}
		tx = append(tx, op)
	}
	_, err := d.Client.TransactWriteItems(ctx, &db.TransactWriteItemsInput{TransactItems: tx})
	var cancelled *t.TransactionCanceledException
	if errors.As(err, &cancelled) {
		for _, r := range cancelled.CancellationReasons {
			if aws.ToString(r.Code) == "ConditionalCheckFailed" || aws.ToString(r.Code) == "TransactionConflict" {
				return core.ErrConflict
			}
		}
	}
	return err
}

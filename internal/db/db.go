// Package db connects to DynamoDB and reads every page of a Query or a Scan.
package db

import (
	"context"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/expression"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"ev-chargers/internal/chargers"
)

// Tables is the DynamoDB client and the names of our two tables. Created once per Lambda instance, in
// main, then reused by every call.
type Tables struct {
	Client *dynamodb.Client
	// The chargers, one item per charger (key chargerId), with the TownIndex GSI on town.
	Chargers string
	// One summary item written by every sync (key metaKey = "summary").
	Meta string
}

// Item is one DynamoDB item as the SDK gives it, before attributevalue turns it into a Go struct.
type Item = map[string]types.AttributeValue

// Connect reads the region, the credentials and the endpoint from the environment (in MiniStack:
// AWS_ENDPOINT_URL from serverless.yml), and the table names from provider.environment in serverless.yml.
func Connect(ctx context.Context) (Tables, error) {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return Tables{}, err
	}
	return Tables{
		Client:   dynamodb.NewFromConfig(cfg),
		Chargers: os.Getenv("TABLE_NAME"),
		Meta:     os.Getenv("META_TABLE_NAME"),
	}, nil
}

// QueryAll calls Query until the last page (one call returns at most 1 MB). Returns the items and how
// many items DynamoDB read (ScannedCount: before the FilterExpression).
func (t Tables) QueryAll(ctx context.Context, input *dynamodb.QueryInput) ([]Item, int, error) {
	var items []Item
	scanned := 0
	pages := dynamodb.NewQueryPaginator(t.Client, input)
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, page.Items...)
		scanned += int(page.ScannedCount)
	}
	return items, scanned, nil
}

// ScanAll is QueryAll for Scan.
func (t Tables) ScanAll(ctx context.Context, input *dynamodb.ScanInput) ([]Item, int, error) {
	var items []Item
	scanned := 0
	pages := dynamodb.NewScanPaginator(t.Client, input)
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, page.Items...)
		scanned += int(page.ScannedCount)
	}
	return items, scanned, nil
}

// WriteAll puts and deletes items with BatchWriteItem: 25 requests per call, the most DynamoDB takes.
// What DynamoDB didn't manage to write (UnprocessedItems, when it is busy) is sent again, a bit later.
func (t Tables) WriteAll(ctx context.Context, table string, requests []types.WriteRequest) error {
	for start := 0; start < len(requests); start += 25 {
		batch := map[string][]types.WriteRequest{table: requests[start:min(start+25, len(requests))]}
		for attempt := 1; len(batch) > 0; attempt++ {
			if attempt > 10 {
				return fmt.Errorf("DynamoDB didn't write %d items after 10 attempts", len(batch[table]))
			}
			if attempt > 1 {
				time.Sleep(time.Duration(attempt*100) * time.Millisecond)
			}
			out, err := t.Client.BatchWriteItem(ctx, &dynamodb.BatchWriteItemInput{RequestItems: batch})
			if err != nil {
				return err
			}
			batch = out.UnprocessedItems
		}
	}
	return nil
}

// Summary reads the summary item with GetItem, or nil before the first sync.
func (t Tables) Summary(ctx context.Context) (*chargers.Summary, error) {
	out, err := t.Client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: &t.Meta,
		Key:       Item{"metaKey": &types.AttributeValueMemberS{Value: chargers.SummaryKey}},
	})
	if err != nil || out.Item == nil {
		return nil, err
	}
	var summary chargers.Summary
	if err := attributevalue.UnmarshalMap(out.Item, &summary); err != nil {
		return nil, err
	}
	return &summary, nil
}

// ListProjection is the ProjectionExpression of the list requests: only what the map needs
// (chargers.ListFields), not the details. The expression builder writes the #names itself, because some
// attribute names are reserved words in DynamoDB.
func ListProjection() expression.ProjectionBuilder {
	var fields []expression.NameBuilder
	for _, field := range chargers.ListFields {
		fields = append(fields, expression.Name(field))
	}
	return expression.NamesList(fields[0], fields[1:]...)
}

// Filter turns the page's filters into a FilterExpression: ?verified=true, ?minPoints=2, and for
// "Brzi punjači" ?minPowerKW=50 and ?connector=CCS. Used by
// GET /chargers and GET /nearby. A filter is applied after DynamoDB reads the items, so it makes the
// answer smaller, not the read. Returns the condition (nil without filters), or a message for the page
// when a filter is wrong.
func Filter(params map[string]string) (*expression.ConditionBuilder, string) {
	var condition *expression.ConditionBuilder
	add := func(next expression.ConditionBuilder) {
		if condition != nil {
			next = condition.And(next)
		}
		condition = &next
	}
	if params["verified"] == "true" {
		add(expression.Name("isRecentlyVerified").Equal(expression.Value(true)))
	}
	if text := params["minPoints"]; text != "" {
		minPoints, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil {
			return nil, "minPoints mora da bude ceo broj"
		}
		if minPoints > 1 {
			add(expression.Name("numberOfPoints").GreaterThanEqual(expression.Value(minPoints)))
		}
	}
	if text := strings.TrimSpace(params["minPowerKW"]); text != "" {
		minPower, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(minPower) || math.IsInf(minPower, 0) || minPower < 0 {
			return nil, "minPowerKW mora da bude broj kilovata, npr. 50"
		}
		// Chargers without a known power have no maxPowerKW, and the comparison leaves them out.
		if minPower > 0 {
			add(expression.Name("maxPowerKW").GreaterThanEqual(expression.Value(minPower)))
		}
	}
	if text := params["connector"]; text != "" {
		kind := connectorKind(text)
		if kind == "" {
			return nil, "connector mora da bude jedan od: " + strings.Join(chargers.ConnectorKinds, ", ")
		}
		add(expression.Name("connectorTypes").Contains(kind))
	}
	return condition, ""
}

// connectorKind finds the kind in chargers.ConnectorKinds however it was written: "Type 2", "type2",
// "TYPE+2" ('+' is a space in a URL, and not every server decodes it). "" when there is no such kind.
func connectorKind(text string) string {
	squash := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, s)
	}
	for _, kind := range chargers.ConnectorKinds {
		if squash(kind) == squash(text) {
			return kind
		}
	}
	return ""
}

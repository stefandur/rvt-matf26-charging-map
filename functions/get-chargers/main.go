package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/expression"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"ev-chargers/internal/chargers"
	"ev-chargers/internal/db"
	"ev-chargers/internal/respond"
	"ev-chargers/internal/towns"
)

var tables db.Tables

func main() {
	var err error
	if tables, err = db.Connect(context.Background()); err != nil {
		panic(err)
	}
	lambda.Start(handler)
}

type answer struct {
	// null for "Cela Srbija"
	Town         *string         `json:"town"`
	TownName     string          `json:"townName"`
	Count        int             `json:"count"`
	ScannedCount int             `json:"scannedCount"`
	Chargers     []chargers.Item `json:"chargers"`
}

func handler(ctx context.Context, request events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	respond.LogRequest(request)
	// QueryStringParameters is nil when the address has no ?..., and reading a nil map gives "".
	params := request.QueryStringParameters
	condition, problem := db.Filter(params)
	if problem != "" {
		return respond.Error(400, problem), nil
	}
	builder := expression.NewBuilder().WithProjection(db.ListProjection())
	if condition != nil {
		builder = builder.WithFilter(*condition)
	}

	var items []db.Item
	var scanned int
	var err error
	body := answer{}
	if text, ok := params["town"]; ok {
		// Normalized exactly the way syncChargers normalized it when writing: "  БЕОГРАД " -> "beograd".
		town := towns.Normalize(text)
		if town == "" {
			return respond.Error(400, "Unesite naziv grada"), nil
		}
		expr, buildErr := builder.WithKeyCondition(expression.Key("town").Equal(expression.Value(town))).Build()
		if buildErr != nil {
			return respond.Error(500, buildErr.Error()), nil
		}
		// Query on the GSI: reads only this town's chargers.
		items, scanned, err = tables.QueryAll(ctx, &dynamodb.QueryInput{
			TableName:                 &tables.Chargers,
			IndexName:                 aws.String("TownIndex"),
			KeyConditionExpression:    expr.KeyCondition(),
			FilterExpression:          expr.Filter(),
			ProjectionExpression:      expr.Projection(),
			ExpressionAttributeNames:  expr.Names(),
			ExpressionAttributeValues: expr.Values(),
		})
		body.Town, body.TownName = &town, towns.Name(town)
	} else {
		expr, buildErr := builder.Build()
		if buildErr != nil {
			return respond.Error(500, buildErr.Error()), nil
		}
		// "Cela Srbija": every charger, so a Scan. Here it is fine: we need every item anyway, so nothing
		// is read for nothing, and the table is small (128 chargers in December 2026, one Scan page).
		items, scanned, err = tables.ScanAll(ctx, &dynamodb.ScanInput{
			TableName:                 &tables.Chargers,
			FilterExpression:          expr.Filter(),
			ProjectionExpression:      expr.Projection(),
			ExpressionAttributeNames:  expr.Names(),
			ExpressionAttributeValues: expr.Values(),
		})
		body.TownName = "Cela Srbija"
	}
	if err != nil {
		fmt.Printf("ERROR: %v\n", err)
		return respond.Error(500, "Čitanje iz baze nije uspelo"), nil
	}

	// Not nil, so that no chargers is [] in JSON and not null.
	list := []chargers.Item{}
	if err := attributevalue.UnmarshalListOfMaps(items, &list); err != nil {
		return respond.Error(500, err.Error()), nil
	}
	slices.SortStableFunc(list, func(a, b chargers.Item) int {
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	})
	fmt.Printf("Count: %d ScannedCount: %d\n", len(list), scanned)
	body.Count, body.ScannedCount, body.Chargers = len(list), scanned, list
	return respond.JSON(200, body), nil
}

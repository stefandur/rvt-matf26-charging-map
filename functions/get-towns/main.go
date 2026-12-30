package main

import (
	"context"
	"fmt"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"

	"ev-chargers/internal/chargers"
	"ev-chargers/internal/db"
	"ev-chargers/internal/respond"
)

var tables db.Tables

func main() {
	var err error
	if tables, err = db.Connect(context.Background()); err != nil {
		panic(err)
	}
	lambda.Start(handler)
}

func handler(ctx context.Context, request events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	respond.LogRequest(request)
	summary, err := tables.Summary(ctx)
	if err != nil {
		fmt.Printf("ERROR: %v\n", err)
		return respond.Error(500, "Čitanje iz baze nije uspelo"), nil
	}
	if summary == nil {
		// Before the first sync.
		return respond.JSON(200, map[string]any{"syncedAt": nil, "chargerCount": 0, "towns": []any{}}), nil
	}
	if summary.Towns == nil {
		summary.Towns = []chargers.TownCount{}
	}
	return respond.JSON(200, summary), nil
}

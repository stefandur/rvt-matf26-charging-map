package main

import (
	"context"
	"fmt"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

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
	id := request.PathParameters["id"]
	// GetItem: the whole primary key is known, so DynamoDB reads exactly one item.
	out, err := tables.Client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: &tables.Chargers,
		Key:       db.Item{"chargerId": &types.AttributeValueMemberS{Value: id}},
	})
	if err != nil {
		fmt.Printf("ERROR: %v\n", err)
		return respond.Error(500, "Čitanje iz baze nije uspelo"), nil
	}
	if out.Item == nil {
		return respond.Error(404, fmt.Sprintf("Punjač %s ne postoji", id)), nil
	}
	var item chargers.Item
	if err := attributevalue.UnmarshalMap(out.Item, &item); err != nil {
		return respond.Error(500, err.Error()), nil
	}
	return respond.JSON(200, item), nil
}

package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/expression"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"ev-chargers/internal/chargers"
	"ev-chargers/internal/db"
	"ev-chargers/internal/respond"
)


const (
	minRadiusKm     = 1
	maxRadiusKm     = 100
	defaultRadiusKm = 10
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
	Lat          float64                  `json:"lat"`
	Lon          float64                  `json:"lon"`
	RadiusKm     float64                  `json:"radiusKm"`
	Count        int                      `json:"count"`
	ScannedCount int                      `json:"scannedCount"`
	Chargers     []chargers.NearbyCharger `json:"chargers"`
	// The nearest charger of all, also outside the circle. null when there are no chargers at all.
	Nearest *chargers.NearbyCharger `json:"nearest"`
}

// number reads one query parameter as a number from min to max. When it is missing, fallback, or wrong
// without one (nil). "NaN" and "Inf" are wrong too: they are not between min and max.
func number(params map[string]string, name string, fallback *float64, min, max float64) (float64, bool) {
	text := strings.TrimSpace(params[name])
	if text == "" {
		if fallback == nil {
			return 0, false
		}
		return *fallback, true
	}
	value, err := strconv.ParseFloat(text, 64)
	return value, err == nil && value >= min && value <= max
}

func handler(ctx context.Context, request events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	respond.LogRequest(request)
	params := request.QueryStringParameters
	// lat and lon must be given; radiusKm may be left out.
	lat, okLat := number(params, "lat", nil, -90, 90)
	lon, okLon := number(params, "lon", nil, -180, 180)
	if !okLat || !okLon {
		return respond.Error(400, "Tačka nije dobra: lat i lon moraju da budu koordinate, npr. ?lat=44.81&lon=20.46"), nil
	}
	fallback := float64(defaultRadiusKm)
	radiusKm, ok := number(params, "radiusKm", &fallback, minRadiusKm, maxRadiusKm)
	if !ok {
		return respond.Error(400, fmt.Sprintf("radiusKm mora da bude broj od %d do %d", minRadiusKm, maxRadiusKm)), nil
	}
	condition, problem := db.Filter(params)
	if problem != "" {
		return respond.Error(400, problem), nil
	}

	// DynamoDB can't search by distance: it only knows keys. So a Scan of the whole (small) table, and the
	// distances are computed here. With millions of chargers, a geohash as the key of an index would let a
	// Query read only the chargers around the point.
	builder := expression.NewBuilder().WithProjection(db.ListProjection())
	if condition != nil {
		builder = builder.WithFilter(*condition)
	}
	expr, err := builder.Build()
	if err != nil {
		return respond.Error(500, err.Error()), nil
	}
	items, scanned, err := tables.ScanAll(ctx, &dynamodb.ScanInput{
		TableName:                 &tables.Chargers,
		FilterExpression:          expr.Filter(),
		ProjectionExpression:      expr.Projection(),
		ExpressionAttributeNames:  expr.Names(),
		ExpressionAttributeValues: expr.Values(),
	})
	if err != nil {
		fmt.Printf("ERROR: %v\n", err)
		return respond.Error(500, "Čitanje iz baze nije uspelo"), nil
	}
	var list []chargers.Item
	if err := attributevalue.UnmarshalListOfMaps(items, &list); err != nil {
		return respond.Error(500, err.Error()), nil
	}

	inCircle, nearest := chargers.Nearby(list, lat, lon, radiusKm)
	fmt.Printf("Count: %d ScannedCount: %d\n", len(inCircle), scanned)
	return respond.JSON(200, answer{
		Lat: lat, Lon: lon, RadiusKm: radiusKm,
		Count: len(inCircle), ScannedCount: scanned,
		Chargers: inCircle, Nearest: nearest,
	}), nil
}

// Draws docs/architecture.png with go-diagrams. A module of its own (go.mod here), so that this library is
// not a dependency of the Lambdas. It writes Graphviz's input (go-diagrams/architecture.dot, with the
// icons next to it); Graphviz (dot) turns it into the picture:
//
//	cd docs/architecture
//	go run .
//	cd go-diagrams && dot -Tpng architecture.dot -o ../../architecture.png
package main

import (
	"log"
	"strings"

	"github.com/blushft/go-diagrams/diagram"
	"github.com/blushft/go-diagrams/nodes/apps"
	"github.com/blushft/go-diagrams/nodes/aws"
)

const (
	pink  = "#E7157B"
	dark  = "#232F3E"
	blue  = "#3334B9"
	green = "#7AA116"
)

// edge: an arrow with a label, a color, and dashed for the arrows to the tables.
func edge(label, color string, dashed bool) diagram.EdgeOption {
	return func(o *diagram.EdgeOptions) {
		o.Label, o.Color, o.Forward = label, color, true
		o.Font.Size = 12
		if dashed {
			o.Style = "dashed"
		}
	}
}

// node: a label under the icon. go-diagrams makes room for one line of label only (it counts "/n",
// not "\n"), so each extra line gets 0.4 more of height here.
func node(label string) diagram.NodeOption {
	return func(o *diagram.NodeOptions) {
		o.Label = label
		o.Font.Size = 13
		o.Height += 0.4 * float64(strings.Count(label, `\n`))
	}
}

func main() {
	d, err := diagram.New(
		diagram.Filename("architecture"),
		diagram.Label("Projekat · EV punjači u Srbiji"),
		diagram.Direction("LR"),
		diagram.WithAttributes(map[string]string{"pad": "0.4", "nodesep": "0.7", "ranksep": "1.5", "fontsize": "22", "splines": "spline"}),
	)
	if err != nil {
		log.Fatal(err)
	}

	browser := apps.Client.Client(node(`Browser\nmapa punjača`))
	you := apps.Client.User(node(`Vi\n./start.sh`))
	ocm := apps.Network.Internet(node(`Open Charge Map\napi.openchargemap.io`))

	schedule := aws.Integration.Eventbridge(node(`EventBridge\nrate(5 minutes)`))
	api := aws.Network.ApiGateway(node(`API Gateway\nHTTP API\nCORS: adresa stranice`))
	bucket := aws.Storage.SimpleStorageServiceS3(node(`S3 bucket\nev-chargers-web-local\nstatički sajt`))

	syncFn := aws.Compute.Lambda(node("syncChargers"))
	getChargers := aws.Compute.Lambda(node("getChargers"))
	getCharger := aws.Compute.Lambda(node("getCharger"))
	getNearby := aws.Compute.Lambda(node("getNearby"))
	getTowns := aws.Compute.Lambda(node("getTowns"))

	table := aws.Database.Dynamodb(node(`chargers-local\nGSI TownIndex (town)`))
	meta := aws.Database.Dynamodb(node(`chargers-meta-local\nsažetak: gradovi, vreme`))

	cloud := diagram.NewGroup("aws").Label("AWS (lokalno: MiniStack, localhost:4566)").Add(schedule, api, bucket)
	cloud.NewGroup("lambdas").Label("Lambde (Go)").Add(syncFn, getChargers, getCharger, getNearby, getTowns)
	cloud.NewGroup("dynamodb").Label("DynamoDB").Add(table, meta)
	d.Add(browser, you, ocm).Group(cloud)

	d.Connect(schedule, syncFn, edge("na svakih 5 min", pink, false))
	d.Connect(syncFn, ocm, edge("GET /v3/poi?countrycode=RS", dark, false))
	d.Connect(syncFn, table, edge("BatchWriteItem, Scan", blue, true))
	d.Connect(syncFn, meta, edge("PutItem", blue, true))

	d.Connect(browser, api, edge("fetch", pink, false), diagram.Bidirectional())
	d.Connect(api, syncFn, edge("POST /sync", pink, false))
	d.Connect(api, getChargers, edge("GET /chargers", pink, false))
	d.Connect(api, getCharger, edge("GET /chargers/{id}", pink, false))
	d.Connect(api, getNearby, edge("GET /nearby", pink, false))
	d.Connect(api, getTowns, edge("GET /towns", pink, false))
	d.Connect(getChargers, table, edge(`Query na TownIndex\n(Scan za celu Srbiju)`, blue, true))
	d.Connect(getCharger, table, edge("GetItem", blue, true))
	d.Connect(getNearby, table, edge(`Scan, udaljenost\nu Lambdi`, blue, true))
	d.Connect(getTowns, meta, edge("GetItem", blue, true))

	d.Connect(browser, bucket, edge("GET index.html, app.js, config.js", green, false))
	d.Connect(you, bucket, edge(`PutObject\nweb/* + config.js`, dark, false))

	if err := d.Render(); err != nil {
		log.Fatal(err)
	}
}

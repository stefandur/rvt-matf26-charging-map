package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/expression"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"ev-chargers/internal/chargers"
	"ev-chargers/internal/db"
	"ev-chargers/internal/respond"
)

const (
	ocmURL = "https://api.openchargemap.io/v3/poi"
	// OCM refuses requests without a User-Agent of their own with 403.
	userAgent = "ev-chargers-matf/1.0"
	// OCM has 128 chargers in Serbia (December 2026). If it returns exactly this many, some are missing: raise it.
	maxResults = 5000
	// POST /sync starts a download from OCM. Once a minute is enough, and protects OCM (and our key) from
	// someone clicking the button again and again.
	minSecondsBetweenManualSyncs = 60
)

var tables db.Tables

func main() {
	var err error
	if tables, err = db.Connect(context.Background()); err != nil {
		panic(err)
	}
	lambda.Start(handler)
}

// codeRoot is the folder the Lambda's zip was unpacked into: OCM_CA_FILE is relative to it.
func codeRoot() string {
	if root := os.Getenv("LAMBDA_TASK_ROOT"); root != "" {
		return root
	}
	executable, _ := os.Executable()
	return filepath.Dir(executable)
}

// ocmClient is the HTTP client for OCM. Directly, or through OCM_PROXY on networks where only a proxy
// reaches the internet. Such proxies often re-sign HTTPS with their own certificate: OCM_CA_FILE then
// trusts it too. Both are optional, and come from .env through serverless.yml (README, "Mreža sa proxy-jem").
func ocmClient() (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if proxy := os.Getenv("OCM_PROXY"); proxy != "" {
		proxyURL, err := url.Parse(proxy)
		if err != nil {
			return nil, fmt.Errorf("OCM_PROXY %q is not an address like http://proxy:3128", proxy)
		}
		transport.Proxy = http.ProxyURL(proxyURL)
	}
	if caFile := os.Getenv("OCM_CA_FILE"); caFile != "" {
		pem, err := os.ReadFile(filepath.Join(codeRoot(), caFile))
		if err != nil {
			return nil, fmt.Errorf("OCM_CA_FILE %s is not in the project folder", caFile)
		}
		roots, err := x509.SystemCertPool()
		if err != nil {
			roots = x509.NewCertPool()
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("OCM_CA_FILE %s has no certificate in it (PEM)", caFile)
		}
		transport.TLSClientConfig = &tls.Config{RootCAs: roots}
	}
	return &http.Client{Transport: transport, Timeout: 20 * time.Second}, nil
}

// fetchChargers downloads every charger in Serbia from Open Charge Map.
func fetchChargers(ctx context.Context) ([]chargers.OCMCharger, error) {
	client, err := ocmClient()
	if err != nil {
		return nil, err
	}
	params := url.Values{
		// The key comes from .env through serverless.yml: it is never written in the code.
		"key":         {os.Getenv("OCM_API_KEY")},
		"countrycode": {"RS"},
		"maxresults":  {strconv.Itoa(maxResults)},
		// compact=false: with names (connector type, operator, status), not only their IDs, for the details.
		// verbose=false: without empty fields.
		"compact": {"false"},
		"verbose": {"false"},
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, ocmURL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", userAgent)
	response, err := client.Do(request)
	if err != nil {
		// Go's error starts with the URL, which has the key in it, and errors end up in the logs.
		// Only the reason goes into the message.
		var urlError *url.Error
		if errors.As(err, &urlError) {
			err = urlError.Err
		}
		return nil, fmt.Errorf("Open Charge Map can't be reached: %v. Behind a proxy? See README", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Open Charge Map answered HTTP %s. Is OCM_API_KEY in .env right?", response.Status)
	}
	var raw []json.RawMessage
	if err := json.NewDecoder(response.Body).Decode(&raw); err != nil {
		return nil, fmt.Errorf("Open Charge Map's answer is not a list of chargers: %v", err)
	}
	// One charger at a time: a charger with an odd value is skipped (and logged), the others are kept.
	list := make([]chargers.OCMCharger, 0, len(raw))
	for _, one := range raw {
		var charger chargers.OCMCharger
		if err := json.Unmarshal(one, &charger); err != nil || charger.ID == 0 {
			fmt.Printf("WARNING: skipped a charger from OCM (%v): %.200s\n", err, one)
			continue
		}
		list = append(list, charger)
	}
	return list, nil
}

// removeStale deletes the chargers that are no longer on OCM. Returns how many.
func removeStale(ctx context.Context, fresh map[string]int) (int, error) {
	expr, err := expression.NewBuilder().WithProjection(expression.NamesList(expression.Name("chargerId"))).Build()
	if err != nil {
		return 0, err
	}
	stored, _, err := tables.ScanAll(ctx, &dynamodb.ScanInput{
		TableName:                &tables.Chargers,
		ProjectionExpression:     expr.Projection(),
		ExpressionAttributeNames: expr.Names(),
	})
	if err != nil {
		return 0, err
	}
	var deletes []types.WriteRequest
	for _, item := range stored {
		var key struct {
			ChargerID string `dynamodbav:"chargerId"`
		}
		if err := attributevalue.UnmarshalMap(item, &key); err != nil {
			return 0, err
		}
		if _, ok := fresh[key.ChargerID]; !ok {
			// The item has only chargerId (the projection), which is exactly its key.
			deletes = append(deletes, types.WriteRequest{DeleteRequest: &types.DeleteRequest{Key: item}})
		}
	}
	return len(deletes), tables.WriteAll(ctx, tables.Chargers, deletes)
}

type syncResult struct {
	Written  int    `json:"written"`
	Removed  int    `json:"removed"`
	Towns    int    `json:"towns"`
	SyncedAt string `json:"syncedAt"`
}

// sync downloads everything from OCM and makes the tables match it.
func sync(ctx context.Context) (syncResult, error) {
	list, err := fetchChargers(ctx)
	if err != nil {
		return syncResult{}, err
	}
	if len(list) == 0 {
		// Rather keep the last good data than show an empty map because of one bad answer.
		return syncResult{}, errors.New("Open Charge Map returned no chargers: the table is left as it was")
	}
	if len(list) >= maxResults {
		fmt.Printf("WARNING: OCM returned %d chargers, the maximum asked for. Raise maxResults.\n", len(list))
	}

	// By chargerId: if OCM lists a charger twice, it is written (and counted) once.
	var items []chargers.Item
	position := map[string]int{}
	for _, charger := range list {
		item := chargers.ToItem(charger)
		if i, seen := position[item.ChargerID]; seen {
			items[i] = item
			continue
		}
		position[item.ChargerID] = len(items)
		items = append(items, item)
	}
	puts := make([]types.WriteRequest, 0, len(items))
	for _, item := range items {
		attributes, err := attributevalue.MarshalMap(item)
		if err != nil {
			return syncResult{}, err
		}
		puts = append(puts, types.WriteRequest{PutRequest: &types.PutRequest{Item: attributes}})
	}
	if err := tables.WriteAll(ctx, tables.Chargers, puts); err != nil {
		return syncResult{}, err
	}
	removed, err := removeStale(ctx, position)
	if err != nil {
		return syncResult{}, err
	}

	syncedAt := time.Now().UTC().Format("2006-01-02T15:04:05-07:00")
	summary := chargers.Summarize(items, syncedAt)
	attributes, err := attributevalue.MarshalMap(summary)
	if err != nil {
		return syncResult{}, err
	}
	if _, err := tables.Client.PutItem(ctx, &dynamodb.PutItemInput{TableName: &tables.Meta, Item: attributes}); err != nil {
		return syncResult{}, err
	}
	return syncResult{Written: len(items), Removed: removed, Towns: len(summary.Towns), SyncedAt: syncedAt}, nil
}

func logResult(result syncResult, started time.Time) {
	line, _ := json.Marshal(struct {
		syncResult
		Seconds float64 `json:"seconds"`
	}{result, math.Round(time.Since(started).Seconds()*10) / 10})
	fmt.Println(string(line))
}

func handler(ctx context.Context, event json.RawMessage) (any, error) {
	// Only POST /sync is an HTTP request, and needs an HTTP answer. The schedule and invoke get the result.
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(event, &fields)
	_, fromAPI := fields["requestContext"]
	started := time.Now()

	if !fromAPI {
		result, err := sync(ctx)
		if err != nil {
			return nil, err
		}
		logResult(result, started)
		return result, nil
	}

	summary, err := tables.Summary(ctx)
	if err != nil {
		fmt.Printf("ERROR: %v\n", err)
		return respond.Error(500, "Čitanje iz baze nije uspelo"), nil
	}
	if summary != nil {
		if last, err := time.Parse(time.RFC3339, summary.SyncedAt); err == nil {
			if since := time.Since(last).Seconds(); since < minSecondsBetweenManualSyncs {
				wait := int(minSecondsBetweenManualSyncs-since) + 1
				return respond.Error(429, fmt.Sprintf("Podaci su upravo osveženi. Pokušajte ponovo za %d s.", wait)), nil
			}
		}
	}
	result, err := sync(ctx)
	if err != nil {
		// The page gets a message, the logs get the whole error.
		fmt.Printf("ERROR: %v\n", err)
		return respond.Error(502, "Preuzimanje sa Open Charge Map nije uspelo: "+err.Error()), nil
	}
	logResult(result, started)
	return respond.JSON(200, result), nil
}

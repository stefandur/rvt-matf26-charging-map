// Package respond builds the API's JSON answers and logs every request.
package respond

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/aws/aws-lambda-go/events"
)

// JSON is an HTTP API answer with a JSON body.
func JSON(status int, body any) events.APIGatewayV2HTTPResponse {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	// "<" and "&" stay as they are, instead of \u003c and \u0026: the page puts text in with textContent.
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(body); err != nil {
		return Error(500, "Odgovor ne može da se napravi")
	}
	return events.APIGatewayV2HTTPResponse{
		StatusCode: status,
		Headers:    map[string]string{"Content-Type": "application/json; charset=utf-8"},
		Body:       buffer.String(),
	}
}

// Error is an answer with only a message, which the page shows: {"message": "Unesite naziv grada"}.
func Error(status int, message string) events.APIGatewayV2HTTPResponse {
	return JSON(status, map[string]string{"message": message})
}

// LogRequest writes one line in the logs (npm run logs) for every API call.
func LogRequest(request events.APIGatewayV2HTTPRequest) {
	line, _ := json.Marshal(map[string]any{
		"request": request.RequestContext.HTTP.Method + " " + request.RequestContext.HTTP.Path,
		"query":   request.QueryStringParameters,
		"path":    request.PathParameters,
	})
	fmt.Println(string(line))
}

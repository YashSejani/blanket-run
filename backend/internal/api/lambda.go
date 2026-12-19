package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"

	"github.com/aws/aws-lambda-go/events"
)

// LambdaHandler adapts an http.Handler to API Gateway HTTP API (payload v2) events,
// so routing and handlers are identical locally and on Lambda.
func LambdaHandler(h http.Handler) func(context.Context, events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	return func(ctx context.Context, e events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
		body := []byte(e.Body)
		if e.IsBase64Encoded {
			decoded, err := base64.StdEncoding.DecodeString(e.Body)
			if err != nil {
				return events.APIGatewayV2HTTPResponse{}, fmt.Errorf("decode body: %w", err)
			}
			body = decoded
		}
		url := e.RawPath
		if e.RawQueryString != "" {
			url += "?" + e.RawQueryString
		}
		req, err := http.NewRequestWithContext(ctx, e.RequestContext.HTTP.Method, url, bytes.NewReader(body))
		if err != nil {
			return events.APIGatewayV2HTTPResponse{}, fmt.Errorf("build request: %w", err)
		}
		for k, v := range e.Headers {
			req.Header.Set(k, v)
		}

		rw := &responseWriter{header: http.Header{}, status: http.StatusOK}
		h.ServeHTTP(rw, req)

		headers := make(map[string]string, len(rw.header))
		for k, v := range rw.header {
			headers[k] = strings.Join(v, ", ")
		}
		return events.APIGatewayV2HTTPResponse{StatusCode: rw.status, Headers: headers, Body: rw.body.String()}, nil
	}
}

type responseWriter struct {
	header      http.Header
	body        bytes.Buffer
	status      int
	wroteHeader bool
}

func (w *responseWriter) Header() http.Header { return w.header }

func (w *responseWriter) WriteHeader(status int) {
	if !w.wroteHeader {
		w.status, w.wroteHeader = status, true
	}
}

func (w *responseWriter) Write(b []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.body.Write(b)
}

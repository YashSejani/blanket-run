// Command api serves the Blanket Run API: on AWS Lambda when running there,
// otherwise as a local HTTP server (default :8080).
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/YashSejani/blanket-run/backend/internal/api"
	"github.com/YashSejani/blanket-run/backend/internal/store"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	db, err := store.NewClient(context.Background(), os.Getenv("DDB_ENDPOINT"))
	if err != nil {
		log.Error("dynamodb client", "err", err)
		os.Exit(1)
	}
	h := api.NewHandler(store.New(db, envOr("TABLE_NAME", "BlanketRun")), log)

	if os.Getenv("AWS_LAMBDA_RUNTIME_API") != "" {
		lambda.Start(api.LambdaHandler(h))
		return
	}

	addr := envOr("ADDR", ":8080")
	log.Info("listening", "addr", addr)
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

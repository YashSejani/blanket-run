// Command seed loads Blanket Run demo data: a Delhi winter-relief drive with
// three drop points, eight bundles and three night shelters.
//
//	go run ./cmd/seed -table BlanketRun -reset                                  # AWS
//	go run ./cmd/seed -endpoint http://localhost:8000 -create-table -reset      # DynamoDB Local
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/YashSejani/blanket-run/backend/internal/store"
)

var points = []store.Point{
	{ID: "karol-bagh", Name: "Karol Bagh Gurudwara", Area: "Karol Bagh"},
	{ID: "lajpat-nagar", Name: "Lajpat Nagar Community Hall", Area: "Lajpat Nagar"},
	{ID: "mayur-vihar", Name: "Mayur Vihar RWA Office", Area: "Mayur Vihar Phase 1"},
}

var shelters = []store.Shelter{
	{ID: "sarai-kale-khan", Name: "Sarai Kale Khan Night Shelter", Area: "Near ISBT", Needs: store.Items{Blankets: 40, Jackets: 12}},
	{ID: "yamuna-pushta", Name: "Yamuna Pushta Shelter", Area: "Yamuna Pushta", Needs: store.Items{Blankets: 25, Jackets: 20}},
	{ID: "kashmere-gate", Name: "Kashmere Gate Rain Basera", Area: "Kashmere Gate", Needs: store.Items{Blankets: 15, Jackets: 8}},
}

var bundles = []store.Bundle{
	{ID: "B1", PointID: "karol-bagh", Items: store.Items{Blankets: 12, Jackets: 0}},
	{ID: "B2", PointID: "karol-bagh", Items: store.Items{Blankets: 6, Jackets: 6}},
	{ID: "B3", PointID: "karol-bagh", Items: store.Items{Blankets: 10, Jackets: 4}},
	{ID: "B4", PointID: "lajpat-nagar", Items: store.Items{Blankets: 8, Jackets: 2}},
	{ID: "B5", PointID: "lajpat-nagar", Items: store.Items{Blankets: 0, Jackets: 10}},
	{ID: "B6", PointID: "lajpat-nagar", Items: store.Items{Blankets: 15, Jackets: 0}},
	{ID: "B7", PointID: "mayur-vihar", Items: store.Items{Blankets: 5, Jackets: 5}},
	{ID: "B8", PointID: "mayur-vihar", Items: store.Items{Blankets: 9, Jackets: 3}},
}

func main() {
	var (
		table    = flag.String("table", "BlanketRun", "DynamoDB table name")
		endpoint = flag.String("endpoint", "", "DynamoDB endpoint (e.g. http://localhost:8000 for DynamoDB Local)")
		create   = flag.Bool("create-table", false, "create the table if it does not exist (DynamoDB Local)")
		reset    = flag.Bool("reset", false, "delete all items before seeding")
	)
	flag.Parse()
	if err := run(context.Background(), *table, *endpoint, *create, *reset); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, table, endpoint string, create, reset bool) error {
	db, err := store.NewClient(ctx, endpoint)
	if err != nil {
		return err
	}
	if create {
		var inUse *types.ResourceInUseException
		if err := store.CreateTable(ctx, db, table); err != nil && !errors.As(err, &inUse) {
			return err
		}
	}
	s := store.New(db, table)
	if reset {
		n, err := s.DeleteAll(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("deleted %d items\n", n)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	for _, p := range points {
		if err := s.PutPoint(ctx, p); err != nil {
			return err
		}
	}
	for _, sh := range shelters {
		sh.NeedsVersion, sh.UpdatedAt = 1, now
		if err := s.PutShelter(ctx, sh); err != nil {
			return err
		}
	}
	for _, b := range bundles {
		b.Status, b.Version = store.StatusAvailable, 1
		if err := s.PutBundle(ctx, b); err != nil {
			return err
		}
	}
	fmt.Printf("seeded %s: %d points, %d shelters, %d bundles\n", table, len(points), len(shelters), len(bundles))
	return nil
}

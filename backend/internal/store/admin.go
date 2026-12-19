package store

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// CreateTable creates the table with the same schema as template.yaml.
// It is used for DynamoDB Local and tests; in AWS the SAM stack owns the table.
func CreateTable(ctx context.Context, db *dynamodb.Client, table string) error {
	attr := func(n string) types.AttributeDefinition {
		return types.AttributeDefinition{AttributeName: aws.String(n), AttributeType: types.ScalarAttributeTypeS}
	}
	keys := func(h, r string) []types.KeySchemaElement {
		return []types.KeySchemaElement{
			{AttributeName: aws.String(h), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String(r), KeyType: types.KeyTypeRange},
		}
	}
	_, err := db.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName:            &table,
		BillingMode:          types.BillingModePayPerRequest,
		AttributeDefinitions: []types.AttributeDefinition{attr("PK"), attr("SK"), attr("GSI1PK"), attr("GSI1SK")},
		KeySchema:            keys("PK", "SK"),
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{{
			IndexName:  aws.String(gsi1),
			KeySchema:  keys("GSI1PK", "GSI1SK"),
			Projection: &types.Projection{ProjectionType: types.ProjectionTypeAll},
		}},
	})
	if err != nil {
		return fmt.Errorf("create table %s: %w", table, err)
	}
	w := dynamodb.NewTableExistsWaiter(db)
	if err := w.Wait(ctx, &dynamodb.DescribeTableInput{TableName: &table}, 30*time.Second); err != nil {
		return fmt.Errorf("wait for table %s: %w", table, err)
	}
	return nil
}

// PutPoint writes a collection point (seed data only).
func (s *Store) PutPoint(ctx context.Context, p Point) error { return s.put(ctx, pointKey(p.ID), p) }

// PutShelter writes a shelter (seed data only).
func (s *Store) PutShelter(ctx context.Context, sh Shelter) error {
	return s.put(ctx, shelterKey(sh.ID), sh)
}

// PutBundle writes a bundle (seed data only).
func (s *Store) PutBundle(ctx context.Context, b Bundle) error {
	return s.put(ctx, bundleKey(b.ID, b.PointID), b)
}

func (s *Store) put(ctx context.Context, k key, v any) error {
	item, err := k.item(v)
	if err != nil {
		return err
	}
	if _, err := s.db.PutItem(ctx, &dynamodb.PutItemInput{TableName: &s.table, Item: item}); err != nil {
		return fmt.Errorf("put %s: %w", k.pk, err)
	}
	return nil
}

// DeleteAll removes every item in the table (demo reset only).
func (s *Store) DeleteAll(ctx context.Context) (int, error) {
	p := dynamodb.NewScanPaginator(s.db, &dynamodb.ScanInput{
		TableName:            &s.table,
		ProjectionExpression: aws.String("PK, SK"),
	})
	n := 0
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return n, fmt.Errorf("scan: %w", err)
		}
		for start := 0; start < len(page.Items); start += 25 {
			end := min(start+25, len(page.Items))
			reqs := make([]types.WriteRequest, 0, end-start)
			for _, it := range page.Items[start:end] {
				reqs = append(reqs, types.WriteRequest{DeleteRequest: &types.DeleteRequest{Key: it}})
			}
			if err := s.batchWrite(ctx, reqs); err != nil {
				return n, err
			}
			n += len(reqs)
		}
	}
	return n, nil
}

func (s *Store) batchWrite(ctx context.Context, reqs []types.WriteRequest) error {
	pending := map[string][]types.WriteRequest{s.table: reqs}
	for attempt := 0; len(pending[s.table]) > 0; attempt++ {
		if attempt == 5 {
			return fmt.Errorf("batch write: %d items unprocessed", len(pending[s.table]))
		}
		out, err := s.db.BatchWriteItem(ctx, &dynamodb.BatchWriteItemInput{RequestItems: pending})
		if err != nil {
			return fmt.Errorf("batch write: %w", err)
		}
		pending = out.UnprocessedItems
		if len(pending[s.table]) > 0 {
			time.Sleep(time.Duration(attempt+1) * 100 * time.Millisecond)
		}
	}
	return nil
}

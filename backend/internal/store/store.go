// Package store is the DynamoDB data layer for Blanket Run.
//
// Every mutation is a conditional write: claims, releases, deliveries and
// retargets are TransactWriteItems guarded by the bundle's status, owner and
// version, and by the shelter's needsVersion. Nothing does an unguarded
// read-modify-write.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const gsi1 = "GSI1"

// Store reads and writes Blanket Run entities in a single DynamoDB table.
type Store struct {
	db    *dynamodb.Client
	table string
	now   func() time.Time
}

// New returns a Store for the given table.
func New(db *dynamodb.Client, table string) *Store {
	return &Store{db: db, table: table, now: time.Now}
}

// NewClient builds a DynamoDB client. A non-empty endpoint targets DynamoDB
// Local with dummy credentials; otherwise the default AWS config chain is used.
func NewClient(ctx context.Context, endpoint string) (*dynamodb.Client, error) {
	var opts []func(*config.LoadOptions) error
	if endpoint != "" {
		opts = append(opts,
			config.WithRegion("local"),
			config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider("local", "local", "")),
		)
	}
	cfg, err := config.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}
	return dynamodb.NewFromConfig(cfg, func(o *dynamodb.Options) {
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
		}
	}), nil
}

// ---- keys ----

type key struct{ pk, sk, gpk, gsk string }

func pointKey(id string) key { return key{"POINT#" + id, "META", "POINT", id} }
func shelterKey(id string) key { return key{"SHELTER#" + id, "META", "SHELTER", id} }
func bundleKey(id, pointID string) key {
	return key{"BUNDLE#" + id, "META", "BUNDLE", pointID + "#" + id}
}
func idemKey(k string) key { return key{pk: "IDEM#" + k, sk: "IDEM"} }

func (k key) primary() map[string]types.AttributeValue {
	return map[string]types.AttributeValue{"PK": str(k.pk), "SK": str(k.sk)}
}

// item marshals v and adds the table and GSI1 keys.
func (k key) item(v any) (map[string]types.AttributeValue, error) {
	av, err := attributevalue.MarshalMap(v)
	if err != nil {
		return nil, fmt.Errorf("marshal %s: %w", k.pk, err)
	}
	av["PK"], av["SK"] = str(k.pk), str(k.sk)
	if k.gpk != "" {
		av["GSI1PK"], av["GSI1SK"] = str(k.gpk), str(k.gsk)
	}
	return av, nil
}

func str(s string) types.AttributeValue { return &types.AttributeValueMemberS{Value: s} }
func num(n int) types.AttributeValue    { return &types.AttributeValueMemberN{Value: strconv.Itoa(n)} }

func items(v Items) types.AttributeValue {
	av, _ := attributevalue.Marshal(v) // Items is two ints; marshalling cannot fail
	return av
}

// ---- reads ----

// State returns all points, bundles and shelters for the dashboard.
func (s *Store) State(ctx context.Context) (State, error) {
	st := State{Points: []Point{}, Bundles: []Bundle{}, Shelters: []Shelter{}}
	if err := s.queryType(ctx, "POINT", &st.Points); err != nil {
		return State{}, err
	}
	if err := s.queryType(ctx, "BUNDLE", &st.Bundles); err != nil {
		return State{}, err
	}
	if err := s.queryType(ctx, "SHELTER", &st.Shelters); err != nil {
		return State{}, err
	}
	return st, nil
}

func (s *Store) queryType(ctx context.Context, typ string, out any) error {
	p := dynamodb.NewQueryPaginator(s.db, &dynamodb.QueryInput{
		TableName:                 &s.table,
		IndexName:                 aws.String(gsi1),
		KeyConditionExpression:    aws.String("GSI1PK = :t"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":t": str(typ)},
	})
	var all []map[string]types.AttributeValue
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return fmt.Errorf("query %s: %w", typ, err)
		}
		all = append(all, page.Items...)
	}
	if len(all) == 0 {
		return nil
	}
	if err := attributevalue.UnmarshalListOfMaps(all, out); err != nil {
		return fmt.Errorf("unmarshal %s: %w", typ, err)
	}
	return nil
}

// Bundle returns one bundle with a strongly consistent read.
func (s *Store) Bundle(ctx context.Context, id string) (Bundle, error) {
	var b Bundle
	found, err := s.get(ctx, key{pk: "BUNDLE#" + id, sk: "META"}, &b)
	if err != nil {
		return Bundle{}, err
	}
	if !found {
		return Bundle{}, notFound("bundle", id)
	}
	return b, nil
}

// Shelter returns one shelter with a strongly consistent read.
func (s *Store) Shelter(ctx context.Context, id string) (Shelter, error) {
	var sh Shelter
	found, err := s.get(ctx, shelterKey(id), &sh)
	if err != nil {
		return Shelter{}, err
	}
	if !found {
		return Shelter{}, notFound("shelter", id)
	}
	return sh, nil
}

func (s *Store) get(ctx context.Context, k key, out any) (bool, error) {
	res, err := s.db.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      &s.table,
		Key:            k.primary(),
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return false, fmt.Errorf("get %s: %w", k.pk, err)
	}
	if res.Item == nil {
		return false, nil
	}
	if err := attributevalue.UnmarshalMap(res.Item, out); err != nil {
		return false, fmt.Errorf("unmarshal %s: %w", k.pk, err)
	}
	return true, nil
}

// ---- transactions ----

var (
	errCancelled = errors.New("transaction cancelled")
	// errRetry asks the retry loop to re-read and rebuild the transaction.
	errRetry = errors.New("retry transaction")
)

const maxAttempts = 4

// runTx executes a transaction. If DynamoDB cancels it, the per-item
// cancellation reasons are returned together with errCancelled.
func (s *Store) runTx(ctx context.Context, items []types.TransactWriteItem) ([]types.CancellationReason, error) {
	_, err := s.db.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: items})
	var tce *types.TransactionCanceledException
	if errors.As(err, &tce) {
		return tce.CancellationReasons, errCancelled
	}
	if err != nil {
		return nil, fmt.Errorf("transact write: %w", err)
	}
	return nil, nil
}

func checkFailed(r []types.CancellationReason, i int) bool {
	return i < len(r) && aws.ToString(r[i].Code) == "ConditionalCheckFailed"
}

func txConflict(r []types.CancellationReason) bool {
	for _, x := range r {
		if aws.ToString(x.Code) == "TransactionConflict" {
			return true
		}
	}
	return false
}

func oldBundle(r types.CancellationReason) (Bundle, bool) {
	var b Bundle
	if r.Item == nil || attributevalue.UnmarshalMap(r.Item, &b) != nil {
		return Bundle{}, false
	}
	return b, true
}

// idemRecord stores the response of a completed mutation so a retried request
// with the same Idempotency-Key gets the same answer instead of a second write.
type idemRecord struct {
	Fingerprint string `dynamodbav:"fingerprint"`
	Response    string `dynamodbav:"response"`
	TTL         int64  `dynamodbav:"ttl"`
}

const idemTTL = 24 * time.Hour

// mutation describes one transactional write.
type mutation[T any] struct {
	idemKey     string // optional Idempotency-Key
	fingerprint string // identifies the request the key was first used for
	// build reads the current state and returns the result the write will
	// produce plus the transaction items. Domain errors returned here (e.g. the
	// bundle is already claimed) fail fast without writing.
	build func() (T, []types.TransactWriteItem, error)
	// onCancel maps DynamoDB's per-item cancellation reasons to a domain error,
	// or returns errRetry to rebuild from fresh reads.
	onCancel func([]types.CancellationReason) error
}

// apply runs m with idempotency and retries on transaction conflicts.
func apply[T any](ctx context.Context, s *Store, m mutation[T]) (T, error) {
	var out T
	for attempt := 1; ; attempt++ {
		err := attemptOnce(ctx, s, m, &out)
		if !errors.Is(err, errRetry) {
			return out, err
		}
		if attempt == maxAttempts {
			return out, &Error{Kind: ErrBusy, Message: "Lots of volunteers are updating this right now. Please try again."}
		}
		backoff := time.Duration(attempt*attempt*15+rand.IntN(25)) * time.Millisecond
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(backoff):
		}
	}
}

func attemptOnce[T any](ctx context.Context, s *Store, m mutation[T], out *T) error {
	if m.idemKey != "" {
		replayed, err := s.replay(ctx, m.idemKey, m.fingerprint, out)
		if err != nil || replayed {
			return err
		}
	}

	res, txItems, err := m.build()
	if err != nil {
		return err
	}

	idemIdx := -1
	if m.idemKey != "" {
		put, err := s.idemPut(m.idemKey, m.fingerprint, res)
		if err != nil {
			return err
		}
		txItems = append(txItems, put)
		idemIdx = len(txItems) - 1
	}

	reasons, err := s.runTx(ctx, txItems)
	switch {
	case err == nil:
		*out = res
		return nil
	case !errors.Is(err, errCancelled):
		return err
	case txConflict(reasons):
		return errRetry
	case idemIdx >= 0 && checkFailed(reasons, idemIdx):
		// A concurrent request with the same key won; the next attempt replays its response.
		return errRetry
	default:
		return m.onCancel(reasons)
	}
}

func (s *Store) replay(ctx context.Context, idem, fingerprint string, out any) (bool, error) {
	var rec idemRecord
	found, err := s.get(ctx, idemKey(idem), &rec)
	if err != nil || !found {
		return false, err
	}
	if rec.Fingerprint != fingerprint {
		return false, &Error{Kind: ErrIdempotencyMismatch, Message: "This Idempotency-Key was already used for a different request."}
	}
	if err := json.Unmarshal([]byte(rec.Response), out); err != nil {
		return false, fmt.Errorf("decode idempotent response: %w", err)
	}
	return true, nil
}

func (s *Store) idemPut(idem, fingerprint string, res any) (types.TransactWriteItem, error) {
	body, err := json.Marshal(res)
	if err != nil {
		return types.TransactWriteItem{}, fmt.Errorf("encode idempotent response: %w", err)
	}
	item, err := idemKey(idem).item(idemRecord{
		Fingerprint: fingerprint,
		Response:    string(body),
		TTL:         s.now().Add(idemTTL).Unix(),
	})
	if err != nil {
		return types.TransactWriteItem{}, err
	}
	return types.TransactWriteItem{Put: &types.Put{
		TableName:           &s.table,
		Item:                item,
		ConditionExpression: aws.String("attribute_not_exists(PK)"),
	}}, nil
}

func (s *Store) timestamp() string { return s.now().UTC().Format(time.RFC3339) }

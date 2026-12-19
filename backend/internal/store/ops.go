package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// "status" is a DynamoDB reserved word, and aliasing version keeps expressions uniform.
var bundleNames = map[string]string{"#st": "status", "#ver": "version"}

// ClaimInput claims an AVAILABLE bundle for delivery to a shelter.
type ClaimInput struct {
	BundleID  string
	Volunteer string
	ShelterID string
	// ExpectedVersion is the bundle version the volunteer saw; 0 means "current".
	ExpectedVersion int
	IdempotencyKey  string
}

// Claim atomically marks a bundle CLAIMED by one volunteer. If two volunteers
// race for the same bundle, DynamoDB's condition lets exactly one through; the
// other gets ErrAlreadyClaimed naming the winner.
func (s *Store) Claim(ctx context.Context, in ClaimInput) (Bundle, error) {
	return apply(ctx, s, mutation[Bundle]{
		idemKey:     in.IdempotencyKey,
		fingerprint: fingerprint("claim", in.BundleID, in.Volunteer, in.ShelterID),
		build: func() (Bundle, []types.TransactWriteItem, error) {
			b, err := s.Bundle(ctx, in.BundleID)
			if err != nil {
				return Bundle{}, nil, err
			}
			sh, err := s.Shelter(ctx, in.ShelterID)
			if err != nil {
				return Bundle{}, nil, err
			}
			expected := cmp.Or(in.ExpectedVersion, b.Version)
			if b.Status != StatusAvailable {
				return Bundle{}, nil, alreadyClaimed(b)
			}
			if b.Version != expected {
				return Bundle{}, nil, staleBundle(b)
			}

			next := b
			next.Status = StatusClaimed
			next.ClaimedBy = in.Volunteer
			next.ShelterID = sh.ID
			next.ClaimedAt = s.timestamp()
			next.NeedsVersionSeen = sh.NeedsVersion
			next.Version = expected + 1

			return next, []types.TransactWriteItem{
				{Update: &types.Update{
					TableName: &s.table,
					Key:       bundleKey(b.ID, b.PointID).primary(),
					UpdateExpression: aws.String("SET #st = :claimed, claimedBy = :vol, shelterId = :sh, " +
						"claimedAt = :at, needsVersionSeen = :nv, #ver = :next"),
					ConditionExpression:      aws.String("#st = :available AND #ver = :expected"),
					ExpressionAttributeNames: bundleNames,
					ExpressionAttributeValues: map[string]types.AttributeValue{
						":claimed": str(StatusClaimed), ":available": str(StatusAvailable),
						":vol": str(next.ClaimedBy), ":sh": str(next.ShelterID), ":at": str(next.ClaimedAt),
						":nv": num(next.NeedsVersionSeen), ":next": num(next.Version), ":expected": num(expected),
					},
					ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
				}},
				shelterVersionCheck(s.table, sh),
			}, nil
		},
		onCancel: func(r []types.CancellationReason) error {
			if checkFailed(r, 0) {
				old, ok := oldBundle(r[0])
				switch {
				case !ok:
					return notFound("bundle", in.BundleID)
				case old.Status != StatusAvailable:
					return alreadyClaimed(old)
				default:
					return staleBundle(old)
				}
			}
			if checkFailed(r, 1) {
				return errRetry // shelter needs moved between our read and write; re-read them
			}
			return unexpectedCancel("claim", r)
		},
	})
}

// ReleaseInput hands a claimed bundle back to the pool.
type ReleaseInput struct {
	BundleID       string
	Volunteer      string
	IdempotencyKey string
}

// Release makes a bundle AVAILABLE again. Only the volunteer holding it may release it.
func (s *Store) Release(ctx context.Context, in ReleaseInput) (Bundle, error) {
	return apply(ctx, s, mutation[Bundle]{
		idemKey:     in.IdempotencyKey,
		fingerprint: fingerprint("release", in.BundleID, in.Volunteer),
		build: func() (Bundle, []types.TransactWriteItem, error) {
			b, err := s.Bundle(ctx, in.BundleID)
			if err != nil {
				return Bundle{}, nil, err
			}
			if b.Status != StatusClaimed || b.ClaimedBy != in.Volunteer {
				return Bundle{}, nil, notOwner(b)
			}
			next := Bundle{ID: b.ID, PointID: b.PointID, Items: b.Items, Status: StatusAvailable, Version: b.Version + 1}
			return next, []types.TransactWriteItem{{Update: &types.Update{
				TableName:                &s.table,
				Key:                      bundleKey(b.ID, b.PointID).primary(),
				UpdateExpression:         aws.String("SET #st = :available, #ver = :next REMOVE claimedBy, shelterId, claimedAt, needsVersionSeen"),
				ConditionExpression:      ownedAt(),
				ExpressionAttributeNames: bundleNames,
				ExpressionAttributeValues: map[string]types.AttributeValue{
					":available": str(StatusAvailable), ":claimed": str(StatusClaimed),
					":vol": str(in.Volunteer), ":ver": num(b.Version), ":next": num(next.Version),
				},
				ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
			}}}, nil
		},
		onCancel: func(r []types.CancellationReason) error {
			return ownerCancel(r, in.BundleID, in.Volunteer, "release")
		},
	})
}

// DeliverInput marks a claimed bundle as delivered to its shelter.
type DeliverInput struct {
	BundleID  string
	Volunteer string
	// AckNeedsVersion is the shelter needsVersion the volunteer has seen and
	// accepts; 0 means "the version at claim time".
	AckNeedsVersion int
	IdempotencyKey  string
}

// Deliver marks the bundle DELIVERED and subtracts its items from the shelter's
// needs, in one transaction. If the shelter changed its needs since the
// volunteer last looked, it fails with ErrNeedsChanged carrying the new needs,
// so the volunteer can decide to deliver anyway, retarget or release.
func (s *Store) Deliver(ctx context.Context, in DeliverInput) (Delivery, error) {
	return apply(ctx, s, mutation[Delivery]{
		idemKey:     in.IdempotencyKey,
		fingerprint: fingerprint("deliver", in.BundleID, in.Volunteer),
		build: func() (Delivery, []types.TransactWriteItem, error) {
			b, err := s.Bundle(ctx, in.BundleID)
			if err != nil {
				return Delivery{}, nil, err
			}
			if b.Status != StatusClaimed || b.ClaimedBy != in.Volunteer {
				return Delivery{}, nil, notOwner(b)
			}
			sh, err := s.Shelter(ctx, b.ShelterID)
			if err != nil {
				return Delivery{}, nil, err
			}
			ack := cmp.Or(in.AckNeedsVersion, b.NeedsVersionSeen)
			if sh.NeedsVersion != ack {
				return Delivery{}, nil, needsChanged(sh)
			}

			nb := b
			nb.Status = StatusDelivered
			nb.DeliveredAt = s.timestamp()
			nb.Version = b.Version + 1

			nsh := sh
			nsh.Needs = sh.Needs.Minus(b.Items)
			nsh.NeedsVersion = sh.NeedsVersion + 1
			nsh.UpdatedAt = nb.DeliveredAt

			return Delivery{Bundle: nb, Shelter: nsh}, []types.TransactWriteItem{
				{Update: &types.Update{
					TableName:                &s.table,
					Key:                      bundleKey(b.ID, b.PointID).primary(),
					UpdateExpression:         aws.String("SET #st = :delivered, deliveredAt = :at, #ver = :next"),
					ConditionExpression:      ownedAt(),
					ExpressionAttributeNames: bundleNames,
					ExpressionAttributeValues: map[string]types.AttributeValue{
						":delivered": str(StatusDelivered), ":claimed": str(StatusClaimed), ":at": str(nb.DeliveredAt),
						":vol": str(in.Volunteer), ":ver": num(b.Version), ":next": num(nb.Version),
					},
					ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
				}},
				{Update: &types.Update{
					TableName:           &s.table,
					Key:                 shelterKey(sh.ID).primary(),
					UpdateExpression:    aws.String("SET needs = :needs, needsVersion = :nextNv, updatedAt = :at"),
					ConditionExpression: aws.String("needsVersion = :ack"),
					ExpressionAttributeValues: map[string]types.AttributeValue{
						":needs": items(nsh.Needs), ":nextNv": num(nsh.NeedsVersion), ":at": str(nsh.UpdatedAt), ":ack": num(ack),
					},
				}},
			}, nil
		},
		onCancel: func(r []types.CancellationReason) error {
			if checkFailed(r, 0) {
				return ownerCancel(r, in.BundleID, in.Volunteer, "deliver")
			}
			if checkFailed(r, 1) {
				// The coordinator edited needs between our read and the write.
				b, err := s.Bundle(ctx, in.BundleID)
				if err != nil {
					return err
				}
				sh, err := s.Shelter(ctx, b.ShelterID)
				if err != nil {
					return err
				}
				return needsChanged(sh)
			}
			return unexpectedCancel("deliver", r)
		},
	})
}

// RetargetInput redirects a claimed bundle to a different shelter.
type RetargetInput struct {
	BundleID       string
	Volunteer      string
	ShelterID      string
	IdempotencyKey string
}

// Retarget points an in-flight claim at another shelter, recording that
// shelter's current needsVersion as the one the volunteer has seen.
func (s *Store) Retarget(ctx context.Context, in RetargetInput) (Bundle, error) {
	return apply(ctx, s, mutation[Bundle]{
		idemKey:     in.IdempotencyKey,
		fingerprint: fingerprint("retarget", in.BundleID, in.Volunteer, in.ShelterID),
		build: func() (Bundle, []types.TransactWriteItem, error) {
			b, err := s.Bundle(ctx, in.BundleID)
			if err != nil {
				return Bundle{}, nil, err
			}
			if b.Status != StatusClaimed || b.ClaimedBy != in.Volunteer {
				return Bundle{}, nil, notOwner(b)
			}
			sh, err := s.Shelter(ctx, in.ShelterID)
			if err != nil {
				return Bundle{}, nil, err
			}
			next := b
			next.ShelterID = sh.ID
			next.NeedsVersionSeen = sh.NeedsVersion
			next.Version = b.Version + 1
			return next, []types.TransactWriteItem{
				{Update: &types.Update{
					TableName:                &s.table,
					Key:                      bundleKey(b.ID, b.PointID).primary(),
					UpdateExpression:         aws.String("SET shelterId = :sh, needsVersionSeen = :nv, #ver = :next"),
					ConditionExpression:      ownedAt(),
					ExpressionAttributeNames: bundleNames,
					ExpressionAttributeValues: map[string]types.AttributeValue{
						":sh": str(sh.ID), ":nv": num(sh.NeedsVersion), ":claimed": str(StatusClaimed),
						":vol": str(in.Volunteer), ":ver": num(b.Version), ":next": num(next.Version),
					},
					ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
				}},
				shelterVersionCheck(s.table, sh),
			}, nil
		},
		onCancel: func(r []types.CancellationReason) error {
			if checkFailed(r, 0) {
				return ownerCancel(r, in.BundleID, in.Volunteer, "retarget")
			}
			if checkFailed(r, 1) {
				return errRetry
			}
			return unexpectedCancel("retarget", r)
		},
	})
}

// UpdateNeedsInput sets a shelter's needs, guarded by the version the coordinator saw.
type UpdateNeedsInput struct {
	ShelterID       string
	Needs           Items
	ExpectedVersion int
}

// UpdateNeeds replaces a shelter's needs and bumps needsVersion. Two
// coordinators editing at once cannot overwrite each other: the second gets
// ErrStaleVersion with the latest numbers.
func (s *Store) UpdateNeeds(ctx context.Context, in UpdateNeedsInput) (Shelter, error) {
	res, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:           &s.table,
		Key:                 shelterKey(in.ShelterID).primary(),
		UpdateExpression:    aws.String("SET needs = :needs, needsVersion = :next, updatedAt = :at"),
		ConditionExpression: aws.String("needsVersion = :expected"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":needs": items(in.Needs), ":next": num(in.ExpectedVersion + 1),
			":at": str(s.timestamp()), ":expected": num(in.ExpectedVersion),
		},
		ReturnValues:                        types.ReturnValueAllNew,
		ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
	})
	var ccf *types.ConditionalCheckFailedException
	if errors.As(err, &ccf) {
		var cur Shelter
		if ccf.Item == nil || attributevalue.UnmarshalMap(ccf.Item, &cur) != nil {
			return Shelter{}, notFound("shelter", in.ShelterID)
		}
		return Shelter{}, staleNeeds(cur)
	}
	if err != nil {
		return Shelter{}, fmt.Errorf("update needs: %w", err)
	}
	var sh Shelter
	if err := attributevalue.UnmarshalMap(res.Attributes, &sh); err != nil {
		return Shelter{}, fmt.Errorf("unmarshal shelter: %w", err)
	}
	return sh, nil
}

// ---- helpers ----

// ownedAt is the condition for writes by the volunteer holding a claim.
func ownedAt() *string {
	return aws.String("#st = :claimed AND claimedBy = :vol AND #ver = :ver")
}

// shelterVersionCheck asserts the shelter still has the needsVersion we read,
// so the needsVersionSeen we record on the bundle is truthful.
func shelterVersionCheck(table string, sh Shelter) types.TransactWriteItem {
	return types.TransactWriteItem{ConditionCheck: &types.ConditionCheck{
		TableName:                 aws.String(table),
		Key:                       shelterKey(sh.ID).primary(),
		ConditionExpression:       aws.String("needsVersion = :seen"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":seen": num(sh.NeedsVersion)},
	}}
}

// ownerCancel explains why a write by the claim holder was rejected.
func ownerCancel(r []types.CancellationReason, bundleID, volunteer, op string) error {
	if !checkFailed(r, 0) {
		return unexpectedCancel(op, r)
	}
	old, ok := oldBundle(r[0])
	if !ok {
		return notFound("bundle", bundleID)
	}
	if old.Status == StatusClaimed && old.ClaimedBy == volunteer {
		// Still ours but the version moved: this volunteer changed it concurrently
		// (e.g. another tab). Rebuild from fresh state.
		return errRetry
	}
	return notOwner(old)
}

func unexpectedCancel(op string, r []types.CancellationReason) error {
	codes := make([]string, len(r))
	for i, x := range r {
		codes[i] = aws.ToString(x.Code)
	}
	return fmt.Errorf("%s transaction cancelled: %v", op, codes)
}

func fingerprint(parts ...string) string {
	out := ""
	for _, p := range parts {
		out += strconv.Itoa(len(p)) + ":" + p + "|"
	}
	return out
}

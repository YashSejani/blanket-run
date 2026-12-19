package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
)

// These are integration tests against DynamoDB Local (make dev-db). Each test
// gets its own table, so they are independent. They skip if DynamoDB Local is not running.

func newTestStore(t *testing.T) *Store {
	t.Helper()
	endpoint := os.Getenv("DDB_ENDPOINT")
	if endpoint == "" {
		endpoint = "http://localhost:8000"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	db, err := NewClient(ctx, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ListTables(ctx, &dynamodb.ListTablesInput{}); err != nil {
		t.Skipf("DynamoDB Local not reachable at %s (run `make dev-db`): %v", endpoint, err)
	}

	table := fmt.Sprintf("test-%s-%d", t.Name(), time.Now().UnixNano())
	if err := CreateTable(context.Background(), db, table); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: &table})
	})

	s := New(db, table)
	ctx = context.Background()
	must(t, s.PutPoint(ctx, Point{ID: "p1", Name: "Karol Bagh Gurudwara", Area: "Karol Bagh"}))
	must(t, s.PutShelter(ctx, Shelter{ID: "s1", Name: "Sarai Kale Khan Shelter", Needs: Items{Blankets: 20, Jackets: 5}, NeedsVersion: 1}))
	must(t, s.PutShelter(ctx, Shelter{ID: "s2", Name: "Yamuna Pushta Shelter", Needs: Items{Blankets: 10, Jackets: 10}, NeedsVersion: 1}))
	must(t, s.PutBundle(ctx, Bundle{ID: "b1", PointID: "p1", Items: Items{Blankets: 10, Jackets: 4}, Status: StatusAvailable, Version: 1}))
	return s
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantKind(t *testing.T, err, kind error) {
	t.Helper()
	if !errors.Is(err, kind) {
		t.Fatalf("want %v, got %v", kind, err)
	}
}

func TestConcurrentClaimsExactlyOneWins(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	const volunteers = 50
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		winners []string
		lost    int
		start   = make(chan struct{})
	)
	for i := range volunteers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			name := fmt.Sprintf("volunteer-%02d", i)
			<-start // release all goroutines at once
			_, err := s.Claim(ctx, ClaimInput{BundleID: "b1", Volunteer: name, ShelterID: "s1", ExpectedVersion: 1})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				winners = append(winners, name)
			case errors.Is(err, ErrAlreadyClaimed), errors.Is(err, ErrStaleVersion), errors.Is(err, ErrBusy):
				lost++
			default:
				t.Errorf("%s: unexpected error: %v", name, err)
			}
		}()
	}
	close(start)
	wg.Wait()

	if len(winners) != 1 {
		t.Fatalf("want exactly 1 winner, got %d: %v", len(winners), winners)
	}
	if lost != volunteers-1 {
		t.Fatalf("want %d rejected claims, got %d", volunteers-1, lost)
	}
	b, err := s.Bundle(ctx, "b1")
	must(t, err)
	if b.Status != StatusClaimed || b.ClaimedBy != winners[0] || b.Version != 2 {
		t.Fatalf("bundle state wrong: %+v (winner %s)", b, winners[0])
	}
	t.Logf("%d concurrent claims: 1 winner (%s), %d rejected", volunteers, winners[0], lost)
}

func TestSecondClaimNamesTheWinner(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	_, err := s.Claim(ctx, ClaimInput{BundleID: "b1", Volunteer: "Asha", ShelterID: "s1"})
	must(t, err)
	_, err = s.Claim(ctx, ClaimInput{BundleID: "b1", Volunteer: "Ravi", ShelterID: "s1"})
	wantKind(t, err, ErrAlreadyClaimed)

	var de *Error
	if !errors.As(err, &de) || de.Details["claimedBy"] != "Asha" {
		t.Fatalf("error should name Asha, got %#v", err)
	}
}

func TestClaimIdempotentReplay(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	in := ClaimInput{BundleID: "b1", Volunteer: "Asha", ShelterID: "s1", IdempotencyKey: "key-1"}

	first, err := s.Claim(ctx, in)
	must(t, err)
	again, err := s.Claim(ctx, in) // network retry with the same key
	must(t, err)
	if first != again {
		t.Fatalf("replay returned a different result:\n%+v\n%+v", first, again)
	}

	b, err := s.Bundle(ctx, "b1")
	must(t, err)
	if b.Version != 2 {
		t.Fatalf("replay must not write again; version = %d", b.Version)
	}

	_, err = s.Claim(ctx, ClaimInput{BundleID: "b1", Volunteer: "Ravi", ShelterID: "s1", IdempotencyKey: "key-1"})
	wantKind(t, err, ErrIdempotencyMismatch)
}

func TestStaleExpectedVersionRejected(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	_, err := s.Claim(ctx, ClaimInput{BundleID: "b1", Volunteer: "Asha", ShelterID: "s1"})
	must(t, err)
	_, err = s.Release(ctx, ReleaseInput{BundleID: "b1", Volunteer: "Asha"})
	must(t, err)

	// Ravi's screen still shows version 1 from before Asha's claim and release.
	_, err = s.Claim(ctx, ClaimInput{BundleID: "b1", Volunteer: "Ravi", ShelterID: "s1", ExpectedVersion: 1})
	wantKind(t, err, ErrStaleVersion)
}

func TestOnlyOwnerCanRelease(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	_, err := s.Claim(ctx, ClaimInput{BundleID: "b1", Volunteer: "Asha", ShelterID: "s1"})
	must(t, err)
	_, err = s.Release(ctx, ReleaseInput{BundleID: "b1", Volunteer: "Ravi"})
	wantKind(t, err, ErrNotOwner)

	b, err := s.Release(ctx, ReleaseInput{BundleID: "b1", Volunteer: "Asha"})
	must(t, err)
	if b.Status != StatusAvailable || b.ClaimedBy != "" {
		t.Fatalf("release left bundle as %+v", b)
	}
}

func TestDeliverReducesNeeds(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	_, err := s.Claim(ctx, ClaimInput{BundleID: "b1", Volunteer: "Asha", ShelterID: "s1"})
	must(t, err)
	d, err := s.Deliver(ctx, DeliverInput{BundleID: "b1", Volunteer: "Asha"})
	must(t, err)

	// s1 needed 20 blankets / 5 jackets; the bundle had 10 / 4.
	if d.Shelter.Needs != (Items{Blankets: 10, Jackets: 1}) || d.Bundle.Status != StatusDelivered {
		t.Fatalf("unexpected delivery result %+v", d)
	}
	sh, err := s.Shelter(ctx, "s1")
	must(t, err)
	if sh.Needs != d.Shelter.Needs || sh.NeedsVersion != 2 {
		t.Fatalf("shelter not updated: %+v", sh)
	}

	_, err = s.Deliver(ctx, DeliverInput{BundleID: "b1", Volunteer: "Asha"})
	wantKind(t, err, ErrNotOwner) // already delivered, cannot deliver twice
}

func TestNeedsChangedMidRoute(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	_, err := s.Claim(ctx, ClaimInput{BundleID: "b1", Volunteer: "Ravi", ShelterID: "s1"})
	must(t, err)

	// While Ravi is on the way, the shelter coordinator says jackets are covered.
	_, err = s.UpdateNeeds(ctx, UpdateNeedsInput{ShelterID: "s1", Needs: Items{Blankets: 20, Jackets: 0}, ExpectedVersion: 1})
	must(t, err)

	_, err = s.Deliver(ctx, DeliverInput{BundleID: "b1", Volunteer: "Ravi"})
	wantKind(t, err, ErrNeedsChanged)
	var de *Error
	if !errors.As(err, &de) || de.Details["needsVersion"] != 2 {
		t.Fatalf("NEEDS_CHANGED should carry the new version, got %#v", err)
	}

	// Option A: Ravi acknowledges the new needs and delivers anyway.
	d, err := s.Deliver(ctx, DeliverInput{BundleID: "b1", Volunteer: "Ravi", AckNeedsVersion: 2})
	must(t, err)
	if d.Shelter.Needs != (Items{Blankets: 10, Jackets: 0}) {
		t.Fatalf("needs should floor at zero, got %+v", d.Shelter.Needs)
	}
}

func TestRetargetAfterNeedsChange(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	_, err := s.Claim(ctx, ClaimInput{BundleID: "b1", Volunteer: "Ravi", ShelterID: "s1"})
	must(t, err)
	_, err = s.UpdateNeeds(ctx, UpdateNeedsInput{ShelterID: "s1", Needs: Items{}, ExpectedVersion: 1})
	must(t, err)

	// Option B: Ravi redirects to a shelter that still needs jackets.
	b, err := s.Retarget(ctx, RetargetInput{BundleID: "b1", Volunteer: "Ravi", ShelterID: "s2"})
	must(t, err)
	if b.ShelterID != "s2" || b.NeedsVersionSeen != 1 {
		t.Fatalf("retarget result %+v", b)
	}
	d, err := s.Deliver(ctx, DeliverInput{BundleID: "b1", Volunteer: "Ravi"})
	must(t, err)
	if d.Shelter.ID != "s2" || d.Shelter.Needs != (Items{Blankets: 0, Jackets: 6}) {
		t.Fatalf("delivered to wrong shelter or wrong needs: %+v", d.Shelter)
	}
}

func TestConcurrentNeedsEditsDoNotOverwrite(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	_, err := s.UpdateNeeds(ctx, UpdateNeedsInput{ShelterID: "s1", Needs: Items{Blankets: 30, Jackets: 5}, ExpectedVersion: 1})
	must(t, err)
	// A second coordinator still looking at version 1.
	_, err = s.UpdateNeeds(ctx, UpdateNeedsInput{ShelterID: "s1", Needs: Items{Blankets: 5, Jackets: 5}, ExpectedVersion: 1})
	wantKind(t, err, ErrStaleVersion)

	sh, err := s.Shelter(ctx, "s1")
	must(t, err)
	if sh.Needs.Blankets != 30 {
		t.Fatalf("first edit was overwritten: %+v", sh.Needs)
	}
}

func TestStateListsEverything(t *testing.T) {
	s := newTestStore(t)
	st, err := s.State(context.Background())
	must(t, err)
	if len(st.Points) != 1 || len(st.Bundles) != 1 || len(st.Shelters) != 2 {
		t.Fatalf("state counts wrong: %d points, %d bundles, %d shelters", len(st.Points), len(st.Bundles), len(st.Shelters))
	}
}

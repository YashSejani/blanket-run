package store

import (
	"errors"
	"fmt"
)

// Error kinds. Match them with errors.Is; the API layer maps each to an HTTP status.
var (
	ErrNotFound            = errors.New("not found")
	ErrAlreadyClaimed      = errors.New("bundle already claimed")
	ErrNotOwner            = errors.New("bundle not claimed by this volunteer")
	ErrNeedsChanged        = errors.New("shelter needs changed")
	ErrStaleVersion        = errors.New("stale version")
	ErrIdempotencyMismatch = errors.New("idempotency key reused for a different request")
	// ErrBusy means the write kept colliding with concurrent transactions; the client may retry.
	ErrBusy = errors.New("too much contention, retry")
)

// Error is a domain error with a human-readable message and details for the client.
type Error struct {
	Kind    error
	Message string
	Details map[string]any
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.Kind }

func notFound(what, id string) error {
	return &Error{Kind: ErrNotFound, Message: fmt.Sprintf("%s %q not found", what, id)}
}

func alreadyClaimed(b Bundle) error {
	msg := fmt.Sprintf("%s already claimed this bundle.", b.ClaimedBy)
	if b.Status == StatusDelivered {
		msg = fmt.Sprintf("This bundle was already delivered by %s.", b.ClaimedBy)
	}
	return &Error{Kind: ErrAlreadyClaimed, Message: msg, Details: map[string]any{
		"bundleId": b.ID, "status": b.Status, "claimedBy": b.ClaimedBy, "claimedAt": b.ClaimedAt, "version": b.Version,
	}}
}

func staleBundle(b Bundle) error {
	return &Error{Kind: ErrStaleVersion, Message: "This bundle changed since you loaded it. Refresh and try again.",
		Details: map[string]any{"bundleId": b.ID, "status": b.Status, "version": b.Version}}
}

func notOwner(b Bundle) error {
	return &Error{Kind: ErrNotOwner, Message: "Only the volunteer who claimed this bundle can do that.",
		Details: map[string]any{"bundleId": b.ID, "status": b.Status, "claimedBy": b.ClaimedBy}}
}

func needsChanged(sh Shelter) error {
	return &Error{Kind: ErrNeedsChanged, Message: fmt.Sprintf("%s updated its needs since you claimed this bundle.", sh.Name),
		Details: map[string]any{"shelterId": sh.ID, "needs": sh.Needs, "needsVersion": sh.NeedsVersion}}
}

func staleNeeds(sh Shelter) error {
	return &Error{Kind: ErrStaleVersion, Message: "Someone else just updated this shelter's needs. Check the latest numbers and try again.",
		Details: map[string]any{"shelterId": sh.ID, "needs": sh.Needs, "needsVersion": sh.NeedsVersion}}
}

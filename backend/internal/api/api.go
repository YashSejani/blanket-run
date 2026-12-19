// Package api exposes the store over HTTP. The same http.Handler serves
// locally (net/http) and on Lambda (see lambda.go).
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/YashSejani/blanket-run/backend/internal/store"
)

// Store is the subset of *store.Store the API uses.
type Store interface {
	State(ctx context.Context) (store.State, error)
	Claim(ctx context.Context, in store.ClaimInput) (store.Bundle, error)
	Release(ctx context.Context, in store.ReleaseInput) (store.Bundle, error)
	Deliver(ctx context.Context, in store.DeliverInput) (store.Delivery, error)
	Retarget(ctx context.Context, in store.RetargetInput) (store.Bundle, error)
	UpdateNeeds(ctx context.Context, in store.UpdateNeedsInput) (store.Shelter, error)
}

type server struct {
	store Store
	log   *slog.Logger
}

// NewHandler returns the HTTP handler for the Blanket Run API.
func NewHandler(st Store, log *slog.Logger) http.Handler {
	s := &server{store: st, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /state", s.state)
	mux.HandleFunc("POST /bundles/{id}/claim", s.claim)
	mux.HandleFunc("POST /bundles/{id}/release", s.release)
	mux.HandleFunc("POST /bundles/{id}/deliver", s.deliver)
	mux.HandleFunc("POST /bundles/{id}/retarget", s.retarget)
	mux.HandleFunc("PUT /shelters/{id}/needs", s.updateNeeds)
	return cors(mux)
}

func (s *server) state(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.State(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, st)
}

func (s *server) claim(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Volunteer       string `json:"volunteer"`
		ShelterID       string `json:"shelterId"`
		ExpectedVersion int    `json:"expectedVersion"`
	}
	if !s.decode(w, r, &body) || !s.requireVolunteer(w, r, &body.Volunteer) || !s.require(w, r, "shelterId", body.ShelterID) {
		return
	}
	b, err := s.store.Claim(r.Context(), store.ClaimInput{
		BundleID: r.PathValue("id"), Volunteer: body.Volunteer, ShelterID: body.ShelterID,
		ExpectedVersion: body.ExpectedVersion, IdempotencyKey: idemKey(r),
	})
	s.respond(w, r, b, err, "bundle claimed", "bundle", b.ID, "volunteer", b.ClaimedBy, "shelter", b.ShelterID)
}

func (s *server) release(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Volunteer string `json:"volunteer"`
	}
	if !s.decode(w, r, &body) || !s.requireVolunteer(w, r, &body.Volunteer) {
		return
	}
	b, err := s.store.Release(r.Context(), store.ReleaseInput{
		BundleID: r.PathValue("id"), Volunteer: body.Volunteer, IdempotencyKey: idemKey(r),
	})
	s.respond(w, r, b, err, "bundle released", "bundle", b.ID, "volunteer", body.Volunteer)
}

func (s *server) deliver(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Volunteer       string `json:"volunteer"`
		AckNeedsVersion int    `json:"ackNeedsVersion"`
	}
	if !s.decode(w, r, &body) || !s.requireVolunteer(w, r, &body.Volunteer) {
		return
	}
	d, err := s.store.Deliver(r.Context(), store.DeliverInput{
		BundleID: r.PathValue("id"), Volunteer: body.Volunteer,
		AckNeedsVersion: body.AckNeedsVersion, IdempotencyKey: idemKey(r),
	})
	s.respond(w, r, d, err, "bundle delivered", "bundle", d.Bundle.ID, "volunteer", body.Volunteer, "shelter", d.Shelter.ID)
}

func (s *server) retarget(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Volunteer string `json:"volunteer"`
		ShelterID string `json:"shelterId"`
	}
	if !s.decode(w, r, &body) || !s.requireVolunteer(w, r, &body.Volunteer) || !s.require(w, r, "shelterId", body.ShelterID) {
		return
	}
	b, err := s.store.Retarget(r.Context(), store.RetargetInput{
		BundleID: r.PathValue("id"), Volunteer: body.Volunteer, ShelterID: body.ShelterID, IdempotencyKey: idemKey(r),
	})
	s.respond(w, r, b, err, "bundle retargeted", "bundle", b.ID, "volunteer", body.Volunteer, "shelter", b.ShelterID)
}

func (s *server) updateNeeds(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Needs           store.Items `json:"needs"`
		ExpectedVersion int         `json:"expectedVersion"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if !body.Needs.Valid() || body.ExpectedVersion < 1 {
		s.badRequest(w, r, "needs must be non-negative and expectedVersion must be the version you loaded")
		return
	}
	sh, err := s.store.UpdateNeeds(r.Context(), store.UpdateNeedsInput{
		ShelterID: r.PathValue("id"), Needs: body.Needs, ExpectedVersion: body.ExpectedVersion,
	})
	s.respond(w, r, sh, err, "shelter needs updated", "shelter", sh.ID, "needsVersion", sh.NeedsVersion)
}

// ---- plumbing ----

const maxBody = 16 << 10

func (s *server) decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		s.badRequest(w, r, "request body must be valid JSON")
		return false
	}
	return true
}

func (s *server) requireVolunteer(w http.ResponseWriter, r *http.Request, name *string) bool {
	*name = strings.TrimSpace(*name)
	if *name == "" || utf8.RuneCountInString(*name) > 40 {
		s.badRequest(w, r, "volunteer name is required (max 40 characters)")
		return false
	}
	return true
}

func (s *server) require(w http.ResponseWriter, r *http.Request, field, v string) bool {
	if strings.TrimSpace(v) == "" {
		s.badRequest(w, r, field+" is required")
		return false
	}
	return true
}

func idemKey(r *http.Request) string {
	k := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(k) > 128 {
		k = k[:128]
	}
	return k
}

// respond writes v on success, or maps err to an error response.
func (s *server) respond(w http.ResponseWriter, r *http.Request, v any, err error, msg string, attrs ...any) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.Info(msg, attrs...)
	writeJSON(w, http.StatusOK, v)
}

type errorBody struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

var errorCodes = []struct {
	kind   error
	status int
	code   string
}{
	{store.ErrAlreadyClaimed, http.StatusConflict, "ALREADY_CLAIMED"},
	{store.ErrNotOwner, http.StatusConflict, "NOT_CLAIM_OWNER"},
	{store.ErrNeedsChanged, http.StatusConflict, "NEEDS_CHANGED"},
	{store.ErrStaleVersion, http.StatusConflict, "STALE_VERSION"},
	{store.ErrIdempotencyMismatch, http.StatusUnprocessableEntity, "IDEMPOTENCY_KEY_REUSED"},
	{store.ErrNotFound, http.StatusNotFound, "NOT_FOUND"},
	{store.ErrBusy, http.StatusServiceUnavailable, "BUSY"},
}

func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var de *store.Error
	if errors.As(err, &de) {
		for _, c := range errorCodes {
			if errors.Is(err, c.kind) {
				// Rejections are expected under contention: log them as warnings so
				// they're easy to find in CloudWatch.
				s.log.Warn("request rejected", "route", r.Pattern, "code", c.code, "path", r.URL.Path, "details", de.Details)
				writeJSON(w, c.status, errorBody{Code: c.code, Message: de.Message, Details: de.Details})
				return
			}
		}
	}
	s.log.Error("request failed", "route", r.Pattern, "path", r.URL.Path, "err", err)
	writeJSON(w, http.StatusInternalServerError, errorBody{Code: "INTERNAL", Message: "Something went wrong. Please try again."})
}

func (s *server) badRequest(w http.ResponseWriter, r *http.Request, msg string) {
	s.log.Warn("bad request", "route", r.Pattern, "msg", msg)
	writeJSON(w, http.StatusBadRequest, errorBody{Code: "BAD_REQUEST", Message: msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// cors allows the browser app to call the API. On AWS, API Gateway's CORS
// configuration takes precedence; this matters for local development.
func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Content-Type, Idempotency-Key")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

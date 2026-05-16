package http

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tomohirosaito/url-shortner/internal/storage"
	urlvalidate "github.com/tomohirosaito/url-shortner/internal/url"
)

// CodeGenerator hands out the next short code for system-generated URLs.
type CodeGenerator interface {
	Next(ctx context.Context) (string, error)
}

// URLStore is the subset of storage operations the handlers need.
type URLStore interface {
	Insert(ctx context.Context, u storage.URL) error
	Get(ctx context.Context, shortCode string) (storage.URL, error)
}

// Handlers holds dependencies for the HTTP layer.
type Handlers struct {
	Store         URLStore
	Generator     CodeGenerator
	PublicBaseURL string
	Now           func() time.Time
	Logger        *slog.Logger
}

type createRequest struct {
	LongURL     string  `json:"longUrl"`
	CustomAlias string  `json:"customAlias"`
	ExpiresAt   *string `json:"expiresAt"`
}

type createResponse struct {
	ShortCode string     `json:"shortCode"`
	ShortURL  string     `json:"shortUrl"`
	LongURL   string     `json:"longUrl"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt *time.Time `json:"expiresAt"`
}

// CreateURL handles POST /api/v1/urls.
func (h *Handlers) CreateURL(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "malformed JSON body")
		return
	}

	if err := urlvalidate.ValidateLongURL(req.LongURL); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}

	var expiresAt *time.Time
	if req.ExpiresAt != nil && *req.ExpiresAt != "" {
		t, err := time.Parse(time.RFC3339, *req.ExpiresAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "expiresAt must be RFC3339 timestamp")
			return
		}
		if !t.After(h.Now()) {
			writeError(w, http.StatusBadRequest, "invalid_request", "expiresAt must be in the future")
			return
		}
		expiresAt = &t
	}

	var shortCode string
	if req.CustomAlias != "" {
		if err := urlvalidate.ValidateCustomAlias(req.CustomAlias); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		shortCode = req.CustomAlias
	} else {
		code, err := h.Generator.Next(r.Context())
		if err != nil {
			h.Logger.Error("generator failed", "err", err)
			writeError(w, http.StatusInternalServerError, "internal_error", "failed to generate short code")
			return
		}
		shortCode = code
	}

	createdAt := h.Now().UTC()
	err := h.Store.Insert(r.Context(), storage.URL{
		ShortCode: shortCode,
		LongURL:   req.LongURL,
		ExpiresAt: expiresAt,
	})
	if err != nil {
		if errors.Is(err, storage.ErrAliasTaken) {
			writeError(w, http.StatusConflict, "alias_taken", "short code already exists")
			return
		}
		h.Logger.Error("insert failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to persist URL")
		return
	}

	resp := createResponse{
		ShortCode: shortCode,
		ShortURL:  strings.TrimRight(h.PublicBaseURL, "/") + "/" + shortCode,
		LongURL:   req.LongURL,
		CreatedAt: createdAt,
		ExpiresAt: expiresAt,
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(resp)
}

// Redirect handles GET /{shortCode}.
func (h *Handlers) Redirect(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "shortCode")
	if code == "" {
		writeError(w, http.StatusNotFound, "not_found", "short code not found")
		return
	}

	u, err := h.Store.Get(r.Context(), code)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "short code not found")
			return
		}
		h.Logger.Error("get failed", "err", err, "shortCode", code)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to look up short code")
		return
	}

	if u.ExpiresAt != nil && !u.ExpiresAt.After(h.Now()) {
		writeError(w, http.StatusNotFound, "expired", "short link has expired")
		return
	}

	w.Header().Set("Location", u.LongURL)
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.WriteHeader(http.StatusFound)
}

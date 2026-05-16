package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tomohirosaito/url-shortner/internal/storage"
)

type fakeStore struct {
	mu      sync.Mutex
	records map[string]storage.URL
}

func newFakeStore() *fakeStore {
	return &fakeStore{records: map[string]storage.URL{}}
}

func (f *fakeStore) Insert(_ context.Context, u storage.URL) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.records[u.ShortCode]; exists {
		return storage.ErrAliasTaken
	}
	u.CreatedAt = time.Now().UTC()
	f.records[u.ShortCode] = u
	return nil
}

func (f *fakeStore) Get(_ context.Context, shortCode string) (storage.URL, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.records[shortCode]
	if !ok {
		return storage.URL{}, storage.ErrNotFound
	}
	return u, nil
}

type fakeGenerator struct {
	mu     sync.Mutex
	codes  []string
	err    error
	served int
}

func (f *fakeGenerator) Next(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", f.err
	}
	if f.served >= len(f.codes) {
		return "", errors.New("no more codes")
	}
	c := f.codes[f.served]
	f.served++
	return c, nil
}

func newTestHandlers(store URLStore, gen CodeGenerator, now time.Time) *Handlers {
	return &Handlers{
		Store:         store,
		Generator:     gen,
		PublicBaseURL: "https://short.example/",
		Now:           func() time.Time { return now },
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func doJSON(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestCreate_Success_SystemGenerated(t *testing.T) {
	store := newFakeStore()
	gen := &fakeGenerator{codes: []string{"abc123"}}
	h := newTestHandlers(store, gen, time.Unix(1_700_000_000, 0).UTC())
	router := NewRouter(h)

	rec := doJSON(t, router, "POST", "/api/v1/urls", `{"longUrl":"https://example.com/page"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	var resp createResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.ShortCode != "abc123" {
		t.Errorf("ShortCode = %q, want abc123", resp.ShortCode)
	}
	if resp.ShortURL != "https://short.example/abc123" {
		t.Errorf("ShortURL = %q", resp.ShortURL)
	}
	if _, ok := store.records["abc123"]; !ok {
		t.Errorf("record not persisted")
	}
}

func TestCreate_Success_CustomAlias(t *testing.T) {
	store := newFakeStore()
	h := newTestHandlers(store, &fakeGenerator{}, time.Now())
	router := NewRouter(h)

	rec := doJSON(t, router, "POST", "/api/v1/urls", `{"longUrl":"https://example.com","customAlias":"my-brand"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if _, ok := store.records["my-brand"]; !ok {
		t.Errorf("alias not persisted")
	}
}

func TestCreate_CustomAliasConflict(t *testing.T) {
	store := newFakeStore()
	store.records["taken"] = storage.URL{ShortCode: "taken", LongURL: "https://x"}
	h := newTestHandlers(store, &fakeGenerator{}, time.Now())
	router := NewRouter(h)

	rec := doJSON(t, router, "POST", "/api/v1/urls", `{"longUrl":"https://example.com","customAlias":"taken"}`)
	if rec.Code != http.StatusConflict {
		t.Errorf("status = %d, want 409", rec.Code)
	}
}

func TestCreate_RejectsBadScheme(t *testing.T) {
	h := newTestHandlers(newFakeStore(), &fakeGenerator{}, time.Now())
	router := NewRouter(h)

	for _, body := range []string{
		`{"longUrl":"javascript:alert(1)"}`,
		`{"longUrl":"ftp://example.com"}`,
		`{"longUrl":"data:text/plain,x"}`,
		`{"longUrl":""}`,
	} {
		rec := doJSON(t, router, "POST", "/api/v1/urls", body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", body, rec.Code)
		}
	}
}

func TestCreate_BadAlias(t *testing.T) {
	h := newTestHandlers(newFakeStore(), &fakeGenerator{}, time.Now())
	router := NewRouter(h)
	rec := doJSON(t, router, "POST", "/api/v1/urls", `{"longUrl":"https://example.com","customAlias":"ab"}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestCreate_ExpiresAtInPast(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	h := newTestHandlers(newFakeStore(), &fakeGenerator{codes: []string{"x"}}, now)
	router := NewRouter(h)

	rec := doJSON(t, router, "POST", "/api/v1/urls", `{"longUrl":"https://example.com","expiresAt":"2025-01-01T00:00:00Z"}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestCreate_MalformedJSON(t *testing.T) {
	h := newTestHandlers(newFakeStore(), &fakeGenerator{}, time.Now())
	router := NewRouter(h)
	rec := doJSON(t, router, "POST", "/api/v1/urls", `{not json`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestRedirect_Success(t *testing.T) {
	store := newFakeStore()
	store.records["abc"] = storage.URL{ShortCode: "abc", LongURL: "https://example.com/dest"}
	h := newTestHandlers(store, &fakeGenerator{}, time.Now())
	router := NewRouter(h)

	rec := doJSON(t, router, "GET", "/abc", "")
	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "https://example.com/dest" {
		t.Errorf("Location = %q", loc)
	}
}

func TestRedirect_NotFound(t *testing.T) {
	h := newTestHandlers(newFakeStore(), &fakeGenerator{}, time.Now())
	router := NewRouter(h)
	rec := doJSON(t, router, "GET", "/missing", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
	var body errorBody
	_ = json.NewDecoder(rec.Body).Decode(&body)
	if body.Error != "not_found" {
		t.Errorf("error code = %q, want not_found", body.Error)
	}
}

func TestRedirect_Expired(t *testing.T) {
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	past := now.Add(-time.Hour)
	store := newFakeStore()
	store.records["old"] = storage.URL{ShortCode: "old", LongURL: "https://x", ExpiresAt: &past}
	h := newTestHandlers(store, &fakeGenerator{}, now)
	router := NewRouter(h)

	rec := doJSON(t, router, "GET", "/old", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	var body errorBody
	_ = json.NewDecoder(rec.Body).Decode(&body)
	if body.Error != "expired" {
		t.Errorf("error code = %q, want expired", body.Error)
	}
}

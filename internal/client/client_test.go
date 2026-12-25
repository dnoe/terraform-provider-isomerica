package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientKeyPrecedenceRetriesAndErrors(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/retry":
			if r.Header.Get("Authorization") != "Bearer iso_suite_test_shared" {
				t.Errorf("expected suite fallback key, got %q", r.Header.Get("Authorization"))
			}
			if attempts.Add(1) == 1 {
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error_code":"ERR_RATE_LIMIT","error":"slow down"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case "/v1/override":
			if r.Header.Get("Authorization") != "Bearer mhk_override" {
				t.Errorf("expected per-service override key, got %q", r.Header.Get("Authorization"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case "/v1/missing":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		}
	}))
	defer srv.Close()

	cli := New(Config{
		SuiteAPIKey: "iso_suite_test_shared",
		ServiceKeys: map[string]string{"maphook": "mhk_override"},
		Endpoints:   map[string]string{"sievehook": srv.URL, "maphook": srv.URL},
		BaseBackoff: time.Millisecond,
	})

	var out map[string]any
	if err := cli.DoJSON(context.Background(), "sievehook", http.MethodGet, "/v1/retry", nil, &out); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("expected 2 attempts, got %d", attempts.Load())
	}
	if err := cli.DoJSON(context.Background(), "maphook", http.MethodGet, "/v1/override", nil, &out); err != nil {
		t.Fatalf("override failed: %v", err)
	}
	if err := cli.DoJSON(context.Background(), "sievehook", http.MethodGet, "/v1/missing", nil, &out); !IsNotFound(err) {
		t.Fatalf("expected IsNotFound, got %v", err)
	}
	if _, err := cli.ResolveEndpoint("unknownhook"); err == nil {
		t.Fatal("expected error for unknown service")
	}
}

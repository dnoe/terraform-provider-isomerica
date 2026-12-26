package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientKeyPrecedenceRetriesAndErrors(t *testing.T) {
	if DefaultEndpoints["record88"] != "https://record88.dev" {
		t.Fatalf("expected record88 apex URL https://record88.dev, got %q", DefaultEndpoints["record88"])
	}

	var attempts atomic.Int32
	var postNoKeyAttempts atomic.Int32
	var postIdempAttempts atomic.Int32
	var redirectTargetSawAuth atomic.Bool

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			redirectTargetSawAuth.Store(true)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/retry":
			if r.Header.Get("Authorization") != "Bearer iso_suite_test_shared" {
				t.Errorf("expected suite fallback key, got %q", r.Header.Get("Authorization"))
			}
			if attempts.Add(1) == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error_code":"ERR_RATE_LIMIT","error":"slow down"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "big": json.Number("9007199254740993")})
		case "/v1/post-no-key":
			postNoKeyAttempts.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"busy"}`))
		case "/v1/post-idemp":
			if postIdempAttempts.Add(1) == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":"busy"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case "/v1/redirect":
			http.Redirect(w, r, target.URL+"/steal", http.StatusFound)
		case "/v1/override":
			if r.Header.Get("Authorization") != "Bearer mhk_override" {
				t.Errorf("expected per-service override key, got %q", r.Header.Get("Authorization"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case "/v1/secret-err":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"failed using Bearer supersecret123 and iso_suite_abcdef1234567890"}`))
		case "/v1/oversize":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(strings.Repeat("a", MaxResponseBytes+16)))
		case "/v1/missing":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		}
	}))
	defer srv.Close()

	cli := New(Config{
		SuiteAPIKey: "iso_suite_test_shared",
		ServiceKeys: map[string]string{"maphook": "mhk_override", "cargohook": "crg_key"},
		Endpoints:   map[string]string{"sievehook": srv.URL, "maphook": srv.URL, "cargohook": srv.URL, "record88": srv.URL},
		BaseBackoff: time.Millisecond,
	})

	// Suite key fallback MUST fail closed on non-suiteauth services.
	if _, err := cli.ResolveAPIKey("record88"); err == nil {
		t.Fatal("expected suite_api_key fallback to be rejected on record88")
	}
	if _, err := cli.ResolveAPIKey("sievehook"); err != nil {
		t.Fatalf("expected suite_api_key to work on sievehook: %v", err)
	}

	var out map[string]any
	if err := cli.DoJSON(context.Background(), "sievehook", http.MethodGet, "/v1/retry", nil, &out); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("expected 2 attempts, got %d", attempts.Load())
	}
	if num, ok := out["big"].(json.Number); !ok || num.String() != "9007199254740993" {
		t.Fatalf("expected UseNumber to preserve int64 precision, got %#v", out["big"])
	}

	// Non-idempotent POST without Idempotency-Key must NOT retry on 503.
	if err := cli.DoJSON(context.Background(), "sievehook", http.MethodPost, "/v1/post-no-key", map[string]any{}, &out); err == nil {
		t.Fatal("expected 503 error")
	}
	if postNoKeyAttempts.Load() != 1 {
		t.Fatalf("expected 1 attempt for POST without Idempotency-Key, got %d", postNoKeyAttempts.Load())
	}

	// POST with Idempotency-Key retries safely.
	if err := cli.DoJSONWithHeaders(context.Background(), "sievehook", http.MethodPost, "/v1/post-idemp", map[string]any{}, map[string]string{"Idempotency-Key": "idk_1"}, &out); err != nil {
		t.Fatalf("idempotent POST retry failed: %v", err)
	}
	if postIdempAttempts.Load() != 2 {
		t.Fatalf("expected 2 attempts for idempotent POST, got %d", postIdempAttempts.Load())
	}

	// 3xx redirects must be rejected without forwarding Authorization.
	if err := cli.DoJSON(context.Background(), "sievehook", http.MethodGet, "/v1/redirect", nil, &out); err == nil {
		t.Fatal("expected redirect error")
	}
	if redirectTargetSawAuth.Load() {
		t.Fatal("Authorization header leaked across redirect!")
	}

	// Origin hijack and control chars rejected before network.
	for _, bad := range []string{"@attacker.example/x", "//attacker.example/x", "/ok\\bad", "/bad\r\n"} {
		if err := cli.DoJSON(context.Background(), "sievehook", http.MethodGet, bad, nil, &out); err == nil {
			t.Fatalf("expected error for bad path %q", bad)
		}
	}

	// Error body redaction.
	err := cli.DoJSON(context.Background(), "sievehook", http.MethodGet, "/v1/secret-err", nil, &out)
	if err == nil || strings.Contains(err.Error(), "supersecret123") || strings.Contains(err.Error(), "iso_suite_abcdef1234567890") {
		t.Fatalf("expected redacted error body, got %v", err)
	}

	// Response size limit enforced strictly (no silent truncation).
	if err := cli.DoJSON(context.Background(), "sievehook", http.MethodGet, "/v1/oversize", nil, &out); err == nil {
		t.Fatal("expected oversize response error")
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

func TestValidateEndpointAndPathSegment(t *testing.T) {
	good := []string{
		"https://api.sievehook.dev",
		"https://record88.dev",
		"https://sievehook.isomerica.net",
		"http://127.0.0.1:8080",
		"http://localhost:9090",
		"http://[::1]:8080",
	}
	for _, u := range good {
		if _, err := ValidateEndpoint(u, false); err != nil {
			t.Fatalf("expected %q valid, got %v", u, err)
		}
	}
	bad := []string{
		"https://attacker.example",
		"http://api.sievehook.dev",
		"https://user:pass@api.sievehook.dev",
		"https://api.sievehook.dev?x=1",
		"https://api.sievehook.dev#frag",
		"https://.dev",
	}
	for _, u := range bad {
		if _, err := ValidateEndpoint(u, false); err == nil {
			t.Fatalf("expected %q rejected", u)
		}
	}
	if _, err := ValidateEndpoint("https://custom.internal.example", true); err != nil {
		t.Fatalf("expected custom HTTPS allowed when allowCustom=true, got %v", err)
	}
	for _, seg := range []string{"", ".", "..", "../routes/1", "a/b", "a\\b", "a?b", "a#b", "a\x00b"} {
		if _, err := ValidatePathSegment(seg, "id"); err == nil {
			t.Fatalf("expected path segment %q rejected", seg)
		}
	}
}

func TestContextCancellationDuringRetry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "10")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	cli := New(Config{
		SuiteAPIKey: "iso_suite_test_shared",
		Endpoints:   map[string]string{"sievehook": srv.URL},
		BaseBackoff: time.Second,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := cli.DoJSON(ctx, "sievehook", http.MethodGet, "/v1/slow", nil, nil); err == nil {
		t.Fatal("expected context deadline error")
	}
	if time.Since(start) > time.Second {
		t.Fatalf("retry sleep did not honor ctx.Done(): took %v", time.Since(start))
	}
}

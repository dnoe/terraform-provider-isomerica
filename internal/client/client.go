package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	// MaxRetries bounds transient 429/503 retries on idempotent/control calls.
	MaxRetries = 3
	// MaxResponseBytes caps decoded JSON API responses.
	MaxResponseBytes = 4 << 20
)

// DefaultEndpoints maps all 15 *hook.dev services to their public production API origins.
var DefaultEndpoints = map[string]string{
	"sievehook":   "https://api.sievehook.dev",
	"maphook":     "https://api.maphook.dev",
	"joinhook":    "https://api.joinhook.dev",
	"spoolhook":   "https://api.spoolhook.dev",
	"cargohook":   "https://api.cargohook.dev",
	"edifacthook": "https://api.edifacthook.dev",
	"x12hook":     "https://api.x12hook.dev",
	"ledeshook":   "https://api.ledeshook.dev",
	"xerhook":     "https://api.xerhook.dev",
	"record88":    "https://api.record88.dev",
	"zughook":     "https://api.zughook.dev",
	"as2hook":     "https://api.as2hook.dev",
	"gpshook":     "https://api.gpshook.dev",
	"ocpphook":    "https://api.ocpphook.dev",
	"cxmlhook":    "https://api.cxmlhook.dev",
}

// APIError represents a non-2xx HTTP response from a *hook.dev API.
type APIError struct {
	Service    string
	StatusCode int
	Code       string
	Message    string
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("%s API HTTP %d (%s): %s", e.Service, e.StatusCode, e.Code, e.Message)
	}
	return fmt.Sprintf("%s API HTTP %d: %s", e.Service, e.StatusCode, e.Message)
}

// IsNotFound reports whether the API responded with HTTP 404.
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.StatusCode == http.StatusNotFound
}

// Config configures the multi-service Isomerica HTTP client.
type Config struct {
	SuiteAPIKey string
	ServiceKeys map[string]string
	Endpoints   map[string]string
	UserAgent   string
	HTTPClient  *http.Client
	BaseBackoff time.Duration
}

// Client dispatches authenticated JSON requests across all 15 *hook.dev services.
type Client struct {
	suiteKey    string
	serviceKeys map[string]string
	endpoints   map[string]string
	userAgent   string
	httpClient  *http.Client
	baseBackoff time.Duration
}

// New constructs a Client with safe defaults.
func New(cfg Config) *Client {
	svcKeys := make(map[string]string, len(cfg.ServiceKeys))
	for k, v := range cfg.ServiceKeys {
		if t := strings.TrimSpace(v); t != "" {
			svcKeys[strings.ToLower(strings.TrimSpace(k))] = t
		}
	}
	eps := make(map[string]string, len(DefaultEndpoints))
	for k, v := range DefaultEndpoints {
		eps[k] = v
	}
	for k, v := range cfg.Endpoints {
		if t := strings.TrimRight(strings.TrimSpace(v), "/"); t != "" {
			eps[strings.ToLower(strings.TrimSpace(k))] = t
		}
	}
	ua := strings.TrimSpace(cfg.UserAgent)
	if ua == "" {
		ua = "terraform-provider-isomerica/0.1.0"
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	backoff := cfg.BaseBackoff
	if backoff <= 0 {
		backoff = 200 * time.Millisecond
	}
	return &Client{
		suiteKey:    strings.TrimSpace(cfg.SuiteAPIKey),
		serviceKeys: svcKeys,
		endpoints:   eps,
		userAgent:   ua,
		httpClient:  hc,
		baseBackoff: backoff,
	}
}

// ResolveEndpoint returns the API base URL for service.
func (c *Client) ResolveEndpoint(service string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(service))
	ep, ok := c.endpoints[s]
	if !ok || ep == "" {
		return "", fmt.Errorf("unknown Isomerica hook service %q", service)
	}
	return ep, nil
}

// ResolveAPIKey returns the per-service key override or falls back to the unified suite_api_key.
func (c *Client) ResolveAPIKey(service string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(service))
	if k, ok := c.serviceKeys[s]; ok && k != "" {
		return k, nil
	}
	if c.suiteKey != "" {
		return c.suiteKey, nil
	}
	return "", fmt.Errorf("no API key configured for service %q; set %s_api_key or suite_api_key", s, s)
}

// DoJSON executes an authenticated JSON request with bounded retry on HTTP 429/503.
func (c *Client) DoJSON(ctx context.Context, service, method, path string, reqBody any, respOut any) error {
	base, err := c.ResolveEndpoint(service)
	if err != nil {
		return err
	}
	apiKey, err := c.ResolveAPIKey(service)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	var bodyBytes []byte
	if reqBody != nil {
		bodyBytes, err = json.Marshal(reqBody)
		if err != nil {
			return err
		}
	}

	var lastErr error
	for attempt := 0; attempt <= MaxRetries; attempt++ {
		var rdr io.Reader
		if bodyBytes != nil {
			rdr = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, base+path, rdr)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("User-Agent", c.userAgent)
		req.Header.Set("Accept", "application/json")
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
			if attempt < MaxRetries && ctx.Err() == nil {
				time.Sleep(c.baseBackoff * time.Duration(1<<attempt))
				continue
			}
			return err
		}
		raw, rErr := io.ReadAll(io.LimitReader(resp.Body, MaxResponseBytes))
		_ = resp.Body.Close()
		if rErr != nil {
			return rErr
		}
		if (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) && attempt < MaxRetries {
			lastErr = parseAPIError(service, resp.StatusCode, raw)
			time.Sleep(c.baseBackoff * time.Duration(1<<attempt))
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return parseAPIError(service, resp.StatusCode, raw)
		}
		if respOut != nil && len(bytes.TrimSpace(raw)) > 0 {
			if err := json.Unmarshal(raw, respOut); err != nil {
				return fmt.Errorf("%s API decode response (%s %s): %w", service, method, path, err)
			}
		}
		return nil
	}
	return lastErr
}

func parseAPIError(service string, status int, raw []byte) *APIError {
	ae := &APIError{
		Service:    service,
		StatusCode: status,
		Message:    strings.TrimSpace(string(raw)),
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		if c, ok := obj["error_code"].(string); ok && c != "" {
			ae.Code = c
		} else if c, ok := obj["code"].(string); ok && c != "" {
			ae.Code = c
		}
		if m, ok := obj["error"].(string); ok && m != "" {
			ae.Message = m
		} else if m, ok := obj["message"].(string); ok && m != "" {
			ae.Message = m
		} else if m, ok := obj["detail"].(string); ok && m != "" {
			ae.Message = m
		}
	}
	if len(ae.Message) > 512 {
		ae.Message = ae.Message[:512]
	}
	return ae
}

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// MaxRetries bounds transient 429/503 retries on idempotent calls.
	MaxRetries = 3
	// MaxResponseBytes caps decoded JSON API responses.
	MaxResponseBytes = 4 << 20
	// MaxRetryAfter caps how long Retry-After sleeps will wait.
	MaxRetryAfter = 30 * time.Second
)

// SuiteAuthServices lists the 4 *hook.dev services that accept unified iso_suite_* keys.
var SuiteAuthServices = map[string]bool{
	"sievehook": true,
	"maphook":   true,
	"joinhook":  true,
	"spoolhook": true,
}

// DefaultEndpoints maps all 17 *hook.dev services to their public production API origins.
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
	"record88":    "https://record88.dev",
	"zughook":     "https://api.zughook.dev",
	"as2hook":     "https://api.as2hook.dev",
	"gpshook":     "https://api.gpshook.dev",
	"ocpphook":    "https://api.ocpphook.dev",
	"cxmlhook":    "https://api.cxmlhook.dev",
	"epcishook":   "https://api.epcishook.dev",
	"railhook":    "https://api.railhook.dev",
}

var (
	secretBearerRe = regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._\-+/=]+`)
	secretTokenRe  = regexp.MustCompile(`\b(?:iso_suite|whsec|svi|sh_in|r88|mk|sk_live|sk_test|rk_live|rk_test)_[A-Za-z0-9_\-]{6,}\b`)
)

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

// New constructs a Client with safe defaults (3xx redirects disabled).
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
	var hc *http.Client
	if cfg.HTTPClient == nil {
		hc = &http.Client{
			Timeout:       30 * time.Second,
			CheckRedirect: noRedirect,
		}
	} else {
		cp := *cfg.HTTPClient
		if cp.CheckRedirect == nil {
			cp.CheckRedirect = noRedirect
		}
		hc = &cp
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

func noRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

func hasControlChars(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

// ValidatePathSegment ensures a single URL path segment cannot traverse or inject query/fragment bytes.
func ValidatePathSegment(raw, name string) (string, error) {
	if raw == "" || raw == "." || raw == ".." {
		return "", fmt.Errorf("invalid %s: must be a non-empty single path segment", name)
	}
	if strings.ContainsAny(raw, "/\\?#") || hasControlChars(raw) {
		return "", fmt.Errorf("invalid %s: contains forbidden URL path characters", name)
	}
	return url.PathEscape(raw), nil
}

// ValidateEndpoint restricts provider endpoint overrides to trusted *.dev / *.isomerica.net HTTPS origins
// or loopback hosts unless allowCustom is explicitly enabled.
func ValidateEndpoint(raw string, allowCustom bool) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", errors.New("endpoint URL must not be empty")
	}
	if hasControlChars(trimmed) {
		return "", errors.New("endpoint URL must not contain control characters")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("invalid endpoint URL %q", raw)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("endpoint URL %q must not contain userinfo, query, or fragment", raw)
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", fmt.Errorf("endpoint URL %q missing hostname", raw)
	}
	isLoopback := host == "localhost" || host == "127.0.0.1" || host == "::1"
	if scheme != "https" && !(scheme == "http" && isLoopback) {
		return "", fmt.Errorf("endpoint URL %q must use https:// (or http:// on loopback)", raw)
	}
	if allowCustom || isLoopback {
		return trimmed, nil
	}
	if (strings.HasSuffix(host, ".dev") && !strings.HasPrefix(host, ".") && host != ".dev") ||
		(strings.HasSuffix(host, ".isomerica.net") && !strings.HasPrefix(host, ".") && host != ".isomerica.net") ||
		host == "isomerica.net" {
		return trimmed, nil
	}
	return "", fmt.Errorf("untrusted endpoint host %q: only https://*.dev, https://*.isomerica.net, and loopback are permitted unless ISOMERICA_ALLOW_CUSTOM_ENDPOINTS=true", host)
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

// ResolveAPIKey returns the per-service key override, or falls back to suite_api_key
// strictly for the 4 suiteauth pipeline services.
func (c *Client) ResolveAPIKey(service string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(service))
	if k, ok := c.serviceKeys[s]; ok && k != "" {
		if strings.ContainsAny(k, "\r\n\x00") {
			return "", fmt.Errorf("invalid API key for service %q: contains control characters", s)
		}
		return k, nil
	}
	if c.suiteKey != "" && SuiteAuthServices[s] {
		if strings.ContainsAny(c.suiteKey, "\r\n\x00") {
			return "", errors.New("invalid suite_api_key: contains control characters")
		}
		return c.suiteKey, nil
	}
	if c.suiteKey != "" && !SuiteAuthServices[s] {
		return "", fmt.Errorf("no per-service API key configured for %q; suite_api_key (iso_suite_*) is only valid for sievehook, maphook, joinhook, and spoolhook", s)
	}
	return "", fmt.Errorf("no API key configured for service %q; set %s_api_key or suite_api_key", s, s)
}

func isRetryableMethod(method string, headers map[string]string) bool {
	switch strings.ToUpper(method) {
	case http.MethodGet, http.MethodHead, http.MethodPut, http.MethodDelete, http.MethodOptions:
		return true
	case http.MethodPost:
		for k, v := range headers {
			if strings.EqualFold(k, "Idempotency-Key") && strings.TrimSpace(v) != "" {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func parseRetryAfter(val string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(val)
	if v == "" {
		return fallback
	}
	if secs, err := strconv.ParseInt(v, 10, 64); err == nil && secs >= 0 {
		d := time.Duration(secs) * time.Second
		if d > MaxRetryAfter {
			return MaxRetryAfter
		}
		return d
	}
	if t, err := http.ParseTime(v); err == nil {
		d := time.Until(t)
		if d <= 0 {
			return 0
		}
		if d > MaxRetryAfter {
			return MaxRetryAfter
		}
		return d
	}
	return fallback
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// DoJSON executes an authenticated JSON request with bounded retry on idempotent calls.
func (c *Client) DoJSON(ctx context.Context, service, method, path string, reqBody any, respOut any) error {
	return c.DoJSONWithHeaders(ctx, service, method, path, reqBody, nil, respOut)
}

// DoJSONWithHeaders executes an authenticated JSON request with optional extra headers.
// Non-idempotent POST requests are only retried when an Idempotency-Key header is set.
func (c *Client) DoJSONWithHeaders(ctx context.Context, service, method, path string, reqBody any, extraHeaders map[string]string, respOut any) error {
	base, err := c.ResolveEndpoint(service)
	if err != nil {
		return err
	}
	apiKey, err := c.ResolveAPIKey(service)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.Contains(path, "\\") || hasControlChars(path) {
		return fmt.Errorf("invalid request path %q: must start with a single '/'", path)
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return fmt.Errorf("invalid base endpoint %q: %w", base, err)
	}
	targetURL, err := url.Parse(base + path)
	if err != nil {
		return fmt.Errorf("invalid target URL: %w", err)
	}
	if !strings.EqualFold(targetURL.Scheme, baseURL.Scheme) || !strings.EqualFold(targetURL.Host, baseURL.Host) || targetURL.User != nil {
		return fmt.Errorf("resolved URL origin %q does not match endpoint %q", targetURL.Host, baseURL.Host)
	}

	var bodyBytes []byte
	if reqBody != nil {
		bodyBytes, err = json.Marshal(reqBody)
		if err != nil {
			return err
		}
	}

	maxAttempts := 1
	if isRetryableMethod(method, extraHeaders) {
		maxAttempts = MaxRetries + 1
	}

	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		var rdr io.Reader
		if bodyBytes != nil {
			rdr = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, targetURL.String(), rdr)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("User-Agent", c.userAgent)
		req.Header.Set("Accept", "application/json")
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range extraHeaders {
			if strings.EqualFold(k, "Authorization") {
				continue
			}
			req.Header.Set(k, v)
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
			if attempt+1 < maxAttempts && ctx.Err() == nil {
				if sErr := sleepWithContext(ctx, c.baseBackoff*time.Duration(1<<attempt)); sErr != nil {
					return sErr
				}
				continue
			}
			return err
		}
		raw, rErr := io.ReadAll(io.LimitReader(resp.Body, MaxResponseBytes+1))
		_ = resp.Body.Close()
		if rErr != nil {
			return rErr
		}
		if len(raw) > MaxResponseBytes {
			return fmt.Errorf("%s API response exceeded %d bytes (%s %s)", service, MaxResponseBytes, method, path)
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			return &APIError{
				Service:    service,
				StatusCode: resp.StatusCode,
				Code:       "redirect_rejected",
				Message:    fmt.Sprintf("HTTP %d redirect refused to prevent credential forwarding", resp.StatusCode),
			}
		}
		if (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) && attempt+1 < maxAttempts {
			lastErr = parseAPIError(service, resp.StatusCode, raw)
			delay := parseRetryAfter(resp.Header.Get("Retry-After"), c.baseBackoff*time.Duration(1<<attempt))
			if sErr := sleepWithContext(ctx, delay); sErr != nil {
				return sErr
			}
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return parseAPIError(service, resp.StatusCode, raw)
		}
		if respOut != nil && len(bytes.TrimSpace(raw)) > 0 {
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.UseNumber()
			if err := dec.Decode(respOut); err != nil {
				return fmt.Errorf("%s API decode response (%s %s): %w", service, method, path, err)
			}
		}
		return nil
	}
	return lastErr
}

func redactErrorText(s string) string {
	s = secretBearerRe.ReplaceAllString(s, "Bearer [REDACTED]")
	s = secretTokenRe.ReplaceAllString(s, "[REDACTED]")
	s = strings.TrimSpace(s)
	if len(s) > 256 {
		s = s[:256]
		// Avoid splitting a multi-byte UTF-8 rune.
		for len(s) > 0 && (s[len(s)-1]&0xC0) == 0x80 {
			s = s[:len(s)-1]
		}
	}
	return s
}

func parseAPIError(service string, status int, raw []byte) *APIError {
	ae := &APIError{
		Service:    service,
		StatusCode: status,
		Message:    redactErrorText(string(raw)),
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		if c, ok := obj["error_code"].(string); ok && c != "" {
			ae.Code = redactErrorText(c)
		} else if c, ok := obj["code"].(string); ok && c != "" {
			ae.Code = redactErrorText(c)
		}
		if m, ok := obj["error"].(string); ok && m != "" {
			ae.Message = redactErrorText(m)
		} else if m, ok := obj["message"].(string); ok && m != "" {
			ae.Message = redactErrorText(m)
		} else if m, ok := obj["detail"].(string); ok && m != "" {
			ae.Message = redactErrorText(m)
		}
	}
	return ae
}

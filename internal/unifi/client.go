package unifi

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/patrickdomnick/unifi-mcp/internal/config"
)

const (
	apiKeyHeader        = "X-API-KEY"
	maxRawResponseBytes = 10 << 20 // 10 MiB
	maxErrorBodyBytes   = 64 << 10 // 64 KiB
	requestTimeout      = 30 * time.Second
	siteCacheTTL        = 5 * time.Minute
	systemLogEndpointID = "v2.system_log.query"
)

var (
	ErrUnknownEndpoint = errors.New("unknown UniFi endpoint")
	ErrWriteNotAllowed = errors.New("write operations are disabled; server is read-only")
	ErrInvalidParam    = errors.New("invalid endpoint parameter")
	ErrSiteRequired    = errors.New("site parameter is required when multiple sites exist")
)

// UpstreamError represents a non-2xx HTTP response from the UniFi console.
// Upstream hostnames/URLs and credentials are never included.
type UpstreamError struct {
	StatusCode int
	EndpointID string
	Message    string
}

func (e *UpstreamError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("unifi %s returned HTTP %d: %s", e.EndpointID, e.StatusCode, e.Message)
	}
	return fmt.Sprintf("unifi %s returned HTTP %d", e.EndpointID, e.StatusCode)
}

// SiteInfo describes a UniFi site returned by /proxy/network/integration/v1/sites.
type SiteInfo struct {
	ID                string `json:"id"`
	InternalReference string `json:"internal_reference"`
	Name              string `json:"name"`
}

// Client talks to a local UniFi Network console over HTTPS.
type Client struct {
	baseURL     *url.URL
	apiKey      config.Secret
	httpClient  *http.Client
	log         *slog.Logger
	allowWrites bool
	plans       *planStore

	siteMu      sync.Mutex
	cachedSites []SiteInfo
	sitesExpiry time.Time
}

// WritesEnabled reports whether opt-in two-step writes are enabled.
func (c *Client) WritesEnabled() bool {
	return c != nil && c.allowWrites
}

// NewClient constructs a UniFi client from cfg. Writes remain disabled unless cfg.AllowWrites is true.
func NewClient(cfg *config.Config, log *slog.Logger) (*Client, error) {
	if cfg == nil {
		return nil, errors.New("config is required")
	}
	if cfg.UpstreamURL == nil || cfg.UpstreamURL.Host == "" {
		return nil, errors.New("upstream URL is not configured")
	}
	if cfg.UpstreamURL.Scheme != "https" {
		return nil, errors.New("upstream URL must use https")
	}
	apiKey := cfg.UpstreamSecrets["unifi_api_key"]
	if apiKey.Reveal() == "" {
		return nil, errors.New("unifi_api_key is not configured")
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}

	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if len(cfg.UpstreamCA) > 0 {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(cfg.UpstreamCA) {
			return nil, errors.New("upstream_ca.pem does not contain a valid PEM certificate")
		}
		tlsCfg.RootCAs = pool
	}

	transport := &http.Transport{
		TLSClientConfig:     tlsCfg,
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        10,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}

	base := *cfg.UpstreamURL
	base.Path = strings.TrimRight(base.Path, "/")
	base.RawPath = ""
	base.RawQuery = ""
	base.Fragment = ""

	return &Client{
		baseURL: &base,
		apiKey:  apiKey,
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   requestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		log:         log,
		allowWrites: cfg.AllowWrites,
		plans:       newPlanStore(),
	}, nil
}

// Call invokes a registered read-only UniFi endpoint and returns a sanitized,
// paged, size-bounded result.
func (c *Client) Call(ctx context.Context, endpointID string, opts CallOptions) (CallResult, error) {
	ep, ok := LookupReadEndpoint(endpointID)
	if !ok {
		if _, isWrite := LookupWriteEndpoint(endpointID); isWrite {
			return CallResult{}, fmt.Errorf("%w: %s is a write endpoint; use unifi_plan_write and unifi_apply_write", ErrWriteNotAllowed, endpointID)
		}
		return CallResult{}, fmt.Errorf("%w: %q", ErrUnknownEndpoint, endpointID)
	}
	if ep.Method == http.MethodGet && opts.Body != nil {
		return CallResult{}, fmt.Errorf("%w: GET endpoint %s does not accept a request body", ErrInvalidParam, ep.ID)
	}

	pathParams, err := c.resolvePathParams(ctx, ep, opts.PathParams)
	if err != nil {
		return CallResult{}, err
	}
	resolvedPath, err := buildPath(ep.Path, ep.PathParams, pathParams)
	if err != nil {
		return CallResult{}, err
	}

	query := url.Values{}
	for k, v := range opts.Query {
		k = strings.TrimSpace(k)
		if k != "" {
			query.Set(k, v)
		}
	}
	if ep.NativePaging && ep.Method == http.MethodGet {
		if !query.Has("limit") {
			query.Set("limit", strconv.Itoa(normalizeLimit(opts.Limit)))
		}
		if !query.Has("offset") && opts.Offset > 0 {
			query.Set("offset", strconv.Itoa(normalizeOffset(opts.Offset)))
		}
	}

	var decoded any
	if ep.ID == systemLogEndpointID {
		decoded, err = c.querySystemLog(ctx, ep, resolvedPath, query, opts)
	} else {
		decoded, err = c.doJSON(ctx, ep.ID, ep.Method, ep.Path, resolvedPath, query, opts.Body)
	}
	if err != nil {
		return CallResult{}, err
	}
	if len(ep.SecretFields) > 0 {
		decoded = redactFields(decoded, ep.SecretFields)
	}
	return ShapeResponse(decoded, ep, opts), nil
}

// querySystemLog translates offset and limit, which count entries, into the
// console's page numbers. An offset inside a page needs that page and the next.
// The result has the same envelope as an official v1 list.
func (c *Client) querySystemLog(ctx context.Context, ep Endpoint, resolvedPath string, query url.Values, opts CallOptions) (any, error) {
	body := map[string]any{
		"timestampFrom": int64(0),
		"timestampTo":   int64(9999999999999),
	}
	if opts.Body != nil {
		given, ok := opts.Body.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%w: %s needs a JSON object as body", ErrInvalidParam, ep.ID)
		}
		maps.Copy(body, given)
	}

	size := normalizeLimit(opts.Limit)
	if n, ok := asInt(body["pageSize"]); ok {
		size = normalizeLimit(n)
	}
	offset := normalizeOffset(opts.Offset)
	if n, ok := asInt(body["pageNumber"]); ok && n > 0 {
		if offset > 0 {
			return nil, fmt.Errorf("%w: use offset or pageNumber, not both", ErrInvalidParam)
		}
		offset = n * size
	}
	body["pageSize"] = size

	fetch := func(page int) ([]any, int, error) {
		body["pageNumber"] = page
		raw, err := c.doJSON(ctx, ep.ID, ep.Method, ep.Path, resolvedPath, query, body)
		if err != nil {
			return nil, 0, err
		}
		m, _ := raw.(map[string]any)
		items, okItems := m["data"].([]any)
		total, okTotal := asInt(m["total_element_count"])
		if !okItems || !okTotal {
			return nil, 0, fmt.Errorf("unifi %s returned an unexpected format", ep.ID)
		}
		return items, total, nil
	}

	page, skip := offset/size, offset%size
	items, total, err := fetch(page)
	if err != nil {
		return nil, err
	}
	if skip > 0 {
		if (page+1)*size < total {
			next, _, err := fetch(page + 1)
			if err != nil {
				return nil, err
			}
			items = append(items, next...)
		}
		items = items[min(skip, len(items)):]
	}
	items = items[:min(size, len(items))]

	return map[string]any{
		"data":       items,
		"totalCount": total,
		"offset":     offset,
		"limit":      size,
	}, nil
}

func (c *Client) resolvePathParams(ctx context.Context, ep Endpoint, provided map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(provided))
	for k, v := range provided {
		out[k] = strings.TrimSpace(v)
	}
	for _, p := range ep.PathParams {
		if p.In != "path" || !p.AutoResolved || out[p.Name] != "" {
			continue
		}
		site, err := c.ResolveSite(ctx, "")
		if err != nil {
			return nil, err
		}
		switch p.Name {
		case "siteId":
			out[p.Name] = site.ID
		case "site":
			out[p.Name] = site.InternalReference
		}
	}
	return out, nil
}

func buildPath(template string, specs []Param, values map[string]string) (string, error) {
	path := template
	for _, p := range specs {
		if p.In != "path" {
			continue
		}
		raw := strings.TrimSpace(values[p.Name])
		if raw == "" {
			return "", fmt.Errorf("%w: missing required path parameter %q", ErrInvalidParam, p.Name)
		}
		if err := validatePathParam(p.Name, raw); err != nil {
			return "", err
		}
		path = strings.ReplaceAll(path, "{"+p.Name+"}", url.PathEscape(raw))
	}
	if strings.ContainsAny(path, "{}") {
		return "", fmt.Errorf("%w: unresolved path placeholder", ErrInvalidParam)
	}
	return path, nil
}

func validatePathParam(name, val string) error {
	if val == "" || val == "." || val == ".." || strings.Contains(val, "..") {
		return fmt.Errorf("%w: invalid value for %q", ErrInvalidParam, name)
	}
	if strings.ContainsAny(val, `/\?#%`) {
		return fmt.Errorf("%w: disallowed character in %q", ErrInvalidParam, name)
	}
	for _, r := range val {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w: control character in %q", ErrInvalidParam, name)
		}
	}
	return nil
}

func (c *Client) doJSON(ctx context.Context, endpointID, method, templatePath, resolvedPath string, query url.Values, body any) (any, error) {
	allowed := method == http.MethodGet || (method == http.MethodPost && isAllowedReadOnlyPostTemplate(templatePath))
	if !allowed {
		return nil, fmt.Errorf("%w: %s %s", ErrWriteNotAllowed, method, templatePath)
	}
	return c.execJSON(ctx, endpointID, method, resolvedPath, query, body)
}

func (c *Client) doWriteJSON(ctx context.Context, endpointID, method, templatePath, resolvedPath string, query url.Values, body any) (any, error) {
	if !c.WritesEnabled() {
		return nil, ErrWritesDisabled
	}
	if !isAllowedWriteTemplate(method, templatePath) {
		return nil, fmt.Errorf("%w: %s %s", ErrWriteNotAllowed, method, templatePath)
	}
	return c.execJSON(ctx, endpointID, method, resolvedPath, query, body)
}

func (c *Client) execJSON(ctx context.Context, endpointID, method, resolvedPath string, query url.Values, body any) (any, error) {
	if !strings.HasPrefix(resolvedPath, "/proxy/network/") {
		return nil, fmt.Errorf("%w: unexpected path prefix", ErrInvalidParam)
	}

	u := *c.baseURL
	u.Path = c.baseURL.Path + resolvedPath
	if len(query) > 0 {
		u.RawQuery = query.Encode()
	}

	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid request body: %v", ErrInvalidParam, err)
		}
		bodyReader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, u.String(), bodyReader)
	if err != nil {
		return nil, c.sanitizeError(endpointID, err)
	}
	req.Header.Set(apiKeyHeader, c.apiKey.Reveal())
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, c.sanitizeError(endpointID, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, &UpstreamError{
			StatusCode: resp.StatusCode,
			EndpointID: endpointID,
			Message:    "unexpected redirect from upstream (redirects are blocked)",
		}
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBytes, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		return nil, &UpstreamError{
			StatusCode: resp.StatusCode,
			EndpointID: endpointID,
			Message:    c.extractErrorMessage(errBytes),
		}
	}

	rawBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxRawResponseBytes+1))
	if err != nil {
		return nil, c.sanitizeError(endpointID, err)
	}
	if len(rawBytes) > maxRawResponseBytes {
		return nil, fmt.Errorf("unifi %s response exceeded %d bytes", endpointID, maxRawResponseBytes)
	}
	if len(bytes.TrimSpace(rawBytes)) == 0 {
		return map[string]any{}, nil
	}

	var decoded any
	if err := json.Unmarshal(rawBytes, &decoded); err != nil {
		return nil, fmt.Errorf("unifi %s returned invalid JSON", endpointID)
	}
	return Sanitize(decoded, c.apiKey.Reveal()), nil
}

func (c *Client) sanitizeError(endpointID string, err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("unifi %s request failed: %w", endpointID, err)
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	msg := err.Error()
	msg = c.scrubText(msg)
	return fmt.Errorf("unifi %s request failed: %s", endpointID, msg)
}

func (c *Client) extractErrorMessage(body []byte) string {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return ""
	}
	var obj map[string]any
	if json.Unmarshal(trimmed, &obj) == nil {
		sanitized, _ := Sanitize(obj, c.apiKey.Reveal()).(map[string]any)
		if msg, ok := sanitized["message"].(string); ok && msg != "" {
			return c.scrubText(msg)
		}
		if code, ok := sanitized["code"].(string); ok && code != "" {
			return c.scrubText(code)
		}
		if meta, ok := sanitized["meta"].(map[string]any); ok {
			if msg, ok := meta["msg"].(string); ok && msg != "" {
				return c.scrubText(msg)
			}
		}
	}
	return ""
}

func (c *Client) scrubText(s string) string {
	replacements := []string{c.apiKey.Reveal(), c.baseURL.String(), c.baseURL.Host, c.baseURL.Hostname()}
	for _, r := range replacements {
		if r != "" {
			s = strings.ReplaceAll(s, r, "[redacted]")
		}
	}
	return s
}

// ResolveSite resolves an optional site selector (ID, internalReference, or name)
// against the console's site list. When selector is empty and the console manages
// exactly one site, that site is returned automatically.
func (c *Client) ResolveSite(ctx context.Context, selector string) (SiteInfo, error) {
	sites, err := c.listSites(ctx)
	if err != nil {
		return SiteInfo{}, err
	}
	if len(sites) == 0 {
		return SiteInfo{}, errors.New("no UniFi sites found on console")
	}

	selector = strings.TrimSpace(selector)
	if selector == "" {
		if len(sites) == 1 {
			return sites[0], nil
		}
		return SiteInfo{}, fmt.Errorf("%w: available sites: %s", ErrSiteRequired, formatSiteList(sites))
	}

	for _, s := range sites {
		if strings.EqualFold(s.ID, selector) ||
			strings.EqualFold(s.InternalReference, selector) ||
			strings.EqualFold(s.Name, selector) {
			return s, nil
		}
	}
	return SiteInfo{}, fmt.Errorf("%w: site %q not found (available: %s)", ErrInvalidParam, selector, formatSiteList(sites))
}

func formatSiteList(sites []SiteInfo) string {
	parts := make([]string, len(sites))
	for i, s := range sites {
		parts[i] = fmt.Sprintf("%s (ref=%s, id=%s)", s.Name, s.InternalReference, s.ID)
	}
	return strings.Join(parts, ", ")
}

func (c *Client) listSites(ctx context.Context) ([]SiteInfo, error) {
	c.siteMu.Lock()
	if len(c.cachedSites) > 0 && time.Now().Before(c.sitesExpiry) {
		out := slices.Clone(c.cachedSites)
		c.siteMu.Unlock()
		return out, nil
	}
	c.siteMu.Unlock()

	ep, _ := LookupEndpoint("v1.sites.list")
	var all []SiteInfo
	offset := 0
	for range 10 {
		q := url.Values{}
		q.Set("offset", strconv.Itoa(offset))
		q.Set("limit", strconv.Itoa(MaxLimit))
		raw, err := c.doJSON(ctx, ep.ID, ep.Method, ep.Path, ep.Path, q, nil)
		if err != nil {
			return nil, err
		}
		m, ok := raw.(map[string]any)
		if !ok {
			break
		}
		arr, _ := m["data"].([]any)
		for _, item := range arr {
			if obj, ok := item.(map[string]any); ok {
				all = append(all, SiteInfo{
					ID:                strField(obj, "id"),
					InternalReference: strField(obj, "internalReference"),
					Name:              strField(obj, "name"),
				})
			}
		}
		total, _ := asInt(m["totalCount"])
		offset += len(arr)
		if len(arr) == 0 || offset >= total {
			break
		}
	}

	if len(all) > 0 {
		c.siteMu.Lock()
		c.cachedSites = slices.Clone(all)
		c.sitesExpiry = time.Now().Add(siteCacheTTL)
		c.siteMu.Unlock()
	}
	return all, nil
}

func (c *Client) fetchAllV1(ctx context.Context, endpointID string, siteID string) ([]map[string]any, error) {
	ep, ok := LookupEndpoint(endpointID)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownEndpoint, endpointID)
	}
	out := []map[string]any{}
	offset := 0
	for range 20 {
		res, err := c.Call(ctx, endpointID, CallOptions{
			PathParams: map[string]string{"siteId": siteID},
			Offset:     offset,
			Limit:      MaxLimit,
			MaxBytes:   MaxAllowedBytes,
		})
		if err != nil {
			return nil, err
		}
		arr, _ := res.Data.([]any)
		for _, item := range arr {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		offset += len(arr)
		if !res.HasMore || len(arr) == 0 || len(out) >= 2000 {
			break
		}
		_ = ep
	}
	return out, nil
}

func strField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func intField(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if v, ok := asInt(m[k]); ok {
			return v
		}
	}
	return 0
}

func floatField(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		switch v := m[k].(type) {
		case float64:
			return v
		case int:
			return float64(v)
		case int64:
			return float64(v)
		}
	}
	return 0
}

func boolField(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		if v, ok := m[k].(bool); ok {
			return v
		}
	}
	return false
}

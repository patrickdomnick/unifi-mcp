// Package unifi is a read-only client for the official local API of the UniFi
// Network application.
package unifi

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/patrickdomnick/unifi-mcp/internal/config"
)

const (
	apiBase = "/proxy/network/integration"
	// specPath is where the console serves the OpenAPI document of its installed version.
	specPath = "/proxy/network/api-docs/integration.json"

	maxSpecBytes     = 16 << 20
	maxResponseBytes = 4 << 20
	requestTimeout   = 30 * time.Second
	requestsPerSec   = 5
	requestBurst     = 10
	catalogueMaxAge  = time.Hour
)

// Client talks to one console. Its only operations are loading the endpoint
// catalogue and reading an endpoint listed there.
type Client struct {
	base    url.URL
	key     config.Secret
	http    *http.Client
	limiter *rate.Limiter

	mu        sync.Mutex
	catalogue *Catalogue
	loadedAt  time.Time
}

var errRefused = errors.New("refused: not a known read request to the console")

// New expects a configuration with nothing missing.
func New(cfg *config.Config) (*Client, error) {
	key := cfg.UpstreamSecrets[config.APIKeyFile]
	if cfg.UpstreamURL == nil || key == "" {
		return nil, errors.New("the console's address or API key is missing")
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: cfg.UpstreamTLSName}
	if len(cfg.UpstreamCA) > 0 {
		tlsConfig.RootCAs = x509.NewCertPool()
		if !tlsConfig.RootCAs.AppendCertsFromPEM(cfg.UpstreamCA) {
			return nil, errors.New("upstream_ca.pem holds no usable certificate")
		}
	}
	base := url.URL{Scheme: "https", Host: cfg.UpstreamURL.Host}
	return &Client{
		base:    base,
		key:     key,
		limiter: rate.NewLimiter(requestsPerSec, requestBurst),
		http: &http.Client{
			Timeout: requestTimeout,
			// No proxy: the key must only ever go to the console.
			Transport: readOnlyTransport{host: base.Host, key: key, next: &http.Transport{
				TLSClientConfig:     tlsConfig,
				TLSHandshakeTimeout: 10 * time.Second,
				IdleConnTimeout:     time.Minute,
			}},
			// The API never redirects, so a redirect is an error.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// readablePath leaves no room for dots or escapes that could lead elsewhere.
var readablePath = regexp.MustCompile(`^` + regexp.QuoteMeta(apiBase) + `/v1(/[A-Za-z0-9_-]+)+$`)

// readOnlyTransport is the last step before the network. It attaches the key and
// refuses everything that is not a read from the configured console, whatever
// the code above it asks for.
type readOnlyTransport struct {
	host string
	key  config.Secret
	next http.RoundTripper
}

func (t readOnlyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	path := r.URL.EscapedPath()
	if r.Method != http.MethodGet || r.Body != nil ||
		r.URL.Scheme != "https" || r.URL.Host != t.host ||
		(path != specPath && !readablePath.MatchString(path)) {
		if r.Body != nil {
			_ = r.Body.Close()
		}
		return nil, errRefused
	}
	r = r.Clone(r.Context())
	r.Header.Set("X-API-KEY", t.key.Reveal())
	return t.next.RoundTrip(r)
}

// get returns the body of a successful response, without the API key should the
// console ever echo it.
func (c *Client) get(ctx context.Context, path string, query url.Values, maxBytes int64) ([]byte, error) {
	if err := c.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	u := c.base
	u.Path, u.RawQuery = path, query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, explain(err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, explain(err)
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("the console's response is larger than %d bytes", maxBytes)
	}
	body = []byte(strings.ReplaceAll(string(body), c.key.Reveal(), "[redacted]"))
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp.StatusCode, body)
	}
	if !json.Valid(body) {
		return nil, errors.New("the console did not answer with JSON")
	}
	return body, nil
}

// explain drops the request URL from connection errors and adds what to do
// about certificate problems.
func explain(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	var unknown x509.UnknownAuthorityError
	var hostname x509.HostnameError
	switch {
	case errors.Is(err, errRefused):
		return err
	case errors.As(err, &unknown):
		return fmt.Errorf("%w: save the console's certificate as upstream_ca.pem", err)
	case errors.As(err, &hostname):
		return fmt.Errorf("%w: set UNIFI_TLS_NAME to a name the certificate covers", err)
	}
	return fmt.Errorf("no answer from the console: %w", err)
}

func statusError(status int, body []byte) error {
	var e struct{ Code, Message string }
	_ = json.Unmarshal(body, &e) // An empty detail is fine, the status says enough.
	detail := []rune(strings.TrimSpace(e.Code + " " + e.Message))
	if len(detail) > 500 {
		detail = detail[:500]
	}
	return fmt.Errorf("the console answered %d %s: %s", status, http.StatusText(status), string(detail))
}

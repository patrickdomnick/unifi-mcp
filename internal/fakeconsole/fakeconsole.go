// Package fakeconsole imitates a UniFi console for tests. All data is made up.
package fakeconsole

import (
	_ "embed"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"

	"github.com/patrickdomnick/unifi-mcp/internal/config"
)

const (
	APIKey  = "made-up-api-key"
	SiteID  = "00000000-0000-4000-8000-000000000001"
	WifiID  = "00000000-0000-4000-8000-000000000002"
	Clients = 450

	base = "/proxy/network"
)

//go:embed spec.json
var spec []byte

// Console records the requests it receives. Handle adds or replaces answers.
type Console struct {
	Config *config.Config

	mu       sync.Mutex
	requests []string
	handlers map[string]http.HandlerFunc
}

func New(t testing.TB) *Console {
	t.Helper()
	c := &Console{handlers: map[string]http.HandlerFunc{}}
	ts := httptest.NewTLSServer(c)
	t.Cleanup(ts.Close)
	u, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	c.Config = &config.Config{
		UpstreamURL:     u,
		UpstreamSecrets: map[string]config.Secret{config.APIKeyFile: APIKey},
		UpstreamCA:      pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ts.Certificate().Raw}),
	}

	site := base + "/integration/v1/sites/" + SiteID
	c.Handle(base+"/api-docs/integration.json", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(spec) })
	c.Handle(base+"/integration/v1/sites", list([]any{map[string]any{"id": SiteID, "name": "Example"}}))
	c.Handle(site+"/wifi/broadcasts/"+WifiID, reply(map[string]any{
		"id": WifiID, "name": "Example WiFi", "type": "STANDARD",
		"securityConfiguration": map[string]any{
			"type": "WPA2_PERSONAL", "passphrase": "made-up-passphrase", "groupRekeyIntervalSeconds": 3600,
			"presharedKeys": []any{map[string]any{"network": "guests", "passphrase": "made-up-passphrase"}},
		},
	}))
	c.Handle(site+"/hotspot/vouchers", list([]any{map[string]any{"name": "guest", "code": "0000011111"}}))
	clients := make([]any, Clients)
	for i := range clients {
		clients[i] = map[string]any{"id": i, "name": "client-" + strconv.Itoa(i), "ipAddress": "192.0.2.10"}
	}
	c.Handle(site+"/clients", list(clients))
	return c
}

func (c *Console) Handle(path string, h http.HandlerFunc) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.handlers[path] = h
}

// Requests returns the method and path of each request so far.
func (c *Console) Requests() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string{}, c.requests...)
}

func (c *Console) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	c.requests = append(c.requests, r.Method+" "+r.URL.Path)
	h, ok := c.handlers[r.URL.Path]
	c.mu.Unlock()
	switch {
	case r.Header.Get("X-API-KEY") != APIKey:
		fail(w, http.StatusUnauthorized, "api.authentication.missing-credentials", "Missing credentials")
	case !ok:
		fail(w, http.StatusNotFound, "api.request.not-found", "Not found")
	default:
		h(w, r)
	}
}

func fail(w http.ResponseWriter, status int, code, message string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"statusCode": status, "code": code, "message": message})
}

func reply(v any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(v) }
}

// list answers page by page like the real API: 25 items by default, 200 at most.
func list(items []any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		offset, limit := 0, 25
		for name, target := range map[string]*int{"offset": &offset, "limit": &limit} {
			if s := r.URL.Query().Get(name); s != "" {
				n, err := strconv.Atoi(s)
				if err != nil || n < 0 || name == "limit" && n > 200 {
					fail(w, http.StatusBadRequest, "api.request.invalid", "Invalid "+name)
					return
				}
				*target = n
			}
		}
		from := min(offset, len(items))
		page := items[from:min(from+limit, len(items))]
		reply(map[string]any{
			"offset": offset, "limit": limit, "count": len(page), "totalCount": len(items), "data": page,
		})(w, r)
	}
}

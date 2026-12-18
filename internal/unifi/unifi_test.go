package unifi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/patrickdomnick/unifi-mcp/internal/fakeconsole"
)

func testClient(t *testing.T) (*Client, *fakeconsole.Console) {
	t.Helper()
	console := fakeconsole.New(t)
	c, err := New(console.Config)
	if err != nil {
		t.Fatal(err)
	}
	return c, console
}

func wantError(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Errorf("error = %v, want one containing %q", err, part)
	}
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestReadFollowsPages(t *testing.T) {
	c, _ := testClient(t)
	params := map[string]string{"siteId": fakeconsole.SiteID, "limit": "200"}
	seen := 0
	for {
		res, err := c.Read(t.Context(), "listClients", params)
		if err != nil {
			t.Fatal(err)
		}
		seen += len(res.Data.([]any))
		if res.NextOffset == nil {
			break
		}
		params["offset"] = asJSON(t, *res.NextOffset)
	}
	if seen != fakeconsole.Clients {
		t.Errorf("read %d clients, want %d", seen, fakeconsole.Clients)
	}
}

func TestReadCutsLongLists(t *testing.T) {
	c, console := testClient(t)
	long := strings.Repeat("x", maxResultBytes/3)
	console.Handle(apiBase+"/v1/sites", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"offset":10,"totalCount":15,"data":["` + strings.Repeat(long+`","`, 4) + `end"]}`))
	})
	res, err := c.Read(t.Context(), "listSites", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(res.Data.([]any)); got != 2 || res.NextOffset == nil || *res.NextOffset != 12 {
		t.Errorf("got %d items, next offset %v; want 2 and 12", got, res.NextOffset)
	}
}

func TestReadRefuses(t *testing.T) {
	c, console := testClient(t)
	ids := map[string]string{"siteId": fakeconsole.SiteID, "wifiId": fakeconsole.WifiID}
	for name, tc := range map[string]struct {
		id     string
		params map[string]string
		want   string
	}{
		"a change":          {"deleteWifi", ids, "refused"},
		"unlisted endpoint": {"GET /v1/other", nil, "no endpoint"},
		"path outside API":  {"escapes", nil, "refused"},
		"missing parameter": {"listClients", nil, "siteId is required"},
		"unknown parameter": {"listSites", map[string]string{"x": "1"}, "no parameter"},
		"parent folder":     {"listClients", map[string]string{"siteId": ".."}, "may only hold"},
		"slash":             {"listClients", map[string]string{"siteId": "a/b"}, "may only hold"},
		"escaped slash":     {"listClients", map[string]string{"siteId": "a%2Fb"}, "may only hold"},
		"empty path value":  {"listClients", map[string]string{"siteId": ""}, "may only hold"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := c.Read(t.Context(), tc.id, tc.params)
			wantError(t, err, tc.want)
		})
	}
	if got := console.Requests(); !slices.Equal(got, []string{"GET " + specPath}) {
		t.Errorf("requests = %v, want only the documentation", got)
	}
}

// TestTransportRefuses bypasses the checks above it.
func TestTransportRefuses(t *testing.T) {
	c, console := testClient(t)
	good := c.base.String() + apiBase + "/v1/sites"
	for _, r := range []*http.Request{
		httptest.NewRequest(http.MethodPost, good, nil),
		httptest.NewRequest(http.MethodDelete, good, nil),
		httptest.NewRequest(http.MethodGet, good, strings.NewReader("body")),
		httptest.NewRequest(http.MethodGet, strings.Replace(good, "https", "http", 1), nil),
		httptest.NewRequest(http.MethodGet, "https://192.0.2.99"+apiBase+"/v1/sites", nil),
		httptest.NewRequest(http.MethodGet, good+"/../../../../api/logout", nil),
		httptest.NewRequest(http.MethodGet, good+"/%2e%2e/x", nil),
		httptest.NewRequest(http.MethodGet, c.base.String()+"/proxy/network/api/s/default/stat/sta", nil),
	} {
		if r.Body == http.NoBody {
			r.Body = nil
		}
		if _, err := c.http.Transport.RoundTrip(r); err != errRefused {
			t.Errorf("%s %s: error = %v, want it refused", r.Method, r.URL, err)
		}
	}
	if got := console.Requests(); len(got) != 0 {
		t.Errorf("the console received %v", got)
	}
}

func TestDoesNotFollowRedirects(t *testing.T) {
	c, console := testClient(t)
	called := false
	other := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer other.Close()
	for _, target := range []string{other.URL + apiBase + "/v1/sites", apiBase + "/v1/elsewhere"} {
		console.Handle(apiBase+"/v1/sites", http.RedirectHandler(target, http.StatusFound).ServeHTTP)
		_, err := c.Read(t.Context(), "listSites", nil)
		wantError(t, err, "302")
	}
	if called || slices.Contains(console.Requests(), "GET "+apiBase+"/v1/elsewhere") {
		t.Error("a redirect was followed")
	}
}

func TestRemovesCredentials(t *testing.T) {
	c, console := testClient(t)
	ids := map[string]string{"siteId": fakeconsole.SiteID, "wifiId": fakeconsole.WifiID}
	res, err := c.Read(t.Context(), "getWifi", ids)
	if err != nil {
		t.Fatal(err)
	}
	got := asJSON(t, res.Data)
	if strings.Contains(got, "made-up-passphrase") {
		t.Errorf("passphrase returned: %s", got)
	}
	for _, kept := range []string{"Example WiFi", "WPA2_PERSONAL", "3600", "guests"} {
		if !strings.Contains(got, kept) {
			t.Errorf("%q is missing: %s", kept, got)
		}
	}

	res, err = c.Read(t.Context(), "listVouchers", map[string]string{"siteId": fakeconsole.SiteID})
	if err != nil {
		t.Fatal(err)
	}
	if got := asJSON(t, res.Data); strings.Contains(got, "0000011111") {
		t.Errorf("voucher code returned: %s", got)
	}

	// The console echoing the key, in an answer and in an error.
	for _, status := range []int{http.StatusOK, http.StatusBadRequest} {
		console.Handle(apiBase+"/v1/sites", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"got ` + r.Header.Get("X-API-KEY") + `"}`))
		})
		res, err := c.Read(t.Context(), "listSites", nil)
		var text string
		if err != nil {
			text = err.Error()
		} else {
			text = asJSON(t, res.Data)
		}
		if !strings.Contains(text, "got [redacted]") {
			t.Errorf("status %d: key not removed: %s", status, text)
		}
	}
}

func TestUnusableAnswers(t *testing.T) {
	c, console := testClient(t)
	for name, tc := range map[string]struct{ body, want string }{
		"web page":         {"<html>", "JSON"},
		"too large":        {`"` + strings.Repeat("x", maxResponseBytes) + `"`, "larger than"},
		"too long to show": {`"` + strings.Repeat("x", maxResultBytes) + `"`, "too long"},
	} {
		t.Run(name, func(t *testing.T) {
			console.Handle(apiBase+"/v1/sites", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(tc.body)) })
			_, err := c.Read(t.Context(), "listSites", nil)
			wantError(t, err, tc.want)
		})
	}
	_, err := c.Read(t.Context(), "listClients", map[string]string{"siteId": "unknown"})
	wantError(t, err, "404 Not Found: api.request.not-found")
}

func TestCertificateChecks(t *testing.T) {
	console := fakeconsole.New(t)
	for name, tc := range map[string]struct {
		ca   bool
		name string
		want string
	}{
		"trusted":               {true, "", ""},
		"trusted, other name":   {true, "example.com", ""},
		"name not covered":      {true, "wrong.example.net", "UNIFI_TLS_NAME"},
		"certificate not given": {false, "", "upstream_ca.pem"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := *console.Config
			cfg.UpstreamTLSName = tc.name
			if !tc.ca {
				cfg.UpstreamCA = nil
			}
			c, err := New(&cfg)
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.Catalogue(t.Context())
			if tc.want == "" {
				if err != nil {
					t.Error(err)
				}
				return
			}
			wantError(t, err, tc.want)
		})
	}
}

func TestRateLimit(t *testing.T) {
	c, _ := testClient(t)
	c.limiter.SetBurst(0) // No request may go out without a permit.
	_, err := c.Catalogue(t.Context())
	wantError(t, err, "rate")
}

func TestSearch(t *testing.T) {
	c, _ := testClient(t)
	cat, err := c.Catalogue(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string][]string{
		"clients": {"listClients"},
		"VOUCHER": {"listVouchers"},
		"wifi":    {"deleteWifi", "getWifi", "listClients"}, // Title matches first.
		"lients":  nil,                                      // Only the start of a word counts.
	} {
		var got []string
		for _, e := range cat.Search(query) {
			got = append(got, e.ID)
		}
		if !slices.Equal(got, want) {
			t.Errorf("Search(%q) = %v, want %v", query, got, want)
		}
	}
	if got := len(cat.Search("")); got != 6 {
		t.Errorf("an empty search finds %d endpoints, want 6", got)
	}
}

func TestResponseShape(t *testing.T) {
	c, _ := testClient(t)
	cat, err := c.Catalogue(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]any{
		"listSites": map[string]any{
			"totalCount": "integer",
			"data":       []any{map[string]any{"id": "string (uuid)", "parent": "object, see Site"}},
		},
		"getWifi": map[string]any{
			"type": "string", "name": "string: Name people see",
			"(if type=STANDARD)": map[string]any{"bands": []any{"string, one of [2.4 5]"}},
			"(if type=IOT)":      map[string]any{},
		},
	} {
		e, err := cat.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		if got := cat.ResponseShape(e); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %s, want %s", id, asJSON(t, got), asJSON(t, want))
		}
	}
}

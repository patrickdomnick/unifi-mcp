package server

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/patrickdomnick/unifi-mcp/internal/config"
	"github.com/patrickdomnick/unifi-mcp/internal/unifi"
)

const testToken = "made-up-token-for-tests-only-0123456789"
const testUniFiKey = "made-up-unifi-key-for-tests-only"

func testServerWithConfig(t *testing.T, cfg *config.Config) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(Handler(cfg, "test", slog.New(slog.DiscardHandler)))
	t.Cleanup(ts.Close)
	return ts
}

func testServer(t *testing.T) *httptest.Server {
	t.Helper()
	return testServerWithConfig(t, &config.Config{Token: testToken, Missing: []string{"something"}})
}

func mockUniFiServer(t *testing.T) *config.Config {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /proxy/network/integration/v1/info", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"applicationVersion": "11.0.104"})
	})
	mux.HandleFunc("GET /proxy/network/integration/v1/sites", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"offset": 0, "limit": 200, "count": 1, "totalCount": 1,
			"data": []any{
				map[string]any{
					"id":                "11111111-1111-4111-8111-111111111111",
					"internalReference": "default",
					"name":              "Default",
				},
			},
		})
	})
	mux.HandleFunc("GET /proxy/network/integration/v1/sites/11111111-1111-4111-8111-111111111111/devices", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"offset": 0, "limit": 200, "count": 1, "totalCount": 1,
			"data": []any{
				map[string]any{
					"id":         "22222222-2222-4222-8222-222222222222",
					"name":       "Office AP",
					"model":      "U7 Lite",
					"macAddress": "00:00:5e:00:53:01",
					"ipAddress":  "192.0.2.10",
					"state":      "ONLINE",
					"supported":  true,
				},
			},
		})
	})
	mux.HandleFunc("GET /proxy/network/integration/v1/sites/11111111-1111-4111-8111-111111111111/clients", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"offset": 0, "limit": 200, "count": 1, "totalCount": 1,
			"data": []any{
				map[string]any{
					"id":         "33333333-3333-4333-8333-333333333333",
					"name":       "Laptop",
					"ipAddress":  "192.0.2.50",
					"macAddress": "00:00:5e:00:53:10",
					"type":       "WIRELESS",
				},
			},
		})
	})
	mux.HandleFunc("GET /proxy/network/v2/api/site/default/clients/active", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]any{
			map[string]any{
				"id":           "33333333-3333-4333-8333-333333333333",
				"display_name": "Laptop",
				"ip":           "192.0.2.50",
				"mac":          "00:00:5e:00:53:10",
				"type":         "WIRELESS",
				"network_name": "Default",
			},
		})
	})
	mux.HandleFunc("GET /proxy/network/integration/v1/sites/11111111-1111-4111-8111-111111111111/networks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"offset": 0, "limit": 200, "count": 1, "totalCount": 1,
			"data": []any{map[string]any{"id": "net-1", "name": "Default", "enabled": true}},
		})
	})
	mux.HandleFunc("GET /proxy/network/integration/v1/sites/11111111-1111-4111-8111-111111111111/wifi/broadcasts", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"offset": 0, "limit": 200, "count": 1, "totalCount": 1,
			"data": []any{map[string]any{"id": "wifi-1", "name": "CorpWiFi", "x_passphrase": "secret-password"}},
		})
	})
	mux.HandleFunc("GET /proxy/network/integration/v1/sites/11111111-1111-4111-8111-111111111111/wans", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"offset": 0, "limit": 200, "count": 1, "totalCount": 1,
			"data": []any{map[string]any{"id": "wan-1", "name": "WAN1"}},
		})
	})
	mux.HandleFunc("GET /proxy/network/integration/v1/sites/11111111-1111-4111-8111-111111111111/dns/policies", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"offset": 0, "limit": 200, "count": 0, "totalCount": 0,
			"data": []any{},
		})
	})
	mux.HandleFunc("GET /proxy/network/api/s/default/stat/sysinfo", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"meta": map[string]any{"rc": "ok"},
			"data": []any{map[string]any{"console_display_version": "4.1.0", "ubnt_device_type": "UDMPRO", "uptime": 100}},
		})
	})
	mux.HandleFunc("GET /proxy/network/api/s/default/stat/health", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"meta": map[string]any{"rc": "ok"},
			"data": []any{map[string]any{"subsystem": "wan", "status": "ok"}},
		})
	})
	mux.HandleFunc("PUT /proxy/network/api/s/default/rest/user/client-1", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"meta": map[string]any{"rc": "ok"},
			"data": []any{map[string]any{"_id": "client-1", "use_fixedip": body["use_fixedip"], "fixed_ip": body["fixed_ip"]}},
		})
	})

	upstream := httptest.NewTLSServer(mux)
	t.Cleanup(upstream.Close)
	u, _ := url.Parse(upstream.URL)
	cert := upstream.Certificate()
	_ = x509.NewCertPool()
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	return &config.Config{
		Token:           testToken,
		UpstreamURL:     u,
		UpstreamSecrets: map[string]config.Secret{"unifi_api_key": testUniFiKey},
		UpstreamCA:      caPEM,
	}
}

func TestRejectsBadTokens(t *testing.T) {
	ts := testServer(t)
	for name, header := range map[string]string{
		"none":         "",
		"wrong":        "Bearer nope",
		"empty bearer": "Bearer ",
		"wrong scheme": "Basic " + testToken,
	} {
		t.Run(name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/mcp", strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			if header != "" {
				req.Header.Set("Authorization", header)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("status = %d, want 401", resp.StatusCode)
			}
		})
	}
}

func TestHealthzIsOpen(t *testing.T) {
	resp, err := http.Get(testServer(t).URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}

type withToken struct{}

func (withToken) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+testToken)
	return http.DefaultTransport.RoundTrip(r)
}

func connectMCP(t *testing.T, ts *httptest.Server) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint:             ts.URL + "/mcp",
		HTTPClient:           &http.Client{Transport: withToken{}},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func decodeStructured[T any](t *testing.T, res *mcp.CallToolResult) T {
	t.Helper()
	if res.IsError {
		t.Fatalf("tool returned error result: %+v", res.Content)
	}
	b, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var out T
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestStatusAndCatalogueWhenUnconfigured verifies tools and read-only annotations without upstream.
func TestStatusAndCatalogueWhenUnconfigured(t *testing.T) {
	session := connectMCP(t, testServer(t))

	tools, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	wantTools := []string{
		"server_status",
		"unifi_search_endpoints",
		"unifi_describe_endpoint",
		"unifi_call",
		"unifi_overview",
		"unifi_list_devices",
		"unifi_list_clients",
		"unifi_network_summary",
	}
	var gotNames []string
	for _, tool := range tools.Tools {
		gotNames = append(gotNames, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("tool %s is not marked read-only", tool.Name)
		}
	}
	for _, want := range wantTools {
		if !slices.Contains(gotNames, want) {
			t.Errorf("missing tool %s (got %v)", want, gotNames)
		}
	}

	if slices.Contains(gotNames, "unifi_plan_write") || slices.Contains(gotNames, "unifi_apply_write") {
		t.Errorf("write tools must not be registered when AllowWrites is false (got %v)", gotNames)
	}

	got := decodeStructured[statusOutput](t, mustCall(t, session, "server_status", nil))
	if got.Version != "test" || got.Mode != "read-only" || got.WritesEnabled || got.UpstreamConfigured {
		t.Errorf("unexpected status: %+v", got)
	}

	descWrite := decodeStructured[describeEndpointOutput](t, mustCall(t, session, "unifi_describe_endpoint", map[string]any{
		"endpoint_id": "legacy.rest.users.update",
	}))
	if descWrite.Callable || descWrite.Note == "" {
		t.Errorf("expected Callable=false and disabled note for write endpoint, got %+v", descWrite)
	}

	searchOut := decodeStructured[searchEndpointsOutput](t, mustCall(t, session, "unifi_search_endpoints", map[string]any{
		"query": "devices",
		"api":   "v1",
	}))
	if searchOut.Count == 0 {
		t.Fatal("expected v1 device endpoints from unifi_search_endpoints")
	}

	descOut := decodeStructured[describeEndpointOutput](t, mustCall(t, session, "unifi_describe_endpoint", map[string]any{
		"endpoint_id": "v1.devices.list",
	}))
	if descOut.Endpoint.ID != "v1.devices.list" {
		t.Errorf("unexpected describe output: %+v", descOut)
	}

	// Upstream-requiring tool should return an error tool result, not fail transport.
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "unifi_overview"})
	if err != nil {
		t.Fatalf("unexpected transport error: %v", err)
	}
	if !res.IsError {
		t.Error("expected IsError=true when calling unifi_overview unconfigured")
	}
}

func TestEndToEndUniFiTools(t *testing.T) {
	session := connectMCP(t, testServerWithConfig(t, mockUniFiServer(t)))

	status := decodeStructured[statusOutput](t, mustCall(t, session, "server_status", nil))
	if !status.UpstreamConfigured {
		t.Fatalf("expected UpstreamConfigured=true, got %+v", status)
	}

	ov := decodeStructured[unifi.OverviewResult](t, mustCall(t, session, "unifi_overview", nil))
	if ov.ApplicationVersion != "11.0.104" || ov.Devices.Total != 1 || ov.Clients.Total != 1 {
		t.Errorf("unexpected overview: %+v", ov)
	}

	devs := decodeStructured[unifi.DevicesResult](t, mustCall(t, session, "unifi_list_devices", map[string]any{
		"state": "ONLINE",
	}))
	if devs.TotalCount != 1 || devs.Devices[0].Name != "Office AP" {
		t.Errorf("unexpected devices: %+v", devs)
	}

	clients := decodeStructured[unifi.ClientsResult](t, mustCall(t, session, "unifi_list_clients", map[string]any{
		"search": "laptop",
	}))
	if clients.TotalCount != 1 || clients.Clients[0].IPAddress != "192.0.2.50" {
		t.Errorf("unexpected clients: %+v", clients)
	}

	netSum := decodeStructured[unifi.NetworkSummaryResult](t, mustCall(t, session, "unifi_network_summary", nil))
	if netSum.Counts.Networks != 1 || netSum.Counts.WiFiBroadcasts != 1 {
		t.Errorf("unexpected network summary: %+v", netSum)
	}

	callRes := decodeStructured[unifi.CallResult](t, mustCall(t, session, "unifi_call", map[string]any{
		"endpoint_id": "v1.wifi.list",
		"limit":       10,
	}))
	items := callRes.Data.([]any)
	wifi := items[0].(map[string]any)
	if wifi["x_passphrase"] != "[redacted]" {
		t.Errorf("x_passphrase was not redacted in unifi_call: %+v", wifi)
	}
}

func TestAllowWritesPlanAndApply(t *testing.T) {
	cfg := mockUniFiServer(t)
	cfg.AllowWrites = true
	session := connectMCP(t, testServerWithConfig(t, cfg))

	tools, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
		if tool.Name == "unifi_apply_write" {
			if tool.Annotations == nil || tool.Annotations.ReadOnlyHint {
				t.Error("unifi_apply_write must not be marked ReadOnlyHint=true")
			}
		} else if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("tool %s should be marked ReadOnlyHint=true", tool.Name)
		}
	}
	if !slices.Contains(names, "unifi_plan_write") || !slices.Contains(names, "unifi_apply_write") {
		t.Fatalf("expected write tools when AllowWrites=true, got %v", names)
	}

	status := decodeStructured[statusOutput](t, mustCall(t, session, "server_status", nil))
	if status.Mode != "read-write" || !status.WritesEnabled || status.WriteEndpoints == 0 {
		t.Errorf("unexpected status with AllowWrites=true: %+v", status)
	}

	// unifi_call still rejects write endpoints even when AllowWrites=true.
	callWriteRes, err := session.CallTool(t.Context(), &mcp.CallToolParams{
		Name: "unifi_call",
		Arguments: map[string]any{
			"endpoint_id": "legacy.rest.users.update",
			"path_params": map[string]any{"userId": "client-1"},
			"body":        map[string]any{"use_fixedip": true, "fixed_ip": "192.0.2.50"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !callWriteRes.IsError {
		t.Fatal("expected unifi_call to reject write endpoint even when AllowWrites=true")
	}

	planOut := decodeStructured[planWriteOutput](t, mustCall(t, session, "unifi_plan_write", map[string]any{
		"endpoint_id": "legacy.rest.users.update",
		"path_params": map[string]any{"userId": "client-1"},
		"body":        map[string]any{"use_fixedip": true, "fixed_ip": "192.0.2.50"},
	}))
	if planOut.Plan.PlanID == "" || planOut.Plan.Method != http.MethodPut {
		t.Fatalf("unexpected plan output: %+v", planOut)
	}

	applyOut := decodeStructured[unifi.ApplyResult](t, mustCall(t, session, "unifi_apply_write", map[string]any{
		"plan_id": planOut.Plan.PlanID,
	}))
	applied := applyOut.Data.([]any)[0].(map[string]any)
	if applied["fixed_ip"] != "192.0.2.50" {
		t.Errorf("unexpected apply output: %+v", applyOut)
	}

	// Replay must fail.
	replayRes, err := session.CallTool(t.Context(), &mcp.CallToolParams{
		Name:      "unifi_apply_write",
		Arguments: map[string]any{"plan_id": planOut.Plan.PlanID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !replayRes.IsError {
		t.Error("expected replay of plan_id to fail")
	}
}

func mustCall(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{
		Name:      name,
		Arguments: args,
	})
	if err != nil {
		t.Fatalf("CallTool(%s) failed: %v", name, err)
	}
	return res
}

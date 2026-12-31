package unifi

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/patrickdomnick/unifi-mcp/internal/config"
)

const testAPIKey = "made-up-unifi-key-for-tests-only"

func certPEM(ts *httptest.Server) []byte {
	return pem.EncodeToMemory(&pem.Block{
		Type:  "CERTIFICATE",
		Bytes: ts.Certificate().Raw,
	})
}

func newTestClient(t *testing.T, handler http.Handler) (*Client, *httptest.Server, *bytes.Buffer) {
	t.Helper()
	ts := httptest.NewTLSServer(handler)
	t.Cleanup(ts.Close)

	u, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	var logBuf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logBuf, nil))
	cfg := &config.Config{
		UpstreamURL:     u,
		UpstreamSecrets: map[string]config.Secret{"unifi_api_key": testAPIKey},
		UpstreamCA:      certPEM(ts),
	}
	c, err := NewClient(cfg, log)
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	return c, ts, &logBuf
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func singleSiteMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /proxy/network/integration/v1/info", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(apiKeyHeader) != testAPIKey {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"message": "missing api key"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"applicationVersion": "11.0.104"})
	})
	mux.HandleFunc("GET /proxy/network/integration/v1/sites", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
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
		writeJSON(w, http.StatusOK, map[string]any{
			"offset": 0, "limit": 200, "count": 2, "totalCount": 2,
			"data": []any{
				map[string]any{
					"id":                "22222222-2222-4222-8222-222222222222",
					"name":              "Office AP",
					"model":             "U7 Lite",
					"macAddress":        "00:00:5e:00:53:01",
					"ipAddress":         "192.0.2.10",
					"state":             "ONLINE",
					"firmwareVersion":   "1.0.0",
					"firmwareUpdatable": false,
					"supported":         true,
					"features":          map[string]any{"accessPoint": map[string]any{}},
				},
				map[string]any{
					"id":                "33333333-3333-4333-8333-333333333333",
					"name":              "Lab Switch",
					"model":             "USW-Lite",
					"macAddress":        "00:00:5e:00:53:02",
					"ipAddress":         "192.0.2.11",
					"state":             "OFFLINE",
					"firmwareVersion":   "1.0.0",
					"firmwareUpdatable": true,
					"supported":         true,
					"features":          map[string]any{"switching": map[string]any{}},
				},
			},
		})
	})
	mux.HandleFunc("GET /proxy/network/integration/v1/sites/11111111-1111-4111-8111-111111111111/devices/22222222-2222-4222-8222-222222222222/statistics/latest", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"uptimeSec":            3600,
			"cpuUtilizationPct":    5.5,
			"memoryUtilizationPct": 42.0,
		})
	})
	mux.HandleFunc("GET /proxy/network/integration/v1/sites/11111111-1111-4111-8111-111111111111/clients", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"offset": 0, "limit": 200, "count": 2, "totalCount": 2,
			"data": []any{
				map[string]any{
					"id":         "44444444-4444-4444-8444-444444444441",
					"name":       "Laptop",
					"ipAddress":  "192.0.2.50",
					"macAddress": "00:00:5e:00:53:10",
					"type":       "WIRELESS",
				},
				map[string]any{
					"id":         "44444444-4444-4444-8444-444444444442",
					"name":       "Workstation",
					"ipAddress":  "192.0.2.51",
					"macAddress": "00:00:5e:00:53:11",
					"type":       "WIRED",
				},
			},
		})
	})
	mux.HandleFunc("GET /proxy/network/v2/api/site/default/clients/active", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, []any{
			map[string]any{
				"id":           "00:00:5e:00:53:10",
				"user_id":      "user-1",
				"tx_bytes-r":   1000,
				"rx_bytes-r":   250,
				"display_name": "Laptop",
				"hostname":     "laptop.example.com",
				"ip":           "192.0.2.50",
				"mac":          "00:00:5e:00:53:10",
				"type":         "WIRELESS",
				"network_name": "Default",
				"essid":        "CorpWiFi",
				"signal":       -52,
				"oui":          "ExampleVendor",
			},
			map[string]any{
				"id":           "00:00:5e:00:53:11",
				"user_id":      "user-2",
				"display_name": "Workstation",
				"hostname":     "ws.example.com",
				"ip":           "192.0.2.51",
				"mac":          "00:00:5e:00:53:11",
				"type":         "WIRED",
				"network_name": "LabVLAN",
				"oui":          "ExampleVendor",
			},
		})
	})
	mux.HandleFunc("GET /proxy/network/integration/v1/sites/11111111-1111-4111-8111-111111111111/networks", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"offset": 0, "limit": 200, "count": 1, "totalCount": 1,
			"data": []any{
				map[string]any{"id": "net-1", "name": "Default", "vlanId": 1, "enabled": true},
			},
		})
	})
	mux.HandleFunc("GET /proxy/network/integration/v1/sites/11111111-1111-4111-8111-111111111111/wifi/broadcasts", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"offset": 0, "limit": 200, "count": 1, "totalCount": 1,
			"data": []any{
				map[string]any{
					"id":           "wifi-1",
					"name":         "CorpWiFi",
					"enabled":      true,
					"x_passphrase": "wifi-secret-should-be-redacted",
				},
			},
		})
	})
	mux.HandleFunc("GET /proxy/network/integration/v1/sites/11111111-1111-4111-8111-111111111111/wans", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"offset": 0, "limit": 200, "count": 1, "totalCount": 1,
			"data": []any{
				map[string]any{"id": "wan-1", "name": "WAN1"},
			},
		})
	})
	mux.HandleFunc("GET /proxy/network/integration/v1/sites/11111111-1111-4111-8111-111111111111/dns/policies", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"offset": 0, "limit": 200, "count": 1, "totalCount": 1,
			"data": []any{
				map[string]any{"id": "dns-1", "domain": "nas.example.com", "ipv4Address": "198.51.100.10", "enabled": true},
			},
		})
	})
	mux.HandleFunc("GET /proxy/network/api/s/default/stat/sysinfo", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"meta": map[string]any{"rc": "ok"},
			"data": []any{
				map[string]any{
					"console_display_version": "4.1.0",
					"ubnt_device_type":        "UDMPRO",
					"uptime":                  12345,
					"update_available":        false,
					"timezone":                "UTC",
				},
			},
		})
	})
	mux.HandleFunc("GET /proxy/network/api/s/default/stat/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"meta": map[string]any{"rc": "ok"},
			"data": []any{
				map[string]any{"subsystem": "wan", "status": "ok"},
				map[string]any{"subsystem": "wlan", "status": "ok", "num_user": 1, "num_ap": 1},
			},
		})
	})
	mux.HandleFunc("POST /proxy/network/v2/api/site/default/system-log/all", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"page_number":         0,
			"total_element_count": 1,
			"total_page_count":    1,
			"data": []any{
				map[string]any{"id": "log-1", "severity": "LOW", "key": "EVT_AP_Connected"},
			},
		})
	})
	return mux
}

func TestClientRejectsUntrustedCert(t *testing.T) {
	ts := httptest.NewTLSServer(singleSiteMux())
	defer ts.Close()
	u, _ := url.Parse(ts.URL)

	c, err := NewClient(&config.Config{
		UpstreamURL:     u,
		UpstreamSecrets: map[string]config.Secret{"unifi_api_key": testAPIKey},
		// Intentionally omit UpstreamCA so self-signed test cert is untrusted.
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Call(t.Context(), "v1.info", CallOptions{})
	if err == nil {
		t.Fatal("expected TLS verification error, got nil")
	}
	if strings.Contains(err.Error(), u.Host) || strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error leaked upstream host or API key: %v", err)
	}
}

func TestClientBlocksRedirectsAndWrites(t *testing.T) {
	redirected := false
	mux := http.NewServeMux()
	mux.HandleFunc("GET /proxy/network/integration/v1/info", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/other", http.StatusFound)
	})
	mux.HandleFunc("GET /other", func(w http.ResponseWriter, r *http.Request) {
		redirected = true
		writeJSON(w, http.StatusOK, map[string]any{})
	})

	c, _, _ := newTestClient(t, mux)
	if _, err := c.Call(t.Context(), "v1.info", CallOptions{}); err == nil {
		t.Fatal("expected redirect error")
	}
	if redirected {
		t.Fatal("client followed redirect")
	}

	if _, err := c.Call(t.Context(), "nonexistent.endpoint", CallOptions{}); !errors.Is(err, ErrUnknownEndpoint) {
		t.Errorf("err = %v, want ErrUnknownEndpoint", err)
	}
	if _, err := c.Call(t.Context(), "v1.info", CallOptions{Body: map[string]any{"x": 1}}); !errors.Is(err, ErrInvalidParam) {
		t.Errorf("err = %v, want ErrInvalidParam for body on GET", err)
	}
	if _, err := c.doJSON(t.Context(), "test", http.MethodDelete, "/proxy/network/integration/v1/info", "/proxy/network/integration/v1/info", nil, nil); !errors.Is(err, ErrWriteNotAllowed) {
		t.Errorf("err = %v, want ErrWriteNotAllowed", err)
	}
	if _, err := c.doJSON(t.Context(), "test", http.MethodPost, "/proxy/network/integration/v1/info", "/proxy/network/integration/v1/info", nil, nil); !errors.Is(err, ErrWriteNotAllowed) {
		t.Errorf("err = %v, want ErrWriteNotAllowed for non-allowlisted POST", err)
	}

	for _, bad := range []string{"../other", "a/b", "a?b=1", "a#frag", "a%2fb"} {
		if _, err := c.Call(t.Context(), "v1.devices.get", CallOptions{
			PathParams: map[string]string{
				"siteId":   "11111111-1111-4111-8111-111111111111",
				"deviceId": bad,
			},
		}); !errors.Is(err, ErrInvalidParam) {
			t.Errorf("path param %q: err = %v, want ErrInvalidParam", bad, err)
		}
	}
}

func TestClientMultiSiteRequiresSite(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /proxy/network/integration/v1/sites", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"offset": 0, "limit": 200, "count": 2, "totalCount": 2,
			"data": []any{
				map[string]any{"id": "site-1", "internalReference": "default", "name": "Home"},
				map[string]any{"id": "site-2", "internalReference": "branch", "name": "Branch"},
			},
		})
	})

	c, _, _ := newTestClient(t, mux)
	if _, err := c.ResolveSite(t.Context(), ""); !errors.Is(err, ErrSiteRequired) {
		t.Fatalf("err = %v, want ErrSiteRequired", err)
	}
	site, err := c.ResolveSite(t.Context(), "branch")
	if err != nil || site.ID != "site-2" {
		t.Fatalf("ResolveSite(branch) = %+v, err=%v", site, err)
	}
}

func TestClientCallsAndShortcuts(t *testing.T) {
	c, _, logBuf := newTestClient(t, singleSiteMux())

	// Allowlisted read-only POST
	logRes, err := c.Call(t.Context(), "v2.system_log.query", CallOptions{})
	if err != nil {
		t.Fatalf("system_log.query failed: %v", err)
	}
	if logRes.TotalCount != 1 || logRes.ReturnedCount != 1 {
		t.Errorf("unexpected system_log result: %+v", logRes)
	}

	ov, err := c.Overview(t.Context(), "")
	if err != nil {
		t.Fatalf("Overview failed: %v", err)
	}
	if ov.ApplicationVersion != "11.0.104" || ov.Devices.Total != 2 || ov.Devices.Online != 1 || ov.Clients.Total != 2 {
		t.Errorf("unexpected overview: %+v", ov)
	}

	devs, err := c.ListDevices(t.Context(), DevicesOptions{State: "ONLINE", IncludeStats: true})
	if err != nil {
		t.Fatalf("ListDevices failed: %v", err)
	}
	if devs.TotalCount != 1 || devs.Devices[0].Stats["uptimeSec"] != float64(3600) {
		t.Errorf("unexpected devices: %+v", devs)
	}

	clients, err := c.ListClients(t.Context(), ClientsOptions{Type: "wireless", Search: "laptop"})
	if err != nil {
		t.Fatalf("ListClients failed: %v", err)
	}
	if clients.SourceAPI != APIV2 || clients.TotalCount != 1 || clients.Clients[0].SSID != "CorpWiFi" {
		t.Errorf("unexpected clients: %+v", clients)
	}

	laptop := clients.Clients[0]
	if laptop.ID != "44444444-4444-4444-8444-444444444441" || laptop.UserID != "user-1" {
		t.Errorf("client IDs = %q, %q; want the v1 ID and the legacy user ID", laptop.ID, laptop.UserID)
	}
	if laptop.TxRateBps != 8000 || laptop.RxRateBps != 2000 {
		t.Errorf("rates = %v, %v; want bits per second", laptop.TxRateBps, laptop.RxRateBps)
	}
	if ov.UpdateAvailable || ov.UpdateNote == "" {
		t.Errorf("overview must say that pending updates are unknown: %+v", ov)
	}

	netSum, err := c.NetworkSummary(t.Context(), "")
	if err != nil {
		t.Fatalf("NetworkSummary failed: %v", err)
	}
	if netSum.Counts.Networks != 1 || netSum.Counts.WiFiBroadcasts != 1 || netSum.Counts.WANs != 1 || netSum.Counts.DNSPolicies != 1 {
		t.Errorf("unexpected network summary counts: %+v", netSum.Counts)
	}
	if netSum.WiFiBroadcasts[0]["x_passphrase"] != redactedValue {
		t.Errorf("wifi passphrase was not redacted: %+v", netSum.WiFiBroadcasts[0])
	}

	if strings.Contains(logBuf.String(), testAPIKey) {
		t.Error("API key appeared in logs")
	}
}

func TestClientListClientsFallbackToV1(t *testing.T) {
	mux := singleSiteMux()
	// Override v2/clients/active with 404 to test fallback to v1.clients.list.
	fallbackMux := http.NewServeMux()
	fallbackMux.HandleFunc("GET /proxy/network/v2/api/site/default/clients/active", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "not found"})
	})
	fallbackMux.Handle("/", mux)

	c, _, _ := newTestClient(t, fallbackMux)
	clients, err := c.ListClients(t.Context(), ClientsOptions{Type: "wired"})
	if err != nil {
		t.Fatalf("ListClients fallback failed: %v", err)
	}
	if clients.SourceAPI != APIV1 || clients.TotalCount != 1 || clients.Clients[0].Name != "Workstation" {
		t.Errorf("unexpected fallback clients: %+v", clients)
	}
}

func TestListClientsWithoutV1IDs(t *testing.T) {
	outer := http.NewServeMux()
	outer.HandleFunc("GET /proxy/network/integration/v1/sites/11111111-1111-4111-8111-111111111111/clients", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"message": "broken"})
	})
	outer.Handle("/", singleSiteMux())

	c, _, _ := newTestClient(t, outer)
	res, err := c.ListClients(t.Context(), ClientsOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.TotalCount != 2 || res.Note == "" || res.Clients[0].ID != "" {
		t.Errorf("want clients without an ID and a note, got %+v", res)
	}
}

func TestSystemLogPaging(t *testing.T) {
	const total = 7
	var bodies []map[string]any
	outer := http.NewServeMux()
	outer.HandleFunc("POST /proxy/network/v2/api/site/default/system-log/all", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		page, size := int(body["pageNumber"].(float64)), int(body["pageSize"].(float64))
		data := []any{}
		for i := page * size; i < min((page+1)*size, total); i++ {
			data = append(data, map[string]any{"n": i})
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": data, "page_number": page, "total_element_count": total})
	})
	outer.Handle("/", singleSiteMux())
	c, _, _ := newTestClient(t, outer)

	for _, tc := range []struct {
		name          string
		opts          CallOptions
		first, count  int
		offset, limit int
		more          bool
	}{
		{"start", CallOptions{Limit: 2}, 0, 2, 0, 2, true},
		{"page boundary", CallOptions{Offset: 2, Limit: 2}, 2, 2, 2, 2, true},
		{"inside a page", CallOptions{Offset: 3, Limit: 2}, 3, 2, 3, 2, true},
		{"last entries", CallOptions{Offset: 5, Limit: 3}, 5, 2, 5, 3, false},
		{"past the end", CallOptions{Offset: 9, Limit: 2}, 0, 0, 9, 2, false},
		{"page number", CallOptions{Body: map[string]any{"pageNumber": float64(1), "pageSize": float64(3)}}, 3, 3, 3, 3, true},
		{"filter with offset", CallOptions{Offset: 1, Limit: 2, Body: map[string]any{"categories": []any{"SECURITY"}}}, 1, 2, 1, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bodies = nil
			res, err := c.Call(t.Context(), systemLogEndpointID, tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			items := res.Data.([]any)
			if len(items) != tc.count || res.ReturnedCount != tc.count || res.TotalCount != total ||
				res.Offset != tc.offset || res.Limit != tc.limit || res.HasMore != tc.more {
				t.Fatalf("unexpected page: %+v", res)
			}
			for i, item := range items {
				if n := item.(map[string]any)["n"]; n != float64(tc.first+i) {
					t.Errorf("entry %d = %v, want %d", i, n, tc.first+i)
				}
			}
			for _, b := range bodies {
				if b["timestampTo"] == nil {
					t.Error("default time range is missing")
				}
				if given, ok := tc.opts.Body.(map[string]any); ok && given["categories"] != nil && b["categories"] == nil {
					t.Error("filter was not sent")
				}
			}
		})
	}

	_, err := c.Call(t.Context(), systemLogEndpointID, CallOptions{Offset: 1, Body: map[string]any{"pageNumber": float64(1)}})
	if !errors.Is(err, ErrInvalidParam) {
		t.Errorf("offset with pageNumber: err = %v, want ErrInvalidParam", err)
	}
}

func TestVoucherCodesAreRedacted(t *testing.T) {
	outer := http.NewServeMux()
	outer.HandleFunc("GET /proxy/network/integration/v1/sites/11111111-1111-4111-8111-111111111111/hotspot/vouchers", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"offset": 0, "limit": 50, "count": 1, "totalCount": 1,
			"data": []any{map[string]any{"id": "v-1", "name": "Visitors", "code": "made-up-code"}},
		})
	})
	outer.HandleFunc("GET /proxy/network/api/s/default/stat/voucher", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"data": []any{map[string]any{"_id": "v-1", "code": "made-up-code"}}})
	})
	outer.Handle("/", singleSiteMux())
	c, _, _ := newTestClient(t, outer)

	for _, id := range []string{"v1.vouchers.list", "legacy.stat.vouchers"} {
		res, err := c.Call(t.Context(), id, CallOptions{})
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if got := res.Data.([]any)[0].(map[string]any)["code"]; got != redactedValue {
			t.Errorf("%s: code = %v, want it redacted", id, got)
		}
	}
}

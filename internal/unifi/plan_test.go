package unifi

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/patrickdomnick/unifi-mcp/internal/config"
)

func newTestWriteClient(t *testing.T, allowWrites bool, handler http.Handler) (*Client, *bytes.Buffer) {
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
		AllowWrites:     allowWrites,
		UpstreamURL:     u,
		UpstreamSecrets: map[string]config.Secret{"unifi_api_key": testAPIKey},
		UpstreamCA:      certPEM(ts),
	}
	c, err := NewClient(cfg, log)
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	return c, &logBuf
}

func TestWritesDisabledByDefault(t *testing.T) {
	c, _ := newTestWriteClient(t, false, singleSiteMux())
	if c.WritesEnabled() {
		t.Fatal("expected WritesEnabled()=false")
	}
	if _, err := c.PlanWrite(t.Context(), "legacy.rest.users.update", CallOptions{
		PathParams: map[string]string{"userId": "u1"},
		Body:       map[string]any{"use_fixedip": true, "fixed_ip": "192.0.2.50"},
	}); !errors.Is(err, ErrWritesDisabled) {
		t.Errorf("PlanWrite err = %v, want ErrWritesDisabled", err)
	}
	if _, err := c.ApplyWrite(t.Context(), "abc", 0); !errors.Is(err, ErrWritesDisabled) {
		t.Errorf("ApplyWrite err = %v, want ErrWritesDisabled", err)
	}
}

func TestCallRejectsWriteEndpointsEvenWhenEnabled(t *testing.T) {
	c, _ := newTestWriteClient(t, true, singleSiteMux())
	if _, err := c.Call(t.Context(), "legacy.rest.users.update", CallOptions{
		PathParams: map[string]string{"userId": "u1"},
		Body:       map[string]any{"use_fixedip": true},
	}); !errors.Is(err, ErrWriteNotAllowed) {
		t.Errorf("Call err = %v, want ErrWriteNotAllowed", err)
	}
}

func TestPlanWriteValidation(t *testing.T) {
	c, _ := newTestWriteClient(t, true, singleSiteMux())

	// Rejects read-only endpoint
	if _, err := c.PlanWrite(t.Context(), "v1.devices.list", CallOptions{}); !errors.Is(err, ErrWriteNotAllowed) {
		t.Errorf("read-only endpoint err = %v, want ErrWriteNotAllowed", err)
	}
	// Rejects unknown endpoint
	if _, err := c.PlanWrite(t.Context(), "unknown.write", CallOptions{}); !errors.Is(err, ErrWriteNotAllowed) {
		t.Errorf("unknown endpoint err = %v, want ErrWriteNotAllowed", err)
	}
	// Rejects missing body on PUT
	if _, err := c.PlanWrite(t.Context(), "legacy.rest.users.update", CallOptions{
		PathParams: map[string]string{"userId": "u1"},
	}); !errors.Is(err, ErrInvalidParam) {
		t.Errorf("missing body err = %v, want ErrInvalidParam", err)
	}
	// Rejects body on DELETE
	if _, err := c.PlanWrite(t.Context(), "v1.dns.policies.delete", CallOptions{
		PathParams: map[string]string{"dnsPolicyId": "dns-1"},
		Body:       map[string]any{"force": true},
	}); !errors.Is(err, ErrInvalidParam) {
		t.Errorf("DELETE with body err = %v, want ErrInvalidParam", err)
	}
	// Rejects path traversal
	if _, err := c.PlanWrite(t.Context(), "legacy.rest.users.update", CallOptions{
		PathParams: map[string]string{"userId": "../admin"},
		Body:       map[string]any{"use_fixedip": true},
	}); !errors.Is(err, ErrInvalidParam) {
		t.Errorf("path traversal err = %v, want ErrInvalidParam", err)
	}
}

func TestPlanAndApplyWriteLifecycle(t *testing.T) {
	mux := singleSiteMux()
	putCalled := false
	mux.HandleFunc("PUT /proxy/network/api/s/default/rest/user/client-1", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(apiKeyHeader) != testAPIKey {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"message": "missing key"})
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"message": "bad json"})
			return
		}
		putCalled = true
		writeJSON(w, http.StatusOK, map[string]any{
			"meta": map[string]any{"rc": "ok"},
			"data": []any{
				map[string]any{
					"_id":         "client-1",
					"use_fixedip": body["use_fixedip"],
					"fixed_ip":    body["fixed_ip"],
					"x_secret":    "upstream-secret",
				},
			},
		})
	})

	c, logBuf := newTestWriteClient(t, true, mux)

	plan, err := c.PlanWrite(t.Context(), "legacy.rest.users.update", CallOptions{
		PathParams: map[string]string{"userId": "client-1"},
		Body: map[string]any{
			"use_fixedip": true,
			"fixed_ip":    "192.0.2.50",
			"network_id":  "net-1",
			"password":    "should-redact-in-preview",
		},
	})
	if err != nil {
		t.Fatalf("PlanWrite failed: %v", err)
	}
	if putCalled {
		t.Fatal("PlanWrite must not call upstream write endpoint")
	}
	if plan.Path != "/proxy/network/api/s/default/rest/user/client-1" {
		t.Errorf("resolved path = %q", plan.Path)
	}
	previewBody := plan.Body.(map[string]any)
	if previewBody["password"] != redactedValue {
		t.Errorf("sensitive field in plan preview not redacted: %+v", previewBody)
	}

	res, err := c.ApplyWrite(t.Context(), plan.PlanID, 0)
	if err != nil {
		t.Fatalf("ApplyWrite failed: %v", err)
	}
	if !putCalled {
		t.Fatal("ApplyWrite did not send PUT request")
	}
	items := res.Data.([]any)
	first := items[0].(map[string]any)
	if first["fixed_ip"] != "192.0.2.50" || first["x_secret"] != redactedValue {
		t.Errorf("unexpected ApplyWrite data: %+v", first)
	}

	// Single-use enforcement
	if _, err := c.ApplyWrite(t.Context(), plan.PlanID, 0); !errors.Is(err, ErrPlanNotFound) {
		t.Errorf("replay err = %v, want ErrPlanNotFound", err)
	}

	// Audit log recorded plan_id and never leaked API key
	if !strings.Contains(logBuf.String(), plan.PlanID) {
		t.Error("expected plan_id in audit log")
	}
	if strings.Contains(logBuf.String(), testAPIKey) {
		t.Error("API key leaked in audit log")
	}
}

func TestPlanExpiration(t *testing.T) {
	c, _ := newTestWriteClient(t, true, singleSiteMux())
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	c.plans.now = func() time.Time { return now }

	plan, err := c.PlanWrite(t.Context(), "legacy.rest.users.update", CallOptions{
		PathParams: map[string]string{"userId": "client-1"},
		Body:       map[string]any{"use_fixedip": true, "fixed_ip": "192.0.2.50"},
	})
	if err != nil {
		t.Fatalf("PlanWrite failed: %v", err)
	}

	now = now.Add(planTTL + time.Second)
	if _, err := c.ApplyWrite(t.Context(), plan.PlanID, 0); !errors.Is(err, ErrPlanExpired) {
		t.Errorf("expired err = %v, want ErrPlanExpired", err)
	}
}

package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/patrickdomnick/unifi-mcp/internal/config"
	"github.com/patrickdomnick/unifi-mcp/internal/fakeconsole"
)

const testToken = "made-up-token-for-tests-only-0123456789"

func testServer(t *testing.T, cfg *config.Config) *httptest.Server {
	t.Helper()
	cfg.Token = testToken
	handler, err := Handler(cfg, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	return ts
}

func TestRejectsBadTokens(t *testing.T) {
	ts := testServer(t, unconfigured())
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
	resp, err := http.Get(testServer(t, unconfigured()).URL + "/healthz")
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

func unconfigured() *config.Config { return &config.Config{Missing: []string{"something"}} }

// connect goes through a real MCP client, so the tests cover the whole path.
func connect(t *testing.T, cfg *config.Config) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint:             testServer(t, cfg).URL + "/mcp",
		HTTPClient:           &http.Client{Transport: withToken{}},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// call returns the tool's output as JSON text, or its error message.
func call(t *testing.T, s *mcp.ClientSession, tool string, args any) (text string, failed bool) {
	t.Helper()
	res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		return res.Content[0].(*mcp.TextContent).Text, true
	}
	b, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	return string(b), false
}

func TestToolDefinitions(t *testing.T) {
	tools, err := connect(t, unconfigured()).ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 4 {
		t.Errorf("got %d tools, want 4", len(tools.Tools))
	}
	for _, tool := range tools.Tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("tool %s is not marked read-only", tool.Name)
		}
		// Some clients drop all tools if a property's schema is just "true".
		for _, s := range []any{tool.InputSchema, tool.OutputSchema} {
			props, _ := s.(map[string]any)["properties"].(map[string]any)
			for name, p := range props {
				if _, ok := p.(map[string]any); !ok {
					t.Errorf("tool %s: schema of %s is %v, want an object", tool.Name, name, p)
				}
			}
		}
	}
}

func TestStatusTool(t *testing.T) {
	text, failed := call(t, connect(t, unconfigured()), "server_status", nil)
	var got statusOutput
	if err := json.Unmarshal([]byte(text), &got); failed || err != nil {
		t.Fatal(text, err)
	}
	if got.Version != "test" || got.Mode != "read-only" || got.UpstreamConfigured {
		t.Errorf("unexpected status: %+v", got)
	}
}

func TestConsoleTools(t *testing.T) {
	s := connect(t, fakeconsole.New(t).Config)
	site := map[string]string{"siteId": fakeconsole.SiteID}
	for name, tc := range map[string]struct {
		tool   string
		args   any
		failed bool
		want   []string
	}{
		"search":        {"search_endpoints", searchInput{Query: "client"}, false, []string{`"matches":1`, `"id":"listClients"`, `"readable":true`}},
		"search writes": {"search_endpoints", searchInput{Query: "delete"}, false, []string{`"id":"deleteWifi"`, `"readable":false`}},
		"describe":      {"describe_endpoint", describeInput{ID: "getWifi"}, false, []string{`"name":"wifiId"`, "Name people see"}},
		"read":          {"read_endpoint", readInput{ID: "listClients", Params: site}, false, []string{`"total_count":450`, `"next_offset":25`, "client-24"}},
		"read a change": {"read_endpoint", readInput{ID: "deleteWifi"}, true, []string{"refused"}},
		"unknown ID":    {"describe_endpoint", describeInput{ID: "x"}, true, []string{"no endpoint"}},
	} {
		t.Run(name, func(t *testing.T) {
			text, failed := call(t, s, tc.tool, tc.args)
			if failed != tc.failed {
				t.Errorf("failed = %v, want %v", failed, tc.failed)
			}
			for _, part := range tc.want {
				if !strings.Contains(text, part) {
					t.Errorf("%q is missing in %s", part, text)
				}
			}
		})
	}
}

func TestConsoleToolsWithoutConfiguration(t *testing.T) {
	s := connect(t, unconfigured())
	for tool, args := range map[string]any{
		"search_endpoints":  searchInput{},
		"describe_endpoint": describeInput{ID: "x"},
		"read_endpoint":     readInput{ID: "x"},
	} {
		if text, failed := call(t, s, tool, args); !failed || !strings.Contains(text, "missing: something") {
			t.Errorf("%s: got %q, want an error naming what is missing", tool, text)
		}
	}
}

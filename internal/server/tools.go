package server

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/patrickdomnick/unifi-mcp/internal/config"
	"github.com/patrickdomnick/unifi-mcp/internal/unifi"
)

type searchEndpointsInput struct {
	Query  string `json:"query,omitempty" jsonschema:"Space-separated keywords to search endpoint IDs, paths, summaries, and tags"`
	API    string `json:"api,omitempty" jsonschema:"Optional API tier filter: v1, v2, or legacy"`
	Tag    string `json:"tag,omitempty" jsonschema:"Optional exact tag filter (e.g. devices, clients, firewall, wifi, dns, logs, write)"`
	Access string `json:"access,omitempty" jsonschema:"Optional access filter: all (default), read, or write"`
}

type searchEndpointsOutput struct {
	Count     int              `json:"count"`
	Endpoints []unifi.Endpoint `json:"endpoints"`
}

type describeEndpointInput struct {
	EndpointID string `json:"endpoint_id" jsonschema:"Exact endpoint ID from unifi_search_endpoints (e.g. v1.devices.list)"`
}

type describeEndpointOutput struct {
	Endpoint unifi.Endpoint `json:"endpoint"`
	Callable bool           `json:"callable"`
	Note     string         `json:"note,omitempty"`
}

type planWriteInput struct {
	EndpointID string            `json:"endpoint_id" jsonschema:"Allowlisted write endpoint ID from unifi_search_endpoints (access=write)"`
	PathParams map[string]string `json:"path_params,omitempty" jsonschema:"Path parameter values; siteId and site are auto-resolved on single-site consoles"`
	Query      map[string]string `json:"query,omitempty" jsonschema:"Optional URL query parameters"`
	Body       map[string]any    `json:"body,omitempty" jsonschema:"JSON request body (required for POST/PUT/PATCH, omitted for DELETE)"`
}

type planWriteOutput struct {
	Plan     unifi.WritePlan `json:"plan"`
	NextStep string          `json:"next_step"`
}

type applyWriteInput struct {
	PlanID   string `json:"plan_id" jsonschema:"Single-use plan_id returned by unifi_plan_write"`
	MaxBytes int    `json:"max_bytes,omitempty" jsonschema:"Maximum serialized data size in bytes (default 65536, max 262144)"`
}

type callEndpointInput struct {
	EndpointID string            `json:"endpoint_id" jsonschema:"Exact endpoint ID from unifi_search_endpoints"`
	PathParams map[string]string `json:"path_params,omitempty" jsonschema:"Path parameter values; siteId and site are auto-resolved on single-site consoles"`
	Query      map[string]string `json:"query,omitempty" jsonschema:"Optional URL query parameters (e.g. filter)"`
	Body       map[string]any    `json:"body,omitempty" jsonschema:"Optional JSON body, allowed only on allowlisted read-only POST endpoints such as v2.system_log.query"`
	Offset     int               `json:"offset,omitempty" jsonschema:"Zero-based pagination offset (default 0)"`
	Limit      int               `json:"limit,omitempty" jsonschema:"Page size (default 50, max 200)"`
	Fields     []string          `json:"fields,omitempty" jsonschema:"Optional top-level field names to keep on each returned item or object"`
	MaxBytes   int               `json:"max_bytes,omitempty" jsonschema:"Maximum serialized data size in bytes (default 65536, max 262144)"`
}

type siteInput struct {
	Site string `json:"site,omitempty" jsonschema:"Optional site ID, internalReference, or name; auto-resolved on single-site consoles"`
}

type listDevicesInput struct {
	Site         string `json:"site,omitempty" jsonschema:"Optional site ID, internalReference, or name; auto-resolved on single-site consoles"`
	State        string `json:"state,omitempty" jsonschema:"Optional state filter (e.g. ONLINE, OFFLINE)"`
	IncludeStats bool   `json:"include_stats,omitempty" jsonschema:"If true, fetch latest CPU, memory, load, and uptime statistics for up to 25 devices"`
}

type listClientsInput struct {
	Site    string `json:"site,omitempty" jsonschema:"Optional site ID, internalReference, or name; auto-resolved on single-site consoles"`
	Search  string `json:"search,omitempty" jsonschema:"Optional case-insensitive substring match against name, hostname, IP, MAC, vendor, or network"`
	Type    string `json:"type,omitempty" jsonschema:"Optional connection type filter: all, wired, or wireless"`
	Network string `json:"network,omitempty" jsonschema:"Optional network name or WiFi SSID substring filter"`
	Offset  int    `json:"offset,omitempty" jsonschema:"Zero-based pagination offset (default 0)"`
	Limit   int    `json:"limit,omitempty" jsonschema:"Page size (default 50, max 200)"`
}

func registerUniFiTools(s *mcp.Server, cfg *config.Config, client *unifi.Client) {
	closedWorld := false
	openWorld := true
	notDestructive := false
	destructive := true
	notIdempotent := false

	readOnlyClosed := &mcp.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: &notDestructive,
		IdempotentHint:  true,
		OpenWorldHint:   &closedWorld,
	}
	readOnlyOpen := &mcp.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: &notDestructive,
		IdempotentHint:  true,
		OpenWorldHint:   &openWorld,
	}
	planOnlyOpen := &mcp.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: &notDestructive,
		IdempotentHint:  notIdempotent,
		OpenWorldHint:   &openWorld,
	}
	writeOpen := &mcp.ToolAnnotations{
		ReadOnlyHint:    false,
		DestructiveHint: &destructive,
		IdempotentHint:  notIdempotent,
		OpenWorldHint:   &openWorld,
	}

	requireClient := func() (*unifi.Client, error) {
		if client != nil {
			return client, nil
		}
		if len(cfg.Missing) > 0 {
			return nil, fmt.Errorf("UniFi upstream is not configured; missing: %s", strings.Join(cfg.Missing, ", "))
		}
		return nil, fmt.Errorf("UniFi upstream client is unavailable")
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "unifi_search_endpoints",
		Description: "Search the UniFi API endpoint catalogue by keywords, API tier (v1, v2, legacy), tag, or access (all, read, write). Official v1 endpoints are ranked first.",
		Annotations: readOnlyClosed,
	}, func(_ context.Context, _ *mcp.CallToolRequest, in searchEndpointsInput) (*mcp.CallToolResult, searchEndpointsOutput, error) {
		matches := unifi.SearchEndpointsAccess(in.Query, in.API, in.Tag, in.Access)
		if matches == nil {
			matches = []unifi.Endpoint{}
		}
		return nil, searchEndpointsOutput{
			Count:     len(matches),
			Endpoints: matches,
		}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "unifi_describe_endpoint",
		Description: "Describe a single UniFi API endpoint from the catalogue, including its path, parameters, paging behavior, risk notes, and whether it is callable.",
		Annotations: readOnlyClosed,
	}, func(_ context.Context, _ *mcp.CallToolRequest, in describeEndpointInput) (*mcp.CallToolResult, describeEndpointOutput, error) {
		if strings.TrimSpace(in.EndpointID) == "" {
			return nil, describeEndpointOutput{}, fmt.Errorf("endpoint_id is required")
		}
		ep, ok := unifi.LookupEndpoint(in.EndpointID)
		if !ok {
			return nil, describeEndpointOutput{}, fmt.Errorf("unknown endpoint_id %q; call unifi_search_endpoints first", in.EndpointID)
		}
		callable := !ep.Write || cfg.AllowWrites
		var note string
		if ep.Write && !cfg.AllowWrites {
			note = "Write endpoint is disabled because ALLOW_WRITES is false."
		}
		return nil, describeEndpointOutput{
			Endpoint: ep,
			Callable: callable,
			Note:     note,
		}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "unifi_call",
		Description: "Call a read-only UniFi API endpoint from the catalogue with automatic site resolution, secret scrubbing, pagination, field filtering, and size limits.",
		Annotations: readOnlyOpen,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in callEndpointInput) (*mcp.CallToolResult, unifi.CallResult, error) {
		c, err := requireClient()
		if err != nil {
			return nil, unifi.CallResult{}, err
		}
		var body any
		if in.Body != nil {
			body = in.Body
		}
		res, err := c.Call(ctx, in.EndpointID, unifi.CallOptions{
			PathParams: in.PathParams,
			Query:      in.Query,
			Body:       body,
			Offset:     in.Offset,
			Limit:      in.Limit,
			Fields:     in.Fields,
			MaxBytes:   in.MaxBytes,
		})
		if err != nil {
			return nil, unifi.CallResult{}, err
		}
		return nil, res, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "unifi_overview",
		Description: "Get a high-level overview of the UniFi console: application/console version, subsystem health, and device/client counts.",
		Annotations: readOnlyOpen,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in siteInput) (*mcp.CallToolResult, *unifi.OverviewResult, error) {
		c, err := requireClient()
		if err != nil {
			return nil, nil, err
		}
		res, err := c.Overview(ctx, in.Site)
		if err != nil {
			return nil, nil, err
		}
		return nil, res, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "unifi_list_devices",
		Description: "List adopted UniFi devices (APs, switches, gateways) for a site, with optional state filter and latest CPU/memory/uptime stats.",
		Annotations: readOnlyOpen,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listDevicesInput) (*mcp.CallToolResult, *unifi.DevicesResult, error) {
		c, err := requireClient()
		if err != nil {
			return nil, nil, err
		}
		res, err := c.ListDevices(ctx, unifi.DevicesOptions{
			Site:         in.Site,
			State:        in.State,
			IncludeStats: in.IncludeStats,
		})
		if err != nil {
			return nil, nil, err
		}
		return nil, res, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "unifi_list_clients",
		Description: "List active connected clients on a UniFi site with optional search, wired/wireless filter, network/SSID filter, and pagination.",
		Annotations: readOnlyOpen,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listClientsInput) (*mcp.CallToolResult, *unifi.ClientsResult, error) {
		c, err := requireClient()
		if err != nil {
			return nil, nil, err
		}
		res, err := c.ListClients(ctx, unifi.ClientsOptions{
			Site:    in.Site,
			Search:  in.Search,
			Type:    in.Type,
			Network: in.Network,
			Offset:  in.Offset,
			Limit:   in.Limit,
		})
		if err != nil {
			return nil, nil, err
		}
		return nil, res, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "unifi_network_summary",
		Description: "Summarize LANs/VLANs, WiFi broadcasts (secrets redacted), WAN interfaces, and DNS policies for a UniFi site.",
		Annotations: readOnlyOpen,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in siteInput) (*mcp.CallToolResult, *unifi.NetworkSummaryResult, error) {
		c, err := requireClient()
		if err != nil {
			return nil, nil, err
		}
		res, err := c.NetworkSummary(ctx, in.Site)
		if err != nil {
			return nil, nil, err
		}
		return nil, res, nil
	})

	if cfg.AllowWrites {
		mcp.AddTool(s, &mcp.Tool{
			Name:        "unifi_plan_write",
			Description: "Stage an allowlisted UniFi write operation without executing it. Returns a single-use plan_id, resolved path, body preview, and risk note for user approval before calling unifi_apply_write.",
			Annotations: planOnlyOpen,
		}, func(ctx context.Context, _ *mcp.CallToolRequest, in planWriteInput) (*mcp.CallToolResult, planWriteOutput, error) {
			c, err := requireClient()
			if err != nil {
				return nil, planWriteOutput{}, err
			}
			var body any
			if in.Body != nil {
				body = in.Body
			}
			plan, err := c.PlanWrite(ctx, in.EndpointID, unifi.CallOptions{
				PathParams: in.PathParams,
				Query:      in.Query,
				Body:       body,
			})
			if err != nil {
				return nil, planWriteOutput{}, err
			}
			return nil, planWriteOutput{
				Plan:     plan,
				NextStep: "Show the plan summary, resolved path, body, and any risk_note to the user and obtain explicit approval before calling unifi_apply_write with this plan_id.",
			}, nil
		})

		mcp.AddTool(s, &mcp.Tool{
			Name:        "unifi_apply_write",
			Description: "Execute a previously staged write plan by plan_id after explicit user approval. Plans expire after 5 minutes and are single-use.",
			Annotations: writeOpen,
		}, func(ctx context.Context, _ *mcp.CallToolRequest, in applyWriteInput) (*mcp.CallToolResult, unifi.ApplyResult, error) {
			c, err := requireClient()
			if err != nil {
				return nil, unifi.ApplyResult{}, err
			}
			res, err := c.ApplyWrite(ctx, in.PlanID, in.MaxBytes)
			if err != nil {
				return nil, unifi.ApplyResult{}, err
			}
			return nil, res, nil
		})
	}
}

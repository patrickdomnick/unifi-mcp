// Package unifi implements a UniFi Network API client, endpoint catalogue,
// response sanitizer, paging helpers, and opt-in two-step write planning.
package unifi

import (
	"net/http"
	"slices"
	"strings"
)

// APITier identifies which UniFi API family an endpoint belongs to.
type APITier string

const (
	// APIV1 is the official local Integration API (/proxy/network/integration/v1/...).
	APIV1 APITier = "v1"
	// APIV2 is the internal v2 API (/proxy/network/v2/api/site/{site}/...).
	APIV2 APITier = "v2"
	// APILegacy is the older internal v1 API (/proxy/network/api/...).
	APILegacy APITier = "legacy"
)

// Param describes a path, query, or body parameter for an endpoint.
type Param struct {
	Name         string `json:"name"`
	In           string `json:"in"` // "path", "query", or "body"
	Required     bool   `json:"required"`
	AutoResolved bool   `json:"auto_resolved,omitempty"`
	Description  string `json:"description"`
}

// Endpoint describes a known UniFi Network API endpoint (read-only or opt-in write).
type Endpoint struct {
	ID                   string   `json:"id"`
	API                  APITier  `json:"api"`
	Method               string   `json:"method"`
	ReadOnlyPost         bool     `json:"read_only_post,omitempty"`
	Write                bool     `json:"write,omitempty"`
	Destructive          bool     `json:"destructive,omitempty"`
	RiskNote             string   `json:"risk_note,omitempty"`
	Path                 string   `json:"path"`
	Summary              string   `json:"summary"`
	Tags                 []string `json:"tags"`
	PathParams           []Param  `json:"path_params,omitempty"`
	QueryParams          []Param  `json:"query_params,omitempty"`
	BodyHint             string   `json:"body_hint,omitempty"`
	NativePaging         bool     `json:"native_paging,omitempty"`
	PreferredAlternative string   `json:"preferred_alternative,omitempty"`
	Notes                string   `json:"notes,omitempty"`
}

func cloneEndpoint(ep Endpoint) Endpoint {
	ep.Tags = slices.Clone(ep.Tags)
	ep.PathParams = slices.Clone(ep.PathParams)
	ep.QueryParams = slices.Clone(ep.QueryParams)
	return ep
}

var (
	paramSiteID = Param{
		Name:         "siteId",
		In:           "path",
		Required:     true,
		AutoResolved: true,
		Description:  "Site UUID from v1.sites.list; auto-resolved if the console has one site.",
	}
	paramSiteRef = Param{
		Name:         "site",
		In:           "path",
		Required:     true,
		AutoResolved: true,
		Description:  "Site internal reference (e.g. default); auto-resolved if the console has one site.",
	}
	v1PagingParams = []Param{
		{Name: "offset", In: "query", Description: "Zero-based item offset for pagination."},
		{Name: "limit", In: "query", Description: "Maximum number of items per page (server/client capped)."},
	}
	v1FilterAndPagingParams = []Param{
		{Name: "offset", In: "query", Description: "Zero-based item offset for pagination."},
		{Name: "limit", In: "query", Description: "Maximum number of items per page (server/client capped)."},
		{Name: "filter", In: "query", Description: "Optional UniFi Integration v1 filter expression."},
	}
)

var endpoints = []Endpoint{
	// Official Integration v1 (/proxy/network/integration/v1/...)
	{
		ID:      "v1.info",
		API:     APIV1,
		Method:  http.MethodGet,
		Path:    "/proxy/network/integration/v1/info",
		Summary: "Get UniFi Network application version and integration info.",
		Tags:    []string{"system", "info", "version"},
	},
	{
		ID:           "v1.sites.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/sites",
		Summary:      "List sites managed by this UniFi console (includes siteId and internalReference).",
		Tags:         []string{"sites", "system"},
		QueryParams:  v1PagingParams,
		NativePaging: true,
	},
	{
		ID:           "v1.devices.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/sites/{siteId}/devices",
		Summary:      "List adopted UniFi devices (APs, switches, gateways) for a site.",
		Tags:         []string{"devices", "inventory", "hardware"},
		PathParams:   []Param{paramSiteID},
		QueryParams:  v1FilterAndPagingParams,
		NativePaging: true,
	},
	{
		ID:      "v1.devices.get",
		API:     APIV1,
		Method:  http.MethodGet,
		Path:    "/proxy/network/integration/v1/sites/{siteId}/devices/{deviceId}",
		Summary: "Get detailed information for a single adopted UniFi device.",
		Tags:    []string{"devices", "inventory", "hardware"},
		PathParams: []Param{
			paramSiteID,
			{Name: "deviceId", In: "path", Required: true, Description: "Device UUID from v1.devices.list."},
		},
	},
	{
		ID:      "v1.devices.stats",
		API:     APIV1,
		Method:  http.MethodGet,
		Path:    "/proxy/network/integration/v1/sites/{siteId}/devices/{deviceId}/statistics/latest",
		Summary: "Get latest CPU, memory, uptime, load, and uplink statistics for a device.",
		Tags:    []string{"devices", "statistics", "metrics", "health"},
		PathParams: []Param{
			paramSiteID,
			{Name: "deviceId", In: "path", Required: true, Description: "Device UUID from v1.devices.list."},
		},
	},
	{
		ID:           "v1.pending_devices.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/pending-devices",
		Summary:      "List devices awaiting adoption.",
		Tags:         []string{"devices", "adoption"},
		QueryParams:  v1PagingParams,
		NativePaging: true,
	},
	{
		ID:           "v1.clients.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/sites/{siteId}/clients",
		Summary:      "List connected wired and wireless clients for a site.",
		Tags:         []string{"clients", "stations"},
		PathParams:   []Param{paramSiteID},
		QueryParams:  v1FilterAndPagingParams,
		NativePaging: true,
	},
	{
		ID:      "v1.clients.get",
		API:     APIV1,
		Method:  http.MethodGet,
		Path:    "/proxy/network/integration/v1/sites/{siteId}/clients/{clientId}",
		Summary: "Get details for a single connected client.",
		Tags:    []string{"clients", "stations"},
		PathParams: []Param{
			paramSiteID,
			{Name: "clientId", In: "path", Required: true, Description: "Client UUID from v1.clients.list."},
		},
	},
	{
		ID:           "v1.networks.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/sites/{siteId}/networks",
		Summary:      "List configured LAN/VLAN networks for a site.",
		Tags:         []string{"networks", "vlan", "lan"},
		PathParams:   []Param{paramSiteID},
		QueryParams:  v1FilterAndPagingParams,
		NativePaging: true,
	},
	{
		ID:      "v1.networks.get",
		API:     APIV1,
		Method:  http.MethodGet,
		Path:    "/proxy/network/integration/v1/sites/{siteId}/networks/{networkId}",
		Summary: "Get full configuration for a single network/VLAN.",
		Tags:    []string{"networks", "vlan", "lan"},
		PathParams: []Param{
			paramSiteID,
			{Name: "networkId", In: "path", Required: true, Description: "Network UUID from v1.networks.list."},
		},
	},
	{
		ID:           "v1.wifi.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/sites/{siteId}/wifi/broadcasts",
		Summary:      "List WiFi broadcasts (SSIDs) for a site.",
		Tags:         []string{"wifi", "wlan", "ssid"},
		PathParams:   []Param{paramSiteID},
		QueryParams:  v1FilterAndPagingParams,
		NativePaging: true,
	},
	{
		ID:      "v1.wifi.get",
		API:     APIV1,
		Method:  http.MethodGet,
		Path:    "/proxy/network/integration/v1/sites/{siteId}/wifi/broadcasts/{wifiBroadcastId}",
		Summary: "Get full configuration for a single WiFi broadcast (SSID).",
		Tags:    []string{"wifi", "wlan", "ssid"},
		PathParams: []Param{
			paramSiteID,
			{Name: "wifiBroadcastId", In: "path", Required: true, Description: "WiFi broadcast UUID from v1.wifi.list."},
		},
	},
	{
		ID:           "v1.firewall.zones.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/sites/{siteId}/firewall/zones",
		Summary:      "List zone-based firewall zones for a site.",
		Tags:         []string{"firewall", "security", "zones"},
		PathParams:   []Param{paramSiteID},
		QueryParams:  v1FilterAndPagingParams,
		NativePaging: true,
	},
	{
		ID:      "v1.firewall.zones.get",
		API:     APIV1,
		Method:  http.MethodGet,
		Path:    "/proxy/network/integration/v1/sites/{siteId}/firewall/zones/{firewallZoneId}",
		Summary: "Get details for a single firewall zone.",
		Tags:    []string{"firewall", "security", "zones"},
		PathParams: []Param{
			paramSiteID,
			{Name: "firewallZoneId", In: "path", Required: true, Description: "Firewall zone UUID from v1.firewall.zones.list."},
		},
	},
	{
		ID:           "v1.firewall.policies.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/sites/{siteId}/firewall/policies",
		Summary:      "List zone-based firewall policies for a site.",
		Tags:         []string{"firewall", "security", "policies"},
		PathParams:   []Param{paramSiteID},
		QueryParams:  v1FilterAndPagingParams,
		NativePaging: true,
	},
	{
		ID:      "v1.firewall.policies.get",
		API:     APIV1,
		Method:  http.MethodGet,
		Path:    "/proxy/network/integration/v1/sites/{siteId}/firewall/policies/{firewallPolicyId}",
		Summary: "Get details for a single firewall policy.",
		Tags:    []string{"firewall", "security", "policies"},
		PathParams: []Param{
			paramSiteID,
			{Name: "firewallPolicyId", In: "path", Required: true, Description: "Firewall policy UUID from v1.firewall.policies.list."},
		},
	},
	{
		ID:         "v1.firewall.policies.ordering",
		API:        APIV1,
		Method:     http.MethodGet,
		Path:       "/proxy/network/integration/v1/sites/{siteId}/firewall/policies/ordering",
		Summary:    "Get evaluation ordering of firewall policies between two firewall zones.",
		Tags:       []string{"firewall", "security", "policies"},
		PathParams: []Param{paramSiteID},
		QueryParams: []Param{
			{Name: "sourceFirewallZoneId", In: "query", Required: true, Description: "Source firewall zone UUID."},
			{Name: "destinationFirewallZoneId", In: "query", Required: true, Description: "Destination firewall zone UUID."},
		},
	},
	{
		ID:           "v1.acl.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/sites/{siteId}/acl-rules",
		Summary:      "List layer-2/layer-3 ACL rules for a site.",
		Tags:         []string{"acl", "security"},
		PathParams:   []Param{paramSiteID},
		QueryParams:  v1FilterAndPagingParams,
		NativePaging: true,
	},
	{
		ID:      "v1.acl.get",
		API:     APIV1,
		Method:  http.MethodGet,
		Path:    "/proxy/network/integration/v1/sites/{siteId}/acl-rules/{aclRuleId}",
		Summary: "Get details for a single ACL rule.",
		Tags:    []string{"acl", "security"},
		PathParams: []Param{
			paramSiteID,
			{Name: "aclRuleId", In: "path", Required: true, Description: "ACL rule UUID from v1.acl.list."},
		},
	},
	{
		ID:         "v1.acl.ordering",
		API:        APIV1,
		Method:     http.MethodGet,
		Path:       "/proxy/network/integration/v1/sites/{siteId}/acl-rules/ordering",
		Summary:    "Get evaluation ordering of ACL rules.",
		Tags:       []string{"acl", "security"},
		PathParams: []Param{paramSiteID},
	},
	{
		ID:           "v1.dns.policies.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/sites/{siteId}/dns/policies",
		Summary:      "List local DNS policies/records for a site.",
		Tags:         []string{"dns", "networks"},
		PathParams:   []Param{paramSiteID},
		QueryParams:  v1FilterAndPagingParams,
		NativePaging: true,
	},
	{
		ID:      "v1.dns.policies.get",
		API:     APIV1,
		Method:  http.MethodGet,
		Path:    "/proxy/network/integration/v1/sites/{siteId}/dns/policies/{dnsPolicyId}",
		Summary: "Get details for a single DNS policy/record.",
		Tags:    []string{"dns", "networks"},
		PathParams: []Param{
			paramSiteID,
			{Name: "dnsPolicyId", In: "path", Required: true, Description: "DNS policy UUID from v1.dns.policies.list."},
		},
	},
	{
		ID:           "v1.traffic_lists.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/sites/{siteId}/traffic-matching-lists",
		Summary:      "List traffic matching lists (IP/port groups) for a site.",
		Tags:         []string{"firewall", "traffic", "security"},
		PathParams:   []Param{paramSiteID},
		QueryParams:  v1FilterAndPagingParams,
		NativePaging: true,
	},
	{
		ID:      "v1.traffic_lists.get",
		API:     APIV1,
		Method:  http.MethodGet,
		Path:    "/proxy/network/integration/v1/sites/{siteId}/traffic-matching-lists/{trafficMatchingListId}",
		Summary: "Get details for a single traffic matching list.",
		Tags:    []string{"firewall", "traffic", "security"},
		PathParams: []Param{
			paramSiteID,
			{Name: "trafficMatchingListId", In: "path", Required: true, Description: "Traffic matching list UUID from v1.traffic_lists.list."},
		},
	},
	{
		ID:           "v1.wans.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/sites/{siteId}/wans",
		Summary:      "List WAN interfaces configured on a site.",
		Tags:         []string{"wan", "internet", "networks"},
		PathParams:   []Param{paramSiteID},
		QueryParams:  v1PagingParams,
		NativePaging: true,
	},
	{
		ID:           "v1.vpn.servers.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/sites/{siteId}/vpn/servers",
		Summary:      "List VPN servers configured on a site.",
		Tags:         []string{"vpn", "security"},
		PathParams:   []Param{paramSiteID},
		QueryParams:  v1PagingParams,
		NativePaging: true,
	},
	{
		ID:           "v1.vpn.tunnels.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/sites/{siteId}/vpn/site-to-site-tunnels",
		Summary:      "List site-to-site VPN tunnels configured on a site.",
		Tags:         []string{"vpn", "security"},
		PathParams:   []Param{paramSiteID},
		QueryParams:  v1PagingParams,
		NativePaging: true,
	},
	{
		ID:           "v1.radius.profiles.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/sites/{siteId}/radius/profiles",
		Summary:      "List RADIUS profiles configured on a site.",
		Tags:         []string{"radius", "security", "wifi"},
		PathParams:   []Param{paramSiteID},
		QueryParams:  v1PagingParams,
		NativePaging: true,
	},
	{
		ID:           "v1.device_tags.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/sites/{siteId}/device-tags",
		Summary:      "List device tags defined for a site.",
		Tags:         []string{"devices", "tags"},
		PathParams:   []Param{paramSiteID},
		QueryParams:  v1PagingParams,
		NativePaging: true,
	},
	{
		ID:           "v1.vouchers.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/sites/{siteId}/hotspot/vouchers",
		Summary:      "List hotspot vouchers for a site.",
		Tags:         []string{"hotspot", "vouchers", "guests"},
		PathParams:   []Param{paramSiteID},
		QueryParams:  v1PagingParams,
		NativePaging: true,
	},
	{
		ID:           "v1.dpi.categories.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/dpi/categories",
		Summary:      "List Deep Packet Inspection (DPI) traffic categories.",
		Tags:         []string{"dpi", "traffic", "reference"},
		QueryParams:  v1PagingParams,
		NativePaging: true,
	},
	{
		ID:           "v1.dpi.applications.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/dpi/applications",
		Summary:      "List Deep Packet Inspection (DPI) applications.",
		Tags:         []string{"dpi", "traffic", "reference"},
		QueryParams:  v1PagingParams,
		NativePaging: true,
	},
	{
		ID:           "v1.countries.list",
		API:          APIV1,
		Method:       http.MethodGet,
		Path:         "/proxy/network/integration/v1/countries",
		Summary:      "List ISO country codes recognized by UniFi.",
		Tags:         []string{"reference", "geo"},
		QueryParams:  v1PagingParams,
		NativePaging: true,
	},

	// Internal v2 (/proxy/network/v2/api/site/{site}/...)
	{
		ID:         "v2.clients.active",
		API:        APIV2,
		Method:     http.MethodGet,
		Path:       "/proxy/network/v2/api/site/{site}/clients/active",
		Summary:    "List active clients with rich signal, throughput, VLAN, and fingerprint fields.",
		Tags:       []string{"clients", "stations", "wifi"},
		PathParams: []Param{paramSiteRef},
		Notes:      "Returns richer client details (signal, RSSI, network_name, essid, rx/tx rates) than v1.clients.list.",
	},
	{
		ID:         "v2.clients.history",
		API:        APIV2,
		Method:     http.MethodGet,
		Path:       "/proxy/network/v2/api/site/{site}/clients/history",
		Summary:    "List offline/historical clients seen by the site.",
		Tags:       []string{"clients", "history"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:         "v2.devices",
		API:        APIV2,
		Method:     http.MethodGet,
		Path:       "/proxy/network/v2/api/site/{site}/device",
		Summary:    "List devices grouped by product family including port tables and parent/uplink info.",
		Tags:       []string{"devices", "ports", "hardware"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:         "v2.topology",
		API:        APIV2,
		Method:     http.MethodGet,
		Path:       "/proxy/network/v2/api/site/{site}/topology",
		Summary:    "Get the network topology graph (vertices and wired/wireless uplink edges).",
		Tags:       []string{"topology", "devices", "clients"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:                   "v2.firewall.policies",
		API:                  APIV2,
		Method:               http.MethodGet,
		Path:                 "/proxy/network/v2/api/site/{site}/firewall-policies",
		Summary:              "List internal v2 firewall policies including predefined rules.",
		Tags:                 []string{"firewall", "security", "policies"},
		PathParams:           []Param{paramSiteRef},
		PreferredAlternative: "v1.firewall.policies.list",
	},
	{
		ID:                   "v2.firewall.zones",
		API:                  APIV2,
		Method:               http.MethodGet,
		Path:                 "/proxy/network/v2/api/site/{site}/firewall/zone",
		Summary:              "List internal v2 firewall zones.",
		Tags:                 []string{"firewall", "security", "zones"},
		PathParams:           []Param{paramSiteRef},
		PreferredAlternative: "v1.firewall.zones.list",
	},
	{
		ID:         "v2.traffic.rules",
		API:        APIV2,
		Method:     http.MethodGet,
		Path:       "/proxy/network/v2/api/site/{site}/trafficrules",
		Summary:    "List traffic management rules.",
		Tags:       []string{"traffic", "firewall", "security"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:         "v2.traffic.routes",
		API:        APIV2,
		Method:     http.MethodGet,
		Path:       "/proxy/network/v2/api/site/{site}/trafficroutes",
		Summary:    "List policy-based traffic routes.",
		Tags:       []string{"traffic", "routing"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:                   "v2.dns.static",
		API:                  APIV2,
		Method:               http.MethodGet,
		Path:                 "/proxy/network/v2/api/site/{site}/static-dns",
		Summary:              "List static DNS entries (internal v2 format).",
		Tags:                 []string{"dns", "networks"},
		PathParams:           []Param{paramSiteRef},
		PreferredAlternative: "v1.dns.policies.list",
	},
	{
		ID:                   "v2.lan.enriched",
		API:                  APIV2,
		Method:               http.MethodGet,
		Path:                 "/proxy/network/v2/api/site/{site}/lan/enriched-configuration",
		Summary:              "Get enriched LAN/VLAN configuration and statistics.",
		Tags:                 []string{"networks", "lan", "vlan", "dhcp"},
		PathParams:           []Param{paramSiteRef},
		PreferredAlternative: "v1.networks.list",
	},
	{
		ID:                   "v2.wlan.enriched",
		API:                  APIV2,
		Method:               http.MethodGet,
		Path:                 "/proxy/network/v2/api/site/{site}/wlan/enriched-configuration",
		Summary:              "Get enriched WLAN/SSID configuration and statistics.",
		Tags:                 []string{"wifi", "wlan", "ssid"},
		PathParams:           []Param{paramSiteRef},
		PreferredAlternative: "v1.wifi.list",
	},
	{
		ID:                   "v2.wan.enriched",
		API:                  APIV2,
		Method:               http.MethodGet,
		Path:                 "/proxy/network/v2/api/site/{site}/wan/enriched-configuration",
		Summary:              "Get enriched WAN configuration, gateway IPs, and uptime statistics.",
		Tags:                 []string{"wan", "internet", "statistics"},
		PathParams:           []Param{paramSiteRef},
		PreferredAlternative: "v1.wans.list",
	},
	{
		ID:         "v2.network.global_config",
		API:        APIV2,
		Method:     http.MethodGet,
		Path:       "/proxy/network/v2/api/site/{site}/global/config/network",
		Summary:    "Get global network settings (mDNS, IGMP snooping, IPv6 PD, security posture).",
		Tags:       []string{"networks", "settings", "mdns"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:           "v2.system_log.query",
		API:          APIV2,
		Method:       http.MethodPost,
		ReadOnlyPost: true,
		Path:         "/proxy/network/v2/api/site/{site}/system-log/all",
		Summary:      "Query system logs (events, alerts, admin actions, client/device logs) via read-only POST.",
		Tags:         []string{"logs", "events", "alerts", "audit"},
		PathParams:   []Param{paramSiteRef},
		BodyHint:     `{"pageNumber": 0, "pageSize": 25, "timestampFrom": 0, "timestampTo": 9999999999999}`,
		NativePaging: true,
		Notes:        "Requires a JSON body; defaults to pageNumber=0, pageSize=25, full timestamp range if body is omitted.",
	},

	// Legacy Internal v1 (/proxy/network/api/...)
	{
		ID:                   "legacy.sites.list",
		API:                  APILegacy,
		Method:               http.MethodGet,
		Path:                 "/proxy/network/api/self/sites",
		Summary:              "List sites in legacy format including device counts and roles.",
		Tags:                 []string{"sites", "system"},
		PreferredAlternative: "v1.sites.list",
	},
	{
		ID:         "legacy.stat.health",
		API:        APILegacy,
		Method:     http.MethodGet,
		Path:       "/proxy/network/api/s/{site}/stat/health",
		Summary:    "Get per-subsystem health status (wlan, wan, www, lan, vpn) and throughput.",
		Tags:       []string{"health", "system", "wan", "wifi"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:         "legacy.stat.sysinfo",
		API:        APILegacy,
		Method:     http.MethodGet,
		Path:       "/proxy/network/api/s/{site}/stat/sysinfo",
		Summary:    "Get controller version, uptime, hostname, update status, and retention settings.",
		Tags:       []string{"system", "info", "version"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:                   "legacy.stat.devices",
		API:                  APILegacy,
		Method:               http.MethodGet,
		Path:                 "/proxy/network/api/s/{site}/stat/device",
		Summary:              "Get full legacy device stats including port tables, radios, and temperatures.",
		Tags:                 []string{"devices", "statistics", "ports"},
		PathParams:           []Param{paramSiteRef},
		PreferredAlternative: "v1.devices.list",
	},
	{
		ID:                   "legacy.stat.devices_basic",
		API:                  APILegacy,
		Method:               http.MethodGet,
		Path:                 "/proxy/network/api/s/{site}/stat/device-basic",
		Summary:              "Get compact legacy device list (MAC, model, state, type).",
		Tags:                 []string{"devices"},
		PathParams:           []Param{paramSiteRef},
		PreferredAlternative: "v1.devices.list",
	},
	{
		ID:                   "legacy.stat.clients",
		API:                  APILegacy,
		Method:               http.MethodGet,
		Path:                 "/proxy/network/api/s/{site}/stat/sta",
		Summary:              "List active clients in legacy stat/sta format.",
		Tags:                 []string{"clients", "stations"},
		PathParams:           []Param{paramSiteRef},
		PreferredAlternative: "v1.clients.list",
	},
	{
		ID:         "legacy.stat.routing",
		API:        APILegacy,
		Method:     http.MethodGet,
		Path:       "/proxy/network/api/s/{site}/stat/routing",
		Summary:    "Get active kernel/gateway routing table.",
		Tags:       []string{"routing", "networks"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:         "legacy.stat.dpi",
		API:        APILegacy,
		Method:     http.MethodGet,
		Path:       "/proxy/network/api/s/{site}/stat/dpi",
		Summary:    "Get site Deep Packet Inspection (DPI) traffic counters.",
		Tags:       []string{"dpi", "traffic", "statistics"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:         "legacy.stat.spectrum_scan",
		API:        APILegacy,
		Method:     http.MethodGet,
		Path:       "/proxy/network/api/s/{site}/stat/spectrum-scan",
		Summary:    "Get RF spectrum scan results from access points.",
		Tags:       []string{"wifi", "rf", "spectrum"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:         "legacy.stat.channels",
		API:        APILegacy,
		Method:     http.MethodGet,
		Path:       "/proxy/network/api/s/{site}/stat/current-channel",
		Summary:    "Get allowed WiFi channels for the site's regulatory domain.",
		Tags:       []string{"wifi", "rf", "channels"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:         "legacy.stat.guests",
		API:        APILegacy,
		Method:     http.MethodGet,
		Path:       "/proxy/network/api/s/{site}/stat/guest",
		Summary:    "List active hotspot guest authorizations.",
		Tags:       []string{"guests", "hotspot", "clients"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:                   "legacy.stat.vouchers",
		API:                  APILegacy,
		Method:               http.MethodGet,
		Path:                 "/proxy/network/api/s/{site}/stat/voucher",
		Summary:              "List hotspot vouchers in legacy format.",
		Tags:                 []string{"hotspot", "vouchers", "guests"},
		PathParams:           []Param{paramSiteRef},
		PreferredAlternative: "v1.vouchers.list",
	},
	{
		ID:         "legacy.rest.portforward",
		API:        APILegacy,
		Method:     http.MethodGet,
		Path:       "/proxy/network/api/s/{site}/rest/portforward",
		Summary:    "List port forwarding rules.",
		Tags:       []string{"firewall", "nat", "portforward"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:                   "legacy.rest.networkconf",
		API:                  APILegacy,
		Method:               http.MethodGet,
		Path:                 "/proxy/network/api/s/{site}/rest/networkconf",
		Summary:              "List legacy network and DHCP server configurations.",
		Tags:                 []string{"networks", "dhcp", "vlan"},
		PathParams:           []Param{paramSiteRef},
		PreferredAlternative: "v1.networks.list",
	},
	{
		ID:                   "legacy.rest.wlanconf",
		API:                  APILegacy,
		Method:               http.MethodGet,
		Path:                 "/proxy/network/api/s/{site}/rest/wlanconf",
		Summary:              "List legacy WLAN/SSID configurations (passphrases redacted).",
		Tags:                 []string{"wifi", "wlan", "ssid"},
		PathParams:           []Param{paramSiteRef},
		PreferredAlternative: "v1.wifi.list",
	},
	{
		ID:         "legacy.rest.portconf",
		API:        APILegacy,
		Method:     http.MethodGet,
		Path:       "/proxy/network/api/s/{site}/rest/portconf",
		Summary:    "List switch port profiles.",
		Tags:       []string{"switches", "ports", "profiles"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:                   "legacy.rest.firewallrule",
		API:                  APILegacy,
		Method:               http.MethodGet,
		Path:                 "/proxy/network/api/s/{site}/rest/firewallrule",
		Summary:              "List legacy firewall rules.",
		Tags:                 []string{"firewall", "security"},
		PathParams:           []Param{paramSiteRef},
		PreferredAlternative: "v1.firewall.policies.list",
	},
	{
		ID:         "legacy.rest.firewallgroup",
		API:        APILegacy,
		Method:     http.MethodGet,
		Path:       "/proxy/network/api/s/{site}/rest/firewallgroup",
		Summary:    "List legacy firewall address and port groups.",
		Tags:       []string{"firewall", "security", "groups"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:         "legacy.rest.routing",
		API:        APILegacy,
		Method:     http.MethodGet,
		Path:       "/proxy/network/api/s/{site}/rest/routing",
		Summary:    "List configured static routes.",
		Tags:       []string{"routing", "networks"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:         "legacy.rest.users",
		API:        APILegacy,
		Method:     http.MethodGet,
		Path:       "/proxy/network/api/s/{site}/rest/user",
		Summary:    "List known client records (fixed IPs, local DNS records, fingerprints).",
		Tags:       []string{"clients", "dhcp", "dns"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:         "legacy.rest.usergroup",
		API:        APILegacy,
		Method:     http.MethodGet,
		Path:       "/proxy/network/api/s/{site}/rest/usergroup",
		Summary:    "List client bandwidth/QoS user groups.",
		Tags:       []string{"clients", "qos", "bandwidth"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:         "legacy.rest.setting",
		API:        APILegacy,
		Method:     http.MethodGet,
		Path:       "/proxy/network/api/s/{site}/rest/setting",
		Summary:    "List controller/site setting sections (country, ntp, mgmt, ips, etc.; secrets redacted).",
		Tags:       []string{"settings", "system"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:         "legacy.rest.dynamicdns",
		API:        APILegacy,
		Method:     http.MethodGet,
		Path:       "/proxy/network/api/s/{site}/rest/dynamicdns",
		Summary:    "List Dynamic DNS configurations (credentials redacted).",
		Tags:       []string{"dns", "ddns", "wan"},
		PathParams: []Param{paramSiteRef},
	},
	{
		ID:                   "legacy.rest.radiusprofile",
		API:                  APILegacy,
		Method:               http.MethodGet,
		Path:                 "/proxy/network/api/s/{site}/rest/radiusprofile",
		Summary:              "List legacy RADIUS profiles (shared secrets redacted).",
		Tags:                 []string{"radius", "security"},
		PathParams:           []Param{paramSiteRef},
		PreferredAlternative: "v1.radius.profiles.list",
	},
	{
		ID:         "legacy.rest.dhcpoption",
		API:        APILegacy,
		Method:     http.MethodGet,
		Path:       "/proxy/network/api/s/{site}/rest/dhcpoption",
		Summary:    "List custom DHCP options.",
		Tags:       []string{"dhcp", "networks"},
		PathParams: []Param{paramSiteRef},
	},

	// Curated write endpoints (opt-in via ALLOW_WRITES=true; only via unifi_plan_write -> unifi_apply_write)
	{
		ID:         "legacy.rest.users.update",
		API:        APILegacy,
		Method:     http.MethodPut,
		Write:      true,
		Path:       "/proxy/network/api/s/{site}/rest/user/{userId}",
		Summary:    "Update a client record (Fixed IP reservation via use_fixedip/fixed_ip/network_id, name, note, or local DNS record).",
		Tags:       []string{"clients", "dhcp", "dns", "fixedip", "write"},
		PathParams: []Param{paramSiteRef, {Name: "userId", In: "path", Required: true, Description: "Client record _id from legacy.rest.users."}},
		BodyHint:   `{"use_fixedip": true, "fixed_ip": "192.0.2.50", "network_id": "<legacy-network-_id>"}`,
		RiskNote:   "Assigning a conflicting or wrong-subnet fixed IP can disrupt DHCP renewal for this client until corrected.",
	},
	{
		ID:         "legacy.rest.users.create",
		API:        APILegacy,
		Method:     http.MethodPost,
		Write:      true,
		Path:       "/proxy/network/api/s/{site}/rest/user",
		Summary:    "Pre-register a client record (MAC address, optional Fixed IP reservation, name, or note).",
		Tags:       []string{"clients", "dhcp", "fixedip", "write"},
		PathParams: []Param{paramSiteRef},
		BodyHint:   `{"mac": "00:00:5e:00:53:10", "name": "Laptop", "use_fixedip": true, "fixed_ip": "192.0.2.50", "network_id": "<legacy-network-_id>"}`,
		RiskNote:   "Pre-allocates a static DHCP lease for the given MAC address.",
	},
	{
		ID:         "v1.dns.policies.create",
		API:        APIV1,
		Method:     http.MethodPost,
		Write:      true,
		Path:       "/proxy/network/integration/v1/sites/{siteId}/dns/policies",
		Summary:    "Create a local DNS policy/record.",
		Tags:       []string{"dns", "networks", "write"},
		PathParams: []Param{paramSiteID},
		BodyHint:   `{"type": "A_RECORD", "domain": "host.example.com", "ipv4Address": "192.0.2.10", "ttlSeconds": 300, "enabled": true}`,
		RiskNote:   "Modifies local DNS resolution for clients using the UniFi gateway as resolver.",
	},
	{
		ID:         "v1.dns.policies.update",
		API:        APIV1,
		Method:     http.MethodPut,
		Write:      true,
		Path:       "/proxy/network/integration/v1/sites/{siteId}/dns/policies/{dnsPolicyId}",
		Summary:    "Update an existing local DNS policy/record.",
		Tags:       []string{"dns", "networks", "write"},
		PathParams: []Param{paramSiteID, {Name: "dnsPolicyId", In: "path", Required: true, Description: "DNS policy UUID from v1.dns.policies.list."}},
		BodyHint:   `{"type": "A_RECORD", "domain": "host.example.com", "ipv4Address": "192.0.2.10", "ttlSeconds": 300, "enabled": true}`,
		RiskNote:   "Changes local DNS resolution immediately for this domain.",
	},
	{
		ID:          "v1.dns.policies.delete",
		API:         APIV1,
		Method:      http.MethodDelete,
		Write:       true,
		Destructive: true,
		Path:        "/proxy/network/integration/v1/sites/{siteId}/dns/policies/{dnsPolicyId}",
		Summary:     "Delete a local DNS policy/record.",
		Tags:        []string{"dns", "networks", "write"},
		PathParams:  []Param{paramSiteID, {Name: "dnsPolicyId", In: "path", Required: true, Description: "DNS policy UUID from v1.dns.policies.list."}},
		RiskNote:    "Removes the local DNS entry; clients depending on it may fail name resolution.",
	},
	{
		ID:          "v1.firewall.policies.create",
		API:         APIV1,
		Method:      http.MethodPost,
		Write:       true,
		Destructive: true,
		Path:        "/proxy/network/integration/v1/sites/{siteId}/firewall/policies",
		Summary:     "Create a zone-based firewall policy.",
		Tags:        []string{"firewall", "security", "policies", "write"},
		PathParams:  []Param{paramSiteID},
		RiskNote:    "Incorrect firewall policies can block management access to the console, NAS, or this MCP server.",
	},
	{
		ID:          "v1.firewall.policies.update",
		API:         APIV1,
		Method:      http.MethodPut,
		Write:       true,
		Destructive: true,
		Path:        "/proxy/network/integration/v1/sites/{siteId}/firewall/policies/{firewallPolicyId}",
		Summary:     "Update an existing zone-based firewall policy.",
		Tags:        []string{"firewall", "security", "policies", "write"},
		PathParams:  []Param{paramSiteID, {Name: "firewallPolicyId", In: "path", Required: true, Description: "Firewall policy UUID from v1.firewall.policies.list."}},
		RiskNote:    "Incorrect firewall policy changes can interrupt traffic or lock out management access.",
	},
	{
		ID:          "v1.firewall.policies.delete",
		API:         APIV1,
		Method:      http.MethodDelete,
		Write:       true,
		Destructive: true,
		Path:        "/proxy/network/integration/v1/sites/{siteId}/firewall/policies/{firewallPolicyId}",
		Summary:     "Delete a zone-based firewall policy.",
		Tags:        []string{"firewall", "security", "policies", "write"},
		PathParams:  []Param{paramSiteID, {Name: "firewallPolicyId", In: "path", Required: true, Description: "Firewall policy UUID from v1.firewall.policies.list."}},
		RiskNote:    "Deleting an allow or block rule immediately alters zone firewall enforcement.",
	},
	{
		ID:          "v1.acl.create",
		API:         APIV1,
		Method:      http.MethodPost,
		Write:       true,
		Destructive: true,
		Path:        "/proxy/network/integration/v1/sites/{siteId}/acl-rules",
		Summary:     "Create an L2/L3 ACL rule.",
		Tags:        []string{"acl", "security", "write"},
		PathParams:  []Param{paramSiteID},
		RiskNote:    "Misconfigured ACL rules can cut off device or workstation network connectivity.",
	},
	{
		ID:          "v1.acl.update",
		API:         APIV1,
		Method:      http.MethodPut,
		Write:       true,
		Destructive: true,
		Path:        "/proxy/network/integration/v1/sites/{siteId}/acl-rules/{aclRuleId}",
		Summary:     "Update an existing L2/L3 ACL rule.",
		Tags:        []string{"acl", "security", "write"},
		PathParams:  []Param{paramSiteID, {Name: "aclRuleId", In: "path", Required: true, Description: "ACL rule UUID from v1.acl.list."}},
		RiskNote:    "Misconfigured ACL rules can cut off device or workstation network connectivity.",
	},
	{
		ID:          "v1.acl.delete",
		API:         APIV1,
		Method:      http.MethodDelete,
		Write:       true,
		Destructive: true,
		Path:        "/proxy/network/integration/v1/sites/{siteId}/acl-rules/{aclRuleId}",
		Summary:     "Delete an L2/L3 ACL rule.",
		Tags:        []string{"acl", "security", "write"},
		PathParams:  []Param{paramSiteID, {Name: "aclRuleId", In: "path", Required: true, Description: "ACL rule UUID from v1.acl.list."}},
		RiskNote:    "Deleting an ACL rule immediately changes L2/L3 switch enforcement.",
	},
	{
		ID:         "v1.traffic_lists.create",
		API:        APIV1,
		Method:     http.MethodPost,
		Write:      true,
		Path:       "/proxy/network/integration/v1/sites/{siteId}/traffic-matching-lists",
		Summary:    "Create a traffic matching list (IP/port group).",
		Tags:       []string{"firewall", "traffic", "security", "write"},
		PathParams: []Param{paramSiteID},
		RiskNote:   "Creates a reusable IP/port matching list for firewall or traffic rules.",
	},
	{
		ID:          "v1.traffic_lists.update",
		API:         APIV1,
		Method:      http.MethodPut,
		Write:       true,
		Destructive: true,
		Path:        "/proxy/network/integration/v1/sites/{siteId}/traffic-matching-lists/{trafficMatchingListId}",
		Summary:     "Update a traffic matching list.",
		Tags:        []string{"firewall", "traffic", "security", "write"},
		PathParams:  []Param{paramSiteID, {Name: "trafficMatchingListId", In: "path", Required: true, Description: "Traffic matching list UUID from v1.traffic_lists.list."}},
		RiskNote:    "Updating a list affects every firewall or traffic rule referencing it.",
	},
	{
		ID:          "v1.traffic_lists.delete",
		API:         APIV1,
		Method:      http.MethodDelete,
		Write:       true,
		Destructive: true,
		Path:        "/proxy/network/integration/v1/sites/{siteId}/traffic-matching-lists/{trafficMatchingListId}",
		Summary:     "Delete a traffic matching list.",
		Tags:        []string{"firewall", "traffic", "security", "write"},
		PathParams:  []Param{paramSiteID, {Name: "trafficMatchingListId", In: "path", Required: true, Description: "Traffic matching list UUID from v1.traffic_lists.list."}},
		RiskNote:    "Fails or alters behavior if referenced by active policies.",
	},
	{
		ID:          "v2.traffic.rules.create",
		API:         APIV2,
		Method:      http.MethodPost,
		Write:       true,
		Destructive: true,
		Path:        "/proxy/network/v2/api/site/{site}/trafficrules",
		Summary:     "Create an internal v2 traffic rule.",
		Tags:        []string{"traffic", "firewall", "security", "write"},
		PathParams:  []Param{paramSiteRef},
		RiskNote:    "Traffic rules can block or rate-limit traffic for clients or networks.",
	},
	{
		ID:          "v2.traffic.rules.update",
		API:         APIV2,
		Method:      http.MethodPut,
		Write:       true,
		Destructive: true,
		Path:        "/proxy/network/v2/api/site/{site}/trafficrules/{ruleId}",
		Summary:     "Update an internal v2 traffic rule.",
		Tags:        []string{"traffic", "firewall", "security", "write"},
		PathParams:  []Param{paramSiteRef, {Name: "ruleId", In: "path", Required: true, Description: "Traffic rule _id from v2.traffic.rules."}},
		RiskNote:    "Modifying traffic rules immediately affects matching client or network traffic.",
	},
	{
		ID:          "v2.traffic.rules.delete",
		API:         APIV2,
		Method:      http.MethodDelete,
		Write:       true,
		Destructive: true,
		Path:        "/proxy/network/v2/api/site/{site}/trafficrules/{ruleId}",
		Summary:     "Delete an internal v2 traffic rule.",
		Tags:        []string{"traffic", "firewall", "security", "write"},
		PathParams:  []Param{paramSiteRef, {Name: "ruleId", In: "path", Required: true, Description: "Traffic rule _id from v2.traffic.rules."}},
		RiskNote:    "Deleting a traffic rule immediately removes its block or QoS action.",
	},
	{
		ID:          "legacy.rest.portforward.create",
		API:         APILegacy,
		Method:      http.MethodPost,
		Write:       true,
		Destructive: true,
		Path:        "/proxy/network/api/s/{site}/rest/portforward",
		Summary:     "Create a WAN port forwarding rule.",
		Tags:        []string{"firewall", "nat", "portforward", "write"},
		PathParams:  []Param{paramSiteRef},
		RiskNote:    "Exposes an internal host/port on the WAN interface.",
	},
	{
		ID:          "legacy.rest.portforward.update",
		API:         APILegacy,
		Method:      http.MethodPut,
		Write:       true,
		Destructive: true,
		Path:        "/proxy/network/api/s/{site}/rest/portforward/{ruleId}",
		Summary:     "Update an existing WAN port forwarding rule.",
		Tags:        []string{"firewall", "nat", "portforward", "write"},
		PathParams:  []Param{paramSiteRef, {Name: "ruleId", In: "path", Required: true, Description: "Port forward _id from legacy.rest.portforward."}},
		RiskNote:    "Changes WAN port exposure immediately.",
	},
	{
		ID:          "legacy.rest.portforward.delete",
		API:         APILegacy,
		Method:      http.MethodDelete,
		Write:       true,
		Destructive: true,
		Path:        "/proxy/network/api/s/{site}/rest/portforward/{ruleId}",
		Summary:     "Delete a WAN port forwarding rule.",
		Tags:        []string{"firewall", "nat", "portforward", "write"},
		PathParams:  []Param{paramSiteRef, {Name: "ruleId", In: "path", Required: true, Description: "Port forward _id from legacy.rest.portforward."}},
		RiskNote:    "Immediately closes the forwarded WAN port.",
	},
}

var (
	endpointByID      map[string]Endpoint
	readOnlyPostPaths map[string]bool
	writeMethodPaths  map[string]bool
)

func init() {
	endpointByID = make(map[string]Endpoint, len(endpoints))
	readOnlyPostPaths = make(map[string]bool)
	writeMethodPaths = make(map[string]bool)
	for _, ep := range endpoints {
		endpointByID[ep.ID] = ep
		if !ep.Write && ep.Method == http.MethodPost && ep.ReadOnlyPost {
			readOnlyPostPaths[ep.Path] = true
		}
		if ep.Write {
			writeMethodPaths[ep.Method+" "+ep.Path] = true
		}
	}
}

// AllEndpoints returns a copy of every endpoint in the catalogue.
func AllEndpoints() []Endpoint {
	out := make([]Endpoint, len(endpoints))
	for i, ep := range endpoints {
		out[i] = cloneEndpoint(ep)
	}
	return out
}

// AllReadEndpoints returns a copy of every read-only endpoint in the catalogue.
func AllReadEndpoints() []Endpoint {
	var out []Endpoint
	for _, ep := range endpoints {
		if !ep.Write {
			out = append(out, cloneEndpoint(ep))
		}
	}
	return out
}

// AllWriteEndpoints returns a copy of every allowlisted write endpoint in the catalogue.
func AllWriteEndpoints() []Endpoint {
	var out []Endpoint
	for _, ep := range endpoints {
		if ep.Write {
			out = append(out, cloneEndpoint(ep))
		}
	}
	return out
}

// LookupEndpoint finds any endpoint (read or write) by its exact catalogue ID.
func LookupEndpoint(id string) (Endpoint, bool) {
	ep, ok := endpointByID[strings.TrimSpace(id)]
	if !ok {
		return Endpoint{}, false
	}
	return cloneEndpoint(ep), true
}

// LookupReadEndpoint finds a read-only endpoint by its exact catalogue ID.
func LookupReadEndpoint(id string) (Endpoint, bool) {
	ep, ok := endpointByID[strings.TrimSpace(id)]
	if !ok || ep.Write {
		return Endpoint{}, false
	}
	return cloneEndpoint(ep), true
}

// LookupWriteEndpoint finds an allowlisted write endpoint by its exact catalogue ID.
func LookupWriteEndpoint(id string) (Endpoint, bool) {
	ep, ok := endpointByID[strings.TrimSpace(id)]
	if !ok || !ep.Write {
		return Endpoint{}, false
	}
	return cloneEndpoint(ep), true
}

func apiRank(api APITier) int {
	switch api {
	case APIV1:
		return 0
	case APIV2:
		return 1
	case APILegacy:
		return 2
	default:
		return 3
	}
}

// SearchEndpoints filters the catalogue by free-text query tokens, optional API
// tier ("v1", "v2", "legacy"), and optional tag. Results prefer v1 over v2 over legacy.
func SearchEndpoints(query, apiFilter, tagFilter string) []Endpoint {
	return SearchEndpointsAccess(query, apiFilter, tagFilter, "all")
}

// SearchEndpointsAccess filters the catalogue by query tokens, API tier, tag,
// and access ("all", "read", or "write").
func SearchEndpointsAccess(query, apiFilter, tagFilter, access string) []Endpoint {
	apiFilter = strings.ToLower(strings.TrimSpace(apiFilter))
	tagFilter = strings.ToLower(strings.TrimSpace(tagFilter))
	access = strings.ToLower(strings.TrimSpace(access))
	tokens := strings.Fields(strings.ToLower(query))

	var matches []Endpoint
	for _, ep := range endpoints {
		switch access {
		case "read":
			if ep.Write {
				continue
			}
		case "write":
			if !ep.Write {
				continue
			}
		}
		if apiFilter != "" && strings.ToLower(string(ep.API)) != apiFilter {
			continue
		}
		if tagFilter != "" && !hasTag(ep.Tags, tagFilter) {
			continue
		}
		if len(tokens) > 0 && !matchesTokens(ep, tokens) {
			continue
		}
		matches = append(matches, cloneEndpoint(ep))
	}

	slices.SortFunc(matches, func(a, b Endpoint) int {
		if ra, rb := apiRank(a.API), apiRank(b.API); ra != rb {
			return ra - rb
		}
		return strings.Compare(a.ID, b.ID)
	})
	return matches
}

func hasTag(tags []string, want string) bool {
	for _, t := range tags {
		if strings.ToLower(t) == want {
			return true
		}
	}
	return false
}

func matchesTokens(ep Endpoint, tokens []string) bool {
	haystack := strings.ToLower(strings.Join([]string{
		ep.ID,
		string(ep.API),
		ep.Path,
		ep.Summary,
		strings.Join(ep.Tags, " "),
	}, " "))
	for _, tok := range tokens {
		if !strings.Contains(haystack, tok) {
			return false
		}
	}
	return true
}

func isAllowedReadOnlyPostTemplate(templatePath string) bool {
	return readOnlyPostPaths[templatePath]
}

func isAllowedWriteTemplate(method, templatePath string) bool {
	return writeMethodPaths[method+" "+templatePath]
}

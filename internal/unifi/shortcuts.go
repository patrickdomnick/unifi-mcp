package unifi

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

const maxDeviceStatsPerCall = 25

// HealthSubsystem summarizes one subsystem entry from legacy.stat.health.
type HealthSubsystem struct {
	Subsystem       string  `json:"subsystem"`
	Status          string  `json:"status"`
	NumUsers        int     `json:"num_users,omitempty"`
	NumGuests       int     `json:"num_guests,omitempty"`
	NumIoT          int     `json:"num_iot,omitempty"`
	NumAPs          int     `json:"num_aps,omitempty"`
	NumAdopted      int     `json:"num_adopted,omitempty"`
	NumDisconnected int     `json:"num_disconnected,omitempty"`
	NumPending      int     `json:"num_pending,omitempty"`
	TxBytesPerSec   float64 `json:"tx_bytes_per_sec,omitempty"`
	RxBytesPerSec   float64 `json:"rx_bytes_per_sec,omitempty"`
}

// DeviceCounts summarizes adopted device states.
type DeviceCounts struct {
	Total     int `json:"total"`
	Online    int `json:"online"`
	Offline   int `json:"offline"`
	Updatable int `json:"updatable"`
	Other     int `json:"other"`
}

// ClientCounts summarizes connected client counts by connection type.
type ClientCounts struct {
	Total    int `json:"total"`
	Wired    int `json:"wired"`
	Wireless int `json:"wireless"`
}

// updateNote explains a missing update_available. The console's own flag stays
// false while its settings page offers updates, so false must not be reported.
const updateNote = "Whether UniFi OS or Network updates are pending is unknown: the API does not report it reliably. Check Settings > Updates on the console. devices.updatable covers adopted devices, not the console itself."

// OverviewResult is a high-level console and site health summary.
type OverviewResult struct {
	Site               SiteInfo          `json:"site"`
	ApplicationVersion string            `json:"application_version,omitempty"`
	ConsoleVersion     string            `json:"console_version,omitempty"`
	DeviceType         string            `json:"device_type,omitempty"`
	UptimeSec          int               `json:"uptime_sec,omitempty"`
	UpdateAvailable    bool              `json:"update_available,omitempty"`
	UpdateNote         string            `json:"update_note,omitempty"`
	Timezone           string            `json:"timezone,omitempty"`
	Health             []HealthSubsystem `json:"health,omitempty"`
	Devices            DeviceCounts      `json:"devices"`
	Clients            ClientCounts      `json:"clients"`
}

// Overview returns console info, site health, and device/client counts.
func (c *Client) Overview(ctx context.Context, siteSelector string) (*OverviewResult, error) {
	site, err := c.ResolveSite(ctx, siteSelector)
	if err != nil {
		return nil, err
	}

	out := &OverviewResult{Site: site}

	if infoRes, err := c.Call(ctx, "v1.info", CallOptions{}); err == nil {
		if m, ok := infoRes.Data.(map[string]any); ok {
			out.ApplicationVersion = strField(m, "applicationVersion")
		}
	}

	if sysRes, err := c.Call(ctx, "legacy.stat.sysinfo", CallOptions{
		PathParams: map[string]string{"site": site.InternalReference},
	}); err == nil {
		if arr, ok := sysRes.Data.([]any); ok && len(arr) > 0 {
			if m, ok := arr[0].(map[string]any); ok {
				out.ConsoleVersion = strField(m, "console_display_version", "udm_version", "version")
				out.DeviceType = strField(m, "ubnt_device_type")
				out.UptimeSec = intField(m, "uptime")
				out.UpdateAvailable = boolField(m, "update_available")
				out.Timezone = strField(m, "timezone")
			}
		}
	}

	if healthRes, err := c.Call(ctx, "legacy.stat.health", CallOptions{
		PathParams: map[string]string{"site": site.InternalReference},
	}); err == nil {
		if arr, ok := healthRes.Data.([]any); ok {
			for _, item := range arr {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				out.Health = append(out.Health, HealthSubsystem{
					Subsystem:       strField(m, "subsystem"),
					Status:          strField(m, "status"),
					NumUsers:        intField(m, "num_user"),
					NumGuests:       intField(m, "num_guest"),
					NumIoT:          intField(m, "num_iot"),
					NumAPs:          intField(m, "num_ap"),
					NumAdopted:      intField(m, "num_adopted"),
					NumDisconnected: intField(m, "num_disconnected"),
					NumPending:      intField(m, "num_pending"),
					TxBytesPerSec:   floatField(m, "tx_bytes-r"),
					RxBytesPerSec:   floatField(m, "rx_bytes-r"),
				})
			}
		}
	}

	if !out.UpdateAvailable {
		out.UpdateNote = updateNote
	}

	devices, err := c.fetchAllV1(ctx, "v1.devices.list", site.ID)
	if err != nil {
		return nil, err
	}
	out.Devices.Total = len(devices)
	for _, d := range devices {
		switch strings.ToUpper(strField(d, "state")) {
		case "ONLINE":
			out.Devices.Online++
		case "OFFLINE":
			out.Devices.Offline++
		default:
			out.Devices.Other++
		}
		if boolField(d, "firmwareUpdatable") {
			out.Devices.Updatable++
		}
	}

	clients, err := c.fetchAllV1(ctx, "v1.clients.list", site.ID)
	if err != nil {
		return nil, err
	}
	out.Clients.Total = len(clients)
	for _, cl := range clients {
		switch strings.ToUpper(strField(cl, "type")) {
		case "WIRED":
			out.Clients.Wired++
		case "WIRELESS":
			out.Clients.Wireless++
		}
	}

	return out, nil
}

// DevicesOptions filters and enriches device listings.
type DevicesOptions struct {
	Site         string
	State        string
	IncludeStats bool
}

// DeviceSummary is a compact view of a UniFi network device.
type DeviceSummary struct {
	ID                string         `json:"id"`
	Name              string         `json:"name"`
	Model             string         `json:"model"`
	MACAddress        string         `json:"mac_address"`
	IPAddress         string         `json:"ip_address,omitempty"`
	State             string         `json:"state"`
	FirmwareVersion   string         `json:"firmware_version,omitempty"`
	FirmwareUpdatable bool           `json:"firmware_updatable"`
	Supported         bool           `json:"supported"`
	Features          []string       `json:"features,omitempty"`
	Stats             map[string]any `json:"stats,omitempty"`
}

// DevicesResult is returned by ListDevices.
type DevicesResult struct {
	Site       SiteInfo        `json:"site"`
	TotalCount int             `json:"total_count"`
	Note       string          `json:"note,omitempty"`
	Devices    []DeviceSummary `json:"devices"`
}

// ListDevices lists adopted UniFi devices for a site, optionally filtered by state
// and enriched with latest CPU/memory/uptime statistics.
func (c *Client) ListDevices(ctx context.Context, opts DevicesOptions) (*DevicesResult, error) {
	site, err := c.ResolveSite(ctx, opts.Site)
	if err != nil {
		return nil, err
	}

	rawDevices, err := c.fetchAllV1(ctx, "v1.devices.list", site.ID)
	if err != nil {
		return nil, err
	}

	wantState := strings.ToUpper(strings.TrimSpace(opts.State))
	devices := []DeviceSummary{}
	for _, d := range rawDevices {
		state := strField(d, "state")
		if wantState != "" && strings.ToUpper(state) != wantState {
			continue
		}
		var feats []string
		if fm, ok := d["features"].(map[string]any); ok {
			for k := range fm {
				feats = append(feats, k)
			}
			slices.Sort(feats)
		}
		devices = append(devices, DeviceSummary{
			ID:                strField(d, "id"),
			Name:              strField(d, "name"),
			Model:             strField(d, "model"),
			MACAddress:        strField(d, "macAddress"),
			IPAddress:         strField(d, "ipAddress"),
			State:             state,
			FirmwareVersion:   strField(d, "firmwareVersion"),
			FirmwareUpdatable: boolField(d, "firmwareUpdatable"),
			Supported:         boolField(d, "supported"),
			Features:          feats,
		})
	}

	var note string
	if opts.IncludeStats && len(devices) > 0 {
		limit := min(len(devices), maxDeviceStatsPerCall)
		if len(devices) > maxDeviceStatsPerCall {
			note = fmt.Sprintf("Included stats for first %d of %d devices.", maxDeviceStatsPerCall, len(devices))
		}
		for i := range limit {
			if devices[i].ID == "" {
				continue
			}
			statsRes, err := c.Call(ctx, "v1.devices.stats", CallOptions{
				PathParams: map[string]string{
					"siteId":   site.ID,
					"deviceId": devices[i].ID,
				},
			})
			if err == nil {
				if sm, ok := statsRes.Data.(map[string]any); ok {
					devices[i].Stats = sm
				}
			}
		}
	}

	return &DevicesResult{
		Site:       site,
		TotalCount: len(devices),
		Note:       note,
		Devices:    devices,
	}, nil
}

// ClientsOptions filters and pages active client listings.
type ClientsOptions struct {
	Site    string
	Search  string
	Type    string // "all", "wired", or "wireless"
	Network string
	Offset  int
	Limit   int
}

// ClientSummary is a compact view of a connected UniFi client.
type ClientSummary struct {
	ID            string  `json:"id,omitempty"`      // for v1.clients.get
	UserID        string  `json:"user_id,omitempty"` // for legacy.rest.users.*
	Name          string  `json:"name"`
	Hostname      string  `json:"hostname,omitempty"`
	MACAddress    string  `json:"mac_address"`
	IPAddress     string  `json:"ip_address,omitempty"`
	Type          string  `json:"type"`
	Network       string  `json:"network,omitempty"`
	SSID          string  `json:"ssid,omitempty"`
	UplinkMAC     string  `json:"uplink_mac,omitempty"`
	UplinkName    string  `json:"uplink_name,omitempty"`
	Signal        int     `json:"signal,omitempty"`
	RSSI          int     `json:"rssi,omitempty"`
	TxRateBps     float64 `json:"tx_rate_bps,omitempty"`
	RxRateBps     float64 `json:"rx_rate_bps,omitempty"`
	TxBytes       float64 `json:"tx_bytes,omitempty"`
	RxBytes       float64 `json:"rx_bytes,omitempty"`
	UptimeSec     int     `json:"uptime_sec,omitempty"`
	ExperiencePct int     `json:"experience_pct,omitempty"`
	Vendor        string  `json:"vendor,omitempty"`
}

// ClientsResult is returned by ListClients.
type ClientsResult struct {
	Site          SiteInfo        `json:"site"`
	SourceAPI     APITier         `json:"source_api"`
	TotalCount    int             `json:"total_count"`
	Offset        int             `json:"offset"`
	Limit         int             `json:"limit"`
	ReturnedCount int             `json:"returned_count"`
	HasMore       bool            `json:"has_more"`
	Note          string          `json:"note,omitempty"`
	Clients       []ClientSummary `json:"clients"`
}

// ListClients returns active connected clients filtered by search, type, and network.
// It prefers v2.clients.active for richer metrics and falls back to v1.clients.list.
func (c *Client) ListClients(ctx context.Context, opts ClientsOptions) (*ClientsResult, error) {
	wantType := strings.ToLower(strings.TrimSpace(opts.Type))
	switch wantType {
	case "", "all", "wired", "wireless":
	default:
		return nil, fmt.Errorf("%w: invalid client type %q (want all, wired, or wireless)", ErrInvalidParam, opts.Type)
	}

	site, err := c.ResolveSite(ctx, opts.Site)
	if err != nil {
		return nil, err
	}

	var items []ClientSummary
	source := APIV2

	v2Res, err := c.Call(ctx, "v2.clients.active", CallOptions{
		PathParams: map[string]string{"site": site.InternalReference},
		Limit:      MaxLimit,
		MaxBytes:   MaxAllowedBytes,
	})
	if err == nil {
		// Fetch full array directly via doJSON if there are >MaxLimit clients; otherwise Call already has up to MaxLimit.
		if !v2Res.HasMore {
			if arr, ok := v2Res.Data.([]any); ok {
				for _, it := range arr {
					if m, ok := it.(map[string]any); ok {
						items = append(items, clientFromV2(m))
					}
				}
			}
		} else {
			ep, _ := LookupEndpoint("v2.clients.active")
			resolved, _ := buildPath(ep.Path, ep.PathParams, map[string]string{"site": site.InternalReference})
			if raw, rawErr := c.doJSON(ctx, ep.ID, ep.Method, ep.Path, resolved, nil, nil); rawErr == nil {
				if arr, ok := raw.([]any); ok {
					for _, it := range arr {
						if m, ok := it.(map[string]any); ok {
							items = append(items, clientFromV2(m))
						}
					}
				}
			}
		}
	}

	if err != nil || len(items) == 0 && err != nil {
		source = APIV1
		rawClients, v1Err := c.fetchAllV1(ctx, "v1.clients.list", site.ID)
		if v1Err != nil {
			return nil, v1Err
		}
		for _, m := range rawClients {
			items = append(items, clientFromV1(m))
		}
	}

	var note string
	if source == APIV2 && len(items) > 0 {
		// v2 uses the MAC address as id, which v1.clients.get rejects.
		if v1Clients, v1Err := c.fetchAllV1(ctx, "v1.clients.list", site.ID); v1Err != nil {
			note = "Client IDs are missing because v1.clients.list failed."
		} else {
			ids := make(map[string]string, len(v1Clients))
			for _, m := range v1Clients {
				if mac := strings.ToLower(strField(m, "macAddress")); mac != "" {
					ids[mac] = strField(m, "id")
				}
			}
			for i := range items {
				items[i].ID = ids[strings.ToLower(items[i].MACAddress)]
			}
		}
	}

	search := strings.ToLower(strings.TrimSpace(opts.Search))
	wantNet := strings.ToLower(strings.TrimSpace(opts.Network))
	filtered := make([]ClientSummary, 0, len(items))
	for _, cl := range items {
		if wantType != "" && wantType != "all" && strings.ToLower(cl.Type) != wantType {
			continue
		}
		if wantNet != "" &&
			!strings.Contains(strings.ToLower(cl.Network), wantNet) &&
			!strings.Contains(strings.ToLower(cl.SSID), wantNet) {
			continue
		}
		if search != "" && !clientMatchesSearch(cl, search) {
			continue
		}
		filtered = append(filtered, cl)
	}

	offset := normalizeOffset(opts.Offset)
	limit := normalizeLimit(opts.Limit)
	total := len(filtered)
	var paged []ClientSummary
	if offset >= total {
		paged = []ClientSummary{}
	} else {
		end := min(offset+limit, total)
		paged = filtered[offset:end]
	}

	return &ClientsResult{
		Site:          site,
		SourceAPI:     source,
		TotalCount:    total,
		Offset:        offset,
		Limit:         limit,
		ReturnedCount: len(paged),
		HasMore:       offset+len(paged) < total,
		Note:          note,
		Clients:       paged,
	}, nil
}

func clientFromV2(m map[string]any) ClientSummary {
	typ := strings.ToUpper(strField(m, "type"))
	if typ == "" {
		if boolField(m, "is_wired") {
			typ = "WIRED"
		} else {
			typ = "WIRELESS"
		}
	}
	return ClientSummary{
		UserID:        strField(m, "user_id"),
		Name:          strField(m, "display_name", "name", "hostname"),
		Hostname:      strField(m, "hostname"),
		MACAddress:    strField(m, "mac"),
		IPAddress:     strField(m, "ip"),
		Type:          typ,
		Network:       strField(m, "network_name"),
		SSID:          strField(m, "essid"),
		UplinkMAC:     strField(m, "uplink_mac", "last_uplink_mac"),
		UplinkName:    strField(m, "last_uplink_name"),
		Signal:        intField(m, "signal"),
		RSSI:          intField(m, "rssi"),
		TxRateBps:     8 * floatField(m, "tx_bytes-r"), // the console reports bytes
		RxRateBps:     8 * floatField(m, "rx_bytes-r"),
		TxBytes:       floatField(m, "tx_bytes"),
		RxBytes:       floatField(m, "rx_bytes"),
		UptimeSec:     intField(m, "uptime"),
		ExperiencePct: intField(m, "wifi_experience_score"),
		Vendor:        strField(m, "oui"),
	}
}

func clientFromV1(m map[string]any) ClientSummary {
	return ClientSummary{
		ID:         strField(m, "id"),
		Name:       strField(m, "name"),
		MACAddress: strField(m, "macAddress"),
		IPAddress:  strField(m, "ipAddress"),
		Type:       strings.ToUpper(strField(m, "type")),
	}
}

func clientMatchesSearch(cl ClientSummary, q string) bool {
	for _, field := range []string{cl.Name, cl.Hostname, cl.IPAddress, cl.MACAddress, cl.Vendor, cl.Network, cl.SSID} {
		if strings.Contains(strings.ToLower(field), q) {
			return true
		}
	}
	return false
}

// NetworkSummaryCounts holds item counts for NetworkSummaryResult.
type NetworkSummaryCounts struct {
	Networks       int `json:"networks"`
	WiFiBroadcasts int `json:"wifi_broadcasts"`
	WANs           int `json:"wans"`
	DNSPolicies    int `json:"dns_policies"`
}

// NetworkSummaryResult combines LANs/VLANs, WiFi SSIDs, WANs, and DNS policies.
type NetworkSummaryResult struct {
	Site           SiteInfo             `json:"site"`
	Counts         NetworkSummaryCounts `json:"counts"`
	Networks       []map[string]any     `json:"networks"`
	WiFiBroadcasts []map[string]any     `json:"wifi_broadcasts"`
	WANs           []map[string]any     `json:"wans"`
	DNSPolicies    []map[string]any     `json:"dns_policies"`
}

// NetworkSummary returns a combined overview of networks/VLANs, WiFi broadcasts,
// WAN interfaces, and DNS policies for a site.
func (c *Client) NetworkSummary(ctx context.Context, siteSelector string) (*NetworkSummaryResult, error) {
	site, err := c.ResolveSite(ctx, siteSelector)
	if err != nil {
		return nil, err
	}

	networks, err := c.fetchAllV1(ctx, "v1.networks.list", site.ID)
	if err != nil {
		return nil, err
	}
	wifi, err := c.fetchAllV1(ctx, "v1.wifi.list", site.ID)
	if err != nil {
		return nil, err
	}
	wans, err := c.fetchAllV1(ctx, "v1.wans.list", site.ID)
	if err != nil {
		return nil, err
	}
	dns, err := c.fetchAllV1(ctx, "v1.dns.policies.list", site.ID)
	if err != nil {
		return nil, err
	}

	return &NetworkSummaryResult{
		Site: site,
		Counts: NetworkSummaryCounts{
			Networks:       len(networks),
			WiFiBroadcasts: len(wifi),
			WANs:           len(wans),
			DNSPolicies:    len(dns),
		},
		Networks:       networks,
		WiFiBroadcasts: wifi,
		WANs:           wans,
		DNSPolicies:    dns,
	}, nil
}

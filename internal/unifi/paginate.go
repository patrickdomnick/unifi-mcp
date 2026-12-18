package unifi

import (
	"encoding/json"
	"slices"
	"strings"
)

const (
	DefaultLimit    = 50
	MaxLimit        = 200
	DefaultMaxBytes = 65536
	MaxAllowedBytes = 262144
	minMaxBytes     = 1024
)

// CallOptions configures an endpoint invocation and response shaping.
type CallOptions struct {
	PathParams map[string]string
	Query      map[string]string
	Body       any
	Offset     int
	Limit      int
	Fields     []string
	MaxBytes   int
}

// CallResult wraps a sanitized, paged, size-bounded UniFi response.
type CallResult struct {
	EndpointID    string  `json:"endpoint_id"`
	API           APITier `json:"api"`
	TotalCount    int     `json:"total_count"`
	Offset        int     `json:"offset"`
	Limit         int     `json:"limit"`
	ReturnedCount int     `json:"returned_count"`
	HasMore       bool    `json:"has_more"`
	Truncated     bool    `json:"truncated,omitempty"`
	Hint          string  `json:"hint,omitempty"`
	Data          any     `json:"data"`
}

func normalizeLimit(limit int) int {
	if limit <= 0 {
		return DefaultLimit
	}
	if limit > MaxLimit {
		return MaxLimit
	}
	return limit
}

func normalizeOffset(offset int) int {
	if offset < 0 {
		return 0
	}
	return offset
}

func normalizeMaxBytes(maxBytes int) int {
	if maxBytes <= 0 {
		return DefaultMaxBytes
	}
	if maxBytes < minMaxBytes {
		return minMaxBytes
	}
	if maxBytes > MaxAllowedBytes {
		return MaxAllowedBytes
	}
	return maxBytes
}

func normalizeFields(fields []string) []string {
	var out []string
	seen := make(map[string]bool, len(fields))
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f != "" && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

// ShapeResponse applies envelope extraction, optional client-side paging, field
// projection, and response size capping to an already-sanitized UniFi payload.
func ShapeResponse(raw any, ep Endpoint, opts CallOptions) CallResult {
	limit := normalizeLimit(opts.Limit)
	offset := normalizeOffset(opts.Offset)
	maxBytes := normalizeMaxBytes(opts.MaxBytes)
	fields := normalizeFields(opts.Fields)

	res := CallResult{
		EndpointID: ep.ID,
		API:        ep.API,
		Offset:     offset,
		Limit:      limit,
	}

	if items, total, serverOffset, serverLimit, pageHasMore, kind := extractList(raw); kind != listNone {
		switch kind {
		case listV1Native:
			res.Offset = serverOffset
			if serverLimit > 0 {
				res.Limit = serverLimit
			}
			res.TotalCount = total
		case listSystemLog:
			res.Offset = serverOffset
			res.TotalCount = total
		case listClientPaged:
			res.TotalCount = total
			if offset >= len(items) {
				items = []any{}
			} else {
				end := min(offset+limit, len(items))
				items = items[offset:end]
			}
		}

		if len(fields) > 0 {
			projected := make([]any, len(items))
			for i, item := range items {
				projected[i] = projectFields(item, fields)
			}
			items = projected
		}

		fitted, truncated := fitListToBytes(items, maxBytes)
		res.Data = fitted
		res.ReturnedCount = len(fitted)
		res.Truncated = truncated
		if kind == listSystemLog {
			res.HasMore = pageHasMore || truncated
		} else {
			res.HasMore = res.Offset+res.ReturnedCount < res.TotalCount || truncated
		}
		if truncated {
			res.Hint = "Response truncated to fit max_bytes; use a smaller limit, higher offset, or pass fields to select specific keys."
		}
		return res
	}

	// Single object / non-list response.
	shaped := raw
	if len(fields) > 0 {
		shaped = projectFields(shaped, fields)
	}
	b, err := json.Marshal(shaped)
	if err == nil && len(b) > maxBytes {
		res.Truncated = true
		res.Hint = "Response exceeded max_bytes; pass fields to select specific top-level keys or increase max_bytes."
		if m, ok := shaped.(map[string]any); ok {
			res.Data = map[string]any{
				"_truncated":        true,
				"_size_bytes":       len(b),
				"_available_fields": sortedMapKeys(m),
			}
		} else {
			res.Data = map[string]any{
				"_truncated":  true,
				"_size_bytes": len(b),
			}
		}
		res.TotalCount = 1
		res.ReturnedCount = 0
		return res
	}

	res.TotalCount = 1
	res.ReturnedCount = 1
	res.Offset = 0
	res.Limit = 1
	res.Data = shaped
	return res
}

type listKind int

const (
	listNone listKind = iota
	listV1Native
	listSystemLog
	listClientPaged
)

func extractList(raw any) (items []any, total, offset, limit int, pageHasMore bool, kind listKind) {
	switch v := raw.(type) {
	case []any:
		return v, len(v), 0, 0, false, listClientPaged
	case map[string]any:
		dataRaw, hasData := v["data"]
		if !hasData {
			return nil, 0, 0, 0, false, listNone
		}
		arr, ok := dataRaw.([]any)
		if !ok {
			return nil, 0, 0, 0, false, listNone
		}
		if tc, hasTC := asInt(v["totalCount"]); hasTC {
			off, _ := asInt(v["offset"])
			lim, _ := asInt(v["limit"])
			return arr, tc, off, lim, false, listV1Native
		}
		if tec, hasTEC := asInt(v["total_element_count"]); hasTEC {
			pageNum, _ := asInt(v["page_number"])
			totalPages, hasTP := asInt(v["total_page_count"])
			hasMore := false
			if hasTP {
				hasMore = pageNum+1 < totalPages
			} else {
				hasMore = len(arr) > 0 && len(arr) < tec
			}
			return arr, tec, pageNum, len(arr), hasMore, listSystemLog
		}
		return arr, len(arr), 0, 0, false, listClientPaged
	default:
		return nil, 0, 0, 0, false, listNone
	}
}

func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	default:
		return 0, false
	}
}

func projectFields(v any, fields []string) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := make(map[string]any, len(fields))
	for _, f := range fields {
		if val, exists := m[f]; exists {
			out[f] = val
		}
	}
	return out
}

func fitListToBytes(items []any, maxBytes int) ([]any, bool) {
	if len(items) == 0 {
		return items, false
	}
	b, err := json.Marshal(items)
	if err == nil && len(b) <= maxBytes {
		return items, false
	}

	// Binary search for the largest prefix whose JSON encoding fits within maxBytes.
	lo, hi := 0, len(items)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		b, err := json.Marshal(items[:mid])
		if err == nil && len(b) <= maxBytes {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return items[:lo], true
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

package unifi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestShapeResponseV1Native(t *testing.T) {
	ep, _ := LookupEndpoint("v1.clients.list")
	raw := map[string]any{
		"offset":     float64(2),
		"limit":      float64(2),
		"count":      float64(2),
		"totalCount": float64(5),
		"data": []any{
			map[string]any{"id": "c3", "name": "Laptop", "ipAddress": "192.0.2.10"},
			map[string]any{"id": "c4", "name": "Phone", "ipAddress": "192.0.2.11"},
		},
	}

	res := ShapeResponse(raw, ep, CallOptions{
		Offset: 2,
		Limit:  2,
		Fields: []string{"id", "name"},
	})
	if res.TotalCount != 5 || res.Offset != 2 || res.Limit != 2 || res.ReturnedCount != 2 || !res.HasMore {
		t.Fatalf("unexpected paging metadata: %+v", res)
	}
	items := res.Data.([]any)
	first := items[0].(map[string]any)
	if _, hasIP := first["ipAddress"]; hasIP {
		t.Error("expected ipAddress to be excluded by fields projection")
	}
	if first["name"] != "Laptop" {
		t.Errorf("unexpected projected item: %+v", first)
	}
}

func TestShapeResponseClientPagingAndTruncation(t *testing.T) {
	ep, _ := LookupEndpoint("v2.clients.active")
	raw := make([]any, 10)
	for i := range raw {
		raw[i] = map[string]any{
			"id":   i,
			"blob": strings.Repeat("a", 300),
		}
	}

	res := ShapeResponse(raw, ep, CallOptions{
		Offset:   2,
		Limit:    6,
		MaxBytes: 1024,
	})
	if res.TotalCount != 10 {
		t.Errorf("TotalCount = %d, want 10", res.TotalCount)
	}
	if !res.Truncated || !res.HasMore {
		t.Errorf("expected Truncated=true and HasMore=true, got %+v", res)
	}
	if res.ReturnedCount >= 6 || res.ReturnedCount == 0 {
		t.Errorf("expected partial truncated slice, got ReturnedCount=%d", res.ReturnedCount)
	}
	b, err := json.Marshal(res.Data)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > 1024 {
		t.Errorf("serialized data %d bytes exceeds maxBytes 1024", len(b))
	}
}

func TestShapeResponseOversizeSingleObject(t *testing.T) {
	ep, _ := LookupEndpoint("v2.topology")
	raw := map[string]any{
		"edges":    strings.Repeat("x", 2000),
		"vertices": []any{"v1"},
	}

	res := ShapeResponse(raw, ep, CallOptions{MaxBytes: 1024})
	if !res.Truncated || res.ReturnedCount != 0 {
		t.Fatalf("expected truncated summary, got %+v", res)
	}
	summary, ok := res.Data.(map[string]any)
	if !ok || summary["_truncated"] != true {
		t.Fatalf("expected _truncated summary map, got %#v", res.Data)
	}
}

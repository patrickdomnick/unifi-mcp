package unifi

import (
	"net/http"
	"strings"
	"testing"
)

func TestCatalogInvariants(t *testing.T) {
	all := AllEndpoints()
	if len(all) == 0 {
		t.Fatal("catalogue is empty")
	}

	seen := make(map[string]bool, len(all))
	for _, ep := range all {
		if ep.ID == "" {
			t.Fatal("endpoint has empty ID")
		}
		if seen[ep.ID] {
			t.Fatalf("duplicate endpoint ID: %s", ep.ID)
		}
		seen[ep.ID] = true

		if !strings.HasPrefix(ep.Path, "/proxy/network/") {
			t.Errorf("%s path %q does not start with /proxy/network/", ep.ID, ep.Path)
		}
		switch ep.Method {
		case http.MethodGet:
			if ep.ReadOnlyPost {
				t.Errorf("%s has GET with ReadOnlyPost=true", ep.ID)
			}
		case http.MethodPost:
			if !ep.ReadOnlyPost || !isAllowedReadOnlyPostTemplate(ep.Path) {
				t.Errorf("%s POST endpoint is not marked/allowlisted as ReadOnlyPost", ep.ID)
			}
		default:
			t.Errorf("%s uses disallowed method %q", ep.ID, ep.Method)
		}
	}
}

func TestSearchEndpointsRankingAndFilters(t *testing.T) {
	matches := SearchEndpoints("firewall policies", "", "")
	if len(matches) < 2 {
		t.Fatalf("expected >= 2 firewall policy endpoints, got %d", len(matches))
	}
	if matches[0].API != APIV1 {
		t.Errorf("expected first match to be v1, got %s (%s)", matches[0].API, matches[0].ID)
	}

	v2Only := SearchEndpoints("clients", "v2", "")
	if len(v2Only) == 0 {
		t.Fatal("expected v2 client endpoints")
	}
	for _, ep := range v2Only {
		if ep.API != APIV2 {
			t.Errorf("got non-v2 endpoint %s when filtering api=v2", ep.ID)
		}
	}

	byTag := SearchEndpoints("", "", "logs")
	if len(byTag) != 1 || byTag[0].ID != "v2.system_log.query" {
		t.Errorf("unexpected tag=logs matches: %+v", byTag)
	}
}

func TestLookupEndpointReturnsCopy(t *testing.T) {
	ep, ok := LookupEndpoint("v1.devices.list")
	if !ok {
		t.Fatal("v1.devices.list not found")
	}
	ep.Tags[0] = "mutated"
	ep2, _ := LookupEndpoint("v1.devices.list")
	if ep2.Tags[0] == "mutated" {
		t.Error("LookupEndpoint did not return an isolated copy")
	}

	if _, ok := LookupEndpoint("does.not.exist"); ok {
		t.Error("LookupEndpoint found unknown endpoint")
	}
}

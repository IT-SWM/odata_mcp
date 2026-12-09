package bridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/zmcp/odata-mcp/internal/config"
)

// metadataWith returns a minimal OData v2 $metadata with one entity set.
func metadataWith(entitySet string) string {
	return strings.ReplaceAll(hangMetadata, "C_MM_SupplierValueHelp", entitySet)
}

// One server, two services: each call must reach the service it names, and
// only that service's metadata is loaded.
func TestMultiBridgeRoutesByService(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/fi/$metadata"):
			w.Header().Set("Content-Type", "application/xml")
			w.Write([]byte(metadataWith("Documents")))
		case strings.HasSuffix(r.URL.Path, "/po/$metadata"):
			w.Header().Set("Content-Type", "application/xml")
			w.Write([]byte(metadataWith("Orders")))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"d":{"results":[]}}`))
		}
	}))
	defer srv.Close()

	services, err := ParseServices(`[
		{"name":"fi","url":"/fi","description":"Finanzbuchhaltung"},
		{"name":"po","url":"/po","description":"Bestellungen"}]`, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	m := NewMultiBridge(&config.Config{}, services)

	tools := m.GetServer().GetTools()
	if len(tools) != 1 || !strings.Contains(tools[0].Description, "po - Bestellungen") {
		t.Fatalf("expected one tool listing the services, got %+v", tools)
	}

	if _, err := m.handle(context.Background(), map[string]any{
		"service": "po", "action": "list", "target": "Orders",
	}); err != nil {
		t.Fatalf("list on po: %v", err)
	}
	// An entity set of another service is unknown here.
	if _, err := m.handle(context.Background(), map[string]any{
		"service": "po", "action": "list", "target": "Documents",
	}); err == nil {
		t.Error("po must not know fi's entity set")
	}
	if _, err := m.handle(context.Background(), map[string]any{
		"service": "xx", "action": "service_info",
	}); err == nil || !strings.Contains(err.Error(), "fi, po") {
		t.Errorf("unknown service must list the valid ones, got %v", err)
	}

	for _, p := range paths {
		if strings.Contains(p, "/fi/") {
			t.Errorf("fi was never used but got request %s", p)
		}
	}
}

func TestParseServicesRejectsBadInput(t *testing.T) {
	for name, raw := range map[string]string{
		"no json":       `fi=/fi`,
		"empty":         `[]`,
		"bad name":      `[{"name":"f i","url":"https://x"}]`,
		"duplicate":     `[{"name":"a","url":"https://x"},{"name":"a","url":"https://y"}]`,
		"no scheme":     `[{"name":"a","url":"sap.local/odata"}]`,
		"relative only": `[{"name":"a","url":"/odata"}]`, // no base URL given
	} {
		if _, err := ParseServices(raw, ""); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}

	s, err := ParseServices(`[{"name":"a","url":"/sap/opu/odata/sap/X"}]`, "https://gw:8443/")
	if err != nil || s[0].URL != "https://gw:8443/sap/opu/odata/sap/X" {
		t.Errorf("relative url not joined: %+v %v", s, err)
	}
}

// SPDX-License-Identifier: MIT

package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/zmcp/odata-mcp/internal/config"
	"github.com/zmcp/odata-mcp/internal/constants"
	"github.com/zmcp/odata-mcp/internal/mcp"
)

// ServiceEntry is one OData service of a multi-service server (ODATA_SERVICES).
type ServiceEntry struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	Description string `json:"description"`
}

var serviceNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// ParseServices reads the ODATA_SERVICES JSON array. A url starting with "/"
// is appended to baseURL, so services on one SAP gateway only need their path.
func ParseServices(raw, baseURL string) ([]ServiceEntry, error) {
	var services []ServiceEntry
	if err := json.Unmarshal([]byte(raw), &services); err != nil {
		return nil, fmt.Errorf("ODATA_SERVICES is not a valid JSON array: %w", err)
	}
	if len(services) == 0 {
		return nil, fmt.Errorf("ODATA_SERVICES contains no service")
	}
	seen := map[string]bool{}
	for i := range services {
		s := &services[i]
		if !serviceNamePattern.MatchString(s.Name) {
			return nil, fmt.Errorf("ODATA_SERVICES[%d]: name %q must match [A-Za-z0-9_-]+", i, s.Name)
		}
		if seen[s.Name] {
			return nil, fmt.Errorf("ODATA_SERVICES: name %q is used twice", s.Name)
		}
		seen[s.Name] = true
		if strings.HasPrefix(s.URL, "/") {
			if baseURL == "" {
				return nil, fmt.Errorf("ODATA_SERVICES[%s]: relative url %q needs ODATA_BASE_URL", s.Name, s.URL)
			}
			s.URL = strings.TrimRight(baseURL, "/") + s.URL
		}
		if !strings.HasPrefix(s.URL, "http://") && !strings.HasPrefix(s.URL, "https://") {
			return nil, fmt.Errorf("ODATA_SERVICES[%s]: url %q must start with http(s):// or /", s.Name, s.URL)
		}
	}
	return services, nil
}

// MultiBridge serves several OData services through one universal tool.
// Each service has its own lazy ODataMCPBridge: its metadata is loaded on the
// first call, so one unreachable service never blocks the others.
type MultiBridge struct {
	server   *mcp.Server
	services []ServiceEntry
	bridges  map[string]*ODataMCPBridge // read-only after construction
}

// NewMultiBridge builds one sub-bridge per service; nothing is fetched yet.
func NewMultiBridge(cfg *config.Config, services []ServiceEntry) *MultiBridge {
	m := &MultiBridge{
		server:   mcp.NewServer(constants.MCPServerName, constants.MCPServerVersion),
		services: services,
		bridges:  make(map[string]*ODataMCPBridge, len(services)),
	}
	if cfg.ProtocolVersion != "" {
		m.server.SetProtocolVersion(cfg.ProtocolVersion)
	}
	for _, s := range services {
		sub := *cfg // ponytail: Kopie je Service, nur die URL unterscheidet sich
		sub.ServiceURL = s.URL
		sub.UniversalTool = true
		m.bridges[s.Name] = NewLazyODataMCPBridge(&sub)
	}
	m.registerTool()
	return m
}

func (m *MultiBridge) registerTool() {
	names := make([]string, len(m.services))
	var sb strings.Builder
	sb.WriteString("Query SAP OData services. Pick the service by its description:\n")
	for i, s := range m.services {
		names[i] = s.Name
		sb.WriteString(fmt.Sprintf("  %s - %s\n", s.Name, s.Description))
	}
	sb.WriteString(`
Start with action="service_info" to see a service's entity sets and functions.

Actions:
  service_info - entity sets and functions of the service (no target)
  list   - Query entities with filter/select/expand/orderby/top/skip
  get    - Retrieve single entity by key
  create - Create new entity
  update - Update existing entity (method: PUT|PATCH|MERGE)
  delete - Delete entity by key
  count  - Count entities matching filter
  search - Full-text search (if supported)
  call   - Execute function/action

Examples:
  service="` + names[0] + `" action="service_info"
  service="` + names[0] + `" action="list" target="<EntitySet>" params={"filter":"...","top":10}
  service="` + names[0] + `" action="get" target="<EntitySet>" params={"key":{"ID":"..."}}
`)

	tool := &mcp.Tool{
		Name:        "Query_OData",
		Description: sb.String(),
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"service": map[string]any{
					"type":        "string",
					"description": "OData service to use (see tool description)",
					"enum":        names,
				},
				"action": map[string]any{
					"type":        "string",
					"description": "Operation: list|get|create|update|delete|count|search|call|service_info",
					"enum":        []string{"list", "get", "create", "update", "delete", "count", "search", "call", "service_info"},
				},
				"target": map[string]any{
					"type":        "string",
					"description": "Entity set name or function name. Not needed for service_info",
				},
				"params": map[string]any{
					"type":        "object",
					"description": "Action-specific parameters (filter, select, expand, orderby, top, skip, key, data, method)",
				},
			},
			"required": []string{"service", "action"},
		},
	}
	m.server.AddTool(tool, m.handle)
}

func (m *MultiBridge) handle(ctx context.Context, args map[string]any) (any, error) {
	name, _ := args["service"].(string)
	b, ok := m.bridges[name]
	if !ok {
		valid := make([]string, len(m.services))
		for i, s := range m.services {
			valid[i] = s.Name
		}
		return nil, fmt.Errorf("unknown service %q (valid: %s)", name, strings.Join(valid, ", "))
	}
	if err := b.EnsureInitialized(); err != nil {
		return nil, fmt.Errorf("OData service %q not available: %w", name, err)
	}
	return b.handleUniversalTool(ctx, args)
}

// GetServer returns the MCP server that carries the shared tool.
func (m *MultiBridge) GetServer() *mcp.Server { return m.server }

// EnsureInitialized is a no-op: services load lazily on their first call.
func (m *MultiBridge) EnsureInitialized() error { return nil }

// Run starts the MCP server.
func (m *MultiBridge) Run() error { return m.server.Run() }

// Stop stops the MCP server.
func (m *MultiBridge) Stop() { m.server.Stop() }

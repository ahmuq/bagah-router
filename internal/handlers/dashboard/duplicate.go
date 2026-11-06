package dashboard

import (
	json "encoding/json/v2"
	"strings"

	"9router/proxy/internal/models"
	"9router/proxy/internal/providers"
)

// findDuplicateConnection returns the existing connection that holds the same
// account identity as the one being created, or nil when there is none.
// The second return value is that connection's parsed data blob, so the caller
// can report which identity matched without re-reading the row.
func (h *DashboardHandler) findDuplicateConnection(provider string, dataMap map[string]any) (*models.ProviderConnection, map[string]any) {
	incoming := providers.IdentityOf(provider, dataMap)
	if incoming.Kind == "" {
		return nil, nil
	}
	conns, err := h.Repo.GetProviderConnections("", false)
	if err != nil {
		return nil, nil
	}
	for _, c := range conns {
		if c == nil || c.ID == "" {
			continue
		}
		// Only compare within the same provider: two providers may legitimately
		// hold the same Google account, and they are not duplicates of each
		// other.
		if providers.ResolveAlias(c.Provider) != providers.ResolveAlias(provider) {
			continue
		}
		var existing map[string]any
		if strings.TrimSpace(c.Data) == "" {
			continue
		}
		if err := json.Unmarshal([]byte(c.Data), &existing); err != nil {
			continue
		}
		if providers.SameIdentity(incoming, providers.IdentityOf(c.Provider, existing)) {
			return c, existing
		}
	}
	return nil, nil
}

// connectionDisplayName is the label shown to the operator for a connection.
func connectionDisplayName(c *models.ProviderConnection) string {
	if c == nil {
		return ""
	}
	if c.Name != nil && strings.TrimSpace(*c.Name) != "" {
		return *c.Name
	}
	if c.Email != nil && strings.TrimSpace(*c.Email) != "" {
		return *c.Email
	}
	return c.Provider
}

package handlers

import (
	"testing"

	"9router/proxy/internal/db"
)

// The client and client-IP dimensions read two stored fields: clientKey on the
// row, and clientIp inside the meta JSON. A fold that ignores either leaves the
// dashboard's new options empty without failing anything else, so both are
// pinned here.
func TestApplyRawAggregate_ClientAndClientIP(t *testing.T) {
	agg := newRawAggregate()
	agg.foldRow(db.UsageHistoryRow{
		Timestamp:        "2026-03-01T10:00:00Z",
		Provider:         "claude",
		Model:            "claude-opus-5-5",
		ClientKey:        "sk-ab…1234",
		Meta:             `{"clientIp":"203.0.113.9"}`,
		PromptTokens:     100,
		CompletionTokens: 20,
		Cost:             0.01,
	})
	agg.foldRow(db.UsageHistoryRow{
		Timestamp:        "2026-03-01T10:01:00Z",
		Provider:         "claude",
		Model:            "claude-opus-5-5",
		Meta:             `{}`, // no client key, no address
		PromptTokens:     10,
		CompletionTokens: 2,
		Cost:             0.001,
	})

	resp := &UsageStatsResponse{
		ByProvider: map[string]ProviderUsageItem{},
		ByModel:    map[string]ModelUsageItem{},
		ByAccount:  map[string]AccountUsageItem{},
		ByApiKey:   map[string]ApiKeyUsageItem{},
		ByEndpoint: map[string]EndpointUsageItem{},
		ByClient:   map[string]ClientUsageItem{},
		ByClientIp: map[string]ClientUsageItem{},
	}
	applyRawAggregate(resp, agg, nil, nil, nil)

	client, ok := resp.ByClient["sk-ab…1234"]
	if !ok || client.Requests != 1 || client.PromptTokens != 100 {
		t.Fatalf("byClient = %+v, want one request with 100 prompt tokens", resp.ByClient)
	}
	if _, ok := resp.ByClient["local-no-key"]; !ok {
		t.Error("the keyless row did not land in local-no-key")
	}
	ip, ok := resp.ByClientIp["203.0.113.9"]
	if !ok || ip.Requests != 1 || ip.Cost <= 0 {
		t.Fatalf("byClientIp = %+v, want 203.0.113.9 with one request", resp.ByClientIp)
	}
	if len(resp.ByClientIp) != 1 {
		t.Errorf("rows without an address must not be bucketed, got %v", resp.ByClientIp)
	}
}

package providers

import "testing"

// The operator override exists because the catalog is a guess for providers
// that do not publish their limits. It must win over every source, survive an
// alias, and disappear cleanly when cleared.
func TestModelLimitsOverrideOutranksCatalog(t *testing.T) {
	ClearAllModelLimitsOverrides()
	t.Cleanup(ClearAllModelLimitsOverrides)

	const provider, model = "claude", "claude-opus-5-5"
	before := GetCapabilitiesDetailForModel(provider, model)
	if before.ContextWindow == 0 || before.MaxOutput == 0 {
		t.Fatalf("fixture has no catalog limits: %d/%d", before.ContextWindow, before.MaxOutput)
	}

	SetModelLimitsOverride(provider, model, 200000, 32000)
	got := GetCapabilitiesDetailForModel(provider, model)
	if got.ContextWindow != 200000 || got.MaxOutput != 32000 {
		t.Errorf("override = %d/%d, want 200000/32000", got.ContextWindow, got.MaxOutput)
	}

	// The cached capability block must not keep publishing the old number.
	if flat := GetCapabilitiesForModel(provider, model); flat.ContextWindow != 200000 {
		t.Errorf("GetCapabilitiesForModel = %d, want the override 200000", flat.ContextWindow)
	}

	// A zero on one field leaves that field to the catalog.
	SetModelLimitsOverride(provider, model, 200000, 0)
	got = GetCapabilitiesDetailForModel(provider, model)
	if got.ContextWindow != 200000 {
		t.Errorf("context window = %d, want 200000", got.ContextWindow)
	}
	if got.MaxOutput != before.MaxOutput {
		t.Errorf("max output = %d, want the catalog %d", got.MaxOutput, before.MaxOutput)
	}

	ClearModelLimitsOverride(provider, model)
	after := GetCapabilitiesDetailForModel(provider, model)
	if after.ContextWindow != before.ContextWindow || after.MaxOutput != before.MaxOutput {
		t.Errorf("cleared limits = %d/%d, want the catalog %d/%d",
			after.ContextWindow, after.MaxOutput, before.ContextWindow, before.MaxOutput)
	}
}

// The dashboard saves under the storage prefix it renders ("cc"); the caps
// route resolves the canonical id first. One override has to answer both.
func TestModelLimitsOverrideFollowsAlias(t *testing.T) {
	ClearAllModelLimitsOverrides()
	t.Cleanup(ClearAllModelLimitsOverrides)

	alias := ""
	for from, to := range ProviderAliasMap {
		if to == "claude" && from != "claude" {
			alias = from
			break
		}
	}
	if alias == "" {
		t.Skip("no alias registered for claude on this build")
	}

	const model = "claude-opus-5-5"
	SetModelLimitsOverride(alias, model, 123456, 4096)

	if got := GetCapabilitiesDetailForModel("claude", model); got.ContextWindow != 123456 || got.MaxOutput != 4096 {
		t.Errorf("canonical lookup = %d/%d, want 123456/4096", got.ContextWindow, got.MaxOutput)
	}
	if got := GetCapabilitiesDetailForModel(alias, model); got.ContextWindow != 123456 || got.MaxOutput != 4096 {
		t.Errorf("alias lookup = %d/%d, want 123456/4096", got.ContextWindow, got.MaxOutput)
	}

	ClearModelLimitsOverride(alias, model)
	if _, ok := ModelLimitsOverride("claude", model); ok {
		t.Error("clearing under the alias left the canonical override behind")
	}
}

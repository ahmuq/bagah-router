package providers

import "testing"

// An override may correct capabilities as well as limits, and a nil flag keeps
// the catalog's answer: fixing a context window must not turn vision off.
func TestCapsOverrideFlags(t *testing.T) {
	ClearAllModelLimitsOverrides()
	t.Cleanup(ClearAllModelLimitsOverrides)

	const provider, model = "claude", "claude-opus-5-5"
	before := GetCapabilitiesDetailForModel(provider, model)
	if !before.Vision {
		t.Fatalf("fixture lost vision; cannot test the override")
	}

	visionOff := false
	SetModelCapsOverrideFields(provider, model, 0, 0, &visionOff, nil, nil, nil, nil)
	got := GetCapabilitiesDetailForModel(provider, model)
	if got.Vision {
		t.Error("vision override false was ignored")
	}
	if got.ContextWindow != before.ContextWindow {
		t.Errorf("context window = %d, want the catalog's %d", got.ContextWindow, before.ContextWindow)
	}

	visionOn := true
	SetModelCapsOverrideFields(provider, model, 0, 0, &visionOn, nil, nil, nil, nil)
	if !GetCapabilitiesDetailForModel(provider, model).Vision {
		t.Error("vision override true was ignored")
	}
	ClearModelLimitsOverride(provider, model)
}

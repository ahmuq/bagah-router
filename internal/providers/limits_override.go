package providers

import "sync"

/*
 * Operator limits: the numbers an operator knows better than the catalog.
 *
 * The catalog's context window and output ceiling are the gateway's best guess
 * for a provider: the static registry for a known model, the synced models.dev
 * figures for anything else, and a 128k floor when neither answers. A provider
 * that sells the same weights with a smaller window — or a compatible node
 * whose model id matches nothing — is exactly where that guess is wrong, and
 * until now the only fix was editing a table and rebuilding the binary.
 *
 * An override is stored per (provider, model) and wins over every catalog
 * source, including a custom model row's own declaration. It is not a custom
 * model: the catalog entry stays the catalog entry, and clearing the override
 * restores whatever the chain below says. That is the difference the
 * static-catalog refusal in SetCustomModelCaps protects, and this map does not
 * weaken it — it is an explicit operator declaration, not a shadow catalog.
 */

const limitsKeySep = "||"

// capsOverride is one endpoint's operator declaration. The capability flags
// are pointers because "not specified" and "off" are different answers: an
// operator fixing a context window must not accidentally clear vision.
type capsOverride struct {
	ContextWindow int   `json:"contextWindow,omitempty"`
	MaxOutput     int   `json:"maxOutput,omitempty"`
	Vision        *bool `json:"vision,omitempty"`
	Search        *bool `json:"search,omitempty"`
	Reasoning     *bool `json:"reasoning,omitempty"`
	Jailbreak     *bool `json:"jailbreak,omitempty"`
	Tools         *bool `json:"tools,omitempty"`
}

var (
	limitsOverrideMu sync.RWMutex
	limitsOverrides  = map[string]capsOverride{}
)

func limitsKey(provider, model string) string {
	return provider + limitsKeySep + model
}

// SetModelLimitsOverride records the operator's ceiling for one endpoint.
// A zero on either field leaves that field to the catalog.
//
// The value is stored under both the id it was saved with (the dashboard's
// storage prefix, "cc") and its canonical alias ("claude"): the caps route
// resolves the alias before it reads, while a dispatch may see either.
func SetModelLimitsOverride(provider, model string, contextWindow, maxOutput int) {
	override := capsOverride{ContextWindow: contextWindow, MaxOutput: maxOutput}
	SetModelCapsOverride(provider, model, override)
}

// SetModelCapsOverrideFields stores the operator's declaration from plain
// values. Nil flags mean "leave the catalog's answer"; limits of zero do too.
func SetModelCapsOverrideFields(
	provider, model string,
	contextWindow, maxOutput int,
	vision, search, reasoning, jailbreak, tools *bool,
) {
	SetModelCapsOverride(provider, model, capsOverride{
		ContextWindow: contextWindow,
		MaxOutput:     maxOutput,
		Vision:        vision,
		Search:        search,
		Reasoning:     reasoning,
		Jailbreak:     jailbreak,
		Tools:         tools,
	})
}

// SetModelCapsOverride stores the operator's full declaration, limits included.
func SetModelCapsOverride(provider, model string, override capsOverride) {
	if provider == "" || model == "" {
		return
	}
	limitsOverrideMu.Lock()
	limitsOverrides[limitsKey(provider, model)] = override
	if canonical := ResolveAlias(provider); canonical != provider {
		limitsOverrides[limitsKey(canonical, model)] = override
	}
	limitsOverrideMu.Unlock()
	// The resolved capability block is cached, so a fresh number must drop the
	// cache or the next /v1/models read keeps publishing the old one.
	InvalidateCapabilitiesCache()
}

// ClearModelLimitsOverride removes the override, restoring the catalog chain.
func ClearModelLimitsOverride(provider, model string) {
	if provider == "" || model == "" {
		return
	}
	limitsOverrideMu.Lock()
	delete(limitsOverrides, limitsKey(provider, model))
	if canonical := ResolveAlias(provider); canonical != provider {
		delete(limitsOverrides, limitsKey(canonical, model))
	}
	limitsOverrideMu.Unlock()
	InvalidateCapabilitiesCache()
}

// ClearAllModelLimitsOverrides drops every override. Used by the boot loader
// before it republishes the stored rows, and by tests.
func ClearAllModelLimitsOverrides() {
	limitsOverrideMu.Lock()
	limitsOverrides = map[string]capsOverride{}
	limitsOverrideMu.Unlock()
	InvalidateCapabilitiesCache()
}

// ModelLimitsOverride reads the override for one model, if any.
//
// The lookup tries the provider id it was given and its canonical alias, since
// the dashboard saves under the storage prefix it renders ("cc") while a
// dispatch may resolve the canonical id ("claude").
func ModelLimitsOverride(provider, model string) (capsOverride, bool) {
	if provider == "" || model == "" {
		return capsOverride{}, false
	}
	limitsOverrideMu.RLock()
	defer limitsOverrideMu.RUnlock()
	if caps, ok := limitsOverrides[limitsKey(provider, model)]; ok {
		return caps, true
	}
	if canonical := ResolveAlias(provider); canonical != provider {
		if caps, ok := limitsOverrides[limitsKey(canonical, model)]; ok {
			return caps, true
		}
	}
	return capsOverride{}, false
}

// applyLimitsOverride replaces the two numbers the catalog resolved. A zero in
// the override means "leave this field alone", so an operator can fix only the
// context window without also asserting an output ceiling.
func applyLimitsOverride(provider, model string, caps *Capabilities) {
	override, ok := ModelLimitsOverride(provider, model)
	if !ok {
		return
	}
	if override.ContextWindow > 0 {
		caps.ContextWindow = override.ContextWindow
	}
	if override.MaxOutput > 0 {
		caps.MaxOutput = override.MaxOutput
	}
	// Flags are applied as written, including `false`: an operator who turns
	// vision off for an endpoint means it, and a pointer is what makes that
	// distinguishable from "not set".
	if override.Vision != nil {
		caps.Vision = *override.Vision
	}
	if override.Search != nil {
		caps.Search = *override.Search
	}
	if override.Reasoning != nil {
		caps.Reasoning = *override.Reasoning
	}
	if override.Jailbreak != nil {
		caps.Jailbreak = *override.Jailbreak
	}
	if override.Tools != nil {
		caps.Tools = *override.Tools
	}
}

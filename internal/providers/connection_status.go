package providers

// Connection status vocabulary, mirroring the upstream Next.js 9router
// connection lifecycle (`src/sse/services/auth.js`). These strings are
// persisted in `providerConnections.data.testStatus` and read back by the
// dashboard, so the spelling has to stay byte-identical to upstream.
//
// Only the value this tree writes today is declared here; the wider
// effective-status helpers live with the dashboard in upstream.
const (
	// StatusReauthRequired marks a connection whose OAuth grant is gone for
	// good: the provider refused the refresh in a way only a re-login can
	// repair (401, or 400 invalid_grant / refresh_token_reused). The account is
	// parked by the OAuth cooldown and reports this status until a successful
	// refresh proves the credential works again.
	StatusReauthRequired = "reauth_required"
)

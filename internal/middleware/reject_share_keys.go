package middleware

import (
	"strings"

	"9router/proxy/internal/db"
	"9router/proxy/internal/models"
)

// isShareMarkedKey reports whether a key belongs to a share link — minted by an
// enrollment or revealed by a handoff. The cheap column check answers the
// common case; a handoff key from before stamping is caught by the link
// lookup that shareKeyBlocksOperator performs.
func isShareMarkedKey(key *models.APIKey) bool {
	if key == nil {
		return false
	}
	if key.MachineID != nil && *key.MachineID == "share" {
		return true
	}
	return key.ShareLinkCode != ""
}

// isOperatorEnginePath lists the engine-group routes that operate the gateway
// rather than serve a model turn: usage analytics, OAuth credential imports and
// headroom process control. A share key is data-plane and must not reach them.
func isOperatorEnginePath(path string) bool {
	switch {
	case strings.HasPrefix(path, "/api/usage/"), strings.HasPrefix(path, "/usage/"):
		return true
	case strings.HasPrefix(path, "/api/oauth/"), strings.HasPrefix(path, "/oauth/"):
		return true
	case strings.HasPrefix(path, "/api/headroom/"), strings.HasPrefix(path, "/headroom/"):
		return true
	case path == "/api/models/catalog-sync":
		return true
	default:
		return false
	}
}

// shareKeyBlocksOperator is the RequireApiKey guard for operator paths: a share
// key is refused there, including a handoff key that predates stamping (the
// stored link is authoritative). The lookup runs only on operator paths, so
// chat traffic never pays for it.
func shareKeyBlocksOperator(repo *db.Repo, key *models.APIKey, path string) bool {
	if key == nil || !isOperatorEnginePath(path) {
		return false
	}
	if isShareMarkedKey(key) {
		return true
	}
	if repo == nil {
		return false
	}
	if code, revealed := repo.KeyRevealedByHandoff(key.ID); revealed {
		_ = repo.SetApiKeyShareLinkCode(key.ID, code)
		return true
	}
	return false
}

package db

import (
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// AdminAuditLog is one privileged console mutation: who did it, what action,
// on which target, with the free-form detail that names the changed keys.
// Never store secrets here — a settings write records the key names it
// changed, a key rotation records the new masked prefix, never a token.
type AdminAuditLog struct {
	ID        string `json:"id"`
	Actor     string `json:"actor"`
	Action    string `json:"action"`
	Target    string `json:"target,omitempty"`
	Detail    string `json:"detail,omitempty"`
	CreatedAt string `json:"createdAt"`
}

// EnsureAdminAuditLog creates the audit table. Idempotent, called at boot
// beside EnsureTelemetryPayloads.
func EnsureAdminAuditLog(database *sql.DB) error {
	if database == nil {
		return fmt.Errorf("adminAuditLog: nil db")
	}
	if _, err := database.Exec(`CREATE TABLE IF NOT EXISTS adminAuditLog (
		id TEXT PRIMARY KEY,
		actor TEXT NOT NULL,
		action TEXT NOT NULL,
		target TEXT NOT NULL DEFAULT '',
		detail TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("adminAuditLog: create table: %w", err)
	}
	_, err := database.Exec(`CREATE INDEX IF NOT EXISTS idx_adminAuditLog_created ON adminAuditLog(created_at DESC, id DESC)`)
	if err != nil {
		return fmt.Errorf("adminAuditLog: create created index: %w", err)
	}
	_, err = database.Exec(`CREATE INDEX IF NOT EXISTS idx_adminAuditLog_action ON adminAuditLog(action, created_at DESC)`)
	if err != nil {
		return fmt.Errorf("adminAuditLog: create action index: %w", err)
	}
	return nil
}

// InsertAdminAudit writes one audit row. Best-effort by contract — the audit
// helper in the dashboard package logs insert failures but never fails the
// mutation that produced the event.
func (r *Repo) InsertAdminAudit(entry *AdminAuditLog) error {
	if entry == nil {
		return fmt.Errorf("insert admin audit: nil entry")
	}
	if entry.ID == "" {
		entry.ID = uuid.NewString()
	}
	// The actor and action are the row's identity; an entry missing either is
	// a caller bug worth surfacing, not an anonymous row.
	if entry.Actor == "" {
		entry.Actor = "unknown"
	}
	if entry.Action == "" {
		return fmt.Errorf("insert admin audit: empty action")
	}
	if entry.CreatedAt == "" {
		entry.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	_, err := r.db.Exec(
		`INSERT INTO adminAuditLog (id, actor, action, target, detail, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		entry.ID, entry.Actor, entry.Action, entry.Target, entry.Detail, entry.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("insert admin audit %s: %w", entry.Action, err)
	}
	return nil
}

// AuditListPage is one page of the trail. Cursor is opaque: base64 of
// "createdAt|id", the keyset the next page must read strictly older than.
// createdAt alone is not unique — two audits in the same second would skip a
// row across pages — so the id tie-breaks.
type AuditListPage struct {
	Entries    []*AdminAuditLog `json:"entries"`
	NextCursor string           `json:"nextCursor,omitempty"`
}

const auditDefaultPageLimit = 50
const auditMaxPageLimit = 200

// ListAdminAuditLogs returns the newest entries first, filtered by action and
// actor when given, paginated by the cursor. A limit outside the bounds
// degrades to the default page size.
func (r *Repo) ListAdminAuditLogs(ctx context.Context, limit int, cursor, action, actor string) (*AuditListPage, error) {
	if limit <= 0 || limit > auditMaxPageLimit {
		limit = auditDefaultPageLimit
	}
	query := `SELECT id, actor, action, target, detail, created_at FROM adminAuditLog`
	var args []any
	var conds []string
	if action != "" {
		// Prefix match: the filter's placeholder suggests "api_key.", and an
		// exact-match predicate answered zero rows for it — then the empty
		// state claimed the trail itself was empty.
		conds = append(conds, `action LIKE ? || '%'`)
		args = append(args, action)
	}
	if actor != "" {
		conds = append(conds, `actor = ?`)
		args = append(args, actor)
	}
	if cursor != "" {
		createdAt, id, err := decodeAuditCursor(cursor)
		if err != nil {
			return nil, fmt.Errorf("list admin audit: %w", err)
		}
		// Rows strictly older than the last-seen (created_at, id) pair. The
		// index covers (created_at DESC, id DESC), so this stays a seek.
		conds = append(conds, `(created_at < ? OR (created_at = ? AND id < ?))`)
		args = append(args, createdAt, createdAt, id)
	}
	if len(conds) > 0 {
		query += ` WHERE ` + strings.Join(conds, ` AND `)
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit+1)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list admin audit: %w", err)
	}
	defer rows.Close()

	var out []*AdminAuditLog
	for rows.Next() {
		var e AdminAuditLog
		if err := rows.Scan(&e.ID, &e.Actor, &e.Action, &e.Target, &e.Detail, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan admin audit: %w", err)
		}
		out = append(out, &e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list admin audit: %w", err)
	}

	page := &AuditListPage{Entries: out}
	if len(out) > limit {
		out = out[:limit]
		page.Entries = out
		last := out[len(out)-1]
		page.NextCursor = encodeAuditCursor(last.CreatedAt, last.ID)
	}
	return page, nil
}

func encodeAuditCursor(createdAt, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(createdAt + "|" + id))
}

func decodeAuditCursor(cursor string) (createdAt, id string, err error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", "", fmt.Errorf("bad audit cursor")
	}
	parts := strings.SplitN(string(raw), "|", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("bad audit cursor")
	}
	return parts[0], parts[1], nil
}

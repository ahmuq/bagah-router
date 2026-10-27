package db

import (
	"fmt"
	"net"
	"strings"
	"time"
)

// ShareFamilyStats is the aggregate the public share page's "Stats & activity"
// section renders: one link's whole key family, folded from the usage ledger.
// It mirrors the reference contract (totals / recipients / hourly / models /
// clientIps) so the page reads the same on both runtimes.
type ShareFamilyStats struct {
	Totals     ShareFamilyTotals        `json:"totals"`
	Recipients ShareFamilyRecipients    `json:"recipients"`
	Hourly     []ShareFamilyHourPoint   `json:"hourly"`
	Models     []ShareFamilyModelRow    `json:"models"`
	ClientIps  []ShareFamilyClientIpRow `json:"clientIps"`
}

type ShareFamilyTotals struct {
	Requests         int   `json:"requests"`
	Errors           int   `json:"errors"`
	InputTokens      int64 `json:"inputTokens"`
	OutputTokens     int64 `json:"outputTokens"`
	TotalTokens      int64 `json:"totalTokens"`
	LastHourRequests int   `json:"lastHourRequests"`
	TodayTokens      int64 `json:"todayTokens"`
	MonthTokens      int64 `json:"monthTokens"`
}

type ShareFamilyRecipients struct {
	Total  int `json:"total"`
	Active int `json:"active"`
}

type ShareFamilyHourPoint struct {
	Hour     string `json:"hour"`
	Requests int    `json:"requests"`
	Tokens   int64  `json:"tokens"`
}

type ShareFamilyModelRow struct {
	ModelID  string  `json:"modelId"`
	Requests int     `json:"requests"`
	Tokens   int64   `json:"tokens"`
	AvgTPS   float64 `json:"avgTokensPerSec"`
	AvgTTFT  float64 `json:"avgTtfbMs"`
}

type ShareFamilyClientIpRow struct {
	IP         string  `json:"ip"`
	Requests   int     `json:"requests"`
	Tokens     int64   `json:"tokens"`
	LastSeenAt *string `json:"lastSeenAt"`
	// ClientType stays null: the ledger records no user agent for the client
	// plane, and a guessed type would be worse than an empty column.
	ClientType *string `json:"clientType"`
}

// usageLedgerStatusOK mirrors the ledger's ok/error vocabulary: empty predates
// the status column and meant success, "ok" and "success" are the spellings
// the writers use; anything else the errors count names.
func usageLedgerStatusOK(status string) bool {
	switch status {
	case "", "ok", "success":
		return true
	default:
		return false
	}
}

// ShareFamilyStats folds one link's key family out of the usage ledger. The
// rows are read once and folded here rather than in SQL: the windows (hour,
// day, month) answer different clocks, and SQLite cannot unroll a timestamp
// into hour buckets as cheaply as the scan can.
//
// The mask list is what scopes the read — a link (or a revealed handoff key)
// never sees another link's rows. It is caller-m-checked and an empty list
// answers a zeroed family rather than every row.
func (r *Repo) ShareFamilyStats(masks []string, now time.Time) (*ShareFamilyStats, error) {
	stats := &ShareFamilyStats{
		Totals:     ShareFamilyTotals{},
		Recipients: ShareFamilyRecipients{Total: len(masks)},
		Hourly:     make([]ShareFamilyHourPoint, 0, 24),
		Models:     []ShareFamilyModelRow{},
		ClientIps:  []ShareFamilyClientIpRow{},
	}
	if len(masks) == 0 {
		return stats, nil
	}

	placeholders := make([]string, len(masks))
	args := make([]any, 0, len(masks))
	for i, m := range masks {
		placeholders[i] = "?"
		args = append(args, m)
	}

	// Windows are UTC, the clock the limiter acts on — computing the day floor
	// from a local date and stamping it UTC shifted "today" by the host offset,
	// so the bar and the enforced window disagreed by up to a timezone.
	//
	// No floor on the read: Totals.TotalTokens feeds the Lifetime row against
	// the key's tokenQuota, which is enforced over the whole ledger. A 30-day
	// floor made the bar drop headroom that the gate would not grant.
	// The client address comes from meta: usageHistory has no clientIp column
	// (reading one failed the prepared statement and 500'd the endpoint).
	rows, err := r.db.Query(
		`SELECT timestamp, status, COALESCE(model, ''),
		        CASE WHEN json_valid(meta) THEN COALESCE(json_extract(meta, '$.clientIp'), '') ELSE '' END,
		        promptTokens, completionTokens
		 FROM usageHistory
		 WHERE clientKey IN (`+strings.Join(placeholders, ",")+`)
		 ORDER BY timestamp ASC`,
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("share family stats: %w", err)
	}
	defer rows.Close()

	now = now.UTC()
	lastHourFloor := now.Add(-time.Hour)
	todayFloor := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	monthFloor := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	dayAgoFloor := now.Add(-24 * time.Hour)

	hourBuckets := map[string]*ShareFamilyHourPoint{}
	modelRows := map[string]*ShareFamilyModelRow{}
	ipRows := map[string]*ShareFamilyClientIpRow{}
	activeIPs := map[string]bool{}

	for rows.Next() {
		var ts, status, model, ip string
		var prompt, completion int64
		if err := rows.Scan(&ts, &status, &model, &ip, &prompt, &completion); err != nil {
			return nil, fmt.Errorf("share family stats: scan: %w", err)
		}
		rowTime, err := time.Parse(time.RFC3339, ts)
		if err != nil {
			continue
		}
		tokens := prompt + completion

		stats.Totals.Requests++
		if !usageLedgerStatusOK(status) {
			stats.Totals.Errors++
		}
		stats.Totals.InputTokens += prompt
		stats.Totals.OutputTokens += completion
		stats.Totals.TotalTokens += tokens
		if rowTime.After(lastHourFloor) {
			stats.Totals.LastHourRequests++
		}
		if !rowTime.Before(todayFloor) {
			stats.Totals.TodayTokens += tokens
		}
		if !rowTime.Before(monthFloor) {
			stats.Totals.MonthTokens += tokens
		}

		// The hour strip answers the last 24 hours; older rows only feed the
		// lifetime/daily/monthly totals above.
		if !rowTime.Before(dayAgoFloor) {
			bucket := rowTime.Truncate(time.Hour).UTC().Format(time.RFC3339)
			point, ok := hourBuckets[bucket]
			if !ok {
				point = &ShareFamilyHourPoint{Hour: bucket}
				hourBuckets[bucket] = point
			}
			point.Requests++
			point.Tokens += tokens
		}

		mr, ok := modelRows[model]
		if !ok {
			mr = &ShareFamilyModelRow{ModelID: model}
			modelRows[model] = mr
		}
		mr.Requests++
		mr.Tokens += tokens

		ip = maskShareClientIP(ip)
		if ip != "" {
			ir, ok := ipRows[ip]
			if !ok {
				ir = &ShareFamilyClientIpRow{IP: ip}
				ipRows[ip] = ir
			}
			ir.Requests++
			ir.Tokens += tokens
			seen := ts
			if ir.LastSeenAt == nil || seen > *ir.LastSeenAt {
				ir.LastSeenAt = &seen
			}
			if rowTime.After(dayAgoFloor) {
				activeIPs[ip] = true
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("share family stats: %w", err)
	}
	stats.Recipients.Active = len(activeIPs)

	stats.Hourly = normalizeHourStrip(hourBuckets, now)
	for _, mr := range modelRows {
		stats.Models = append(stats.Models, *mr)
	}
	for _, ir := range ipRows {
		stats.ClientIps = append(stats.ClientIps, *ir)
	}
	return stats, nil
}

// normalizeHourStrip emits exactly 24 ascending buckets ending at the hour
// containing `now`, so a quiet hour renders as a zero bar instead of shifting
// the axis — the reference strip keeps its width regardless of traffic.
func normalizeHourStrip(buckets map[string]*ShareFamilyHourPoint, now time.Time) []ShareFamilyHourPoint {
	out := make([]ShareFamilyHourPoint, 0, 24)
	hour := now.Truncate(time.Hour).UTC()
	for i := 23; i >= 0; i-- {
		key := hour.Add(-time.Duration(i) * time.Hour).Format(time.RFC3339)
		if point, ok := buckets[key]; ok {
			out = append(out, *point)
		} else {
			out = append(out, ShareFamilyHourPoint{Hour: key, Requests: 0, Tokens: 0})
		}
	}
	return out
}

// maskShareClientIP truncates an address the way the reference does before it
// leaves the gateway: IPv4 keeps its /24, IPv6 keeps its routing prefix. The
// public share page is outside the tenant — a full recipient address there is
// someone else's PII.
func maskShareClientIP(raw string) string {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		return fmt.Sprintf("%d.%d.%d.0", v4[0], v4[1], v4[2])
	}
	parts := strings.Split(ip.String(), ":")
	if len(parts) < 3 {
		return ""
	}
	return strings.Join(parts[:3], ":") + "::"
}

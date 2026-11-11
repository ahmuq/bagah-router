package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"9router/proxy/internal/handlerutil"
)

// usageHistoryColumns is the projection every usageHistory reader shares.
const usageHistoryColumns = `SELECT timestamp, COALESCE(provider, ''), COALESCE(model, ''), COALESCE(connectionId, ''),
	       COALESCE(apiKey, ''), COALESCE(endpoint, ''), COALESCE(promptTokens, 0),
	       COALESCE(completionTokens, 0), COALESCE(cost, 0.0), COALESCE(status, 'ok'), COALESCE(tokens, '{}'),
	       COALESCE(clientKey, ''), COALESCE(meta, '{}')
		FROM usageHistory`

// The three usageHistory reads are named constants because
// usage_query_plan_test.go runs EXPLAIN QUERY PLAN against them. The plan is the
// contract: ordering by rowid forces a full scan that grows with the table and
// runs on the dashboard's 5-second poll, while `timestamp` is covered by
// idx_uh_ts. Keeping the SQL here means that test pins what these functions
// execute rather than a copy that could drift (#138).
const (
	usageHistorySinceQuery = usageHistoryColumns + `
		WHERE timestamp >= ?
		ORDER BY timestamp DESC
	`
	usageHistoryBetweenQuery = usageHistoryColumns + `
		WHERE timestamp > ? AND timestamp <= ?
		ORDER BY timestamp ASC
	`
	usageHistoryRecentQuery = usageHistoryColumns + `
		ORDER BY timestamp DESC
		LIMIT ?
	`
)

// GetUsageDaily returns the daily usage JSON data for a given date key.
func (r *Repo) GetUsageDaily(dateKey string) (string, error) {
	var data string
	err := r.db.QueryRow(`SELECT data FROM usageDaily WHERE dateKey = ?`, dateKey).Scan(&data)
	if err != nil {
		return "", fmt.Errorf("get daily usage %s: %w", dateKey, err)
	}
	return data, nil
}

// InsertUsageHistory logs a single request's token usage to the usageHistory table.
//
// clientKey is the CLIENT key that sent the request, masked, and it is what a
// per-key token budget is measured from (#365). It is a trailing variadic so the
// call sites that have no client attribution (migrations, fixtures) keep
// compiling unchanged: only the live request path knows the caller.
func (r *Repo) InsertUsageHistory(provider, model, connectionID, apiKey, endpoint string, promptTokens, completionTokens int, cost float64, status string, totalTokens int, meta string, tokensJSON string, clientKey ...string) error {
	attributedTo := ""
	if len(clientKey) > 0 {
		attributedTo = clientKey[0]
	}
	timestamp := time.Now().UTC().Format(time.RFC3339)
	_, err := r.db.Exec(
		`INSERT INTO usageHistory (timestamp, provider, model, connectionId, apiKey, clientKey, endpoint, promptTokens, completionTokens, cost, status, tokens, meta)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		timestamp, provider, model, connectionID, apiKey, attributedTo, endpoint, promptTokens, completionTokens, cost, status, tokensJSON, meta,
	)
	if err != nil {
		return fmt.Errorf("insert usage history: %w", err)
	}
	return nil
}

// UpsertUsageDaily inserts or replaces a daily usage aggregation record.
// The data parameter should be a JSON string matching the 9router-go daily aggregation format.
// NOTE: INSERT OR REPLACE is an atomic full-row replace of the pre-merged JSON
// blob. Merging happens in-process (see handlers/chat/usage.go dailyUsageMu), so
// concurrent writers from MULTIPLE processes can still clobber each other. This
// is documented as single-writer unless the aggregation moves SQL-side.
func (r *Repo) UpsertUsageDaily(dateKey string, data string) error {
	_, err := r.db.Exec(
		`INSERT OR REPLACE INTO usageDaily (dateKey, data) VALUES (?, ?)`,
		dateKey, data,
	)
	if err != nil {
		return fmt.Errorf("upsert daily usage %s: %w", dateKey, err)
	}
	return nil
}

// InsertRequestDetail logs a request detail record for the Recent Requests dashboard tab.
func (r *Repo) InsertRequestDetail(id, provider, model, connectionID, status string, data string) error {
	timestamp := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	_, err := r.db.Exec(
		`INSERT OR IGNORE INTO requestDetails (id, timestamp, provider, model, connectionId, status, data) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, timestamp, provider, model, connectionID, status, data,
	)
	if err != nil {
		return fmt.Errorf("insert request detail %s: %w", id, err)
	}
	return nil
}

// UsageHistoryRow represents a record from the usageHistory table.
type UsageHistoryRow struct {
	Timestamp        string
	Provider         string
	Model            string
	ConnectionID     string
	APIKey           string
	Endpoint         string
	PromptTokens     int
	CompletionTokens int
	Cost             float64
	Status           string
	Tokens           string
	// ClientKey is the masked key the caller authenticated with, and Meta is
	// the stored JSON that carries clientIp; together they are the "client" and
	// "client IP" dimensions of the usage breakdown.
	ClientKey string
	Meta      string
}

// GetUsageDailyRecent returns the most recent daily usage records up to limit.

func (r *Repo) GetUsageDailyRecent(limit int) ([]string, error) {
	rows, err := r.db.Query(`SELECT data FROM usageDaily ORDER BY dateKey DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("query recent usageDaily: %w", err)
	}
	defer rows.Close()

	var res []string
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, fmt.Errorf("scan usageDaily recent: %w", err)
		}
		res = append(res, data)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate usageDaily recent: %w", err)
	}
	return res, nil
}

// UsageDailyRow is one usageDaily row: the local date key plus its aggregate
// payload. The chart endpoint needs the key (the existing
// GetUsageDailyRecent drops it), so this keeps both.
type UsageDailyRow struct {
	DateKey string
	Data    string
}

// GetUsageDailyRange returns the most recent daily usage rows up to limit,
// newest first, each with its dateKey.
func (r *Repo) GetUsageDailyRange(limit int) ([]UsageDailyRow, error) {
	rows, err := r.db.Query(`SELECT dateKey, data FROM usageDaily ORDER BY dateKey DESC LIMIT ?`, limit) //nolint:noctx
	if err != nil {
		return nil, fmt.Errorf("query usageDaily range: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var res []UsageDailyRow
	for rows.Next() {
		var row UsageDailyRow
		if err := rows.Scan(&row.DateKey, &row.Data); err != nil {
			return nil, fmt.Errorf("scan usageDaily range: %w", err)
		}
		res = append(res, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate usageDaily range: %w", err)
	}
	return res, nil
}

// UsageGroupRow is one provider (or provider+model) aggregate over a time
// window, used by the usage dashboard's node-health table.
type UsageGroupRow struct {
	Provider         string
	Model            string
	Requests         int
	Errors           int
	PromptTokens     int
	CompletionTokens int
	Cost             float64
	LastUsed         string
}

const usageGroupStats = `
	COUNT(*) AS requests,
	SUM(CASE WHEN status NOT IN ('ok', 'success') THEN 1 ELSE 0 END) AS errors,
	COALESCE(SUM(promptTokens), 0) AS promptTokens,
	COALESCE(SUM(completionTokens), 0) AS completionTokens,
	COALESCE(SUM(cost), 0) AS cost,
	MAX(timestamp) AS lastUsed
`

func scanUsageGroupRows(rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}, op string) ([]UsageGroupRow, error) {
	var res []UsageGroupRow
	for rows.Next() {
		var row UsageGroupRow
		if err := rows.Scan(
			&row.Provider, &row.Model, &row.Requests, &row.Errors,
			&row.PromptTokens, &row.CompletionTokens, &row.Cost, &row.LastUsed,
		); err != nil {
			return nil, fmt.Errorf("scan usage group %s: %w", op, err)
		}
		res = append(res, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate usage group %s: %w", op, err)
	}
	return res, nil
}

// GetUsageGroupByProviderSince aggregates usageHistory per provider since the
// cutoff. The model column is a constant empty string: provider rows have no
// single model, and the shared scanner expects both key columns.
func (r *Repo) GetUsageGroupByProviderSince(since string) ([]UsageGroupRow, error) {
	rows, err := r.db.Query( //nolint:noctx,rowserrcheck
		`SELECT COALESCE(provider, ''), '', `+usageGroupStats+`
		   FROM usageHistory WHERE timestamp >= ? GROUP BY COALESCE(provider, '')`, since)
	if err != nil {
		return nil, fmt.Errorf("query usage group by provider: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanUsageGroupRows(rows, "provider")
}

// GetUsageGroupByModelSince aggregates usageHistory per provider+model since
// the cutoff.
func (r *Repo) GetUsageGroupByModelSince(since string) ([]UsageGroupRow, error) {
	rows, err := r.db.Query( //nolint:noctx,rowserrcheck
		`SELECT COALESCE(provider, ''), COALESCE(model, ''), `+usageGroupStats+`
		   FROM usageHistory WHERE timestamp >= ? GROUP BY COALESCE(provider, ''), COALESCE(model, '')`, since)
	if err != nil {
		return nil, fmt.Errorf("query usage group by model: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanUsageGroupRows(rows, "model")
}

// GetUsageTopModelSince returns the model that consumed the most tokens since
// the cutoff, with the provider it ran on. The aggregate runs in SQL: reading
// the window's rows into the process to fold them there cost a transfer of
// every row in the window for two numbers.
func (r *Repo) GetUsageTopModelSince(since string) (provider, model string, tokens int64, ok bool, err error) {
	err = r.db.QueryRow( //nolint:noctx
		`SELECT COALESCE(provider, ''), COALESCE(model, ''),
		        SUM(COALESCE(promptTokens, 0) + COALESCE(completionTokens, 0))
		   FROM usageHistory WHERE timestamp >= ?
		  GROUP BY COALESCE(provider, ''), COALESCE(model, '')
		  ORDER BY 3 DESC, 1, 2
		  LIMIT 1`, since).
		Scan(&provider, &model, &tokens)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", 0, false, nil
	}
	if err != nil {
		return "", "", 0, false, fmt.Errorf("query usage top model since %s: %w", since, err)
	}
	return provider, model, tokens, true, nil
}

// GetUsageCacheHitTotalsSince returns the cached and total input tokens of the
// window, as the cache-hit rate counts them.
//
// The counters live in the row's tokens JSON, so the read has to reach the
// row; it does that in SQL instead of in the process, because the process
// version shipped every row of the window — including the JSON payload — into
// memory to fold it there.
//
// The rules mirror the ones the row-level fold used:
//   - cached tokens are `cached_tokens`, and `cache_read_input_tokens` when
//     the first is zero;
//   - the input is the row's own promptTokens, and the JSON's prompt_tokens
//     when that column is zero;
//   - a request whose whole input is a cache read with no write is a
//     distorted import and stays out of both sums;
//   - the denominator is max(input, cached + writes), so a cache-exclusive
//     row counts its cached part.
func (r *Repo) GetUsageCacheHitTotalsSince(since string) (hit, total int64, err error) {
	err = r.db.QueryRow( //nolint:noctx
		`WITH raw AS (
		   SELECT COALESCE(promptTokens, 0) AS prompt_column,
		          CASE WHEN json_valid(tokens) THEN COALESCE(json_extract(tokens, '$.cached_tokens'), 0) ELSE 0 END AS cached_primary,
		          CASE WHEN json_valid(tokens) THEN COALESCE(json_extract(tokens, '$.cache_read_input_tokens'), 0) ELSE 0 END AS cached_read,
		          CASE WHEN json_valid(tokens) THEN COALESCE(json_extract(tokens, '$.cache_creation_input_tokens'), 0) ELSE 0 END AS creation,
		          CASE WHEN json_valid(tokens) THEN COALESCE(json_extract(tokens, '$.prompt_tokens'), 0) ELSE 0 END AS prompt_json
		     FROM usageHistory WHERE timestamp >= ?
		 ), resolved AS (
		   SELECT CASE WHEN cached_primary != 0 THEN cached_primary ELSE cached_read END AS cached,
		          CASE WHEN prompt_column != 0 THEN prompt_column ELSE prompt_json END AS prompt,
		          creation
		     FROM raw
		 ), counted AS (
		   SELECT cached, prompt, creation
		     FROM resolved
		    WHERE cached > 0 AND prompt > 0 AND NOT (cached = prompt AND creation <= 0)
		 )
		 SELECT COALESCE(SUM(cached), 0),
		        COALESCE(SUM(MAX(prompt, cached + creation)), 0)
		   FROM counted`, since).
		Scan(&hit, &total)
	if err != nil {
		return 0, 0, fmt.Errorf("query usage cache hit totals since %s: %w", since, err)
	}
	return hit, total, nil
}

// RequestDetailPerfRow is one latency observation from the requestDetails
// ring. The numbers are read out of the stored payload by SQL, so the read
// never ships the payload itself: a stored request carries the request
// messages and the response body, and the ring holds thousands of them, so
// fetching every payload made the node-health table scale with the size of
// the stored traffic rather than with the number of rows.
type RequestDetailPerfRow struct {
	Provider         string
	Model            string
	TTFTMs           int64
	TotalMs          int64
	CompletionTokens int64
	OutputTokens     int64
}

// requestDetailPerfSelect reads the latency and output numbers out of the
// stored payload. json_valid guards the extraction: a row whose payload is
// not JSON makes json_extract fail, and a broken row must read as "no
// observation" rather than take the whole read down.
const requestDetailPerfSelect = `
	SELECT COALESCE(provider, ''), COALESCE(model, ''),
	       CASE WHEN json_valid(data) THEN COALESCE(json_extract(data, '$.latency.ttft'), 0) ELSE 0 END,
	       CASE WHEN json_valid(data) THEN COALESCE(json_extract(data, '$.latency.total'), 0) ELSE 0 END,
	       CASE WHEN json_valid(data) THEN COALESCE(json_extract(data, '$.tokens.completion_tokens'), 0) ELSE 0 END,
	       CASE WHEN json_valid(data) THEN COALESCE(json_extract(data, '$.tokens.output_tokens'), 0) ELSE 0 END
	FROM requestDetails`

// GetRequestDetailPerf returns the latency observation of every request
// detail. The ring is retention-bounded, so this stays cheap; it is the
// gateway's only source of per-request latency for the node-health table.
func (r *Repo) GetRequestDetailPerf() ([]RequestDetailPerfRow, error) {
	rows, err := r.db.Query(requestDetailPerfSelect) //nolint:noctx
	if err != nil {
		return nil, fmt.Errorf("query request detail perf: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var res []RequestDetailPerfRow
	for rows.Next() {
		var row RequestDetailPerfRow
		if err := rows.Scan(&row.Provider, &row.Model, &row.TTFTMs, &row.TotalMs,
			&row.CompletionTokens, &row.OutputTokens); err != nil {
			return nil, fmt.Errorf("scan request detail perf: %w", err)
		}
		res = append(res, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate request detail perf: %w", err)
	}
	return res, nil
}

// ModelLatencyAgg is one model's mean responsiveness over the retained window.
// Either average may be zero — a model whose responses never reported a
// first-token time has a total but no TTFT — so a consumer must read the
// Samples count alongside the numbers rather than treating zero as "fast".
type ModelLatencyAgg struct {
	Provider string
	Model    string
	TTFTMs   int64
	TotalMs  int64
	Samples  int64
}

// GetModelLatency aggregates the requestDetails ring into one mean-latency row
// per provider/model pair. It lives beside the read it summarises so the two
// cannot disagree about what a buffered flush means: the node-health table
// folds the same rows in the handler, and a second implementation of that fold
// would drift the moment either changed its mind.
//
// The aggregation is done in Go rather than SQL because the fold has a rule a
// query cannot express cheaply — a burst faster than 300 tok/s is a buffered
// flush, so the end-to-end total is the honest duration there, and dampening it
// keeps fast-but-honest streams from reading as slow ones.
func (r *Repo) GetModelLatency() ([]ModelLatencyAgg, error) {
	rows, err := r.GetRequestDetailPerf()
	if err != nil {
		return nil, err
	}
	type acc struct {
		total, count    int64
		ttft, ttftCount int64
	}
	byKey := make(map[string]*acc, len(rows))
	keyOf := func(provider, model string) string { return provider + "|" + model }
	for _, row := range rows {
		if row.TotalMs <= 0 {
			continue
		}
		k := keyOf(row.Provider, row.Model)
		a := byKey[k]
		if a == nil {
			a = &acc{}
			byKey[k] = a
		}
		a.total += row.TotalMs
		a.count++
		if row.TTFTMs > 0 {
			a.ttft += row.TTFTMs
			a.ttftCount++
		}
	}
	out := make([]ModelLatencyAgg, 0, len(byKey))
	for k, a := range byKey {
		provider, model := k, ""
		for i := range len(k) {
			if k[i] == '|' {
				provider, model = k[:i], k[i+1:]
				break
			}
		}
		agg := ModelLatencyAgg{Provider: provider, Model: model, Samples: a.count}
		if a.count > 0 {
			agg.TotalMs = a.total / a.count
		}
		if a.ttftCount > 0 {
			agg.TTFTMs = a.ttft / a.ttftCount
		}
		out = append(out, agg)
	}
	return out, nil
}

// UsageChartRow is one usageHistory row as the chart needs it: the bucket
// timestamp, the model the family split is derived from, and the token and
// cost totals. The chart reads no other column — in particular not the tokens
// JSON — so it gets its own projection instead of the wide one the stats
// readers share.
type UsageChartRow struct {
	Timestamp        string
	Model            string
	PromptTokens     int
	CompletionTokens int
	CachedTokens     int
	Cost             float64
}

// usageChartSinceQuery is the chart's projection of the ledger. The order is
// the caller's business, so the read carries no ORDER BY: the window is
// scanned through idx_uh_ts, and sorting every row of it afterwards would
// cost a sort of the whole window for nothing.
const usageChartSinceQuery = `SELECT timestamp, COALESCE(model, ''),
	       COALESCE(promptTokens, 0), COALESCE(completionTokens, 0),
	       CASE WHEN json_valid(tokens) THEN COALESCE(CAST(json_extract(tokens, '$.cached_tokens') AS INTEGER), 0) ELSE 0 END,
	       COALESCE(cost, 0.0)
	FROM usageHistory
	WHERE timestamp >= ?`

// GetUsageHistoryChartSince returns the chart projection of the usage history
// since the cutoff.
func (r *Repo) GetUsageHistoryChartSince(cutoff string) ([]UsageChartRow, error) {
	rows, err := r.db.Query(usageChartSinceQuery, cutoff) //nolint:noctx
	if err != nil {
		return nil, fmt.Errorf("query usageHistory chart since %s: %w", cutoff, err)
	}
	defer func() { _ = rows.Close() }()
	var res []UsageChartRow
	for rows.Next() {
		var row UsageChartRow
		if err := rows.Scan(&row.Timestamp, &row.Model, &row.PromptTokens,
			&row.CompletionTokens, &row.CachedTokens, &row.Cost); err != nil {
			return nil, fmt.Errorf("scan usageHistory chart since %s: %w", cutoff, err)
		}
		res = append(res, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate usageHistory chart since %s: %w", cutoff, err)
	}
	return res, nil
}

// GetUsageHistorySince returns usage history records since the cutoff timestamp.
func (r *Repo) GetUsageHistorySince(cutoff string) ([]UsageHistoryRow, error) {
	rows, err := r.db.Query(usageHistorySinceQuery, cutoff)
	if err != nil {
		return nil, fmt.Errorf("query usageHistory since %s: %w", cutoff, err)
	}
	defer rows.Close()

	var res []UsageHistoryRow
	for rows.Next() {
		var row UsageHistoryRow
		if err := rows.Scan(
			&row.Timestamp, &row.Provider, &row.Model, &row.ConnectionID,
			&row.APIKey, &row.Endpoint, &row.PromptTokens, &row.CompletionTokens,
			&row.Cost, &row.Status, &row.Tokens, &row.ClientKey, &row.Meta,
		); err != nil {
			return nil, fmt.Errorf("scan usageHistory since %s: %w", cutoff, err)
		}
		res = append(res, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate usageHistory since %s: %w", cutoff, err)
	}
	return res, nil
}

// GetUsageHistoryWatermark returns the timestamp of the newest usageHistory row.
// It rides idx_uh_ts as a covering-index seek, so it stays O(log n) no matter
// how large the table grows — that is what makes a cached aggregate safe to
// refresh from a delta instead of re-reading the whole window.
func (r *Repo) GetUsageHistoryWatermark() (string, error) {
	var ts string
	if err := r.db.QueryRow(`SELECT COALESCE(MAX(timestamp), '') FROM usageHistory`).Scan(&ts); err != nil {
		return "", fmt.Errorf("read usageHistory watermark: %w", err)
	}
	return ts, nil
}

// GetUsageHistoryBetween returns rows in (since, until] — the delta a cached
// window aggregate has yet to fold in. The bounds are exclusive on the low end
// so a row already folded in at the watermark is never counted twice.
func (r *Repo) GetUsageHistoryBetween(since, until string) ([]UsageHistoryRow, error) {
	rows, err := r.db.Query(usageHistoryBetweenQuery, since, until)
	if err != nil {
		return nil, fmt.Errorf("query usageHistory between %s and %s: %w", since, until, err)
	}
	defer rows.Close()

	var res []UsageHistoryRow
	for rows.Next() {
		var row UsageHistoryRow
		if err := rows.Scan(&row.Timestamp, &row.Provider, &row.Model, &row.ConnectionID,
			&row.APIKey, &row.Endpoint, &row.PromptTokens, &row.CompletionTokens,
			&row.Cost, &row.Status, &row.Tokens, &row.ClientKey, &row.Meta); err != nil {
			return nil, fmt.Errorf("scan usageHistory between %s and %s: %w", since, until, err)
		}
		res = append(res, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate usageHistory between %s and %s: %w", since, until, err)
	}
	return res, nil
}

// GetRecentUsageHistory returns the latest N usage history records.
func (r *Repo) GetRecentUsageHistory(limit int) ([]UsageHistoryRow, error) {
	rows, err := r.db.Query(usageHistoryRecentQuery, limit)
	if err != nil {
		return nil, fmt.Errorf("query recent usageHistory: %w", err)
	}
	defer rows.Close()

	var res []UsageHistoryRow
	for rows.Next() {
		var row UsageHistoryRow
		if err := rows.Scan(
			&row.Timestamp, &row.Provider, &row.Model, &row.ConnectionID,
			&row.APIKey, &row.Endpoint, &row.PromptTokens, &row.CompletionTokens,
			&row.Cost, &row.Status, &row.Tokens, &row.ClientKey, &row.Meta,
		); err != nil {
			return nil, fmt.Errorf("scan recent usageHistory: %w", err)
		}
		res = append(res, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate recent usageHistory: %w", err)
	}
	return res, nil
}

// RequestDetailListRow is one row of the Details table: every value the table
// renders, and nothing else.
//
// The stored payload also carries the request messages and the response body —
// up to MaxLoggedMessages × MaxMessageContentLen plus MaxResponseContentLen
// characters, which measured ~20 KB per row. A page of 20 is 400 KB that the
// table never reads: it shows timestamps, provider, model, latency and token
// counts, and only the View action wants the text. So the list query selects
// those values out of the JSON and the payload stays behind
// GetRequestDetailByID until a row is actually opened.
type RequestDetailListRow struct {
	ID           string
	Timestamp    string
	Provider     string
	Model        string
	ConnectionID string
	Status       string
	LatencyTTFT  int64
	LatencyTotal int64
	TokensJSON   string
	Account      string
	Cost         float64
	Combo        string
	Protocol     string
	ClientIP     string
	ClientKey    string
	HTTPStatus   int64
	Stream       int64
	Capture      int64
	// ReasoningEffort is the effort level the client asked for ("high",
	// "medium", …), empty for a body that asked for none. It rides the list
	// so the usage table can show the thinking chip without opening the row.
	ReasoningEffort string
	// ReportedModel is the model name the upstream answered with, when its
	// response named one — the "Reported by upstream" line's data.
	ReportedModel string
	// PayloadStages is the capture bitmask (1/2/4/8). The list carries it so
	// the four stage icons describe the frame; without it the table fell back
	// to the legacy capture bits and painted the wrong stages.
	PayloadStages int64
	// ClientUserAgent is the caller's User-Agent as recorded with the row; the
	// requests table shows it under the API key, like the reference's client
	// label.
	ClientUserAgent string
	// ErrorKind/ErrorLayer classify a failed row (client_aborted, upstream_http,
	// …) so the drawer can name the failing layer; empty on success rows.
	ErrorKind  string
	ErrorLayer string
	// LoopWarning is the detector's one-line verdict carried by the stored
	// payload's `anomalies` (or its legacy `loopWarning` key), so the table can
	// badge a repeated-tool request without reading the full JSON.
	LoopWarning string
}

// requestDetailListSelect pulls the renderable values straight out of the
// stored JSON. The key paths mirror what internal/handlers/chat writes into
// `latency` and `tokens`; json_extract returns NULL for a path a given row does
// not carry, which COALESCE folds to the zero the table already renders for
// "not reported".
const requestDetailListSelect = `
	SELECT id, timestamp, COALESCE(provider, ''), COALESCE(model, ''), COALESCE(connectionId, ''),
	       COALESCE(status, ''),
	       COALESCE(json_extract(data, '$.latency.ttft'), 0),
	       COALESCE(json_extract(data, '$.latency.total'), 0),
	       COALESCE(json_extract(data, '$.tokens'), '{}'),
	       COALESCE(json_extract(data, '$.account'), ''),
	       COALESCE(json_extract(data, '$.cost'), 0.0),
	       COALESCE(json_extract(data, '$.combo'), ''),
	       COALESCE(json_extract(data, '$.protocol'), ''),
	       COALESCE(json_extract(data, '$.clientIp'), ''),
	       COALESCE(json_extract(data, '$.clientKey'), ''),
	       COALESCE(json_extract(data, '$.httpStatus'), 0),
	       COALESCE(json_extract(data, '$.stream'), 0),
	       COALESCE(json_extract(data, '$.capture'), 0),
	       COALESCE(json_extract(data, '$.reasoningEffort'), ''),
	       COALESCE(json_extract(data, '$.reportedModel'), ''),
	       COALESCE(json_extract(data, '$.payload.stages'), 0),
	       COALESCE(json_extract(data, '$.clientUserAgent'), ''),
	       COALESCE(json_extract(data, '$.errorKind'), ''),
	       COALESCE(json_extract(data, '$.errorLayer'), ''),
	       COALESCE(json_extract(data, '$.loopWarning'), COALESCE(json_extract(data, '$.anomalies[0].message'), '')),
	       json_valid(data)
	FROM requestDetails
	%s
	ORDER BY %s
	LIMIT ? OFFSET ?`

// requestDetailCount counts exactly the rows requestDetailListSelect would page.
// The two share the predicate slot so a windowed page can never report a total
// gathered from outside its window.
const requestDetailCount = `SELECT COUNT(*) FROM requestDetails %s`

// GetRequestDetailsPaged returns one page of collapsed detail rows and the
// total number of recorded requests.
//
// since is the optional timestamp floor behind ?period on the Details tab; an
// empty string reads the whole table.
//
// The count is not allowed to fail quietly. Reporting 0 next to a page that
// does carry rows is the same "zero that means broken" class this reader's
// siblings were fixed for, and it reaches the caller looking like a coherent
// empty page.
// detailSortColumns is the allowlist behind ?sort=. A map rather than string
// concatenation from the query: an ORDER BY assembled from user input is the
// one place a SQL injection can hide behind a "read-only" query.
var detailSortColumns = map[string]string{
	"timestamp":  "timestamp",
	"provider":   "provider",
	"model":      "model",
	"status":     "status",
	"ttft":       "json_extract(data, '$.latency.ttft')",
	"duration":   "json_extract(data, '$.latency.total')",
	"tokens":     "json_extract(data, '$.tokens.total_tokens')",
	"prompt":     "json_extract(data, '$.tokens.prompt_tokens')",
	"completion": "json_extract(data, '$.tokens.completion_tokens')",
	"cached":     "json_extract(data, '$.tokens.cached_tokens')",
	"tps":        "(CAST(json_extract(data, '$.tokens.completion_tokens') AS REAL) / NULLIF(json_extract(data, '$.latency.total'), 0))",
	"cost":       "json_extract(data, '$.cost')",
	"clientIp":   "json_extract(data, '$.clientIp')",
	"apiKey":     "json_extract(data, '$.clientKey')",
}

// detailOrder builds the ORDER BY clause from the allowlist. An unknown key
// falls back to newest-first, which is what the table shows by default.
func detailOrder(sortKey, direction string) string {
	column, ok := detailSortColumns[sortKey]
	if !ok {
		column = "timestamp"
	}
	dir := "DESC"
	if strings.EqualFold(direction, "asc") {
		dir = "ASC"
	}
	return column + " " + dir
}

// requestDetailsWhere builds the shared predicate for the request table. The
// page and the fast (count-free) page must read the same rows, so the filter
// lives in one place.
func requestDetailsWhere(since, status string) (string, []any) {
	conditions := make([]string, 0, 2)
	var args []any
	if since != "" {
		conditions = append(conditions, "timestamp >= ?")
		args = append(args, since)
	}
	switch {
	case status == "ok":
		conditions = append(conditions, "COALESCE(status, '') IN ('', 'ok', 'success')")
	case status == "error":
		conditions = append(conditions, "COALESCE(status, '') NOT IN ('', 'ok', 'success')")
		conditions = append(conditions, "COALESCE(CAST(json_extract(data, '$.httpStatus') AS INTEGER), 0) = 0")
	case status != "":
		if code, err := strconv.Atoi(status); err == nil {
			if code == http.StatusOK {
				conditions = append(conditions, `(CAST(json_extract(data, '$.httpStatus') AS INTEGER) = ?
					OR (COALESCE(CAST(json_extract(data, '$.httpStatus') AS INTEGER), 0) = 0
					    AND COALESCE(status, '') IN ('', 'ok', 'success')))`)
				args = append(args, code)
			} else {
				conditions = append(conditions, "CAST(json_extract(data, '$.httpStatus') AS INTEGER) = ?")
				args = append(args, code)
			}
		}
	}
	if len(conditions) > 0 {
		return "WHERE " + strings.Join(conditions, " AND "), args
	}
	return "", args
}

func (r *Repo) GetRequestDetailsPaged(ctx context.Context, limit, offset int, since, status, sortKey, direction string) ([]RequestDetailListRow, int, error) {
	where, args := requestDetailsWhere(since, status)

	var total int
	if err := r.db.QueryRowContext(ctx, fmt.Sprintf(requestDetailCount, where), args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count requestDetails: %w", err)
	}

	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(requestDetailListSelect, where, detailOrder(sortKey, direction)), append(args, limit, offset)...)
	if err != nil {
		return nil, total, fmt.Errorf("query requestDetails paged: %w", err)
	}
	defer rows.Close()

	res := make([]RequestDetailListRow, 0, limit)
	for rows.Next() {
		var row RequestDetailListRow
		var dataValid int
		if err := rows.Scan(&row.ID, &row.Timestamp, &row.Provider, &row.Model,
			&row.ConnectionID, &row.Status, &row.LatencyTTFT, &row.LatencyTotal, &row.TokensJSON,
			&row.Account, &row.Cost, &row.Combo, &row.Protocol,
			&row.ClientIP, &row.ClientKey, &row.HTTPStatus, &row.Stream, &row.Capture,
			&row.ReasoningEffort, &row.ReportedModel, &row.PayloadStages, &row.ClientUserAgent,
			&row.ErrorKind, &row.ErrorLayer, &row.LoopWarning, &dataValid); err != nil {
			return nil, total, fmt.Errorf("scan requestDetails: %w", err)
		}
		// A stored `data` that is NULL or not JSON is a broken read, not an
		// empty row. The raw-column query this replaced surfaced that as a scan
		// error; json_extract alone would fold it to the COALESCE defaults above
		// and render the row as a request with zero tokens and no payload, which
		// reads as real data. json_valid separates the two cases in the same pass.
		if dataValid != 1 {
			return nil, total, fmt.Errorf("requestDetails %s has an unreadable data column", row.ID)
		}
		res = append(res, row)
	}
	if err := rows.Err(); err != nil {
		return nil, total, fmt.Errorf("iterate requestDetails paged: %w", err)
	}
	return res, total, nil
}

// GetRequestDetailsPageFast returns one page without the COUNT(*) the pager
// needs. A silent live refresh reuses the total already on screen; running an
// unbounded count (period=all is a table scan) on every tick is what this
// avoids.
func (r *Repo) GetRequestDetailsPageFast(ctx context.Context, limit, offset int, since, status, sortKey, direction string) ([]RequestDetailListRow, error) {
	where, args := requestDetailsWhere(since, status)
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(requestDetailListSelect, where, detailOrder(sortKey, direction)), append(args, limit, offset)...)
	if err != nil {
		return nil, fmt.Errorf("query requestDetails page: %w", err)
	}
	defer func() { _ = rows.Close() }()
	res := make([]RequestDetailListRow, 0, limit)
	for rows.Next() {
		var row RequestDetailListRow
		var dataValid int
		if err := rows.Scan(&row.ID, &row.Timestamp, &row.Provider, &row.Model,
			&row.ConnectionID, &row.Status, &row.LatencyTTFT, &row.LatencyTotal, &row.TokensJSON,
			&row.Account, &row.Cost, &row.Combo, &row.Protocol,
			&row.ClientIP, &row.ClientKey, &row.HTTPStatus, &row.Stream, &row.Capture,
			&row.ReasoningEffort, &row.ReportedModel, &row.PayloadStages, &row.ClientUserAgent,
			&row.ErrorKind, &row.ErrorLayer, &row.LoopWarning, &dataValid); err != nil {
			return nil, fmt.Errorf("scan requestDetails: %w", err)
		}
		if dataValid != 1 {
			return nil, fmt.Errorf("requestDetails %s has an unreadable data column", row.ID)
		}
		res = append(res, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate requestDetails page: %w", err)
	}
	return res, nil
}

// GetRequestDetailByID returns the full stored payload for one request, which
// is what the inspector shows. It is a primary-key lookup, so opening a row
// costs the same whether the table holds ten rows or ten million.
func (r *Repo) GetRequestDetailByID(id string) (string, error) {
	if id == "" {
		return "", fmt.Errorf("get request detail: empty id")
	}
	var data string
	if err := r.db.QueryRow(`SELECT data FROM requestDetails WHERE id = ?`, id).Scan(&data); err != nil {
		return "", fmt.Errorf("get request detail %s: %w", id, err)
	}
	return data, nil
}

// GetRequestDetailsErrorCountSince returns the number of failed requests the
// detail ring recorded since cutoff, which is the same millisecond format the
// inserts write (`2006-01-02T15:04:05.000Z`), so the comparison is
// lexicographic. An empty cutoff counts every retained failure.
//
// The ring is retention-bounded, so this is a floor for windows older than the
// retention: callers that need a lifetime figure read the daily rollup instead.
func (r *Repo) GetRequestDetailsErrorCountSince(ctx context.Context, since string) (int, error) {
	query := `SELECT COUNT(*) FROM requestDetails WHERE status = 'error'`
	args := []any{}
	if since != "" {
		query += ` AND timestamp >= ?`
		args = append(args, since)
	}
	var count int
	if err := r.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("count requestDetails errors since %s: %w", since, err)
	}
	return count, nil
}

// LatencySummary is the responsiveness of the window's retained requests.
// Percentiles come from the requestDetails ring, which is retention-bounded;
// Samples says how many rows answered, so a page can print "—" instead of a
// percentile computed from three requests.
type LatencySummary struct {
	AvgTTFTMs   int64 `json:"avgTtftMs"`
	P50Ms       int64 `json:"p50Ms"`
	P95Ms       int64 `json:"p95Ms"`
	P99Ms       int64 `json:"p99Ms"`
	Samples     int64 `json:"samples"`
	TTFTSamples int64 `json:"ttftSamples"`
	// Resolve is the gateway-side slice: request arrival to first upstream
	// dispatch. Rows written before the field existed simply carry no resolve
	// and fall out of the average without pulling it down.
	AvgResolveMs   int64 `json:"avgResolveMs"`
	ResolveSamples int64 `json:"resolveSamples"`
	// AvgDurationMs is the mean total completion time — the usage card's
	// headline quotes it as "avg <dur>" next to the call and token totals.
	AvgDurationMs int64 `json:"avgDurationMs"`
}

// LatencySummarySince folds the latency fields out of the stored detail rows
// at or after since (an empty since reads the whole ring).
//
// The fold is in Go, not SQL: SQLite has no percentile aggregate, and sorting a
// bounded ring (the retention window) is cheaper than adding one. Total
// durations of zero are skipped — a row with no completion time never measured
// one, and treating it as instant would pull every percentile down.
func (r *Repo) LatencySummarySince(ctx context.Context, since string) (LatencySummary, error) {
	where := ""
	var args []any
	if since != "" {
		where = "WHERE timestamp >= ?"
		args = append(args, since)
	}
	query := `SELECT
		CASE WHEN json_valid(data) THEN COALESCE(json_extract(data, '$.latency.ttft'), 0) ELSE 0 END,
		CASE WHEN json_valid(data) THEN COALESCE(json_extract(data, '$.latency.total'), 0) ELSE 0 END,
		CASE WHEN json_valid(data) THEN COALESCE(json_extract(data, '$.latency.resolve'), 0) ELSE 0 END
		FROM requestDetails ` + where
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return LatencySummary{}, fmt.Errorf("query latency summary: %w", err)
	}
	defer rows.Close()

	var totals []int64
	var resolveSum int64
	var resolveCount int64
	var ttftSum, ttftCount int64
	for rows.Next() {
		var ttft, total, resolve int64
		if err := rows.Scan(&ttft, &total, &resolve); err != nil {
			return LatencySummary{}, fmt.Errorf("scan latency summary: %w", err)
		}
		if total > 0 {
			totals = append(totals, total)
		}
		if ttft > 0 {
			ttftSum += ttft
			ttftCount++
		}
		if resolve > 0 {
			resolveSum += resolve
			resolveCount++
		}
	}
	if err := rows.Err(); err != nil {
		return LatencySummary{}, fmt.Errorf("iterate latency summary: %w", err)
	}

	summary := LatencySummary{Samples: int64(len(totals)), TTFTSamples: ttftCount}
	if len(totals) > 0 {
		var totalSum int64
		for _, v := range totals {
			totalSum += v
		}
		summary.AvgDurationMs = totalSum / int64(len(totals))
	}
	if ttftCount > 0 {
		summary.AvgTTFTMs = ttftSum / ttftCount
	}
	if resolveCount > 0 {
		summary.AvgResolveMs = resolveSum / resolveCount
		summary.ResolveSamples = resolveCount
	}
	if len(totals) > 0 {
		sort.Slice(totals, func(i, j int) bool { return totals[i] < totals[j] })
		summary.P50Ms = nearestRank(totals, 0.50)
		summary.P95Ms = nearestRank(totals, 0.95)
		summary.P99Ms = nearestRank(totals, 0.99)
	}
	return summary, nil
}

// nearestRank picks the value at the requested percentile with the "nearest
// rank" method: the smallest value whose rank is at least p × N. It keeps a
// short window honest — interpolation between two samples would invent a
// latency no request observed.
func nearestRank(sorted []int64, p float64) int64 {
	if len(sorted) == 0 {
		return 0
	}
	rank := int(math.Ceil(p * float64(len(sorted))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1]
}

// UsageStatusCountsSince counts the window's rows by stored status, so the
// request list can show "200 · 41" style chips without paging every row.
//
// usageHistory stores the tracker's vocabulary ("success", "ok", "error"), not
// HTTP codes; the caller folds those into the outcomes it can honestly name.
func (r *Repo) UsageStatusCountsSince(ctx context.Context, since string) (map[string]int64, error) {
	where := ""
	var args []any
	if since != "" {
		where = "WHERE timestamp >= ?"
		args = append(args, since)
	}
	rows, err := r.db.QueryContext(ctx,
		"SELECT COALESCE(status, ''), "+
			"CASE WHEN json_valid(meta) THEN COALESCE(json_extract(meta, '$.httpStatus'), 0) ELSE 0 END AS code, "+
			"COUNT(*) FROM usageHistory "+where+" GROUP BY status, code", args...)
	if err != nil {
		return nil, fmt.Errorf("query usage status counts: %w", err)
	}
	defer rows.Close()
	counts := map[string]int64{}
	for rows.Next() {
		var status string
		var code, count int64
		if err := rows.Scan(&status, &code, &count); err != nil {
			return nil, fmt.Errorf("scan usage status count: %w", err)
		}
		switch {
		case code > 0:
			counts[strconv.FormatInt(code, 10)] += count
		case status == "" || status == "ok" || status == "success":
			// Rows written before the code was recorded belong to the success
			// bucket; 200 is what a successful call answered.
			counts["200"] += count
		default:
			counts["error"] += count
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate usage status counts: %w", err)
	}
	return counts, nil
}

// UsageTotalsForClientKeys folds the ledger for a set of caller keys. Share
// links use it to report what their issued keys spent; the set is small (one
// entry per key the link minted) and the clientKey column is indexed.
func (r *Repo) UsageTotalsForClientKeys(clientKeys []string) (requests, prompt, completion int64, cost float64, last string, err error) {
	if len(clientKeys) == 0 {
		return 0, 0, 0, 0, "", nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(clientKeys)), ",")
	args := make([]any, len(clientKeys))
	for i, key := range clientKeys {
		args[i] = key
	}
	row := r.db.QueryRow(
		`SELECT COUNT(*), COALESCE(SUM(promptTokens),0), COALESCE(SUM(completionTokens),0),
		        COALESCE(SUM(cost),0), COALESCE(MAX(timestamp),'')
		 FROM usageHistory WHERE clientKey IN (`+placeholders+`)`, args...)
	if err := row.Scan(&requests, &prompt, &completion, &cost, &last); err != nil {
		return 0, 0, 0, 0, "", fmt.Errorf("usage totals for client keys: %w", err)
	}
	return requests, prompt, completion, cost, last, nil
}

// RollupUsageHistoryBeforeDate scans all usageHistory rows strictly older than cutoff,
// aggregates their metrics grouped by calendar day (UTC date), and merges them into
// usageDaily. This guarantees historical metrics are safely captured in daily summaries
// before retention purge deletes the raw rows.
func (r *Repo) RollupUsageHistoryBeforeDate(ctx context.Context, cutoff string) (int, error) {
	if r == nil || r.db == nil {
		return 0, fmt.Errorf("rollup usageHistory: nil repo")
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT timestamp, COALESCE(provider, ''), COALESCE(model, ''), COALESCE(connectionId, ''),
		       COALESCE(apiKey, ''), COALESCE(endpoint, ''), COALESCE(promptTokens, 0),
		       COALESCE(completionTokens, 0), COALESCE(cost, 0.0), COALESCE(tokens, '{}')
		  FROM usageHistory
		 WHERE timestamp < ?
		 ORDER BY timestamp ASC
	`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("query usageHistory before cutoff %s: %w", cutoff, err)
	}
	defer func() { _ = rows.Close() }()

	type dailyAgg struct {
		data map[string]any
	}
	dailyMap := make(map[string]*dailyAgg)
	// skipDaily holds date keys that already have a live usageDaily summary.
	// The request path writes usageDaily in real time on every live request
	// (upsertDailyUsage), so rolling raw usageHistory rows into it again would
	// double-count tokens and requests. Rollup backfills only dates that were
	// missed while the gateway was offline.
	skipDaily := make(map[string]bool)

	for rows.Next() {
		var ts, provider, model, connID, apiKey, endpoint, tokensJSON string
		var prompt, compl int
		var cost float64
		if err := rows.Scan(&ts, &provider, &model, &connID, &apiKey, &endpoint, &prompt, &compl, &cost, &tokensJSON); err != nil {
			return 0, fmt.Errorf("scan usageHistory for rollup: %w", err)
		}

		dateKey := ""
		if len(ts) >= 10 {
			dateKey = ts[:10]
		} else {
			parsed, pErr := time.Parse(time.RFC3339, ts)
			if pErr != nil {
				continue
			}
			dateKey = parsed.UTC().Format("2006-01-02")
		}

		if skipDaily[dateKey] {
			continue
		}
		agg := dailyMap[dateKey]
		if agg == nil {
			existingJSON, err := r.GetUsageDaily(dateKey)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return 0, fmt.Errorf("get daily usage %s before rollup: %w", dateKey, err)
			}
			if existingJSON != "" {
				skipDaily[dateKey] = true
				continue
			}
			agg = &dailyAgg{data: make(map[string]any)}
			dailyMap[dateKey] = agg
		}

		cached := extractCachedTokens(tokensJSON)
		mergeDailyUsageItem(agg.data, provider, model, endpoint, connID, apiKey, prompt, compl, cached, cost)
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("iterate usageHistory for rollup: %w", err)
	}

	for dateKey, agg := range dailyMap {
		b, err := json.Marshal(agg.data)
		if err != nil {
			return 0, fmt.Errorf("marshal rollup daily %s: %w", dateKey, err)
		}
		if err := r.UpsertUsageDaily(dateKey, string(b)); err != nil {
			return 0, fmt.Errorf("save rollup daily %s: %w", dateKey, err)
		}
	}

	return len(dailyMap), nil
}

// extractCachedTokens reads cached prompt tokens from the raw tokens JSON payload,
// matching translator.CachedTokensFromJSON precedence without introducing a package cycle.
func extractCachedTokens(raw string) int {
	if raw == "" {
		return 0
	}
	var usage struct {
		CachedTokens          *float64 `json:"cached_tokens"`
		CacheReadInputTokens  *float64 `json:"cache_read_input_tokens"`
		PromptEvalCachedCount *float64 `json:"prompt_eval_cached_count"`
		PromptTokensDetails   *struct {
			CachedTokens *float64 `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		InputTokensDetails *struct {
			CachedTokens *float64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
	}
	if json.Unmarshal([]byte(raw), &usage) != nil {
		return 0
	}
	var promptCached *float64
	if usage.PromptTokensDetails != nil {
		promptCached = usage.PromptTokensDetails.CachedTokens
	}
	var inputCached *float64
	if usage.InputTokensDetails != nil {
		inputCached = usage.InputTokensDetails.CachedTokens
	}
	for _, candidate := range []*float64{
		usage.CachedTokens,
		usage.CacheReadInputTokens,
		promptCached,
		inputCached,
		usage.PromptEvalCachedCount,
	} {
		if candidate != nil && *candidate >= 0 {
			return int(*candidate)
		}
	}
	return 0
}

func getMapIntVal(m map[string]any, key string) int {
	if v, ok := m[key]; ok {
		if n, ok := v.(float64); ok {
			return int(n)
		}
		if n, ok := v.(int); ok {
			return n
		}
	}
	return 0
}

func getMapFloatVal(m map[string]any, key string) float64 {
	if v, ok := m[key]; ok {
		if n, ok := v.(float64); ok {
			return n
		}
		if n, ok := v.(int); ok {
			return float64(n)
		}
	}
	return 0
}

func getNestedMap(m map[string]any, key string) map[string]any {
	if v, ok := m[key]; ok {
		if sub, ok := v.(map[string]any); ok {
			return sub
		}
	}
	return make(map[string]any)
}

func mergeDailyUsageItem(data map[string]any, provider, model, endpoint, connectionID, apiKey string, promptTokens, completionTokens, cachedTokens int, cost float64) {
	data["requests"] = getMapIntVal(data, "requests") + 1
	data["promptTokens"] = getMapIntVal(data, "promptTokens") + promptTokens
	data["completionTokens"] = getMapIntVal(data, "completionTokens") + completionTokens
	data["cachedTokens"] = getMapIntVal(data, "cachedTokens") + cachedTokens
	data["cost"] = getMapFloatVal(data, "cost") + cost

	data["totalPromptTokens"] = getMapIntVal(data, "totalPromptTokens") + promptTokens
	data["totalCompletionTokens"] = getMapIntVal(data, "totalCompletionTokens") + completionTokens
	data["totalRequests"] = getMapIntVal(data, "totalRequests") + 1

	// byProvider
	byProvider := getNestedMap(data, "byProvider")
	pp := getNestedMap(byProvider, provider)
	pp["requests"] = getMapIntVal(pp, "requests") + 1
	pp["promptTokens"] = getMapIntVal(pp, "promptTokens") + promptTokens
	pp["completionTokens"] = getMapIntVal(pp, "completionTokens") + completionTokens
	pp["cachedTokens"] = getMapIntVal(pp, "cachedTokens") + cachedTokens
	pp["cost"] = getMapFloatVal(pp, "cost") + cost
	byProvider[provider] = pp
	data["byProvider"] = byProvider

	// byModel
	modelKey := model + "|" + provider
	byModel := getNestedMap(data, "byModel")
	mm := getNestedMap(byModel, modelKey)
	mm["requests"] = getMapIntVal(mm, "requests") + 1
	mm["promptTokens"] = getMapIntVal(mm, "promptTokens") + promptTokens
	mm["completionTokens"] = getMapIntVal(mm, "completionTokens") + completionTokens
	mm["cachedTokens"] = getMapIntVal(mm, "cachedTokens") + cachedTokens
	mm["cost"] = getMapFloatVal(mm, "cost") + cost
	if mm["rawModel"] == nil {
		mm["rawModel"] = model
	}
	if mm["provider"] == nil {
		mm["provider"] = provider
	}
	byModel[modelKey] = mm
	data["byModel"] = byModel

	// byApiKey
	apiKeyVal := handlerutil.MaskAPIKey(apiKey)
	if apiKeyVal == "" {
		apiKeyVal = "local-no-key"
	}
	akKey := apiKeyVal + "|" + model + "|" + provider
	byApiKey := getNestedMap(data, "byApiKey")
	ak := getNestedMap(byApiKey, akKey)
	ak["requests"] = getMapIntVal(ak, "requests") + 1
	ak["promptTokens"] = getMapIntVal(ak, "promptTokens") + promptTokens
	ak["completionTokens"] = getMapIntVal(ak, "completionTokens") + completionTokens
	ak["cachedTokens"] = getMapIntVal(ak, "cachedTokens") + cachedTokens
	ak["cost"] = getMapFloatVal(ak, "cost") + cost
	ak["rawModel"] = model
	ak["provider"] = provider
	ak["apiKey"] = apiKeyVal
	byApiKey[akKey] = ak
	data["byApiKey"] = byApiKey

	// byEndpoint
	epKey := endpoint + "|" + model + "|" + provider
	byEndpoint := getNestedMap(data, "byEndpoint")
	ep := getNestedMap(byEndpoint, epKey)
	ep["requests"] = getMapIntVal(ep, "requests") + 1
	ep["promptTokens"] = getMapIntVal(ep, "promptTokens") + promptTokens
	ep["completionTokens"] = getMapIntVal(ep, "completionTokens") + completionTokens
	ep["cachedTokens"] = getMapIntVal(ep, "cachedTokens") + cachedTokens
	ep["cost"] = getMapFloatVal(ep, "cost") + cost
	if ep["endpoint"] == nil {
		ep["endpoint"] = endpoint
	}
	if ep["rawModel"] == nil {
		ep["rawModel"] = model
	}
	if ep["provider"] == nil {
		ep["provider"] = provider
	}
	byEndpoint[epKey] = ep
	data["byEndpoint"] = byEndpoint

	// byAccount
	if connectionID != "" {
		byAccount := getNestedMap(data, "byAccount")
		acc := getNestedMap(byAccount, connectionID)
		acc["requests"] = getMapIntVal(acc, "requests") + 1
		acc["promptTokens"] = getMapIntVal(acc, "promptTokens") + promptTokens
		acc["completionTokens"] = getMapIntVal(acc, "completionTokens") + completionTokens
		acc["cachedTokens"] = getMapIntVal(acc, "cachedTokens") + cachedTokens
		acc["cost"] = getMapFloatVal(acc, "cost") + cost
		if acc["rawModel"] == nil {
			acc["rawModel"] = model
		}
		if acc["provider"] == nil {
			acc["provider"] = provider
		}
		byAccount[connectionID] = acc
		data["byAccount"] = byAccount
	}

	// providers (legacy nested format)
	providers := getNestedMap(data, "providers")
	pd := getNestedMap(providers, provider)
	pd["promptTokens"] = getMapIntVal(pd, "promptTokens") + promptTokens
	pd["completionTokens"] = getMapIntVal(pd, "completionTokens") + completionTokens
	pd["requests"] = getMapIntVal(pd, "requests") + 1

	models := getNestedMap(pd, "models")
	md := getNestedMap(models, model)
	md["promptTokens"] = getMapIntVal(md, "promptTokens") + promptTokens
	md["completionTokens"] = getMapIntVal(md, "completionTokens") + completionTokens
	md["requests"] = getMapIntVal(md, "requests") + 1
	models[model] = md
	pd["models"] = models
	providers[provider] = pd
	data["providers"] = providers
}

// GetModelTPSSince computes aggregate generation throughput (tokens per
// second) per model from successful requestDetails rows recorded since cutoff.
//
// The rate is measured over the streamed part of the turn: total latency minus
// time-to-first-token when both are known, because the wait before the first
// token is model queueing, not generation. A rate above 300 tok/s against that
// window is not a real stream — it is a short turn where the subtraction left a
// sliver of a millisecond — so those fall back to the full latency, and a turn
// without a measured duration contributes nothing rather than a zero.
func (r *Repo) GetModelTPSSince(ctx context.Context, since string) (map[string]float64, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	query := `
		SELECT COALESCE(provider, ''), COALESCE(model, ''),
		       CASE WHEN json_valid(data) THEN CAST(COALESCE(json_extract(data, '$.latency.ttft'), 0) AS INTEGER) ELSE 0 END,
		       CASE WHEN json_valid(data) THEN CAST(COALESCE(json_extract(data, '$.latency.total'), 0) AS INTEGER) ELSE 0 END,
		       CASE WHEN json_valid(data) THEN CAST(COALESCE(json_extract(data, '$.tokens.completion_tokens'), 0) AS INTEGER) ELSE 0 END,
		       CASE WHEN json_valid(data) THEN CAST(COALESCE(json_extract(data, '$.tokens.output_tokens'), 0) AS INTEGER) ELSE 0 END
		FROM requestDetails
		WHERE status = 'success'`
	args := []any{}
	if since != "" {
		query += " AND timestamp >= ?"
		args = append(args, since)
	}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query request details tps: %w", err)
	}
	defer func() { _ = rows.Close() }()

	type acc struct {
		tokensSum int64
		durMsSum  int64
	}
	byKey := make(map[string]*acc)

	for rows.Next() {
		var provider, model string
		var ttftMs, totalMs, compTokens, outTokens int64
		if err := rows.Scan(&provider, &model, &ttftMs, &totalMs, &compTokens, &outTokens); err != nil {
			return nil, fmt.Errorf("scan request details tps: %w", err)
		}
		if totalMs <= 0 {
			continue
		}
		tokens := compTokens
		if tokens <= 0 {
			tokens = outTokens
		}
		if tokens <= 0 {
			continue
		}

		duration := totalMs
		if ttftMs > 0 && totalMs > ttftMs && totalMs-ttftMs >= 50 {
			duration = totalMs - ttftMs
		}
		if duration > 0 && float64(tokens)/float64(duration)*1000 > 300 && totalMs >= 50 {
			duration = totalMs
		}
		if duration <= 0 {
			continue
		}

		// Two keys: a model aggregated across providers, and the same model
		// split per provider, matching the byModel keys the handler builds.
		keys := []string{model}
		if provider != "" {
			keys = append(keys, model+" ("+provider+")")
		}
		for _, k := range keys {
			a := byKey[k]
			if a == nil {
				a = &acc{}
				byKey[k] = a
			}
			a.tokensSum += tokens
			a.durMsSum += duration
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate request details tps: %w", err)
	}

	res := make(map[string]float64, len(byKey))
	for k, a := range byKey {
		if a.durMsSum > 0 && a.tokensSum > 0 {
			res[k] = math.Round(float64(a.tokensSum)/(float64(a.durMsSum)/1000.0)*10) / 10
		}
	}
	return res, nil
}

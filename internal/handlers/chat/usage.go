package chat

import (
	"context"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"9router/proxy/internal/constants"
	"9router/proxy/internal/db"
	"9router/proxy/internal/detection"
	"9router/proxy/internal/handlers/shared"
	"9router/proxy/internal/handlerutil"
	"9router/proxy/internal/log"
	"9router/proxy/internal/middleware"
	"9router/proxy/internal/observ"
	"9router/proxy/internal/pricing"
	"9router/proxy/internal/translator"
	"9router/proxy/internal/usagetracker"
)

// shouldLogRequestDetail reports whether a request detail row may be written.
// The settings row is the request's own holder, so the check costs no read of
// its own on the request path.
func (h *ChatHandler) shouldLogRequestDetail(ctx context.Context, isError bool) bool {
	if h == nil || h.Repo == nil {
		return true
	}
	settings := h.settingsForRequest(ctx)
	if settings == nil {
		return true
	}
	if settings.ObservabilityMode == "off" {
		return false
	}
	if settings.ObservabilityMode == "errors_only" && !isError {
		return false
	}
	return true
}

// dailyUsageRow is the stored daily aggregate. It replaces the map[string]any the
// aggregate used to be built from, decoded from and marshaled to on every
// request (upstream #1873), while preserving bagah-router's byClient and
// byClientIp dimensions.
type dailyUsageRow struct {
	memoMarker           bool
	Requests             int                                `json:"requests"`
	PromptTokens         int                                `json:"promptTokens"`
	CompletionTokens     int                                `json:"completionTokens"`
	CachedTokens         int                                `json:"cachedTokens"`
	Cost                 float64                            `json:"cost"`
	TotalPromptTokens    int                                `json:"totalPromptTokens"`
	TotalCompletionToken int                                `json:"totalCompletionTokens"`
	TotalRequests        int                                `json:"totalRequests"`
	Errors               int                                `json:"errors,omitzero"`
	ByProvider           map[string]dailyUsageBucket        `json:"byProvider"`
	ByModel              map[string]dailyUsageModelBucket   `json:"byModel"`
	ByApiKey             map[string]dailyUsageApiKeyBucket  `json:"byApiKey"`
	ByClient             map[string]dailyUsageBucket        `json:"byClient,omitempty"`
	ByClientIP           map[string]dailyUsageBucket        `json:"byClientIp,omitempty"`
	ByEndpoint           map[string]dailyUsageBucket        `json:"byEndpoint"`
	ByAccount            map[string]dailyUsageBucket        `json:"byAccount"`
	Providers            map[string]dailyUsageProviderBlock `json:"providers"`
}

type dailyUsageBucket struct {
	Requests         int     `json:"requests"`
	PromptTokens     int     `json:"promptTokens"`
	CompletionTokens int     `json:"completionTokens"`
	CachedTokens     int     `json:"cachedTokens"`
	Cost             float64 `json:"cost"`
	Errors           int     `json:"errors,omitzero"`
	Endpoint         string  `json:"endpoint,omitempty"`
	RawModel         string  `json:"rawModel,omitempty"`
	Provider         string  `json:"provider,omitempty"`
}

type dailyUsageModelBucket struct {
	Requests         int     `json:"requests"`
	PromptTokens     int     `json:"promptTokens"`
	CompletionTokens int     `json:"completionTokens"`
	CachedTokens     int     `json:"cachedTokens"`
	Cost             float64 `json:"cost"`
	Errors           int     `json:"errors,omitzero"`
	RawModel         string  `json:"rawModel,omitempty"`
	Provider         string  `json:"provider,omitempty"`
}

type dailyUsageApiKeyBucket struct {
	Requests         int     `json:"requests"`
	PromptTokens     int     `json:"promptTokens"`
	CompletionTokens int     `json:"completionTokens"`
	CachedTokens     int     `json:"cachedTokens"`
	Cost             float64 `json:"cost"`
	RawModel         string  `json:"rawModel"`
	Provider         string  `json:"provider"`
	APIKey           string  `json:"apiKey"`
}

type dailyUsageProviderBlock struct {
	PromptTokens     int                        `json:"promptTokens"`
	CompletionTokens int                        `json:"completionTokens"`
	Requests         int                        `json:"requests"`
	Models           map[string]dailyUsageModel `json:"models"`
}

type dailyUsageModel struct {
	PromptTokens     int `json:"promptTokens"`
	CompletionTokens int `json:"completionTokens"`
	Requests         int `json:"requests"`
}

var dailyUsageMu sync.Mutex

// dailyUsageMemo caches the parsed daily aggregate for the date this process is
// writing, guarded by the mutex that already serializes the per-request update.
// Reading the row and decoding its JSON cost 23MB of the request path in the
// measured rig (17.5MB of it the single row read), once per request, for a row
// that this process's own writes are what change.
//
// It is a cache, not the source of truth: every write goes through to the
// database, a write failure drops the memo so the next request re-reads instead
// of merging onto a row the database never accepted, and the entry expires
// after dailyUsageMemoTTL so a second process writing the same day still
// converges. That widens the read-modify-write window a concurrent writer can
// lose from one read latency to the TTL; the retention rollup never writes a
// day that already has a row, so the live day is the only one this touches.
var (
	dailyUsageMemoRepo *db.Repo
	// dailyUsageMemoDateKey and the rest are valid only for dailyUsageMemoRepo.
	// A row cached while reading one database must never be served for another:
	// a process that opens a second database (a test's fresh file, a tenant swap,
	// a reopen after a restore) would otherwise inherit the first one's totals.
	dailyUsageMemoDateKey string
	dailyUsageMemoData    *dailyUsageRow
	dailyUsageMemoAt      time.Time
)

// dailyUsageMemoTTL bounds how long the memo may answer before the row is
// re-read. A var so tests can compress it.
var dailyUsageMemoTTL = time.Second

// readDailyUsageForUpdate returns the daily row to merge increments into: from
// the memo when it is fresh, from the database otherwise. Callers hold
// dailyUsageMu.
func (h *ChatHandler) readDailyUsageForUpdate(dateKey string) *dailyUsageRow {
	if dailyUsageMemoRepo == h.Repo && dailyUsageMemoData != nil &&
		dailyUsageMemoDateKey == dateKey &&
		time.Since(dailyUsageMemoAt) < dailyUsageMemoTTL {
		return dailyUsageMemoData
	}
	existing, err := h.Repo.GetUsageDaily(dateKey)
	if err != nil {
		// An unreadable row starts the merge empty, exactly as the uncached
		// path did with the "" the error handed it, and it is not memoized: a
		// transient read failure must not cache an empty day.
		return &dailyUsageRow{}
	}
	memo := parseDailyData(existing)
	dailyUsageMemoRepo = h.Repo
	dailyUsageMemoDateKey = dateKey
	dailyUsageMemoData = memo
	dailyUsageMemoAt = time.Now()
	return memo
}

// writeDailyUsageForUpdate writes the merged row and re-seats the memo on it.
// A failed write drops the memo. Callers hold dailyUsageMu.
func (h *ChatHandler) writeDailyUsageForUpdate(dateKey string, data *dailyUsageRow) {
	dataJSON, err := json.Marshal(data)
	if err != nil {
		log.Error("usage", "marshal daily usage failed", "error", err)
		return
	}
	if err := h.Repo.UpsertUsageDaily(dateKey, string(dataJSON)); err != nil {
		log.Error("usage", "upsert daily usage failed", "error", err)
		dropDailyUsageMemo()
		return
	}
	dailyUsageMemoRepo = h.Repo
	dailyUsageMemoDateKey = dateKey
	dailyUsageMemoData = data
	dailyUsageMemoAt = time.Now()
}

// dropDailyUsageMemo forces the next read to hit the database. Tests call it to
// isolate one case from the memo a previous case left behind.
func dropDailyUsageMemo() {
	dailyUsageMemoRepo = nil
	dailyUsageMemoDateKey = ""
	dailyUsageMemoData = nil
	dailyUsageMemoAt = time.Time{}
}

const maxPersistedErrorLen = 512

// LogFailure persists a bounded, credential-free diagnostic for a failed or
// aborted request. It records the request itself — an error row in
// usageHistory and the daily rollup's request/error counts, so the window's
// success rate sees it — but never billed tokens or cost: a failed call is
// not spend.
//
// ctx is the request context, and it is not optional: the abort verdict is
// taken from it, so a call site that passes a nil context records a client
// abort as an ordinary 502 while the response says 499. The same context and
// the same classifier decide both, so the row and the response agree.
func (h *ChatHandler) LogFailure(
	ctx context.Context,
	info *UsageLogInfo,
	usage *translator.OpenAIUsage,
	err error,
	latencyMs int64,
	requestBody []byte,
	metrics *streamMetrics,
) {
	if info == nil || h.Repo == nil || err == nil {
		return
	}
	if usage == nil {
		usage = &translator.OpenAIUsage{}
	}
	now := time.Now().UTC()
	reqID := fmt.Sprintf("%d-%s", now.UnixMilli(), info.Model)
	tokens := map[string]int{
		"prompt_tokens":               usage.PromptTokens,
		"completion_tokens":           usage.CompletionTokens,
		"cached_tokens":               usage.GetCachedTokens(),
		"cache_creation_input_tokens": usage.CacheCreationInputTokens,
	}
	addCacheCreationSplit(tokens, usage)
	if info.SavedTokens > 0 {
		tokens["original_input_tokens"] = info.OriginalInputTokens
		tokens["compressed_input_tokens"] = info.OriginalInputTokens - info.SavedTokens
		tokens["saved_tokens"] = info.SavedTokens
		tokens["saved_percent"] = info.SavedPercent
	}
	statusCode := http.StatusBadGateway
	var upstreamErr *upstreamError
	if errors.As(err, &upstreamErr) && upstreamErr.StatusCode > 0 {
		statusCode = upstreamErr.StatusCode
	}
	if isClientCanceled(ctx, err) {
		statusCode = StatusClientClosedRequest
	}
	message := extractErrorText([]byte(err.Error()))
	if message == "" {
		var upstreamErr *upstreamError
		if errors.As(err, &upstreamErr) {
			message = extractErrorText(upstreamErr.Body)
		}
	}
	if message == "" {
		message = "request failed"
	}
	message = sanitizeDetailError(message)
	var responseContent string
	if metrics != nil {
		responseContent = metrics.ResponseBuf.String()
		if len(responseContent) > constants.MaxResponseContentLen {
			responseContent = truncateDetailText(responseContent, constants.MaxResponseContentLen, "...[truncated]")
		}
	}
	startedAt := info.StartedAt
	if startedAt.IsZero() {
		startedAt = now.Add(-time.Duration(latencyMs) * time.Millisecond)
	}

	failureClientKey := ""
	if caller := middleware.AuthenticatedApiKeyFromContext(ctx); caller != nil {
		failureClientKey = maskAPIKey(caller.Key)
	}
	failureStream := requestIsStreaming(requestBody)
	failureCapture := captureStages(extractRequestMessages(requestBody), responseContent)
	// The attempt's payload frame: the holder holds the forwarding stages,
	// and the upstream error body rides in as the provider stage when the
	// lane was not instrumented. State + stages travel on the row so the
	// drawer can explain an empty panel.
	failureUpstreamBody, _ := upstreamBodyFromError(err)
	failurePayload, failurePayloadState := h.finalizeCapture(ctx, reqID, []byte(responseContent), failureUpstreamBody)
	failureKind, failureLayer := classifyFailure(err, statusCode)
	// Upstream refusals sometimes still name the model they rejected for.
	if len(failureUpstreamBody) > 0 {
		var probe struct {
			Model string `json:"model"`
		}
		if json.Unmarshal(failureUpstreamBody, &probe) == nil && probe.Model != "" {
			info.ReportedModel = probe.Model
		}
	}
	var failureReq translator.OpenAIRequest
	_ = json.Unmarshal(requestBody, &failureReq)
	failureFindings := detection.DetectLoops(
		detection.ExtractToolCallsFromOpenAIMessages(failureReq.Messages),
		message,
	)
	logDetail := h.shouldLogRequestDetail(ctx, true)
	failureDetail := map[string]any{
		"id":              reqID,
		"provider":        info.Provider,
		"model":           info.Model,
		"anomalies":       optionalFindings(failureFindings),
		"requestedModel":  info.RequestedModel,
		"connectionId":    info.ConnectionID,
		"connName":        info.ConnName,
		"connEmail":       info.ConnEmail,
		"account":         info.AccountLabel(),
		"apiKey":          maskAPIKey(info.APIKey),
		"combo":           info.ComboName,
		"protocol":        info.Protocol,
		"cacheSource":     info.CacheSource,
		"status":          "error",
		"httpStatus":      statusCode,
		"stream":          failureStream,
		"capture":         failureCapture,
		"payload":         failurePayload,
		"payloadState":    failurePayloadState,
		"errorKind":       failureKind,
		"errorLayer":      failureLayer,
		"reasoningEffort": reasoningEffortFromRequest(requestBody),
		"clientKey":       failureClientKey,
		"clientIp":        middleware.ClientIPFromContext(ctx),
		"clientUserAgent": handlerutil.ClientUserAgentFromContext(ctx),
		"timestamp":       now.Format("2006-01-02T15:04:05.000Z"),
		"startedAt":       startedAt.Format("2006-01-02T15:04:05.000Z"),
		"endedAt":         now.Format("2006-01-02T15:04:05.000Z"),
		"latency": map[string]int64{
			"ttft":    metricsTTFT(metrics),
			"total":   latencyMs,
			"resolve": resolveMs(ctx),
		},
		"reportedModel": info.ReportedModel,
		"tokens":        tokens,
		"request":       map[string]any{"messages": extractRequestMessages(requestBody)},
		"response":      map[string]any{"error": message, "status": statusCode, "content": responseContent},
	}
	if logDetail {
		failureDetail = redactStoredSecrets(failureDetail)
	}
	reqData, marshalErr := json.Marshal(failureDetail)
	if marshalErr != nil {
		return
	}
	if logDetail {
		if insertErr := h.Repo.InsertRequestDetail(
			reqID,
			info.Provider,
			info.Model,
			info.ConnectionID,
			"error",
			string(reqData),
		); insertErr != nil {
			log.Error("usage", "insert failed request detail failed", "error", insertErr)
		}
	}

	// A client disconnect is not an upstream error and must not be billed in
	// usageHistory or counted in daily error aggregates.
	if statusCode != StatusClientClosedRequest {
		// A failed request is still a request the window should count: without this
		// row the usage ledger only ever saw successes, so the dashboard's status
		// chips and its request total described a gateway that never failed.
		tokensJSON, _ := json.Marshal(tokens)
		failureMeta := fmt.Sprintf(
			`{"provider":%q,"model":%q,"connectionId":%q,"clientIp":%q,"userAgent":%q,"httpStatus":%d,"stream":%t,"capture":%d}`,
			info.Provider, info.Model, info.ConnectionID, middleware.ClientIPFromContext(ctx),
			handlerutil.ClientUserAgentFromContext(ctx), statusCode, failureStream, failureCapture,
		)
		if err := h.Repo.InsertUsageHistory(
			info.Provider, info.Model, info.ConnectionID, maskAPIKey(info.APIKey), info.Endpoint,
			0, 0, 0, "error", 0, failureMeta, string(tokensJSON), failureClientKey,
		); err != nil {
			log.Error("usage", "insert failed request usage failed", "error", err)
		}
		// Whole-day windows read usageDaily, not the ledger, so a failure that
		// only reached usageHistory would make a 7d success rate read 100%. The
		// rollup gains a request and an error; cost and tokens stay untouched,
		// because a failed call bills nothing.
		h.upsertDailyUsageError(info.Provider, info.Model)
	}

	observ.RecordRequest(info.Provider, info.Model, info.Endpoint, statusCode)
	observ.RecordDuration(info.Provider, info.Model, time.Duration(latencyMs)*time.Millisecond)
}

func metricsTTFT(metrics *streamMetrics) int64 {
	if metrics == nil {
		return 0
	}
	return metrics.TTFT
}

// reportedModelFor merges the two sources the row can learn the upstream's
// model name from: the forward lane's per-response capture wins (it saw the
// body this turn served), the info field covers lanes that recorded the name
// without flowing through metrics.
func reportedModelFor(info *UsageLogInfo, metrics *streamMetrics) string {
	if metrics != nil && metrics.ReportedModel != "" {
		return metrics.ReportedModel
	}
	if info != nil {
		return info.ReportedModel
	}
	return ""
}

// classifyFailure names the failing layer and a short kind so the drawer can
// say "Gateway · client_aborted" instead of a bare status code. The terms are
// the reference's: a 499 is the client's doing, an upstream HTTP error is the
// provider's, everything else on the failure path is the gateway's.
func classifyFailure(err error, statusCode int) (kind, layer string) {
	// An upstream answer is classified by the status it returned: a provider
	// 429 is rate limiting, not a generic upstream fault, and the layer is
	// always upstream.
	var ue *upstreamError
	if errors.As(err, &ue) {
		switch ue.StatusCode {
		case http.StatusTooManyRequests:
			return "rate_limited", "upstream"
		case http.StatusUnauthorized, http.StatusForbidden:
			return "permission_denied", "upstream"
		default:
			return "upstream_http", "upstream"
		}
	}
	if statusCode == 499 || errors.Is(err, context.Canceled) {
		return "client_aborted", "client"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout", "gateway"
	}
	switch statusCode {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return "gateway_error", "gateway"
	case http.StatusTooManyRequests:
		return "rate_limited", "upstream"
	case http.StatusForbidden, http.StatusUnauthorized:
		return "permission_denied", "gateway"
	default:
		return "request_failed", "gateway"
	}
}

// upstreamBodyFromError extracts the upstream's own body from an upstreamError
// so a failed attempt's frame can still show the refusal. Non-upstream errors
// contribute nothing.
func upstreamBodyFromError(err error) ([]byte, bool) {
	var ue *upstreamError
	if err == nil || !errors.As(err, &ue) || len(ue.Body) == 0 {
		return nil, false
	}
	return ue.Body, true
}

func sanitizeDetailError(message string) string {
	return truncateDetailText(message, maxPersistedErrorLen, "...[truncated]")
}

// truncateDetailText bounds text stored in a request-detail row.
//
// The cut is by byte, so it can land inside a multi-byte rune and leave a
// fragment that is no longer valid UTF-8. encoding/json/v2 — the marshaler
// used for these rows — rejects such a string outright instead of replacing
// the bad bytes as encoding/json v1 did, so one CJK or emoji character
// straddling the limit used to fail the whole marshal and silently drop the
// row, the daily aggregate and the recent-requests entry with it.
//
// Invalid bytes are scrubbed on the untruncated path too: a value that
// arrived already malformed is just as fatal to the marshal as one this
// function damaged. The ContainsFunc guard keeps that path free — measured
// at 0 allocs/op — by returning the original string when nothing needs
// fixing. The truncated path allocates once for the concatenated result,
// which is what the bare s[:max] + suffix did as well.
func truncateDetailText(s string, max int, suffix string) string {
	if len(s) > max {
		if !strings.ContainsFunc(s[:max], isInvalidRune) {
			return s[:max] + suffix
		}
		return strings.ToValidUTF8(s[:max], "") + suffix
	}
	if !strings.ContainsFunc(s, isInvalidRune) {
		return s
	}
	return strings.ToValidUTF8(s, "")
}

// isInvalidRune reports whether r is a byte sequence Go could not decode.
func isInvalidRune(r rune) bool { return r == utf8.RuneError }

// LogUsage is the exported method to persist a usage record and update connection metadata.
func (h *ChatHandler) LogUsage(ctx context.Context, info *UsageLogInfo, usage *translator.OpenAIUsage, latencyMs int64, requestBody []byte, metrics *streamMetrics) {
	h.logUsage(ctx, info, usage, latencyMs, requestBody, metrics)
}

// logUsage persists a usage record and updates connection metadata.
// addCacheCreationSplit records Anthropic's per-window split of a cache write
// beside the total. An upstream that does not report it leaves both at zero, so
// a row that never carried the split stays distinguishable from a 5m-only write.
func addCacheCreationSplit(tokens map[string]int, usage *translator.OpenAIUsage) {
	if usage.CacheCreation5mInputTokens > 0 {
		tokens["cache_creation_5m_input_tokens"] = usage.CacheCreation5mInputTokens
	}
	if usage.CacheCreation1hInputTokens > 0 {
		tokens["cache_creation_1h_input_tokens"] = usage.CacheCreation1hInputTokens
	}
}

// cacheCreationSplitJSON renders the split as comma-free JSON members, or ""
// when the upstream never reported it. joinJSONTail adds the separators.
func cacheCreationSplitJSON(usage *translator.OpenAIUsage) string {
	var parts []string
	if usage.CacheCreation5mInputTokens > 0 {
		parts = append(parts, fmt.Sprintf(`"cache_creation_5m_input_tokens":%d`, usage.CacheCreation5mInputTokens))
	}
	if usage.CacheCreation1hInputTokens > 0 {
		parts = append(parts, fmt.Sprintf(`"cache_creation_1h_input_tokens":%d`, usage.CacheCreation1hInputTokens))
	}
	return strings.Join(parts, ",")
}

func (h *ChatHandler) logUsage(ctx context.Context, info *UsageLogInfo, usage *translator.OpenAIUsage, latencyMs int64, requestBody []byte, metrics *streamMetrics) {
	if usage == nil {
		usage = &translator.OpenAIUsage{}
	}

	var ttftMs int64
	var respContent string
	if metrics != nil {
		ttftMs = metrics.TTFT
		respContent = metrics.ResponseBuf.String()
		if len(respContent) > constants.MaxResponseContentLen {
			respContent = truncateDetailText(respContent, constants.MaxResponseContentLen, "...[truncated]")
		}
	}

	// The repair runs before the evidence is derived, and the counter it fills
	// is tagged by hand rather than left to the derivation: a filled input
	// arrives as a positive count, which the derivation would otherwise read as
	// reported (#1758).
	repairedInput := repairTrailingInput(usage, requestBody)
	evidence := deriveUsageEvidence(usage, requestBody, respContent)
	if repairedInput {
		evidence.Input = usageFieldEvidence{Source: usageEstimated, Method: "body_estimate"}
	}
	// The generation-rate numerator: set after the fallback estimate so a turn
	// whose upstream reported no usage still logs a rate consistent with the
	// completion count actually billed.
	if metrics != nil {
		metrics.OutputTokens = usage.CompletionTokens
	}

	totalTokens := usage.PromptTokens + usage.CompletionTokens
	cachedTokens := usage.GetCachedTokens()
	cacheCreationTokens := usage.CacheCreationInputTokens

	// prompt_tokens is cache-inclusive, so the cached and cache-creation counts
	// are handed over too: the formula takes them out of the input rate and
	// charges them at their own, cheaper rate. The provider matters because
	// gateways can price the same model differently.
	cost := pricing.EstimateCost(info.Provider, info.Model, pricing.TokenCounts{
		PromptTokens:          usage.PromptTokens,
		CompletionTokens:      usage.CompletionTokens,
		CachedTokens:          cachedTokens,
		CacheCreationTokens:   cacheCreationTokens,
		CacheCreation1hTokens: usage.CacheCreation1hInputTokens,
		ReasoningTokens:       usage.ReasoningTokens(),
	})
	// The caller's address is part of the ledger record because "which client
	// is this?" is a usage question the dashboard now answers by dimension. It
	// is resolved once in the transport (middleware.ClientIP) and read here:
	// after a stream has been copied out, the *http.Request is gone.
	clientIP := middleware.ClientIPFromContext(ctx)
	// What the client received, and which payload stages this row kept: the
	// usage table filters by HTTP code and shows the capture icons, and both
	// have to be written here because after the stream only the row remains.
	stream := requestIsStreaming(requestBody)
	capture := captureStages(extractRequestMessages(requestBody), respContent)
	metaJSON := fmt.Sprintf(
		`{"provider":%q,"model":%q,"connectionId":%q,"clientIp":%q,"userAgent":%q,"httpStatus":%d,"stream":%t,"capture":%d}`,
		info.Provider, info.Model, info.ConnectionID, clientIP,
		handlerutil.ClientUserAgentFromContext(ctx), http.StatusOK, stream, capture,
	)

	// Built only when an Info line will actually be emitted: at LOG_LEVEL=error
	// — the level most deployments run at — the slice, the two metric calls and
	// the formatted compression summary were all discarded by shouldLog.
	if log.InfoEnabled() {
		usageKVs := []any{
			"provider", info.Provider, "model", info.Model,
			"prompt", usage.PromptTokens, "completion", usage.CompletionTokens, "cached", cachedTokens,
			"cache_creation", cacheCreationTokens, "cache_creation_5m", usage.CacheCreation5mInputTokens,
			"cache_creation_1h", usage.CacheCreation1hInputTokens,
			"ttft_ms", ttftMs, "latency_ms", latencyMs, "cost", cost,
		}
		if metrics != nil {
			usageKVs = append(usageKVs, "tok_per_sec", metrics.TokPerSec(), "max_gap_ms", metrics.MaxGapMs)
		}
		if info.SavedTokens > 0 {
			usageKVs = append(usageKVs, "compressed", fmt.Sprintf("%d->%d (%d%% saved)", info.OriginalInputTokens, info.OriginalInputTokens-info.SavedTokens, info.SavedPercent))
		}
		log.Info("usage", "logged", append(usageKVs, info.ConnIdentityKV()...)...)
	}

	// Reconcile the limiter's TPM reservation against what the turn actually
	// cost. Without this the bucket is charged an estimate forever: a key whose
	// prompts are consistently under-estimated spends past the limit that
	// exists to bound exactly that.
	//
	// The reservation was taken before dispatch, from a body the gateway may
	// since have rewritten, so the real total is the only honest number to
	// settle against.
	middleware.SettleTokenUsageFromContext(ctx, totalTokens)

	// reasoning_tokens belongs here for the same reason as the cache figures:
	// the stored row is what the dashboard bills and charts from, so omitting
	// it makes every reasoning turn look cheaper than it was.
	tokensJSON := fmt.Sprintf(`{"prompt_tokens":%d,"completion_tokens":%d,"total_tokens":%d,"cached_tokens":%d,"cache_creation_input_tokens":%d,"reasoning_tokens":%d%s}`,
		usage.PromptTokens, usage.CompletionTokens, totalTokens, cachedTokens, cacheCreationTokens,
		usage.ReasoningTokens(), joinJSONTail(cacheCreationSplitJSON(usage), usageEvidenceJSON(evidence)))
	// The caller is recorded beside the upstream credential (#365). A per-key
	// token budget is measured from what THAT client spent, and
	// usageHistory.apiKey holds the provider credential — which attributed every
	// request to a backend account and left the budget reading zero forever.
	clientKey := ""
	if caller := middleware.AuthenticatedApiKeyFromContext(ctx); caller != nil {
		clientKey = maskAPIKey(caller.Key)
	}
	bundle := &db.UsageBundleWrite{
		Provider: info.Provider, Model: info.Model, ConnectionID: info.ConnectionID,
		APIKey: maskAPIKey(info.APIKey), Endpoint: info.Endpoint,
		PromptTokens: usage.PromptTokens, CompletionTkns: usage.CompletionTokens,
		Cost: cost, Status: "success", TotalTokens: totalTokens,
		Meta: metaJSON, TokensJSON: tokensJSON, ClientKey: clientKey,
	}

	// Prometheus mirrors the row that was just inserted: a request is counted
	// once, labelled with the provider/model the usage row names, and never
	// with the caller's API key.
	observ.RecordUsage(
		info.Provider, info.Model, info.Endpoint, http.StatusOK,
		time.Duration(latencyMs)*time.Millisecond,
		usage.PromptTokens, usage.CompletionTokens,
		cost*1_000_000, ttftMs,
	)

	now := time.Now().UTC()
	reqID := fmt.Sprintf("%d-%s", now.UnixMilli(), info.Model)

	if h.Repo != nil && (info.SavedTokens > 0 || info.OriginalInputTokens > 0) {
		mode := resolveCompressionMode(h.TokenSaver, info.SavedTokens)
		skipReason := ""
		if info.SavedTokens == 0 {
			skipReason = "no_savings"
		}
		_ = h.Repo.InsertCompressionAnalytics(context.Background(), db.CompressionAnalyticsRecord{
			Timestamp:              now.Format(time.RFC3339),
			Provider:               info.Provider,
			Model:                  info.Model,
			Mode:                   mode,
			OriginalTokens:         info.OriginalInputTokens,
			CompressedTokens:       info.OriginalInputTokens - info.SavedTokens,
			TokensSaved:            info.SavedTokens,
			DurationMs:             int(latencyMs),
			RequestID:              reqID,
			ActualPromptTokens:     usage.PromptTokens,
			ActualCompletionTokens: usage.CompletionTokens,
			ActualTotalTokens:      totalTokens,
			ActualCacheReadTokens:  cachedTokens,
			ActualCacheWriteTokens: cacheCreationTokens,
			SkipReason:             skipReason,
		})
	}
	reqMsgs := extractRequestMessages(requestBody)

	// The five base keys are always stored, zero included; the rest stay zero
	// unless the upstream or the compressor reported them, which the omitzero
	// tags turn into absence — the same shape the map's conditional inserts gave.
	tokensMap := requestDetailTokens{
		PromptTokens:          usage.PromptTokens,
		CompletionTokens:      usage.CompletionTokens,
		CachedTokens:          cachedTokens,
		CacheCreationInTokens: cacheCreationTokens,
		ReasoningTokens:       usage.ReasoningTokens(),
	}
	tokensMap.CacheCreation5mIn = usage.CacheCreation5mInputTokens
	tokensMap.CacheCreation1hIn = usage.CacheCreation1hInputTokens
	if info.SavedTokens > 0 {
		tokensMap.OriginalInputTokens = info.OriginalInputTokens
		tokensMap.CompressedInputTokens = info.OriginalInputTokens - info.SavedTokens
		tokensMap.SavedTokens = info.SavedTokens
		tokensMap.SavedPercent = info.SavedPercent
	}

	startedAtUsage := info.StartedAt
	if startedAtUsage.IsZero() {
		startedAtUsage = now.Add(-time.Duration(latencyMs) * time.Millisecond)
	}

	// The terminal attempt's frame: the holder's stages are exactly this
	// attempt's (each try resets them), the handler's assembled response text
	// completes the client stage.
	successPayload, successPayloadState := h.finalizeCapture(ctx, reqID, []byte(respContent), nil)
	var successReq translator.OpenAIRequest
	_ = json.Unmarshal(requestBody, &successReq)
	successFindings := detection.DetectLoops(
		detection.ExtractToolCallsFromOpenAIMessages(successReq.Messages),
		"",
	)
	successLoopWarning := ""
	if len(successFindings) > 0 {
		successLoopWarning = successFindings[0].Message
	}
	row := requestDetailRow{
		ID:              reqID,
		Provider:        info.Provider,
		Model:           info.Model,
		RequestedModel:  info.RequestedModel,
		ConnectionID:    info.ConnectionID,
		ConnName:        info.ConnName,
		ConnEmail:       info.ConnEmail,
		Account:         info.AccountLabel(),
		APIKey:          maskAPIKey(info.APIKey),
		Combo:           info.ComboName,
		Protocol:        info.Protocol,
		CacheSource:     info.CacheSource,
		Status:          "success",
		HTTPStatus:      http.StatusOK,
		Stream:          stream,
		Capture:         capture,
		Payload:         successPayload,
		PayloadState:    successPayloadState,
		ReasoningEffort: reasoningEffortFromRequest(requestBody),
		ClientKey:       clientKey,
		ClientIP:        clientIP,
		ClientUserAgent: handlerutil.ClientUserAgentFromContext(ctx),
		ReportedModel:   reportedModelFor(info, metrics),
		Timestamp:       now.Format("2006-01-02T15:04:05.000Z"),
		StartedAt:       startedAtUsage.Format("2006-01-02T15:04:05.000Z"),
		EndedAt:         now.Format("2006-01-02T15:04:05.000Z"),
		Latency:         requestDetailLatency{Ttft: ttftMs, Total: latencyMs, Resolve: resolveMs(ctx)},
		Tokens:          tokensMap,
		Cost:            cost,
		Response:        requestDetailResponse{Content: collapseOversizedDataURLForLog(respContent)},
	}
	row.Request.Messages = reqMsgs
	if opt := optionalFindings(successFindings); opt != nil {
		row.Anomalies = opt
	}
	if rec := FallbackAttemptRecorderFrom(ctx); rec != nil {
		if attempts := rec.Snapshot(); len(attempts) > 0 {
			row.Attempts = attempts
		}
	}
	// The settings read decides the row's fate: the mask runs only when a row
	// will actually be written, so "off"/"errors_only" on a success pays no
	// scan for a payload that is never stored. The row goes to disk, so a
	// credential the client pasted is masked out of it before the write.
	logDetail := h.shouldLogRequestDetail(ctx, false)
	reqData, err := json.Marshal(row)
	if err != nil {
		log.Error("usage", "marshal request detail failed", "error", err)
		return
	}
	if logDetail {
		if masked, changed := redactStoredDetailBytes(reqData); changed {
			reqData = masked
		}
	}
	if logDetail {
		bundle.DetailID, bundle.DetailData = reqID, reqData
	}
	if h.Repo != nil {
		if err := h.Repo.WriteUsageBundle(*bundle); err != nil {
			log.Error("usage", "insert failed", "error", err)
		}
	}

	h.upsertDailyUsage(info.Provider, info.Model, info.Endpoint, info.ConnectionID, info.APIKey, clientKey, clientIP, usage.PromptTokens, usage.CompletionTokens, cachedTokens, cost)

	usagetracker.GetTracker().PushRecent(usagetracker.RecentRequest{
		Timestamp:        now.Format(time.RFC3339),
		Model:            info.Model,
		Provider:         info.Provider,
		RequestedModel:   info.RequestedModel,
		ComboName:        info.ComboName,
		LatencyMs:        latencyMs,
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		CachedTokens:     cachedTokens,
		Status:           "ok",
		LoopWarning:      successLoopWarning,
	}, h.Repo)
}

// optionalFindings keeps the anomalies key out of a clean row: the detector
// returns an empty slice for "nothing found", and writing `"anomalies": []` on
// every request would make absence indistinguishable from an empty verdict in
// the stored JSON.
func optionalFindings(findings []detection.LoopFinding) []detection.LoopFinding {
	if len(findings) == 0 {
		return nil
	}
	return findings
}

// extractRequestMessages extracts truncated messages from the request body for logging.
func extractRequestMessages(body []byte) []loggedMessage {
	var req translator.OpenAIRequest
	if err := json.Unmarshal(body, &req); err != nil || len(req.Messages) == 0 {
		return nil
	}
	return extractMessagesForLogging(req.Messages)
}

func extractMessagesForLogging(messages []translator.OpenAIMessage) []loggedMessage {
	if len(messages) == 0 {
		return nil
	}
	msgs := make([]loggedMessage, 0, len(messages))
	for _, m := range messages {
		content := extractContent(m.Content)
		content = truncateDetailText(content, constants.MaxMessageContentLen, "...")
		entry := loggedMessage{Role: m.Role, Content: content}
		if len(m.ToolCalls) > 0 {
			names := make([]string, 0, len(m.ToolCalls))
			for _, tc := range m.ToolCalls {
				names = append(names, toolCallSignature(tc.Function.Name, tc.Function.Arguments))
			}
			entry.ToolCalls = strings.Join(names, ",")
		}
		msgs = append(msgs, entry)
	}
	if len(msgs) > constants.MaxLoggedMessages {
		msgs = msgs[len(msgs)-constants.MaxLoggedMessages:]
	}
	return msgs
}

func toolCallSignature(name, args string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.TrimSpace(args)))
	return fmt.Sprintf("%s#%08x", name, h.Sum32())
}

// extractContent handles content that is either a string or array of content blocks.
func extractContent(content any) string {
	// Compaction runs here, before the per-message truncation the caller
	// applies, because that truncation cuts by byte: an inline image reaching it
	// is cut to a corrupt half-image no viewer can read, and its real size and
	// identity are already gone by the time the stored row is redacted. The
	// reference takes the full value's place inside the shared budget below.
	content = compactOversizedImages(content)
	switch v := content.(type) {
	case string:
		return v
	case []any:
		var b strings.Builder
		for _, block := range v {
			if b.Len() >= constants.MaxMessageContentLen {
				b.WriteString(" ...")
				break
			}
			m, ok := block.(map[string]any)
			if !ok {
				continue
			}
			// A Claude block carries its text under text/thinking/tool_use.input/
			// tool_result.content, never all under "text". Reading only "text"
			// logged every tool turn as an empty message, so the detail view
			// showed a 186k-token request as twenty empty rows and a lost tool
			// result could not be diagnosed from it.
			switch blockType(m) {
			case "tool_use":
				// Name only. The arguments are already logged by the entry
				// builder as `name#hash8` (toolCallSignature), and serialising
				// an arbitrary tool payload here would allocate in proportion to
				// a body the preview is about to discard.
				name, _ := m["name"].(string)
				writePreview(&b, "[tool_use "+truncateDetailText(name, 100, "...")+"]")
			case "tool_result":
				// A string is the shape a tool result actually has; anything
				// else gets a marker rather than a recursive walk of a payload
				// this preview would discard anyway.
				out, _ := m["content"].(string)
				writePreview(&b, "[tool_result "+truncateDetailText(out, 400, "...")+"]")
			case "thinking":
				// Checked assertion: a thinking block whose payload is null or
				// not a string used to panic the very request this log describes.
				thought, _ := m["thinking"].(string)
				writePreview(&b, "[thinking "+truncateDetailText(thought, 200, "...")+"]")
			}
			if preview := imageBlockPreview(m); preview != "" {
				writePreview(&b, preview)
			}
			if text, ok := m["text"].(string); ok {
				writePreview(&b, truncateDetailText(text, constants.MaxMessageContentLen, "..."))
			}
		}
		return b.String()
	default:
		return fmt.Sprintf("%v", content)
	}
}

// imageBlockPreview renders an inline media block as the compact reference
// compaction produced, or "" when the block carries no inline image.
// Without it the block loop appended nothing for image_url/file blocks, so an
// image was dropped from the stored row before redaction ever ran and the row
// kept no trace of it at all. A block at or under the limit renders nothing
// here and keeps its ordinary path.
func imageBlockPreview(m map[string]any) string {
	if inner, ok := m["image_url"].(map[string]any); ok {
		if ref, ok := inner["url"].(map[string]any); ok {
			if raw, err := json.Marshal(ref); err == nil {
				return string(raw)
			}
		}
	}
	if inner, ok := m["file"].(map[string]any); ok {
		if ref, ok := inner["file_data"].(map[string]any); ok {
			if raw, err := json.Marshal(ref); err == nil {
				return string(raw)
			}
		}
	}
	return ""
}

// writePreview appends one separator-prefixed fragment, cut to whatever is left
// of the shared budget. The cut happens before the copy, so a fragment the
// budget cannot hold is never built.
func writePreview(b *strings.Builder, fragment string) {
	remaining := constants.MaxMessageContentLen - b.Len()
	if remaining <= 0 {
		return
	}
	if b.Len() > 0 {
		b.WriteString(" ")
		remaining--
	}
	if len(fragment) > remaining {
		fragment = truncateDetailText(fragment, remaining, "")
	}
	b.WriteString(fragment)
}

// blockType names a content block by its own type field, falling back to the
// key that carries its payload for clients that omit it.
func blockType(m map[string]any) string {
	if t, ok := m["type"].(string); ok && t != "" {
		return t
	}
	switch {
	case m["input"] != nil:
		return "tool_use"
	case m["tool_use_id"] != nil:
		return "tool_result"
	case m["thinking"] != nil:
		return "thinking"
	}
	return ""
}

// upsertDailyUsage reads the existing daily aggregate, merges new tokens, and upserts.
func (h *ChatHandler) upsertDailyUsage(provider, model, endpoint, connectionID, apiKey, clientKey, clientIP string, promptTokens, completionTokens, cachedTokens int, cost float64) {
	dailyUsageMu.Lock()
	defer dailyUsageMu.Unlock()

	dateKey := time.Now().UTC().Format("2006-01-02")
	data := h.readDailyUsageForUpdate(dateKey)

	data.Requests++
	data.PromptTokens += promptTokens
	data.CompletionTokens += completionTokens
	data.CachedTokens += cachedTokens
	data.Cost += cost

	data.TotalPromptTokens += promptTokens
	data.TotalCompletionToken += completionTokens
	data.TotalRequests++

	// byProvider
	if data.ByProvider == nil {
		data.ByProvider = make(map[string]dailyUsageBucket)
	}
	pp := data.ByProvider[provider]
	pp.Requests++
	pp.PromptTokens += promptTokens
	pp.CompletionTokens += completionTokens
	pp.CachedTokens += cachedTokens
	pp.Cost += cost
	data.ByProvider[provider] = pp

	// byModel
	modelKey := model + "|" + provider
	if data.ByModel == nil {
		data.ByModel = make(map[string]dailyUsageModelBucket)
	}
	mm := data.ByModel[modelKey]
	mm.Requests++
	mm.PromptTokens += promptTokens
	mm.CompletionTokens += completionTokens
	mm.CachedTokens += cachedTokens
	mm.Cost += cost
	if mm.RawModel == "" {
		mm.RawModel = model
	}
	if mm.Provider == "" {
		mm.Provider = provider
	}
	data.ByModel[modelKey] = mm

	// byApiKey
	apiKeyVal := maskAPIKey(apiKey)
	if apiKeyVal == "" {
		apiKeyVal = "local-no-key"
	}
	akKey := apiKeyVal + "|" + model + "|" + provider
	if data.ByApiKey == nil {
		data.ByApiKey = make(map[string]dailyUsageApiKeyBucket)
	}
	ak := data.ByApiKey[akKey]
	ak.Requests++
	ak.PromptTokens += promptTokens
	ak.CompletionTokens += completionTokens
	ak.CachedTokens += cachedTokens
	ak.Cost += cost
	ak.RawModel = model
	ak.Provider = provider
	ak.APIKey = apiKeyVal
	data.ByApiKey[akKey] = ak

	// byClient: the caller's own key, which is a different question from the
	// upstream credential above ("who spent this?" vs "which account paid?").
	clientVal := clientKey
	if clientVal == "" {
		clientVal = "local-no-key"
	}
	if data.ByClient == nil {
		data.ByClient = make(map[string]dailyUsageBucket)
	}
	ck := data.ByClient[clientVal]
	ck.Requests++
	ck.PromptTokens += promptTokens
	ck.CompletionTokens += completionTokens
	ck.CachedTokens += cachedTokens
	ck.Cost += cost
	data.ByClient[clientVal] = ck

	// byClientIp: the caller's address. A row written before the address was
	// captured has none, and is skipped rather than bucketed as "unknown".
	if clientIP != "" {
		if data.ByClientIP == nil {
			data.ByClientIP = make(map[string]dailyUsageBucket)
		}
		ipBucket := data.ByClientIP[clientIP]
		ipBucket.Requests++
		ipBucket.PromptTokens += promptTokens
		ipBucket.CompletionTokens += completionTokens
		ipBucket.CachedTokens += cachedTokens
		ipBucket.Cost += cost
		data.ByClientIP[clientIP] = ipBucket
	}

	// byEndpoint
	epKey := endpoint + "|" + model + "|" + provider
	if data.ByEndpoint == nil {
		data.ByEndpoint = make(map[string]dailyUsageBucket)
	}
	ep := data.ByEndpoint[epKey]
	ep.Requests++
	ep.PromptTokens += promptTokens
	ep.CompletionTokens += completionTokens
	ep.CachedTokens += cachedTokens
	ep.Cost += cost
	if ep.Endpoint == "" {
		ep.Endpoint = endpoint
	}
	if ep.RawModel == "" {
		ep.RawModel = model
	}
	if ep.Provider == "" {
		ep.Provider = provider
	}
	data.ByEndpoint[epKey] = ep

	// byAccount
	if connectionID != "" {
		if data.ByAccount == nil {
			data.ByAccount = make(map[string]dailyUsageBucket)
		}
		acc := data.ByAccount[connectionID]
		acc.Requests++
		acc.PromptTokens += promptTokens
		acc.CompletionTokens += completionTokens
		acc.CachedTokens += cachedTokens
		acc.Cost += cost
		if acc.RawModel == "" {
			acc.RawModel = model
		}
		if acc.Provider == "" {
			acc.Provider = provider
		}
		data.ByAccount[connectionID] = acc
	}

	// providers (legacy nested format)
	if data.Providers == nil {
		data.Providers = make(map[string]dailyUsageProviderBlock)
	}
	pd := data.Providers[provider]
	pd.PromptTokens += promptTokens
	pd.CompletionTokens += completionTokens
	pd.Requests++
	if pd.Models == nil {
		pd.Models = make(map[string]dailyUsageModel)
	}
	md := pd.Models[model]
	md.PromptTokens += promptTokens
	md.CompletionTokens += completionTokens
	md.Requests++
	pd.Models[model] = md
	data.Providers[provider] = pd

	h.writeDailyUsageForUpdate(dateKey, data)
}

// upsertDailyUsageError records a failed request in the day's aggregate. It
// mirrors upsertDailyUsage's bucket shape for the fields a failure has — a
// provider and a model, no tokens and no cost — so the daily reader can answer
// both "how many requests" and "how many of them failed".
func (h *ChatHandler) upsertDailyUsageError(provider, model string) {
	dailyUsageMu.Lock()
	defer dailyUsageMu.Unlock()

	dateKey := time.Now().UTC().Format("2006-01-02")
	data := h.readDailyUsageForUpdate(dateKey)

	data.Requests++
	data.TotalRequests++
	data.Errors++

	if data.ByProvider == nil {
		data.ByProvider = make(map[string]dailyUsageBucket)
	}
	pp := data.ByProvider[provider]
	pp.Requests++
	pp.Errors++
	data.ByProvider[provider] = pp

	modelKey := model + "|" + provider
	if data.ByModel == nil {
		data.ByModel = make(map[string]dailyUsageModelBucket)
	}
	mm := data.ByModel[modelKey]
	mm.Requests++
	mm.Errors++
	if mm.RawModel == "" {
		mm.RawModel = model
	}
	if mm.Provider == "" {
		mm.Provider = provider
	}
	data.ByModel[modelKey] = mm

	h.writeDailyUsageForUpdate(dateKey, data)
}

// parseDailyData decodes an existing daily JSON string into the row. A row that
// cannot be decoded starts the merge empty, exactly as the uncached path did with
// the "" the error handed it.
func parseDailyData(raw string) *dailyUsageRow {
	if raw == "" {
		return &dailyUsageRow{}
	}
	var row dailyUsageRow
	if err := json.Unmarshal([]byte(raw), &row); err != nil {
		return &dailyUsageRow{}
	}
	return &row
}

// maskAPIKey returns a masked version of an API key for storage. The canonical
// implementation lives in handlerutil so the usage-stats reader can derive the
// same mask from a stored row to recover the key's name.
func maskAPIKey(key string) string {
	return handlerutil.MaskAPIKey(key)
}

func resolveCompressionMode(ts *shared.TokenSaverConfig, savedTokens int) string {
	hasRTK := savedTokens > 0
	hasCaveman := false
	hasPonytail := false
	hasADHD := false
	hasHeadroom := false
	hasDedup := false
	hasCompact := false
	hasCleanup := false

	if ts != nil {
		if ts.RTKEnabled() {
			hasRTK = true
		}
		hasCaveman = ts.CavemanEnabled()
		hasPonytail = ts.PonytailEnabled()
		hasADHD = ts.ADHDEnabled()
		hasHeadroom = ts.HeadroomEnabled()
		hasDedup = ts.DedupEnabled()
		hasCompact = ts.CompactEnabled()
		hasCleanup = ts.SafeCleanupEnabled()
	}

	personaCount := 0
	if hasCaveman {
		personaCount++
	}
	if hasPonytail {
		personaCount++
	}
	if hasADHD {
		personaCount++
	}

	// "stacked" means more than one distinct stage acted on the same request:
	// RTK, dedup, headroom and the style prompts are all separate stages.
	stageCount := personaCount
	if hasRTK {
		stageCount++
	}
	if hasDedup {
		stageCount++
	}
	if hasCompact {
		stageCount++
	}
	if hasCleanup {
		stageCount++
	}
	if hasHeadroom {
		stageCount++
	}
	if stageCount > 1 {
		return "stacked"
	}
	if hasRTK {
		return "rtk"
	}
	if hasDedup {
		return "dedup"
	}
	if hasCompact {
		return "compact"
	}
	if hasCleanup {
		return "cleanup"
	}
	if hasCaveman {
		return "caveman"
	}
	if hasADHD {
		return "adhd"
	}
	if hasPonytail {
		return "ponytail"
	}
	return "rtk"
}

// requestIsStreaming reads the client's `stream` flag out of the body the
// gateway accepted. The row keeps it because "was this a stream?" is a column
// in the usage table, and the request itself is gone by the time the row is written.
func requestIsStreaming(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	var probe struct {
		Stream bool `json:"stream"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		return false
	}
	return probe.Stream
}

// capture stage bits stored on a row: what the dashboard's icons report was
// kept. Tokens are always captured (they are counted, not stored verbatim).
const (
	captureRequest  = 1
	captureResponse = 2
	captureTokens   = 4
)

func captureStages(messages []loggedMessage, response string) int {
	stages := captureTokens
	if len(messages) > 0 {
		stages |= captureRequest
	}
	if strings.TrimSpace(response) != "" {
		stages |= captureResponse
	}
	return stages
}

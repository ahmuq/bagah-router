package middleware

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"9router/proxy/internal/auth"
	"9router/proxy/internal/budget"
	"9router/proxy/internal/handlerutil"
	"9router/proxy/internal/log"
	"9router/proxy/internal/models"
	"9router/proxy/internal/observ"
	"9router/proxy/internal/policy"
)

// RateLimiter implements per-key rate limiting with sliding window RPM,
// token bucket TPM, and concurrency control, plus a FIFO request queue.
type RateLimiter struct {
	mu      sync.Mutex
	windows map[string]*slidingWindow
	tokens  map[string]*tokenBucket
	active  map[string]*int32
	// queues holds each key's waiting queue. A request that cannot be admitted
	// immediately is parked at the tail and granted at the head, in arrival
	// order, when a slot frees or the RPM window rolls forward — the FIFO
	// fairness the reference's queue provides, so a burst cannot starve an
	// earlier caller.
	queues map[string]*waitQueue
	// windowTimers holds the per-key wake timers that fire when the RPM window
	// rolls far enough to admit the head waiter. One timer per key, removed when
	// it fires.
	windowTimers map[string]*time.Timer
	window       time.Duration
	// maxKeys bounds every per-key map. Eviction prunes them together.
	maxKeys int
	// maxQueueDepth bounds how many requests may park on ONE key. Past it a
	// request is refused rather than queued, so a flood against a saturated
	// key costs a 429, not one goroutine per caller. It is a field, not a
	// constant, so a test can shrink it.
	maxQueueDepth int
	// plans resolves the plan template assigned to a key (F-3). Atomic so a
	// late wiring call cannot race a request in flight; nil means the install
	// has no plan tier, which is every setup that has not configured one.
	plans atomic.Pointer[policy.PlanSource]
	// budgetSpend reads a key's per-period spend (F-2). Atomic for the same
	// reason as plans; nil means no budget is wired, and the engine's Armed()
	// short-circuit means a nil reader is never dereferenced for a key that
	// has no budget configured.
	budgetSpend atomic.Pointer[budget.Reader]
	// ipLimits is the operator's per-client-IP request ceiling. Atomic for the
	// same reason as plans: it can be changed without a restart, and a reader
	// must never observe a half-written value. nil means no IP ceiling.
	ipLimits atomic.Pointer[IPLimits]
}

type tokenBucket struct {
	tokens     float64
	lastRefill time.Time
}

// NewRateLimiter creates a new rate limiter with the given window size.
func NewRateLimiter(window time.Duration) *RateLimiter {
	if window <= 0 {
		window = time.Minute
	}
	return &RateLimiter{
		windows:       make(map[string]*slidingWindow),
		tokens:        make(map[string]*tokenBucket),
		active:        make(map[string]*int32),
		queues:        make(map[string]*waitQueue),
		windowTimers:  make(map[string]*time.Timer),
		window:        window,
		maxKeys:       10000,
		maxQueueDepth: DefaultMaxQueueDepth,
	}
}

// SetPlanSource wires the plan tier (F-3). Call it before the first request;
// the atomic pointer keeps a later rewiring safe for readers already resolving
// a key.
func (rl *RateLimiter) SetPlanSource(src policy.PlanSource) {
	if rl == nil {
		return
	}
	rl.plans.Store(&src)
}

// planSource returns the wired plan source, or nil when none was set.
func (rl *RateLimiter) planSource() policy.PlanSource {
	if rl == nil {
		return nil
	}
	p := rl.plans.Load()
	if p == nil {
		return nil
	}
	return *p
}

// SetBudgetReader wires the per-period spend reader (F-2). Call it before the
// first request; the atomic pointer keeps a later rewiring safe for readers
// already measuring a key.
func (rl *RateLimiter) SetBudgetReader(src budget.Reader) {
	if rl == nil {
		return
	}
	rl.budgetSpend.Store(&src)
}

// budgetReader returns the wired spend reader, or nil when none was set.
func (rl *RateLimiter) budgetReader() budget.Reader {
	if rl == nil {
		return nil
	}
	p := rl.budgetSpend.Load()
	if p == nil {
		return nil
	}
	return *p
}

// Check verifies if a request is allowed under the given limits.
// Returns (allowed, retryAfterSec, scope), where scope names the axis that
// refused the request ("rpm", "tpm", or "concurrency") and is empty when the
// request was allowed. The scope is returned rather than re-derived so a metric
// label reflects the limit that actually tripped.
//
// Check is the NON-blocking gate. It never queues; a caller that wants to wait
// for a slot uses Acquire, which shares the same admit test.

// TokenUsageReader reports a key's cumulative prompt+completion tokens, which
// is what a lifetime tokenQuota is measured against. It is a narrow interface
// so the limiter does not bind to the repository and a test can supply a fixed
// number without a database.
type TokenUsageReader interface {
	GetApiKeyTokenUsage(rawKey string) (int, error)
}

// RequireRateLimit creates a middleware that enforces per-key rate limits.
//
// TPM is charged against the request's own prompt tokens, so the body is read
// once here to size it and then handed to the next handler intact. Reading it
// unconditionally would buffer large uploads for every request, so it is only
// read when a TPM limit is actually configured.
//
// Order matters. The lifetime quota is a hard budget refused before anything
// else. TPM is a continuous refill and is NOT queueable, so it is charged and
// may refuse outright. RPM and concurrency are both queueable: a request waits
// in the key's FIFO queue, up to queueTimeoutMs, for the window to roll or a
// concurrent slot to free. A key with no queue timeout configured keeps the
// pre-queue behaviour (refuse immediately), because Acquire tries once when the
// timeout is zero.
func RequireRateLimit(rl *RateLimiter, defaults Defaults, usage TokenUsageReader) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			apiKey := GetAuthenticatedApiKey(r)
			if apiKey == nil {
				next.ServeHTTP(w, r)
				return
			}

			limits := limitsFor(r.Context(), apiKey, defaults, rl.planSource())
			// The budget reader lives on the limiter, and budgetCheck is a
			// sibling function rather than a closure over it, so the limiter
			// travels on the request context. It is recorded only when a
			// budget is actually armed: a key with no budget configured —
			// which is every key on an install that has not set one — must not
			// pay a context allocation on the hot path.
			if limits.Budget.Armed() {
				r = withRateLimiter(r, rl)
			}

			// Lifetime token quota: a hard budget, refused with 403 the same way
			// a not-yet-ported plan-tier cap would be. It is checked before
			// RPM/TPM because an exhausted key must not consume a slot or a
			// request stamp on its way to being told no.
			if quotaCheck(w, r, apiKey, limits, usage) {
				return
			}
			// Windowed budgets next: the same stop-before-dispatch reasoning
			// applies, and a spent day must not park a request it cannot serve.
			if windowQuotaCheck(w, r, apiKey, limits, usage) {
				return
			}
			// Per-period budget (F-2): a spend ceiling over daily/weekly/
			// monthly/total. It runs after the token quotas for the same
			// reason — an exhausted key must not spend a queue slot on its way
			// to a refusal — and before TPM so an over-budget request is
			// answered with 402 rather than a token-bucket 429 that would send
			// the client looking at the wrong limit.
			if budgetCheck(w, r, apiKey, limits) {
				return
			}

			// TPM is charged up front and is not queueable: a token bucket
			// refills continuously, so a queued request could be admitted and
			// immediately re-refused forever. It is checked before the queue so
			// an oversized prompt is refused without waiting at all.
			pendingTPM := 0
			if limits.TPM > 0 {
				pendingTPM = promptTokensForRequest(r)
				if allowed, retryAfter, scope := rl.checkTPMOnly(apiKey.ID, limits.TPM, pendingTPM); !allowed {
					rejectRateLimited(w, apiKey.ID, limits, retryAfter, scope)
					return
				}
			}

			// Per-IP admission runs before the key's own windows. It is the one
			// axis that survives a caller minting fresh keys: a reseller's
			// per-key ceiling protects each key, while a per-IP ceiling protects
			// the upstream account from one host holding many keys. It is
			// skipped entirely when the operator configured no IP ceiling, so a
			// default install pays nothing for it.
			if ipLimits := rl.IPLimits(); ipLimits.Armed() {
				ip := auth.LoginClientIP(r)
				if _, ok := rl.AcquireIP(r.Context(), ip, ipLimits, ipQueueTimeout); !ok {
					rejectIPRateLimited(w, ip)
					return
				}
			}

			// RPM, RPH, RPD and concurrency: admit now if there is room,
			// otherwise wait in FIFO order up to the key's queue timeout. The
			// caller's context is passed so a client that hangs up leaves the
			// queue instead of being granted a slot and dispatched upstream for
			// nobody.
			waited, ok := rl.AcquireWithWindows(r.Context(), apiKey.ID, limits.RPM, limits.RPH, limits.RPD, limits.Concurrency, limits.QueueTimeout)
			if !ok {
				// The TPM charge was taken before the queue. A request the queue
				// refused never reaches the metering path, so the settle hook can
				// never reconcile it: the charge has to be given back here, or a
				// key under a flood spends its token budget on turns that were
				// never served.
				if pendingTPM > 0 {
					rl.RefundTPM(apiKey.ID, limits.TPM, pendingTPM)
				}
				rejectRateLimited(w, apiKey.ID, limits, queueRetryAfter(limits), queueScope(limits))
				return
			}
			if waited > 0 {
				observ.ObserveRateLimitQueueWait(waited.Seconds())
			}
			if limits.Concurrency > 0 {
				defer rl.ReleaseConcurrency(apiKey.ID)
			}

			// The admitted path now answers "how much headroom is left"
			// with the same header names the refusal uses, so a client
			// reads one vocabulary on both responses and can pace itself
			// instead of colliding with the ceiling to learn its budget.
			// Written before the handler starts, so streaming responses
			// carry them too. A key with no armed axis writes nothing.
			writeRemainingRateLimitHeaders(w, rl.RemainingQuota(apiKey.ID, limits))

			// A TPM charge is an estimate; the meter reconciles it once the real
			// usage is known. The reservation travels on the context so the settle
			// hook is only installed for requests that were actually charged, and
			// only now that the request is admitted.
			if limits.TPM > 0 {
				r = r.WithContext(withReservedTokens(r.Context(), pendingTPM))
			}

			next.ServeHTTP(w, r)
		})
	}
}

// queueLimit names the configured value a queue timeout was waiting on, so the
// refusal can report the number the operator actually set.
func queueLimit(limits Limits) int {
	if limits.Concurrency > 0 {
		return limits.Concurrency
	}
	return limits.RPM
}

// Snapshot reports the live admission state of a scope key: how many requests sit
// in its RPM window and how many hold a concurrency slot right now.
//
// It exists for the debug trail a refused provider attempt writes. From the
// refusal alone, "this endpoint is busy" and "this limit is set absurdly low"
// look identical; these two numbers are what tell them apart, and a queue wait
// (which leaves no trace in the window) is why the concurrency count is reported
// even when RPM is the axis that refused.
//
// Stale stamps are excluded rather than counted: the window's own pruning happens
// on the write path, so a count that trusted the slice would report the peak of
// every window that ever rolled, which is exactly the number that would make an
// operator raise a limit that is already generous.
func (rl *RateLimiter) Snapshot(keyID string) (windowCount, active int) {
	if rl == nil || keyID == "" {
		return 0, 0
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()
	cutoff := time.Now().Add(-rl.window)
	if w, ok := rl.windows[keyID]; ok {
		for _, stamp := range w.stamps {
			if stamp.After(cutoff) {
				windowCount++
			}
		}
	}
	if counter, ok := rl.active[keyID]; ok && counter != nil {
		active = int(atomic.LoadInt32(counter))
	}
	return windowCount, active
}

// checkTPMOnly charges the token bucket and names the refusal when it is full.
// It is separate from Check so the middleware can run TPM before the queue: a
// TPM refusal must not park the request first.
func (rl *RateLimiter) checkTPMOnly(keyID string, tpm, tokens int) (bool, int, string) {
	now := time.Now()
	if rl.checkTPM(keyID, tpm, tokens, now) {
		return true, 0, ""
	}
	return false, rl.tpmRetryAfter(keyID, tpm, tokens), "tpm"
}

// queueScope names which axis a queue timeout was waiting on, for the metric
// label. When both are capped, concurrency is the likelier cause of a wait, but
// the label is only a hint; the Retry-After carries the actionable value.
func queueScope(limits Limits) string {
	if limits.Concurrency > 0 {
		return "concurrency"
	}
	return "rpm"
}

// quotaCheck refuses a key whose lifetime token budget is spent. It returns
// true when the request was written a 403 and the handler must stop.
//
// A failed quota read allows the request: a storage blip must not lock a key
// out of a service it has always been able to call, which mirrors how a failed
// allowlist read degrades to "allow all". The quota is a spend ceiling, not an
// access grant, so failing open costs at most a delayed enforcement.
func quotaCheck(w http.ResponseWriter, r *http.Request, apiKey *models.APIKey, limits Limits, usage TokenUsageReader) bool {
	if limits.TokenQuota <= 0 || usage == nil || apiKey.Key == "" {
		return false
	}
	used, err := usage.GetApiKeyTokenUsage(apiKey.Key)
	if err != nil {
		log.Warn("rate limit", "token quota read failed, allowing", "key", apiKey.ID, "error", err)
		return false
	}
	if used < limits.TokenQuota {
		return false
	}
	log.Warn("rate limit", "token quota exhausted", "key", apiKey.ID, "used", used, "quota", limits.TokenQuota)
	observ.IncRateLimitReject("token_quota", apiKey.ID)
	rejectQuotaExhausted(w, used, limits.TokenQuota)
	return true
}

// windowQuotaCheck refuses a key whose daily or monthly token budget is spent.
// Windows are UTC-clock — the day resets at midnight, the month on the 1st —
// because that is the clock the share page's bars read, and a recipient seeing
// "resets in 3h" must be told the same truth the limiter acts on.
//
// Failure policy mirrors quotaCheck: a failed ledger read allows the request,
// and a reader without window support (a Test double) skips enforcement.
func windowQuotaCheck(w http.ResponseWriter, r *http.Request, apiKey *models.APIKey, limits Limits, usage TokenUsageReader) bool {
	if usage == nil || apiKey.Key == "" {
		return false
	}
	windowed, ok := usage.(WindowTokenUsageReader)
	if !ok {
		return false
	}
	now := time.Now().UTC()
	if limits.DailyQuota > 0 {
		dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		if used, err := windowed.GetApiKeyWindowTokenUsage(apiKey.Key, dayStart); err != nil {
			log.Warn("rate limit", "daily quota read failed, allowing", "key", apiKey.ID, "error", err)
		} else if used >= limits.DailyQuota {
			log.Warn("rate limit", "daily token quota exhausted", "key", apiKey.ID, "used", used, "quota", limits.DailyQuota)
			observ.IncRateLimitReject("daily_token_quota", apiKey.ID)
			rejectWindowQuota(w, "Daily", used, limits.DailyQuota, time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC))
			return true
		}
	}
	if limits.MonthlyQuota > 0 {
		monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		if used, err := windowed.GetApiKeyWindowTokenUsage(apiKey.Key, monthStart); err != nil {
			log.Warn("rate limit", "monthly quota read failed, allowing", "key", apiKey.ID, "error", err)
		} else if used >= limits.MonthlyQuota {
			log.Warn("rate limit", "monthly token quota exhausted", "key", apiKey.ID, "used", used, "quota", limits.MonthlyQuota)
			observ.IncRateLimitReject("monthly_token_quota", apiKey.ID)
			rejectWindowQuota(w, "Monthly", used, limits.MonthlyQuota, time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC))
			return true
		}
	}
	return false
}

// rejectWindowQuota answers a spent windowed budget with 403 and the reset
// moment — unlike a lifetime quota, waiting genuinely helps here, so the
// headers say when.
func rejectWindowQuota(w http.ResponseWriter, window string, used, quota int, resetAt time.Time) {
	w.Header().Set("X-Token-Quota-Window", window)
	w.Header().Set("X-Token-Quota-Limit", strconv.Itoa(quota))
	w.Header().Set("X-Token-Quota-Used", strconv.Itoa(used))
	w.Header().Set("X-Token-Quota-Reset", strconv.FormatInt(resetAt.Unix(), 10))
	handlerutil.WriteJSONError(w, http.StatusForbidden,
		fmt.Sprintf("%s token quota exhausted for this API key (%d/%d). Resets %s.",
			window, used, quota, resetAt.UTC().Format(time.RFC3339)))
}

// queueRetryAfter is the Retry-After for a request that timed out waiting for a
// concurrency slot. The wait is bounded by the key's own timeout, so that is
// the honest answer: retrying sooner only means parking again for the same span.
func queueRetryAfter(limits Limits) int {
	if limits.QueueTimeout <= 0 {
		return 1
	}
	return int(limits.QueueTimeout.Seconds()) + 1
}

// budgetCheck refuses a key that has spent its per-period budget (F-2).
// It returns true when the request was written a 402 and the handler must
// stop.
//
// The spend read is skipped entirely for a key with no budget armed, so an
// install that has not configured one pays nothing per request. A failed read
// fails open for the same reason quotaCheck does: a storage blip must not
// lock a key out of a service it has always been able to call.
//
// A key that is over its alert threshold but under a soft ceiling is served
// with a warning header rather than refused, so a client can see the budget
// closing without being cut off mid-session.
func budgetCheck(w http.ResponseWriter, r *http.Request, apiKey *models.APIKey, limits Limits) bool {
	if !limits.Budget.Armed() || apiKey == nil || apiKey.Key == "" {
		return false
	}
	reader := rlFromRequest(r)
	if reader == nil {
		return false
	}
	d := budget.Check(r.Context(), reader.budgetReader(), apiKey.Key, limits.Budget, time.Now())
	if d.Alerting && !d.Refuse {
		w.Header().Set("X-Budget-Status", "approaching")
	}
	if !d.Refuse {
		return false
	}
	log.Warn("rate limit", "budget exhausted", "key", apiKey.ID, "axis", d.Axis,
		"spendMicros", d.Spend.Micros, "spendTokens", d.Spend.Tokens)
	observ.IncRateLimitReject("budget_"+d.Axis, apiKey.ID)
	rejectBudgetExhausted(w, d)
	return true
}

// rlFromRequest recovers the limiter that is running this middleware. The
// closure in RequireRateLimit holds it, but the helper is called from a
// sibling function rather than from inside that closure, so it travels on the
// request context instead.
type rlCtxKey struct{}

// withRateLimiter records the limiter on the request context.
func withRateLimiter(r *http.Request, rl *RateLimiter) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), rlCtxKey{}, rl))
}

// rlFromRequest returns the limiter recorded by withRateLimiter, or nil.
func rlFromRequest(r *http.Request) *RateLimiter {
	if r == nil {
		return nil
	}
	rl, _ := r.Context().Value(rlCtxKey{}).(*RateLimiter)
	return rl
}

// rejectBudgetExhausted answers a key that has spent its period budget.
//
// 402 rather than 403: the lifetime token quota is an access decision, while
// this one is a payment-adjacent one — the request is well-formed and the key
// is valid, it simply has no budget left to spend. Retry-After names the
// period reset, which for a total budget is absent because waiting never
// helps there.
func rejectBudgetExhausted(w http.ResponseWriter, d budget.Decision) {
	if !d.ResetAt.IsZero() {
		secs := int(time.Until(d.ResetAt).Seconds())
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
	}
	if d.Axis == "cost" {
		w.Header().Set("X-Budget-Limit", budget.FormatMicros(d.Limits.LimitMicros))
		w.Header().Set("X-Budget-Spent", budget.FormatMicros(d.Spend.Micros))
		handlerutil.WriteJSONError(w, http.StatusPaymentRequired,
			fmt.Sprintf("Budget exhausted for this API key ($%s of $%s this %s period).",
				budget.FormatMicros(d.Spend.Micros), budget.FormatMicros(d.Limits.LimitMicros), d.Limits.Period))
		return
	}
	w.Header().Set("X-Budget-Limit", strconv.FormatInt(d.Limits.LimitTokens, 10))
	w.Header().Set("X-Budget-Spent", strconv.FormatInt(d.Spend.Tokens, 10))
	handlerutil.WriteJSONError(w, http.StatusPaymentRequired,
		fmt.Sprintf("Token budget exhausted for this API key (%d of %d this %s period).",
			d.Spend.Tokens, d.Limits.LimitTokens, d.Limits.Period))
}

// rejectQuotaExhausted answers a key that has spent its lifetime token budget.
//
// A quota is not a per-window rate, so the answer is a plain 403 with the spend
// it reached: Retry-After and X-RateLimit-Reset would both promise that waiting
// helps, and for a lifetime budget only an operator raising the quota does.
func rejectQuotaExhausted(w http.ResponseWriter, used, quota int) {
	w.Header().Set("X-Token-Quota-Limit", strconv.Itoa(quota))
	w.Header().Set("X-Token-Quota-Used", strconv.Itoa(used))
	handlerutil.WriteJSONError(w, http.StatusForbidden,
		fmt.Sprintf("Token quota exhausted for this API key (%d/%d).", used, quota))
}

// EffectiveTPM returns the TPM limit that applies to a key, resolving the
// key's column against the plan tier and the operator's global default
// exactly as the limiter does. It is a method so it resolves through the same
// plan source the limiter charged against.
//
// The metering path needs the same number the limiter charged: reconciling the
// real usage against a different limit would settle the charge into the wrong
// bucket.
func (rl *RateLimiter) EffectiveTPM(ctx context.Context, d Defaults, apiKey *models.APIKey) int {
	return limitsFor(ctx, apiKey, d, rl.planSource()).TPM
}

// reservedCtxKey carries the TPM charge the limiter took for this request, and
// tokenSettlerKey the hook that reconciles it once the real usage is known.
type reservedCtxKey struct{}

type tokenSettlerKey struct{}

// withReservedTokens records the TPM reservation on the context so the metering
// path can settle it.
func withReservedTokens(ctx context.Context, reserved int) context.Context {
	return context.WithValue(ctx, reservedCtxKey{}, reserved)
}

// ReservedTokensFromContext returns the TPM reservation, or false when no TPM
// limit applied and therefore nothing was charged.
func ReservedTokensFromContext(ctx context.Context) (int, bool) {
	if ctx == nil {
		return 0, false
	}
	v, ok := ctx.Value(reservedCtxKey{}).(int)
	return v, ok
}

// WithTokenSettler installs the hook the metering path calls with the turn's
// real token count.
func WithTokenSettler(ctx context.Context, settle func(actual int)) context.Context {
	if ctx == nil || settle == nil {
		return ctx
	}
	return context.WithValue(ctx, tokenSettlerKey{}, settle)
}

// SettleTokenUsageFromContext reconciles the reservation against actual usage,
// if this request had one. A request that was never charged, or whose handler
// never reached the meter, simply has nothing to settle.
func SettleTokenUsageFromContext(ctx context.Context, actual int) {
	if ctx == nil {
		return
	}
	if settle, ok := ctx.Value(tokenSettlerKey{}).(func(int)); ok {
		settle(actual)
	}
}

// Defaults supplies the operator's global fallback, read fresh per request so
// a settings change takes effect without a restart. It takes the request
// context so the read can share the request's one settings-row read instead of
// querying SQLite again.
type Defaults func(ctx context.Context) Limits

// Limits is the effective limit set for one key.
type Limits struct {
	RPM         int
	TPM         int
	Concurrency int
	// RPH and RPD bound requests per hour and per day. RPM alone cannot express
	// a reseller's daily tier without also capping the minute, and a daily
	// ceiling is the axis abuse actually trips: a key can sit far under its
	// minute cap all day and still drain the upstream account.
	RPH int
	RPD int
	// TokenQuota caps the key's cumulative prompt+completion tokens. It is
	// enforced before dispatch and is not a per-window rate: it only ever
	// decreases the key's remaining budget.
	TokenQuota int
	// QueueTimeout is how long a request may wait for a free concurrency slot
	// before it is refused instead of served.
	QueueTimeout time.Duration
	// DailyQuota and MonthlyQuota are windowed token budgets charged from the
	// ledger (UTC day / calendar month). Like TokenQuota they never come from
	// the global fallback or a plan: a default cap would hit every key, and a
	// window budget belongs to the key the share link minted.
	DailyQuota   int
	MonthlyQuota int
	// Budget is the per-period spend ceiling. Zero-valued means no budget,
	// which is what every key without one resolves to.
	Budget budget.Limits
}

// WindowTokenUsageReader reports a key's ledger tokens within one window. It
// is optional on the quota reader: a reader that predates windowed budgets
// (only lifetime usage) simply never enforces them, exactly like quotaCheck
// fails open on a failed read.
type WindowTokenUsageReader interface {
	GetApiKeyWindowTokenUsage(rawKey string, windowStart time.Time) (int, error)
}

// limitsFor resolves the effective limits for a key.
//
// Precedence, least specific first: the operator's global default, the plan
// assigned to the key, then the key's own column. That ordering is what keeps
// a global default from quietly capping a key that was deliberately given a
// higher budget, and lets a plan cap many keys while a single key still
// escapes its plan without editing the plan for everyone on it.
//
// The plan layer comes from policy.Resolve, the one place that merge happens.
func limitsFor(ctx context.Context, apiKey *models.APIKey, d Defaults, plans policy.PlanSource) Limits {
	// A nil Defaults means the operator configured no global fallback, which
	// is the same as a fallback of zero. Every install without the settings
	// keys reaches here, so it must not be a nil call.
	var out Limits
	if d != nil {
		out = d(ctx)
	}
	// The plan tier arrives with the key's own overrides already folded in, so
	// this one value carries the whole precedence rule — global default, then
	// plan, then key — and the two sources can never be applied in the wrong
	// order by two call sites.
	pol := policy.Resolve(plans, apiKey)
	if pol.RPM > 0 {
		out.RPM = pol.RPM
	}
	if pol.TPM > 0 {
		out.TPM = pol.TPM
	}
	// The hourly and daily ceilings resolve exactly like RPM: plan first (which
	// already carries the key's own columns), then the operator default.
	if pol.RPH > 0 {
		out.RPH = pol.RPH
	}
	if pol.RPD > 0 {
		out.RPD = pol.RPD
	}
	if pol.Concurrency > 0 {
		out.Concurrency = pol.Concurrency
	}
	// The quota is a lifetime budget, so it is never taken from the global
	// fallback and never from a plan: a default token quota would silently cap
	// every key in the install, and a plan's token limit is a per-period
	// budget the budget engine enforces — a different guarantee.
	if pol.TokenQuota > 0 {
		out.TokenQuota = pol.TokenQuota
	}
	// Windowed budgets likewise belong to the key alone — the share engine
	// writes them at issue time and they travel with the key, never a plan.
	if keyDaily := derefInt(apiKey.DailyQuota); keyDaily > 0 {
		out.DailyQuota = keyDaily
	}
	if keyMonthly := derefInt(apiKey.MonthlyQuota); keyMonthly > 0 {
		out.MonthlyQuota = keyMonthly
	}
	// Per-period budget. It comes from the same resolution as everything
	// else here — global default has no budget axis, so it is plan-then-key
	// only — and a key with no plan and no columns resolves to the zero
	// Limits, which the engine short-circuits without a database read.
	out.Budget = budget.Limits{
		LimitMicros: pol.LimitMicros,
		LimitTokens: pol.LimitTokens,
		Period:      pol.Period,
		AlertPct:    pol.AlertPct,
		HardCutoff:  pol.HardCutoff,
	}

	// Queue timeout. The default only applies when the CONCURRENCY cap is the
	// key's own or its plan's: a cap that arrived only from the operator's
	// global fallback must not silently acquire a 60s queue. On the release
	// before that change such a key was refused immediately, and turning that
	// into a minute-long wait is a behaviour change the dashboard cannot show
	// (the key reads "unset").
	//
	// So the ordering is deliberate: peek at the key's own columns first.
	keyConc := derefInt(apiKey.RateLimitConcurrency)
	keyQueue := derefInt(apiKey.QueueTimeoutMs)
	switch {
	case keyQueue > 0:
		// The operator set a queue timeout on the key: honour it, and it
		// applies whether the concurrency cap is per-key or from its plan.
		out.QueueTimeout = time.Duration(keyQueue) * time.Millisecond
	case keyConc > 0:
		// The key set its own concurrency cap but no timeout: the documented
		// default applies.
		out.QueueTimeout = DefaultQueueTimeout
	case pol.PlanID != "" && pol.Concurrency > 0:
		// The concurrency cap came from the key's plan. A plan is assigned to
		// this key deliberately, so it queues like the key's own cap rather
		// than behaving like the global fallback. Reaching this branch means
		// the key's own column is 0, so pol.Concurrency is the plan's value.
		out.QueueTimeout = DefaultQueueTimeout
	case out.Concurrency > 0:
		// Concurrency came only from the global fallback: no queueing. This is
		// the pre-change behaviour for such a key, and it is the one reading
		// that keeps a global default from changing an existing install.
		out.QueueTimeout = 0
	}
	return out
}

// DefaultMaxQueueDepth is how many requests may wait on one key. It bounds the
// memory a saturated key can hold: each parked request is a live goroutine with
// its parsed body, so an unbounded queue turns a rate-limit rejection into
// unbounded growth. Chosen well above any real concurrency ceiling so it never
// refuses a legitimate burst, but low enough to cap a flood.
const DefaultMaxQueueDepth = 1024

// DefaultQueueTimeout is how long a request waits for a free concurrency slot
// when the key sets its own concurrency cap but no queueTimeoutMs. It matches
// the upstream reference's own 60s fallback, so a key that only sets a
// concurrency cap behaves the same on both gateways rather than being refused
// on the first collision here. It is NOT applied when the concurrency cap came
// from the operator's global fallback: see limitsFor.
const DefaultQueueTimeout = 60 * time.Second

func derefInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

// rejectRateLimited answers a refused request.
//
// The headers name which limit was hit rather than a single X-RateLimit-Limit,
// because a key can be bounded on three independent axes at once and a client
// that has to guess cannot back off correctly. X-RateLimit-Limit still carries
// RPM for the clients that only read the standard name.
func rejectRateLimited(w http.ResponseWriter, keyID string, limits Limits, retryAfter int, scope string) {
	log.Warn("rate limit", "key", keyID, "retryAfter", retryAfter, "scope", scope)
	observ.IncRateLimitReject(rateLimitScope(scope), keyID)

	w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	if limits.RPM > 0 {
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(limits.RPM))
		w.Header().Set("X-RateLimit-Limit-RPM", strconv.Itoa(limits.RPM))
	}
	if limits.TPM > 0 {
		w.Header().Set("X-RateLimit-Limit-TPM", strconv.Itoa(limits.TPM))
	}
	if limits.Concurrency > 0 {
		w.Header().Set("X-RateLimit-Limit-Concurrency", strconv.Itoa(limits.Concurrency))
	}
	w.Header().Set("X-RateLimit-Remaining", "0")
	w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(time.Duration(retryAfter)*time.Second).Unix(), 10))

	handlerutil.WriteJSONError(w, http.StatusTooManyRequests,
		fmt.Sprintf("Rate limit exceeded. Retry after %ds.", retryAfter))
}

// remainingAxis is one armed axis's headroom on the success path: its
// ceiling and what the key has left after the admitted request.
type remainingAxis struct {
	// Name is the axis header suffix ("RPM", "TPM", ...) and matches the
	// rejection path's X-RateLimit-Limit-<Name> spelling, so one client
	// parser reads both responses.
	Name      string
	Limit     int
	Remaining int
}

// remainingQuota is the full headroom view writeRemainingRateLimitHeaders
// renders. Reset is the epoch second when the tightest armed request
// window next frees a slot; 0 means no request window is armed.
type remainingQuota struct {
	axes  []remainingAxis
	reset int64
}

// RemainingQuota reads the limiter's live state for one key and reports
// what the key has left on every armed axis, after the request that is
// being admitted.
//
// It exists so the success path can answer "how much headroom do I
// have" without waiting for the 429 that ends the guessing. The numbers
// are read, not estimated: the request windows count the stamps the
// admit path already recorded (so the in-flight request is included),
// and the token bucket performs the same lazy refill checkTPM performs,
// so the value is the bucket's current truth rather than a second
// accounting layer.
//
// A key with no armed axis returns an empty quota and never takes the
// lock: the common case on a fresh install pays nothing for the
// feature.
func (rl *RateLimiter) RemainingQuota(keyID string, limits Limits) remainingQuota {
	spans := spansFor(limits.RPM, limits.RPH, limits.RPD, rl.window)
	if len(spans) == 0 && limits.TPM <= 0 && limits.Concurrency <= 0 {
		return remainingQuota{}
	}

	now := time.Now()
	quota := remainingQuota{}

	rl.mu.Lock()
	defer rl.mu.Unlock()

	if list, exists := rl.windows[keyID]; exists {
		for _, span := range spans {
			cutoff := now.Add(-span.length)
			used, oldest := 0, time.Time{}
			for _, t := range list.stamps {
				if !t.After(cutoff) {
					continue
				}
				used++
				if oldest.IsZero() || t.Before(oldest) {
					oldest = t
				}
			}
			remaining := span.limit - used
			if remaining < 0 {
				// A key admitted while its window was already at the
				// ceiling (the concurrency-queue path) reports zero,
				// never an underflow a client would read as a bug.
				remaining = 0
			}
			quota.axes = append(quota.axes, remainingAxis{
				Name:      strings.ToUpper(span.axis),
				Limit:     span.limit,
				Remaining: remaining,
			})
			if !oldest.IsZero() {
				if frees := oldest.Add(span.length).Unix(); quota.reset == 0 || frees < quota.reset {
					quota.reset = frees
				}
			}
		}
	}

	if limits.TPM > 0 {
		bucket, exists := rl.tokens[keyID]
		if exists {
			// The same refill checkTPM applies before it answers, so the
			// header shows the available tokens as of now.
			elapsed := now.Sub(bucket.lastRefill).Seconds()
			if elapsed > 0 {
				refillRate := float64(limits.TPM) / rl.window.Seconds()
				bucket.tokens += elapsed * refillRate
				if bucket.tokens > float64(limits.TPM) {
					bucket.tokens = float64(limits.TPM)
				}
				bucket.lastRefill = now
			}
			available := int(bucket.tokens)
			if available < 0 {
				available = 0
			}
			quota.axes = append(quota.axes, remainingAxis{
				Name:      "TPM",
				Limit:     limits.TPM,
				Remaining: available,
			})
		}
	}

	if limits.Concurrency > 0 {
		inFlight := 0
		if counter, exists := rl.active[keyID]; exists && counter != nil {
			inFlight = int(atomic.LoadInt32(counter))
		}
		remaining := limits.Concurrency - inFlight
		if remaining < 0 {
			remaining = 0
		}
		quota.axes = append(quota.axes, remainingAxis{
			Name:      "Concurrency",
			Limit:     limits.Concurrency,
			Remaining: remaining,
		})
	}

	return quota
}

// writeRemainingRateLimitHeaders renders one quota onto a response,
// before the handler starts writing it. The names match
// rejectRateLimited's vocabulary exactly: a client parses one spelling
// on both the 200 and the 429 path, with the remaining counts actually
// meaning something on the former.
func writeRemainingRateLimitHeaders(w http.ResponseWriter, quota remainingQuota) {
	if len(quota.axes) == 0 {
		return
	}
	for _, axis := range quota.axes {
		w.Header().Set("X-RateLimit-Limit-"+axis.Name, strconv.Itoa(axis.Limit))
		w.Header().Set("X-RateLimit-Remaining-"+axis.Name, strconv.Itoa(axis.Remaining))
		if axis.Name == "RPM" {
			// The RFC-draft standard names carry RPM, the axis every
			// generic client reads, exactly as the rejection path does.
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(axis.Limit))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(axis.Remaining))
		}
	}
	if quota.reset > 0 {
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(quota.reset, 10))
	}
}

// rateLimitScope names which axis refused the request, for the metric label.
//
// The label is a closed vocabulary of five values, so a key id can never become
// a metric cardinality explosion. The caller passes the axis it actually
// refused on: inferring it from the Limits here mislabelled a concurrency-queue
// timeout as "rpm" whenever the key also had an RPM cap, which is exactly the
// common case and would have hidden queue pressure behind the wrong series.
func rateLimitScope(scope string) string {
	switch scope {
	case "rpm", "tpm", "concurrency", "token_quota":
		return scope
	default:
		return "rpm"
	}
}

// maxTokenScanBody caps how much of a body the limiter buffers to size a TPM
// charge. A prompt past this is charged from its declared length instead of
// being read, so a large multimodal or base64 payload cannot make every
// request hold two copies of itself in memory.
const maxTokenScanBody = 4 << 20 // 4 MiB

// promptTokensForRequest sizes the prompt for the TPM charge, leaving r.Body
// readable for the next handler.
func promptTokensForRequest(r *http.Request) int {
	if r.Body == nil || r.Body == http.NoBody {
		return 0
	}
	// A body too large to buffer is charged from the declared length, which
	// over-counts relative to a real tokenizer. Biasing high is the safe
	// direction for a limit: it can reject a request that would have fit,
	// never admit one that would not.
	if r.ContentLength > maxTokenScanBody {
		return int(r.ContentLength/4) + 1
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxTokenScanBody))
	if err != nil {
		// The body is consumed on error and cannot be handed on. Charging the
		// request and letting the handler see a closed body would turn a
		// limiter problem into a request failure, so the limiter declines to
		// judge it.
		return 0
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return estimatePromptTokens(body)
}

// ipQueueTimeout is how long an IP may wait for a free slot. IP admission is a
// flood guard, not a fairness queue: a caller already over its host ceiling is
// the caller the ceiling exists to slow down, so it is refused immediately
// rather than parked. A zero value here is the policy, not an unset default.
const ipQueueTimeout time.Duration = 0

// ipLimits holds the operator's per-IP ceiling. It is an atomic pointer for the
// same reason as plans: an operator can change it without a restart, and a
// reader already resolving limits must not observe a half-written value.
func (rl *RateLimiter) SetIPLimits(l IPLimits) {
	if rl == nil {
		return
	}
	rl.ipLimits.Store(&l)
}

// IPLimits returns the configured per-IP ceiling, or the zero value when none
// was set. The zero value is what Armed reads, so an install that never
// configured one runs no IP work at all.
func (rl *RateLimiter) IPLimits() IPLimits {
	if rl == nil {
		return IPLimits{}
	}
	if p := rl.ipLimits.Load(); p != nil {
		return *p
	}
	return IPLimits{}
}

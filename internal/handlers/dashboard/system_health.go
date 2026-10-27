package dashboard

import (
	"net/http"
	"os"
	"runtime"
	"time"

	"9router/proxy/internal/handlerutil"
	"9router/proxy/internal/proc"
)

// processStartedAt is this process's boot time as far as the dashboard is
// concerned. A package-level value is exact enough for an uptime tile: it is
// initialised when the handler package loads, microseconds after main starts.
var processStartedAt = time.Now()

// HandleSystemHealth reports the runtime numbers the console's health tiles
// show. They are process-local and unauthenticated-by-nature, so the route sits
// in the dashboard group where a session is required.
func (h *DashboardHandler) HandleSystemHealth(w http.ResponseWriter, r *http.Request) {
	rss, cpu, usageErr := proc.SelfUsage()
	payload := map[string]any{
		"uptimeSeconds": int64(time.Since(processStartedAt).Seconds()),
		"goroutines":    runtime.NumGoroutine(),
		"goVersion":     runtime.Version(),
		"platform":      runtime.GOOS + "/" + runtime.GOARCH,
		"cpuCount":      runtime.NumCPU(),
		"pid":           os.Getpid(),
	}
	if usageErr == nil {
		payload["rssBytes"] = rss
		payload["cpuPercent"] = cpu
	}
	handlerutil.WriteJSON(w, http.StatusOK, payload)
}

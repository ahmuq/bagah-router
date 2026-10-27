package handlers

import (
	"net/http"
	"strings"

	json "encoding/json/v2"
	"net/url"
	"time"

	"9router/proxy/internal/db"
	"9router/proxy/internal/handlerutil"
	"9router/proxy/internal/middleware"
	"9router/proxy/internal/payloadcapture"
)

// callerOwnsRequest guards captured bodies: when the caller authenticated with
// an API key (the dashboard group admits active keys), the frame is served only
// if the detail row's clientKey matches that key's ledger mask. Request ids are
// time+model strings, so without this any key could enumerate another tenant's
// prompts by walking a window.
func callerOwnsRequest(repo *db.Repo, r *http.Request, requestID string) bool {
	key := middleware.GetAuthenticatedApiKey(r)
	if key == nil {
		// Session or CLI caller: the operator is the owner of everything.
		return true
	}
	detail, err := repo.GetRequestDetailByID(requestID)
	if err != nil || detail == "" {
		return false
	}
	var row struct {
		ClientKey string `json:"clientKey"`
	}
	if err := json.Unmarshal([]byte(detail), &row); err != nil {
		return false
	}
	return row.ClientKey != "" && row.ClientKey == handlerutil.MaskAPIKey(key.Key)
}

// HandleRequestPayload serves one request's captured frame: the four body
// surfaces (client request, provider request, provider response, client
// response) that the request detail row only summarizes.
//
// The reference row is written by the store's worker a few milliseconds after
// the capture was requested, so a drawer that opens fast after a request
// finished can find nothing yet — that window answers 404 with state
// "capturing" rather than an error, and the next open shows the frame.
func HandleRequestPayload(repo *db.Repo) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := url.PathUnescape(r.PathValue("id"))
		if err != nil || id == "" {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid request id")
			return
		}
		if !callerOwnsRequest(repo, r, id) {
			handlerutil.WriteJSONError(w, http.StatusNotFound, "request_not_found")
			return
		}
		row, err := repo.GetLatestTelemetryPayloadByRequest(r.Context(), id)
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if row == nil {
			handlerutil.WriteJSON(w, http.StatusNotFound, map[string]any{
				"state": "capturing_or_absent",
			})
			return
		}
		store := payloadcapture.Get()
		if store == nil {
			handlerutil.WriteJSON(w, http.StatusNotFound, map[string]any{"state": "capture_disabled"})
			return
		}
		frame, err := store.Read(payloadcapture.FrameReference{
			Storage:  row.Storage,
			File:     row.File,
			Offset:   row.Offset,
			Length:   row.Length,
			Checksum: row.Checksum,
			Version:  row.Version,
		})
		if err != nil {
			// A frame that no longer parses is a storage fault, not a missing
			// one: 410 Gone names it exactly.
			handlerutil.WriteJSON(w, http.StatusGone, map[string]any{
				"state": "frame_unreadable",
				"error": err.Error(),
			})
			return
		}
		handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
			"payload":    frame,
			"stages":     row.Stages,
			"capturedAt": row.CapturedAt,
			"expiresAt":  row.ExpiresAt,
		})
	}
}

// HandleRequestPayloadDownload serves the captured frame as a file, with the
// stored detail row as the fallback when no frame exists (capture off, or an
// older row). One click gives an operator the whole artefact to attach to a
// bug report — the reference's "Download telemetry" button.
func HandleRequestPayloadDownload(repo *db.Repo) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := url.PathUnescape(r.PathValue("id"))
		if err != nil || id == "" {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid request id")
			return
		}
		if !callerOwnsRequest(repo, r, id) {
			handlerutil.WriteJSONError(w, http.StatusNotFound, "request_not_found")
			return
		}
		safe := strings.NewReplacer("/", "_", "\\", "_", "..", "_").Replace(id)
		filename := "request-" + safe + "-detail.json"
		var body []byte
		row, rowErr := repo.GetLatestTelemetryPayloadByRequest(r.Context(), id)
		if rowErr != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, rowErr.Error())
			return
		}
		if row != nil {
			// A frame that exists but cannot be read is a storage fault, not a
			// reason to hand over a different artifact under a success status.
			store := payloadcapture.Get()
			if store == nil {
				handlerutil.WriteJSONError(w, http.StatusGone, "payload_store_unavailable")
				return
			}
			frame, readErr := store.Read(payloadcapture.FrameReference{
				Storage: row.Storage, File: row.File, Offset: row.Offset,
				Length: row.Length, Checksum: row.Checksum, Version: row.Version,
			})
			if readErr != nil {
				handlerutil.WriteJSONError(w, http.StatusGone, "frame_unreadable: "+readErr.Error())
				return
			}
			encoded, marshalErr := json.Marshal(frame)
			if marshalErr != nil {
				handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to encode frame")
				return
			}
			body = encoded
			filename = "request-" + safe + "-payload.json"
		} else {
			detail, detailErr := repo.GetRequestDetailByID(id)
			if detailErr != nil {
				handlerutil.WriteJSONError(w, http.StatusNotFound, "request_not_found")
				return
			}
			body = []byte(detail)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}
}

// HandlePayloadReclaim runs the prune pass on demand: expired reference rows,
// then frame files whose every frame has expired. This is what the Data
// Management panel's reclaim button calls; the retention loop runs the same
// pass on its timer.
func HandlePayloadReclaim(repo *db.Repo) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		store := payloadcapture.Get()
		if store == nil {
			handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
				"rows": 0, "files": 0, "enabled": false,
			})
			return
		}
		rows, err := repo.PruneTelemetryPayloadsByAge(r.Context())
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		now := time.Now()
		files := store.PruneFiles(now, now.Add(-payloadcapture.MaxRetention))
		filesOnDisk, bytesOnDisk := store.DirStats()
		count, refBytes, err := repo.CountTelemetryPayloads(r.Context())
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
			"rows":      rows,
			"files":     files,
			"enabled":   true,
			"liveRows":  count,
			"liveBytes": refBytes,
			"diskFiles": filesOnDisk,
			"diskBytes": bytesOnDisk,
		})
	}
}

// HandlePayloadStats answers the Data Management panel's disk-usage line:
// what the reference table accounts for, and what the frame directory
// actually occupies. The two can disagree while the writer's backlog drains
// or after a damaged-file window; both numbers are reported rather than one
// being derived from the other.
func HandlePayloadStats(repo *db.Repo) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		count, refBytes, err := repo.CountTelemetryPayloads(r.Context())
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		filesOnDisk, bytesOnDisk := 0, int64(0)
		if store := payloadcapture.Get(); store != nil {
			filesOnDisk, bytesOnDisk = store.DirStats()
		}
		handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
			"liveRows":  count,
			"liveBytes": refBytes,
			"diskFiles": filesOnDisk,
			"diskBytes": bytesOnDisk,
		})
	}
}

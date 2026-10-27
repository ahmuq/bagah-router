package handlers

import (
	"net/http"
	"strings"

	json "encoding/json/v2"
	"net/url"
	"time"

	"9router/proxy/internal/db"
	"9router/proxy/internal/handlerutil"
	"9router/proxy/internal/payloadcapture"
)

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
		safe := strings.NewReplacer("/", "_", "\\", "_", "..", "_").Replace(id)
		filename := "request-" + safe + "-detail.json"
		var body []byte
		if row, err := repo.GetLatestTelemetryPayloadByRequest(r.Context(), id); err == nil && row != nil {
			if store := payloadcapture.Get(); store != nil {
				frame, readErr := store.Read(payloadcapture.FrameReference{
					Storage: row.Storage, File: row.File, Offset: row.Offset,
					Length: row.Length, Checksum: row.Checksum, Version: row.Version,
				})
				if readErr == nil {
					if encoded, marshalErr := json.Marshal(frame); marshalErr == nil {
						body = encoded
						filename = "request-" + safe + "-payload.json"
					}
				}
			}
		}
		if body == nil {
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

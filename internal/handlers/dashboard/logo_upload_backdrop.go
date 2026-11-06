package dashboard

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"9router/proxy/internal/config"
	"9router/proxy/internal/handlerutil"
)

// The dashboard backdrop is the second asset an operator uploads rather than
// links. It lives beside the logo, under the same DATA_DIR/uploads slot, and is
// served back from /uploads, so one upload reaches every device that opens the
// dashboard — including the login page, which renders before any session
// exists.
//
// Before this, the backdrop was a Blob in the browser's IndexedDB and the
// framing knobs were localStorage: the change was real, but only on the browser
// that made it. A second device kept the bundled artwork, which reads as "the
// upload did not work".

const (
	// backdropUploadField is the multipart field name the dashboard posts.
	backdropUploadField = "file"
	// backdropMaxBytes caps the stored asset. It matches the browser-side limit
	// the Appearance page enforces (12 MiB) so a file the picker accepts is not
	// rejected by the server afterwards; it also bounds what one upload can put
	// into the operator's data dir, and what a booted dashboard must download.
	backdropMaxBytes = 12 << 20
	// backdropUploadMemory is the in-memory portion ParseMultipartForm buffers
	// before spilling to disk.
	backdropUploadMemory = 1 << 20
	// The three settings keys that describe the stored asset live beside the
	// other settings keys in backdrop_settings.go, because internal/db parses
	// them and cannot import this package.
)

// backdropExtensions maps the accepted extensions to the media type served for
// them. Videos are included because the Appearance page has always accepted
// them; the type matters here — served as image/*, a video renders as nothing.
var backdropExtensions = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
	".gif":  "image/gif",
	".avif": "image/avif",
	".mp4":  "video/mp4",
	".webm": "video/webm",
}

// backdropFileName is the single stored name for the backdrop, derived from the
// extension the upload actually carries. One fixed base name means replacing
// the artwork overwrites the previous asset instead of accumulating a file per
// upload, and the revision query string is what tells browsers to re-fetch.
func backdropFileName(ext string) string {
	return "backdrop" + ext
}

// isBackdropName reports whether a request path names the stored backdrop. The
// name is rebuilt from the extension list rather than trusted from the URL, so
// a wildcard serve cannot be turned into a reader for other files.
func isBackdropName(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	if _, ok := backdropExtensions[ext]; !ok {
		return false
	}
	return name == backdropFileName(ext)
}

// backdropDir returns the directory holding operator-supplied dashboard assets.
func backdropDir() (string, error) {
	dir := filepath.Join(config.ResolveDataDir(), uploadsDirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// HandleUploadBackdrop handles POST /api/settings/background.
//
// The body is multipart/form-data with a single "file" field. On success the
// stored settings gain appBackgroundUrl (the path this gateway serves the file
// from), appBackgroundType and a bumped appBackgroundRevision, so every
// dashboard — not just the uploader's browser — picks the artwork up on its
// next settings read and re-fetches past any cached copy.
func (h *DashboardHandler) HandleUploadBackdrop(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(backdropUploadMemory); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "failed to parse multipart form: "+err.Error())
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	file, header, err := r.FormFile(backdropUploadField)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "missing '"+backdropUploadField+"' field in multipart form")
		return
	}
	defer func() { _ = file.Close() }()

	ext := strings.ToLower(filepath.Ext(header.Filename))
	mediaType, ok := backdropExtensions[ext]
	if !ok {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "background must be a PNG, JPEG, WebP, GIF, AVIF, MP4 or WebM file")
		return
	}
	if header.Size > backdropMaxBytes {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "background must be 12 MB or smaller")
		return
	}

	dir, err := backdropDir()
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to prepare the upload directory: "+err.Error())
		return
	}
	// The slot holds one asset: a previous upload under a different extension
	// would otherwise linger and be served by a URL nobody chose.
	for staleExt := range backdropExtensions {
		if staleExt == ext {
			continue
		}
		_ = os.Remove(filepath.Join(dir, backdropFileName(staleExt)))
	}

	// The cap is enforced on the bytes actually read, not on the declared
	// Content-Length: a request that understates its size must not write past it.
	limited := io.LimitReader(file, backdropMaxBytes+1)
	dst, err := os.Create(filepath.Join(dir, backdropFileName(ext)))
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to create the background file: "+err.Error())
		return
	}
	written, copyErr := func() (int64, error) {
		defer func() { _ = dst.Close() }()
		return io.Copy(dst, limited)
	}()
	if copyErr != nil {
		_ = os.Remove(filepath.Join(dir, backdropFileName(ext)))
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to write the background file: "+copyErr.Error())
		return
	}
	if written > backdropMaxBytes {
		_ = os.Remove(filepath.Join(dir, backdropFileName(ext)))
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "background must be 12 MB or smaller")
		return
	}

	url := "/" + uploadsDirName + "/" + backdropFileName(ext)
	revision := backdropRevision(h) + 1
	if err := h.Repo.UpdateSettingsRaw(map[string]any{
		backdropURLKey:      url,
		backdropTypeKey:     mediaType,
		backdropRevisionKey: revision,
	}); err != nil {
		_ = os.Remove(filepath.Join(dir, backdropFileName(ext)))
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to save the background setting: "+err.Error())
		return
	}

	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"url":       url,
		"mediaType": mediaType,
		"revision":  revision,
		"bytes":     written,
	})
}

// HandleClearBackdrop handles DELETE /api/settings/background.
//
// The stored asset is removed and the three settings keys are cleared, so every
// device falls back to the bundled artwork on its next read. The framing knobs
// (opacity, blur, scale) are left alone: they are a separate preference, and
// removing an image is not a request to forget how it was shown.
func (h *DashboardHandler) HandleClearBackdrop(w http.ResponseWriter, r *http.Request) {
	if err := h.Repo.UpdateSettingsRaw(map[string]any{
		backdropURLKey:      "",
		backdropTypeKey:     "",
		backdropRevisionKey: backdropRevision(h) + 1,
	}); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to clear the background setting: "+err.Error())
		return
	}
	if dir, err := backdropDir(); err == nil {
		for ext := range backdropExtensions {
			_ = os.Remove(filepath.Join(dir, backdropFileName(ext)))
		}
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

// backdropRevision reads the stored revision counter, which bumps on every
// upload and every clear so a client can tell "same file" from "same name".
func backdropRevision(h *DashboardHandler) int {
	raw, err := h.Repo.GetSettingsRaw()
	if err != nil || raw == nil {
		return 0
	}
	switch v := raw[backdropRevisionKey].(type) {
	case float64:
		return int(v)
	case int64:
		return int(v)
	case int:
		return v
	}
	return 0
}

// serveBackdrop streams a stored backdrop, reporting whether the request was
// answered. A missing file answers 404 rather than falling through, because the
// settings may still point at it and a silent HTML body would be decoded as
// image bytes by the browser.
func serveBackdrop(w http.ResponseWriter, r *http.Request, name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	mediaType, ok := backdropExtensions[ext]
	if !ok {
		return false
	}
	dir, err := backdropDir()
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return true
	}
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			handlerutil.WriteJSONError(w, http.StatusNotFound, "not found")
			return true
		}
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return true
	}
	defer func() { _ = f.Close() }()

	stat, err := f.Stat()
	if err != nil || stat.IsDir() {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "not found")
		return true
	}

	w.Header().Set("Content-Type", mediaType)
	// The revision query string is what busts the cache, so the file itself may
	// be cached for a while: a re-upload changes the URL, not the bytes behind
	// an unchanged one.
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Range support comes from ServeContent, which matters for a video
	// backdrop: a browser seeks a <video> before it plays it.
	http.ServeContent(w, r, name, stat.ModTime(), f)
	return true
}

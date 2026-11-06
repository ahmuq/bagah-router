package dashboard

import (
	json "encoding/json/v2"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The backdrop is a gateway setting, not a browser preference: it used to live
// in IndexedDB, so an upload changed only the device that made it. These tests
// pin the server half — upload, serve, publish, clear.

func backdropUploadRequest(t *testing.T, filename, content, contentType string) *http.Request {
	t.Helper()
	var buf strings.Builder
	w := multipart.NewWriter(&buf)
	part, err := w.CreatePart(map[string][]string{
		"Content-Disposition": {`form-data; name="file"; filename="` + filename + `"`},
		"Content-Type":        {contentType},
	})
	if err != nil {
		t.Fatalf("create part: %v", err)
	}
	if _, err := io.WriteString(part, content); err != nil {
		t.Fatalf("write part: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/settings/background", strings.NewReader(buf.String()))
	req.Header.Set("Content-Type", w.FormDataContentType())
	return req
}

func withTempDataDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	t.Setenv("NINE_ROUTER_DATA_DIR", dir)
}

func TestBackdropUploadServePublishClear(t *testing.T) {
	withTempDataDir(t)
	repo, cleanup := setupTestDB(t)
	defer cleanup()
	h := &DashboardHandler{Repo: repo}

	rec := httptest.NewRecorder()
	h.HandleUploadBackdrop(rec, backdropUploadRequest(t, "wall.png", "\x89PNG\r\n\x1a\nbytes", "image/png"))
	if rec.Code != http.StatusOK {
		t.Fatalf("upload status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var up struct {
		URL      string `json:"url"`
		Revision int    `json:"revision"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &up); err != nil {
		t.Fatalf("decode upload: %v", err)
	}
	if up.URL != "/uploads/backdrop.png" || up.Revision != 1 {
		t.Fatalf("upload = %+v, want /uploads/backdrop.png revision 1", up)
	}

	// Served back with the right type and range support.
	serve := httptest.NewRecorder()
	h.HandleServeUploads(serve, httptest.NewRequest(http.MethodGet, up.URL, nil))
	if serve.Code != http.StatusOK || serve.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("serve = %d %q, want 200 image/png", serve.Code, serve.Header().Get("Content-Type"))
	}

	// Published to the pre-auth branding endpoint so the login screen and every
	// other device see it.
	brand := httptest.NewRecorder()
	h.HandleGetPublicBranding(brand, httptest.NewRequest(http.MethodGet, "/api/branding", nil))
	var branding map[string]any
	if err := json.Unmarshal(brand.Body.Bytes(), &branding); err != nil {
		t.Fatalf("decode branding: %v", err)
	}
	if branding["appBackgroundUrl"] != up.URL || branding["appBackgroundType"] != "image/png" {
		t.Fatalf("branding = %+v, want the uploaded backdrop", branding)
	}
	if rev, _ := branding["appBackgroundRevision"].(float64); int(rev) != 1 {
		t.Fatalf("branding revision = %v, want 1", branding["appBackgroundRevision"])
	}

	// A replacement bumps the revision (the cache-buster) and removes the old
	// extension from the slot.
	rec = httptest.NewRecorder()
	h.HandleUploadBackdrop(rec, backdropUploadRequest(t, "clip.mp4", "fake-mp4", "video/mp4"))
	if rec.Code != http.StatusOK {
		t.Fatalf("video upload status = %d, body=%s", rec.Code, rec.Body.String())
	}
	dir, err := backdropDir()
	if err != nil {
		t.Fatalf("backdrop dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "backdrop.png")); !os.IsNotExist(err) {
		t.Errorf("stale backdrop.png still on disk after a mp4 upload")
	}
	video := httptest.NewRecorder()
	h.HandleServeUploads(video, httptest.NewRequest(http.MethodGet, "/uploads/backdrop.mp4", nil))
	if video.Code != http.StatusOK || video.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("video serve = %d %q, want 200 video/mp4", video.Code, video.Header().Get("Content-Type"))
	}

	// Clearing removes the asset and the published values.
	clear := httptest.NewRecorder()
	h.HandleClearBackdrop(clear, httptest.NewRequest(http.MethodDelete, "/api/settings/background", nil))
	if clear.Code != http.StatusOK {
		t.Fatalf("clear status = %d", clear.Code)
	}
	missing := httptest.NewRecorder()
	h.HandleServeUploads(missing, httptest.NewRequest(http.MethodGet, "/uploads/backdrop.mp4", nil))
	if missing.Code != http.StatusNotFound {
		t.Fatalf("serve after clear = %d, want 404", missing.Code)
	}
	brand = httptest.NewRecorder()
	h.HandleGetPublicBranding(brand, httptest.NewRequest(http.MethodGet, "/api/branding", nil))
	if err := json.Unmarshal(brand.Body.Bytes(), &branding); err != nil {
		t.Fatalf("decode branding: %v", err)
	}
	if branding["appBackgroundUrl"] != "" {
		t.Fatalf("branding url after clear = %v, want empty", branding["appBackgroundUrl"])
	}
}

func TestBackdropUploadRejectsUnsupportedType(t *testing.T) {
	withTempDataDir(t)
	repo, cleanup := setupTestDB(t)
	defer cleanup()
	h := &DashboardHandler{Repo: repo}

	rec := httptest.NewRecorder()
	h.HandleUploadBackdrop(rec, backdropUploadRequest(t, "evil.svg", "<svg onload='x'/>", "image/svg+xml"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("svg upload status = %d, want 400 (an SVG is a script container)", rec.Code)
	}
}

func TestServeUploadsRefusesUnknownBackdropName(t *testing.T) {
	withTempDataDir(t)
	repo, cleanup := setupTestDB(t)
	defer cleanup()
	h := &DashboardHandler{Repo: repo}

	for _, path := range []string{"/uploads/backdrop-other.png", "/uploads/backdrop.png/../logo.png", "/uploads/..%2fbackdrop.png"} {
		rec := httptest.NewRecorder()
		h.HandleServeUploads(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", path, rec.Code)
		}
	}
}

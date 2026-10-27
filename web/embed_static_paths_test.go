package web

import "testing"

// The router derives its static routes from this list. A file that exists in
// the bundle but is missing here is embedded, shipped, and then answered with
// 404 — the console backdrop shipped that way and the dashboard fell back to a
// flat colour behind its glass panels.
func TestStaticPathsCoversBundleAssets(t *testing.T) {
	paths := StaticPaths()
	if len(paths) == 0 {
		t.Fatal("StaticPaths() is empty; the bundle was not built or was not embedded")
	}
	present := make(map[string]bool, len(paths))
	for _, name := range paths {
		present[name] = true
	}

	// Assets the running dashboard requests by name.
	for _, required := range []string{"app-backdrop.svg", "favicon.svg", "sw.js", "manifest.webmanifest"} {
		if !present[required] {
			t.Errorf("StaticPaths() is missing %q; /%s would answer 404", required, required)
		}
	}

	if present["index.html"] {
		t.Error("StaticPaths() must not route index.html; the SPA routes own it")
	}
}

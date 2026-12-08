package spa

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	frontend "dispatcher/web"
)

func handler(t *testing.T) http.Handler {
	t.Helper()
	h, err := Handler()
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func firstAsset(t *testing.T) string {
	t.Helper()
	entries, err := fs.ReadDir(frontend.Build, "build/client/assets")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			return "/assets/" + entry.Name()
		}
	}
	t.Fatal("no built assets to serve")
	return ""
}

func TestFingerprintedAssetsAreCachedForever(t *testing.T) {
	recorder := httptest.NewRecorder()
	handler(t).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, firstAsset(t), nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control = %q, want %q", got, "public, max-age=31536000, immutable")
	}
	if recorder.Header().Get("ETag") == "" {
		t.Error("asset served without an ETag")
	}
}

func TestAssetRevalidationReturnsNotModified(t *testing.T) {
	handler := handler(t)
	asset := firstAsset(t)
	first := httptest.NewRecorder()
	handler.ServeHTTP(first, httptest.NewRequest(http.MethodGet, asset, nil))

	request := httptest.NewRequest(http.MethodGet, asset, nil)
	request.Header.Set("If-None-Match", first.Header().Get("ETag"))
	second := httptest.NewRecorder()
	handler.ServeHTTP(second, request)

	if second.Code != http.StatusNotModified {
		t.Fatalf("status = %d, want 304", second.Code)
	}
	if second.Body.Len() != 0 {
		t.Errorf("304 carried %d bytes of body", second.Body.Len())
	}
}

func TestAppShellIsRevalidatedNotReused(t *testing.T) {
	for _, path := range []string{"/", "/analytics"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Accept", "text/html")
		recorder := httptest.NewRecorder()
		handler(t).ServeHTTP(recorder, request)

		if recorder.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", path, recorder.Code)
		}
		if got := recorder.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("%s Cache-Control = %q, want %q", path, got, "no-cache")
		}
		if recorder.Header().Get("ETag") == "" {
			t.Errorf("%s served the shell without an ETag", path)
		}
	}
}

func TestClientRouteFallbackVariesOnAccept(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/analytics", nil)
	request.Header.Set("Accept", "text/html")
	recorder := httptest.NewRecorder()
	handler(t).ServeHTTP(recorder, request)

	if got := recorder.Header().Get("Vary"); !strings.Contains(got, "Accept") {
		t.Errorf("Vary = %q, want it to include Accept", got)
	}
}

func TestMissingAssetIsNotCached(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/assets/gone-DEADBEEF.js", nil)
	request.Header.Set("Accept", "*/*")
	recorder := httptest.NewRecorder()
	handler(t).ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
}

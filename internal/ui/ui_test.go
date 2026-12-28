package ui

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

const builtPage = `<!doctype html><html lang="en"><head>`

var built = fstest.MapFS{
	"index.html":      {Data: []byte(builtPage)},
	"theme.js":        {Data: []byte("theme")},
	"assets/a-123.js": {Data: []byte("code")},
}

func request(t *testing.T, method, path, etag string) *httptest.ResponseRecorder {
	t.Helper()
	h, err := New(built, `hu"`)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(t.Context(), method, path, nil)
	r.Header.Set("If-None-Match", etag)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAnswers(t *testing.T) {
	const (
		// Escaped: the setting is checked, but this must not depend on it.
		page    = `<!doctype html><html lang="en" data-default-language="hu&#34;"><head>`
		check   = "no-cache"
		forever = "public, max-age=31536000, immutable"
		html    = "text/html; charset=utf-8"
		script  = "text/javascript; charset=utf-8"
	)
	for path, want := range map[string]struct {
		status                   int
		body, contentType, cache string
	}{
		"/":                      {200, page, html, check},
		"/index.html":            {200, page, html, check},
		"/approvals/42":          {200, page, html, check},
		"/people/a.person@x.org": {200, page, html, check},
		"/theme.js":              {200, "theme", script, check},
		"/assets/a-123.js":       {200, "code", script, forever},
		"/assets/a-122.js":       {404, "404 page not found\n", "text/plain; charset=utf-8", ""},
		"/assets/":               {404, "404 page not found\n", "text/plain; charset=utf-8", ""},
		"/old.css":               {404, "404 page not found\n", "text/plain; charset=utf-8", ""},
		"/assets/../theme.js":    {404, "404 page not found\n", "text/plain; charset=utf-8", ""},
	} {
		got := request(t, http.MethodGet, path, "")
		if got.Code != want.status || got.Body.String() != want.body {
			t.Errorf("%s = %d %q, want %d %q", path, got.Code, got.Body, want.status, want.body)
		}
		if h := got.Header(); h.Get("Content-Type") != want.contentType || h.Get("Cache-Control") != want.cache {
			t.Errorf("%s: type %q, cache %q, want %q, %q", path, h.Get("Content-Type"), h.Get("Cache-Control"), want.contentType, want.cache)
		}
	}
}

func TestAnUnchangedFileIsNotSentAgain(t *testing.T) {
	etag := request(t, http.MethodGet, "/", "").Header().Get("ETag")
	if got := request(t, http.MethodGet, "/", etag); got.Code != http.StatusNotModified || got.Body.Len() != 0 {
		t.Errorf("answer = %d %q, want 304 without content", got.Code, got.Body)
	}
	if other := request(t, http.MethodGet, "/theme.js", "").Header().Get("ETag"); etag == "" || other == etag {
		t.Errorf("tags %q and %q, want two different ones", etag, other)
	}
}

func TestOnlyReading(t *testing.T) {
	if got := request(t, http.MethodHead, "/", ""); got.Code != http.StatusOK {
		t.Errorf("HEAD = %d", got.Code)
	}
	if got := request(t, http.MethodPost, "/", ""); got.Code != http.StatusMethodNotAllowed || got.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST = %d, Allow %q", got.Code, got.Header().Get("Allow"))
	}
}

func TestWithoutABuild(t *testing.T) {
	missing, err := fs.Sub(fstest.MapFS{"other": {}}, "app")
	if err != nil {
		t.Fatal(err)
	}
	for name, files := range map[string]fs.FS{
		"no folder": missing, "nothing": fstest.MapFS{}, "no page": fstest.MapFS{"theme.js": {}},
	} {
		if _, err := New(files, "en"); !errors.Is(err, ErrNotBuilt) {
			t.Errorf("%s: %v, want ErrNotBuilt", name, err)
		}
	}
}

func TestAFileOfUnknownTypeIsRefused(t *testing.T) {
	_, err := New(fstest.MapFS{"index.html": {Data: []byte(builtPage)}, "photo.xyz": {}}, "en")
	if err == nil || !strings.Contains(err.Error(), "photo.xyz") {
		t.Errorf("error = %v, want the name of the file", err)
	}
}

func TestSecure(t *testing.T) {
	w := httptest.NewRecorder()
	Secure(http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
	for name, want := range map[string]string{
		"Content-Security-Policy": "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; " +
			"connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
		"Referrer-Policy":              "no-referrer",
		"X-Content-Type-Options":       "nosniff",
	} {
		if got := w.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	for _, feature := range []string{"camera=()", "microphone=()", "geolocation=()", "publickey-credentials-get=(self)"} {
		if got := w.Header().Get("Permissions-Policy"); !strings.Contains(got, feature) {
			t.Errorf("Permissions-Policy = %q, want %s", got, feature)
		}
	}
}

func TestAPageWithoutAPlaceForTheLanguageIsRefused(t *testing.T) {
	if _, err := New(fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}, "hu"); err == nil {
		t.Error("no error, and nobody would notice that the setting does nothing")
	}
}

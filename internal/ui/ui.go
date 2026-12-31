// Package ui serves the built interface.
package ui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// ErrNotBuilt means that the program was built without the interface.
var ErrNotBuilt = errors.New("the interface is missing: build it with \"mise run build\"")

const (
	page = "index.html"
	// The build puts a hash of the content into the names of these files.
	hashed = "assets/"
)

// The types are listed here, because the ones of the system differ from machine to machine.
var types = map[string]string{
	".css":   "text/css; charset=utf-8",
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".svg":   "image/svg+xml",
	".txt":   "text/plain; charset=utf-8",
	".woff2": "font/woff2",
}

type file struct {
	content     []byte
	contentType string
	etag        string
}

type handler map[string]file

// The place in the page where the language of the installation goes. The interface reads it before it asks for anything.
const languagePlace = `<html lang="en"`

// New returns a handler for the files of the interface, which shows the given language to whoever asks for none that exists. Every other address gets the page, which knows its own routes.
func New(files fs.FS, language string) (http.Handler, error) {
	h := handler{}
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		contentType, ok := types[path.Ext(name)]
		if !ok {
			return fmt.Errorf("no content type for %s", name)
		}
		content, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		if name == page {
			if !bytes.Contains(content, []byte(languagePlace)) {
				return fmt.Errorf("%s has no place for the language", name)
			}
			content = bytes.Replace(content, []byte(languagePlace), []byte(languagePlace+` data-default-language="`+html.EscapeString(language)+`"`), 1)
		}
		sum := sha256.Sum256(content)
		h[name] = file{content, contentType, `"` + hex.EncodeToString(sum[:16]) + `"`}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotBuilt
	}
	if err != nil {
		return nil, fmt.Errorf("read the interface: %w", err)
	}
	if _, ok := h[page]; !ok {
		return nil, ErrNotBuilt
	}
	return h, nil
}

func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	found, ok := h[name]
	if !ok {
		// A missing file must not look like a page: after an update an old page would run HTML as a script.
		if strings.HasPrefix(name, hashed) || types[path.Ext(name)] != "" {
			http.NotFound(w, r)
			return
		}
		found = h[page]
	}
	w.Header().Set("Content-Type", found.contentType)
	w.Header().Set("ETag", found.etag)
	if strings.HasPrefix(name, hashed) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(found.content))
}

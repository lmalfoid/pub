package main

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"strings"
)

// staticHandler serves /static/ with caching headers; the embedded files
// carry no modification time, so without them browsers refetch every load.
// Fonts never change under a name: cached for a year. Everything else
// (CSS, scripts, images) revalidates against a content-hash ETag, so an
// unchanged file costs a 304 and a deploy is seen at once.
func staticHandler(static fs.FS) http.Handler {
	etags := map[string]string{} // path under static/ → quoted ETag
	// The files are embedded, so a read error is a build fault.
	if err := fs.WalkDir(static, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(static, p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		etags[p] = `"` + hex.EncodeToString(sum[:8]) + `"`
		return nil
	}); err != nil {
		panic(err)
	}
	files := http.FileServerFS(static)
	return http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "fonts/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		// FileServer answers If-None-Match against an ETag set beforehand.
		if e, ok := etags[r.URL.Path]; ok {
			w.Header().Set("ETag", e)
		}
		files.ServeHTTP(w, r)
	}))
}

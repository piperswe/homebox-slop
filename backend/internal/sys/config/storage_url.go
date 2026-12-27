package config

import (
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

// ResolveFileStorage separates the file path from Go Cloud fileblob URL
// options. Non-file URLs are returned unchanged, with an empty directory.
func ResolveFileStorage(conn string) (bucketURL, directory string, relative bool, err error) {
	if !strings.HasPrefix(conn, "file://") {
		return conn, "", false, nil
	}
	// Accept native Windows separators in the path, but never rewrite options.
	path, query, hasQuery := strings.Cut(conn, "?")
	path = strings.ReplaceAll(path, "\\", "/")
	if hasQuery {
		path += "?" + query
	}
	u, err := url.Parse(path)
	if err != nil {
		return "", "", false, fmt.Errorf("invalid file storage URL: %w", err)
	}
	if u.Host != "" && u.Host != "localhost" && u.Host != "." {
		return "", "", false, fmt.Errorf("unsupported file storage URL host %q", u.Host)
	}
	raw := u.Path
	// Homebox's historical relative shorthand is file:///./; fileblob also
	// supports file://./. Keep both with the same physical directory.
	switch {
	case strings.HasPrefix(raw, "/./") && u.Host == "":
		raw = strings.TrimPrefix(raw, "/./")
		relative = true
	case u.Host == ".":
		raw = strings.TrimPrefix(raw, "/")
		relative = true
	case runtime.GOOS == "windows":
		raw = strings.TrimPrefix(raw, "/")
	}
	directory, err = filepath.Abs(filepath.FromSlash(raw))
	if err != nil {
		return "", "", false, err
	}
	u.Host = ""
	u.Path = filepath.ToSlash(directory)
	if runtime.GOOS == "windows" {
		u.Path = "/" + u.Path
	}
	u.RawPath = ""
	if relative {
		q := u.Query()
		if !q.Has("no_tmp_dir") {
			q.Set("no_tmp_dir", "true")
		}
		u.RawQuery = q.Encode()
	}
	return u.String(), directory, relative, nil
}

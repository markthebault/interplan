package server

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (s *Server) handleArtifact(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")

	// Reject raw path traversal encodings before ServeMux/path splitting.
	if raw := r.URL.EscapedPath(); strings.Contains(strings.ToLower(raw), "%2e%2e") || strings.Contains(raw, "..") {
		writeAPIError(w, http.StatusForbidden, "forbidden", "INVALID_PATH", "Asset path escapes artifact directory.")
		return
	}

	trimmed := strings.TrimPrefix(r.URL.Path, "/artifact/")
	parts := strings.Split(trimmed, "/")
	if len(parts) < 2 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	key := parts[0]
	sess, err := s.store.GetByKey(key)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "INTERNAL_ERROR", err.Error())
		return
	}

	var relParts []string
	if s.token != "" {
		if len(parts) < 3 || !validServerToken(sess.BrowserToken, parts[1]) {
			writeAPIError(w, http.StatusForbidden, "forbidden", "INVALID_SESSION_TOKEN", "Missing or invalid artifact capability token.")
			return
		}
		relParts = parts[2:]
	} else {
		if len(parts) >= 3 && sess.BrowserToken != "" && validServerToken(sess.BrowserToken, parts[1]) {
			relParts = parts[2:]
		} else {
			relParts = parts[1:]
		}
	}

	if len(relParts) == 0 || relParts[0] == "" {
		http.NotFound(w, r)
		return
	}

	if len(relParts) == 1 && relParts[0] == "index.html" {
		if _, err := validateArtifactFile(sess.File); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				http.NotFound(w, r)
				return
			}
			writeAPIError(w, http.StatusForbidden, "invalid_artifact", "INVALID_ARTIFACT", err.Error())
			return
		}
		resolved, err := filepath.EvalSymlinks(sess.File)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				http.NotFound(w, r)
				return
			}
			writeAPIError(w, http.StatusForbidden, "invalid_artifact", "INVALID_ARTIFACT", err.Error())
			return
		}
		if _, err := validateArtifactFile(resolved); err != nil {
			writeAPIError(w, http.StatusForbidden, "invalid_artifact", "INVALID_ARTIFACT", err.Error())
			return
		}
		data, err := os.ReadFile(resolved)
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, "internal_error", "INTERNAL_ERROR", err.Error())
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(injectSDK(data, key))
		return
	}

	root := filepath.Dir(sess.File)
	target, status, err := resolveArtifactAsset(root, relParts)
	if err != nil {
		if status == http.StatusNotFound {
			http.NotFound(w, r)
			return
		}
		if status == http.StatusForbidden {
			writeAPIError(w, http.StatusForbidden, "forbidden", "INVALID_PATH", err.Error())
			return
		}
		writeAPIError(w, status, "internal_error", "INTERNAL_ERROR", err.Error())
		return
	}
	http.ServeFile(w, r, target)
}

func resolveArtifactAsset(root string, relParts []string) (string, int, error) {
	if len(relParts) == 0 {
		return "", http.StatusNotFound, os.ErrNotExist
	}
	if relParts[0] == "assets" {
		if len(relParts) < 2 {
			return "", http.StatusNotFound, os.ErrNotExist
		}
		// Prefer <root>/assets/<subpath>, falling back to <root>/<subpath> ONLY on 404 (never on 403!).
		target, status, err := resolveConfinedFile(root, relParts)
		if err == nil || status != http.StatusNotFound {
			return target, status, err
		}
		return resolveConfinedFile(root, relParts[1:])
	}
	return resolveConfinedFile(root, relParts)
}

func resolveConfinedFile(root string, relSegments []string) (string, int, error) {
	if len(relSegments) == 0 {
		return "", http.StatusNotFound, os.ErrNotExist
	}
	for _, seg := range relSegments {
		if seg == "" || seg == "." || seg == ".." || strings.ContainsAny(seg, `/\`+"\x00") {
			return "", http.StatusForbidden, errors.New("asset path escapes artifact directory")
		}
	}

	rootResolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", http.StatusNotFound, err
		}
		return "", http.StatusInternalServerError, err
	}
	rootAbs, err := filepath.Abs(rootResolved)
	if err != nil {
		return "", http.StatusInternalServerError, err
	}

	candidate := filepath.Join(append([]string{rootAbs}, relSegments...)...)
	if !isWithinRoot(candidate, rootAbs) {
		return "", http.StatusForbidden, errors.New("asset path escapes artifact directory")
	}

	targetResolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", http.StatusNotFound, err
		}
		return "", http.StatusForbidden, err
	}
	targetAbs, err := filepath.Abs(targetResolved)
	if err != nil {
		return "", http.StatusInternalServerError, err
	}
	if !isWithinRoot(targetAbs, rootAbs) {
		return "", http.StatusForbidden, errors.New("asset path escapes artifact directory")
	}

	info, err := os.Stat(targetAbs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", http.StatusNotFound, err
		}
		return "", http.StatusInternalServerError, err
	}
	if info.IsDir() {
		return "", http.StatusNotFound, os.ErrNotExist
	}
	if !info.Mode().IsRegular() {
		return "", http.StatusForbidden, errors.New("asset is not a regular file")
	}
	return targetAbs, http.StatusOK, nil
}

func isWithinRoot(target, root string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

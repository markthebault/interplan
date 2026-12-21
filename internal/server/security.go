package server

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/markthebault/interplan/internal/protocol"
)

func csrfGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			if !sameOriginRequest(r) {
				writeJSON(w, http.StatusForbidden, protocol.ErrorResponse{
					Error:   "forbidden",
					Code:    "ORIGIN_MISMATCH",
					Message: "Cross-origin request rejected.",
				})
				return
			}
		}
		next(w, r)
	}
}

func sameOriginRequest(r *http.Request) bool {
	if origins := r.Header.Values("Origin"); len(origins) > 0 {
		return headerHostMatches(strings.TrimSpace(origins[0]), r.Host)
	}
	if referers := r.Header.Values("Referer"); len(referers) > 0 {
		return headerHostMatches(strings.TrimSpace(referers[0]), r.Host)
	}
	return true
}

func headerHostMatches(rawURL, requestHost string) bool {
	if rawURL == "" || requestHost == "" {
		return false
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, requestHost)
}

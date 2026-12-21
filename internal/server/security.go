package server

import (
	"errors"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	sessionTokenHeader = "X-Interplan-Session"
	maxArtifactBytes   = 32 << 20 // 32 MiB
	maxJSONBodyBytes   = 1 << 20  // 1 MiB
)

type hostAllowlist struct {
	exposeExternal bool
	staticAllowed  map[string]struct{}

	mu          sync.RWMutex
	dynamicIPs  map[string]struct{}
	lastRefresh time.Time
}

func newHostAllowlist(bindAddr, extraHostsEnv string) *hostAllowlist {
	al := &hostAllowlist{
		staticAllowed: map[string]struct{}{
			"127.0.0.1": {},
			"localhost": {},
			"::1":       {},
		},
		dynamicIPs: make(map[string]struct{}),
	}

	bindHost := extractBindHost(bindAddr)
	if isWildcardBindHost(bindHost) {
		al.exposeExternal = true
		if hn, err := os.Hostname(); err == nil {
			if norm, ok := normalizeHostName(hn); ok {
				al.staticAllowed[norm] = struct{}{}
			}
		}
		al.refreshDynamicIPs()
	} else if bindHost != "" {
		if norm, ok := normalizeHostName(bindHost); ok {
			al.staticAllowed[norm] = struct{}{}
		}
	}

	for _, entry := range parseAllowedHostsEnv(extraHostsEnv) {
		if norm, ok := normalizeHostName(entry); ok {
			al.staticAllowed[norm] = struct{}{}
		}
	}

	return al
}

func (a *hostAllowlist) allow(rawHost string) bool {
	if a == nil {
		return true
	}
	host, ok := extractRequestHostname(rawHost)
	if !ok {
		return false
	}
	if _, exists := a.staticAllowed[host]; exists {
		return true
	}
	if !a.exposeExternal {
		return false
	}
	a.mu.RLock()
	_, exists := a.dynamicIPs[host]
	stale := time.Since(a.lastRefresh) > 5*time.Second
	a.mu.RUnlock()
	if exists {
		return true
	}
	if stale {
		a.refreshDynamicIPs()
		a.mu.RLock()
		_, exists = a.dynamicIPs[host]
		a.mu.RUnlock()
		return exists
	}
	return false
}

func (a *hostAllowlist) refreshDynamicIPs() {
	ips := localInterfaceIPs()
	a.mu.Lock()
	a.dynamicIPs = ips
	a.lastRefresh = time.Now()
	a.mu.Unlock()
}

func localInterfaceIPs() map[string]struct{} {
	out := make(map[string]struct{})
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return out
	}
	for _, addr := range addrs {
		var ip net.IP
		switch v := addr.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if ip == nil {
			continue
		}
		if parsed, ok := netip.AddrFromSlice(ip); ok {
			out[parsed.Unmap().String()] = struct{}{}
		}
	}
	return out
}

func extractBindHost(addr string) string {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		return ""
	}
	h, _, err := net.SplitHostPort(trimmed)
	if err == nil {
		return h
	}
	return trimmed
}

func isWildcardBindHost(host string) bool {
	h := strings.Trim(strings.TrimSpace(host), "[]")
	return h == "" || h == "0.0.0.0" || h == "::"
}

func parseAllowedHostsEnv(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	})
}

func normalizeHostName(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || hasUnsafeHostChars(trimmed) {
		return "", false
	}
	if h, _, err := net.SplitHostPort(trimmed); err == nil {
		trimmed = h
	}
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		trimmed = trimmed[1 : len(trimmed)-1]
	}
	if addr, err := netip.ParseAddr(trimmed); err == nil {
		return addr.Unmap().String(), true
	}
	trimmed = strings.ToLower(strings.TrimSuffix(trimmed, "."))
	if trimmed == "" {
		return "", false
	}
	return trimmed, true
}

func extractRequestHostname(rawHost string) (string, bool) {
	trimmed := strings.TrimSpace(rawHost)
	if trimmed == "" || hasUnsafeHostChars(trimmed) {
		return "", false
	}
	if h, port, err := net.SplitHostPort(trimmed); err == nil {
		if !validPortString(port) {
			return "", false
		}
		return normalizeHostName(h)
	}
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		inner := trimmed[1 : len(trimmed)-1]
		addr, err := netip.ParseAddr(inner)
		if err != nil {
			return "", false
		}
		return addr.Unmap().String(), true
	}
	if strings.Contains(trimmed, ":") {
		// Reject malformed host:port; accept bare IPv6 only if valid address.
		addr, err := netip.ParseAddr(trimmed)
		if err != nil {
			return "", false
		}
		return addr.Unmap().String(), true
	}
	return normalizeHostName(trimmed)
}

func validPortString(port string) bool {
	if port == "" {
		return false
	}
	p, err := strconv.Atoi(port)
	return err == nil && p >= 1 && p <= 65535
}

func hasUnsafeHostChars(s string) bool {
	for _, r := range s {
		if r <= 0x20 || r == 0x7f || r == '/' || r == '\\' || r == '@' || r == '?' || r == '#' {
			return true
		}
	}
	return false
}

func validatePublicHost(host string) bool {
	if host == "" {
		return true
	}
	if hasUnsafeHostChars(host) {
		return false
	}
	trimmed := host
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		trimmed = trimmed[1 : len(trimmed)-1]
	}
	if _, err := netip.ParseAddr(trimmed); err == nil {
		return true
	}
	return isValidRFC1123Hostname(trimmed)
}

func isValidRFC1123Hostname(host string) bool {
	host = strings.TrimSuffix(host, ".")
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-') {
				return false
			}
		}
	}
	return true
}

func validateArtifactFile(path string) (os.FileInfo, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".html" && ext != ".htm" {
		return nil, errors.New("artifact must have a .html or .htm extension")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("artifact must be a regular file")
	}
	if info.Size() > maxArtifactBytes {
		return nil, errors.New("artifact exceeds maximum allowed size (32 MiB)")
	}
	return info, nil
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func hostGuard(allowlist *hostAllowlist, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowlist.allow(r.Host) {
			writeAPIError(w, http.StatusForbidden, "forbidden", "INVALID_HOST", "Host header is not allowed.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func csrfGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if isStateChangingMethod(r.Method) {
			if !sameOriginRequest(r) {
				writeAPIError(w, http.StatusForbidden, "forbidden", "ORIGIN_MISMATCH", "Cross-origin request rejected.")
				return
			}
		}
		next(w, r)
	}
}

func isStateChangingMethod(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

func sameOriginRequest(r *http.Request) bool {
	if sfsVals := r.Header.Values("Sec-Fetch-Site"); len(sfsVals) > 0 {
		if len(sfsVals) > 1 {
			return false
		}
		v := strings.ToLower(strings.TrimSpace(sfsVals[0]))
		if v != "" && v != "same-origin" && v != "none" {
			return false
		}
	}

	origins := r.Header.Values("Origin")
	if len(origins) > 1 {
		return false
	}
	referers := r.Header.Values("Referer")
	if len(referers) > 1 {
		return false
	}

	if len(origins) == 1 {
		return headerHostMatches(strings.TrimSpace(origins[0]), r.Host)
	}
	if len(referers) == 1 {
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
	defaultPort := "80"
	if u.Scheme == "https" {
		defaultPort = "443"
	}
	originHost, originPort, ok := normalizeHostPort(u.Host, defaultPort)
	if !ok {
		return false
	}
	reqHost, reqPort, ok := normalizeHostPort(requestHost, defaultPort)
	if !ok {
		return false
	}
	return originHost == reqHost && originPort == reqPort
}

func normalizeHostPort(raw, defaultPort string) (string, string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || hasUnsafeHostChars(trimmed) {
		return "", "", false
	}
	host := trimmed
	port := defaultPort
	if h, p, err := net.SplitHostPort(trimmed); err == nil {
		if !validPortString(p) {
			return "", "", false
		}
		host = h
		port = p
	} else if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		host = trimmed[1 : len(trimmed)-1]
	} else if strings.Contains(trimmed, ":") {
		if _, err := netip.ParseAddr(trimmed); err != nil {
			return "", "", false
		}
	}
	normHost, ok := normalizeHostName(host)
	if !ok {
		return "", "", false
	}
	return normHost, port, true
}

func hasBrowserOriginHeaders(r *http.Request) bool {
	return len(r.Header.Values("Origin")) > 0 ||
		len(r.Header.Values("Referer")) > 0 ||
		len(r.Header.Values("Sec-Fetch-Site")) > 0
}

func (s *Server) requireJSONContentType(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if isStateChangingMethod(r.Method) {
			ct := strings.TrimSpace(r.Header.Get("Content-Type"))
			if ct != "" {
				mediaType, _, err := mime.ParseMediaType(ct)
				if err != nil || !strings.EqualFold(mediaType, "application/json") {
					writeAPIError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json.")
					return
				}
			} else if r.ContentLength != 0 && r.Body != nil && r.Body != http.NoBody {
				if s.token != "" || hasBrowserOriginHeaders(r) {
					writeAPIError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json.")
					return
				}
			}
		}
		next(w, r)
	}
}

func (s *Server) requireCLIToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.token != "" {
			provided := r.Header.Get(serverTokenHeader)
			if provided == "" {
				writeAPIError(w, http.StatusUnauthorized, "unauthorized", "INVALID_TOKEN", "Missing X-Interplan-Token header.")
				return
			}
			if !validServerToken(s.token, provided) {
				writeAPIError(w, http.StatusForbidden, "forbidden", "INVALID_TOKEN", "Invalid X-Interplan-Token header.")
				return
			}
		}
		next(w, r)
	}
}

func providedBrowserToken(r *http.Request) string {
	if hdr := strings.TrimSpace(r.Header.Get(sessionTokenHeader)); hdr != "" {
		return hdr
	}
	return strings.TrimSpace(r.URL.Query().Get("t"))
}

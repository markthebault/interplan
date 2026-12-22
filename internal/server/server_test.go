package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/markthebault/interplan/internal/protocol"
	"github.com/markthebault/interplan/internal/session"
)

func TestParseIdleTimeout(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		wantDur time.Duration
		wantOn  bool
		wantErr bool
	}{
		{raw: "", wantDur: 30 * time.Minute, wantOn: true},
		{raw: "  ", wantDur: 30 * time.Minute, wantOn: true},
		{raw: "0", wantDur: 0, wantOn: false},
		{raw: "0s", wantDur: 0, wantOn: false},
		{raw: "off", wantDur: 0, wantOn: false},
		{raw: "OFF", wantDur: 0, wantOn: false},
		{raw: "5m", wantDur: 5 * time.Minute, wantOn: true},
		{raw: "250ms", wantDur: 250 * time.Millisecond, wantOn: true},
		{raw: "-5s", wantErr: true},
		{raw: "nope", wantErr: true},
	} {
		dur, on, err := ParseIdleTimeout(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("ParseIdleTimeout(%q): expected error", tc.raw)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseIdleTimeout(%q): unexpected error: %v", tc.raw, err)
		}
		if dur != tc.wantDur || on != tc.wantOn {
			t.Fatalf("ParseIdleTimeout(%q) = (%v, %v), want (%v, %v)", tc.raw, dur, on, tc.wantDur, tc.wantOn)
		}
	}
}

func TestServeFailsOnInvalidIdleTimeout(t *testing.T) {
	t.Setenv("INTERPLAN_IDLE_TIMEOUT", "not-a-duration")
	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err := Serve("127.0.0.1:0", store); err == nil {
		t.Fatal("expected Serve to fail on invalid INTERPLAN_IDLE_TIMEOUT")
	}
}

func TestServeLifecycleHealthMetadataAndShutdown(t *testing.T) {
	t.Setenv("INTERPLAN_IDLE_TIMEOUT", "off")
	stateDir := t.TempDir()
	store := session.NewStore(filepath.Join(stateDir, "state.json"))

	errCh := make(chan error, 1)
	go func() {
		errCh <- Serve("127.0.0.1:0", store)
	}()

	meta, metaPath := waitForAnyServerMetadata(t, stateDir)
	if meta.PID != os.Getpid() {
		t.Fatalf("meta.PID = %d, want %d", meta.PID, os.Getpid())
	}
	if meta.Port <= 0 {
		t.Fatalf("meta.Port = %d", meta.Port)
	}
	if len(meta.Token) != 64 {
		t.Fatalf("token length = %d, want 64 hex chars", len(meta.Token))
	}
	if meta.Port != protocol.DefaultPort && filepath.Base(metaPath) != "server-"+strconv.Itoa(meta.Port)+".json" {
		t.Fatalf("per-port metadata filename = %q, want server-%d.json", filepath.Base(metaPath), meta.Port)
	}
	info, err := os.Stat(metaPath)
	if err != nil {
		t.Fatalf("stat metadata: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("metadata mode = %o, want 0600", perm)
	}

	baseURL := "http://127.0.0.1:" + strconv.Itoa(meta.Port)
	resp, err := http.Get(baseURL + "/health")
	if err != nil {
		t.Fatalf("GET /health: %v", err)
	}
	var health protocol.HealthResponse
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		t.Fatalf("decode /health: %v", err)
	}
	resp.Body.Close()
	if !health.OK || health.Name != "interplan" || health.ProtocolVersion != 3 || health.PID != os.Getpid() || health.Port != meta.Port {
		t.Fatalf("health = %+v", health)
	}

	// Missing token -> 403
	resp, err = http.Post(baseURL+"/shutdown", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /shutdown without token: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("POST /shutdown without token = %d, want 403", resp.StatusCode)
	}

	// Wrong token -> 403
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/shutdown", nil)
	req.Header.Set("X-Interplan-Token", "wrong-token")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /shutdown wrong token: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("POST /shutdown wrong token = %d, want 403", resp.StatusCode)
	}

	// Cross-origin with valid token -> 403 (CSRF guard)
	req, _ = http.NewRequest(http.MethodPost, baseURL+"/shutdown", nil)
	req.Header.Set("X-Interplan-Token", meta.Token)
	req.Header.Set("Origin", "http://evil.example")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /shutdown bad origin: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("POST /shutdown bad origin = %d, want 403", resp.StatusCode)
	}

	// Valid token -> 200 and graceful shutdown + metadata removed
	req, _ = http.NewRequest(http.MethodPost, baseURL+"/shutdown", nil)
	req.Header.Set("X-Interplan-Token", meta.Token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /shutdown valid token: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /shutdown valid token = %d, want 200", resp.StatusCode)
	}

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Serve returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Serve did not shut down after /shutdown")
	}

	if _, err := os.Stat(metaPath); !os.IsNotExist(err) {
		t.Fatalf("metadata file was not removed on graceful shutdown: err=%v", err)
	}
}

func TestCLITokenAuthAndBrowserCapabilityTokens(t *testing.T) {
	dir := t.TempDir()
	doc := writeTestHTML(t, dir, "auth.html", "<!doctype html><body><h1>Auth</h1></body>")
	if err := os.WriteFile(filepath.Join(dir, "style.css"), []byte("body{color:#111}"), 0o600); err != nil {
		t.Fatal(err)
	}
	key := session.Key(doc)

	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()

	const cliToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	h := newHandler(store, watcher, serverConfig{
		port:        37917,
		token:       cliToken,
		bindAddr:    "127.0.0.1:37917",
		enforceHost: true,
		hub:         newSessionHub(),
	})

	doReq := func(method, target, body, tok, sessTok, ct string) *httptest.ResponseRecorder {
		var r io.Reader
		if body != "" {
			r = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, target, r)
		req.Host = "127.0.0.1:37917"
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		if tok != "" {
			req.Header.Set("X-Interplan-Token", tok)
		}
		if sessTok != "" {
			req.Header.Set("X-Interplan-Session", sessTok)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// CLI routes reject missing token (401) and wrong token (403)
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/sessions", ""},
		{http.MethodPost, "/api/sessions", `{"file":"` + doc + `"}`},
		{http.MethodGet, "/api/poll?file=" + url.QueryEscape(doc) + "&timeoutMs=1", ""},
		{http.MethodPost, "/api/poll", `{"file":"` + doc + `","timeout_ms":1}`},
		{http.MethodPost, "/api/agent-reply", `{"file":"` + doc + `","message":"hi"}`},
		{http.MethodPost, "/api/end", `{"file":"` + doc + `"}`},
	} {
		ct := ""
		if tc.body != "" {
			ct = "application/json"
		}
		if rec := doReq(tc.method, tc.path, tc.body, "", "", ct); rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without token = %d, want 401 (body=%s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
		if rec := doReq(tc.method, tc.path, tc.body, "wrong", "", ct); rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s wrong token = %d, want 403 (body=%s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// Open session with valid CLI token -> returns URL with ?t=<browserToken>
	openRec := doReq(http.MethodPost, "/api/sessions", `{"file":"`+doc+`"}`, cliToken, "", "application/json")
	if openRec.Code != http.StatusOK {
		t.Fatalf("POST /api/sessions with token = %d, body=%s", openRec.Code, openRec.Body.String())
	}
	var openResp protocol.SessionResponse
	if err := json.NewDecoder(openRec.Body).Decode(&openResp); err != nil {
		t.Fatal(err)
	}
	parsedURL, err := url.Parse(openResp.Session.URL)
	if err != nil {
		t.Fatalf("parse returned URL %q: %v", openResp.Session.URL, err)
	}
	browserToken := parsedURL.Query().Get("t")
	if len(browserToken) != 32 {
		t.Fatalf("returned URL %q missing 32-char ?t= token", openResp.Session.URL)
	}

	// CLI list, poll (GET and POST), agent-reply succeed with CLI token
	if rec := doReq(http.MethodGet, "/api/sessions", "", cliToken, "", ""); rec.Code != http.StatusOK {
		t.Fatalf("GET /api/sessions = %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/api/poll?file="+url.QueryEscape(doc)+"&timeoutMs=1", "", cliToken, "", ""); rec.Code != http.StatusOK {
		t.Fatalf("GET /api/poll = %d, body=%s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, "/api/poll", `{"file":"`+doc+`","timeout_ms":1}`, cliToken, "", "application/json"); rec.Code != http.StatusOK {
		t.Fatalf("POST /api/poll = %d, body=%s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, "/api/agent-reply", `{"file":"`+doc+`","message":"hello"}`, cliToken, "", "application/json"); rec.Code != http.StatusOK {
		t.Fatalf("POST /api/agent-reply = %d, body=%s", rec.Code, rec.Body.String())
	}

	// Browser routes require matching ?t= or X-Interplan-Session
	if rec := doReq(http.MethodGet, "/session/"+key, "", "", "", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("GET /session without token = %d, want 403", rec.Code)
	}
	sessRec := doReq(http.MethodGet, "/session/"+key+"?t="+browserToken, "", "", "", "")
	if sessRec.Code != http.StatusOK {
		t.Fatalf("GET /session with ?t= = %d", sessRec.Code)
	}
	if got := sessRec.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q, want DENY", got)
	}
	if got := sessRec.Header().Get("Content-Security-Policy"); got != "frame-ancestors 'none'" {
		t.Fatalf("session CSP = %q", got)
	}
	if got := sessRec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	if got := sessRec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("Referrer-Policy = %q", got)
	}

	if rec := doReq(http.MethodGet, "/api/"+key+"/chat", "", "", "", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("GET /api/{key}/chat without token = %d, want 403", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/api/"+key+"/chat", "", "", browserToken, ""); rec.Code != http.StatusOK {
		t.Fatalf("GET /api/{key}/chat with X-Interplan-Session = %d", rec.Code)
	}
	if rec := doReq(http.MethodPost, "/api/"+key+"/prompts", `{"prompts":[{"tag":"message","prompt":"ok"}]}`, "", "", "application/json"); rec.Code != http.StatusForbidden {
		t.Fatalf("POST prompts without token = %d, want 403", rec.Code)
	}
	if rec := doReq(http.MethodPost, "/api/"+key+"/prompts", `{"prompts":[{"tag":"message","prompt":"ok"}]}`, "", browserToken, "application/json"); rec.Code != http.StatusOK {
		t.Fatalf("POST prompts with token = %d, body=%s", rec.Code, rec.Body.String())
	}

	// Artifact routes require capability-in-path when authenticated
	if rec := doReq(http.MethodGet, "/artifact/"+key+"/index.html", "", "", "", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("GET /artifact/{key}/index.html without token = %d, want 403", rec.Code)
	}
	artRec := doReq(http.MethodGet, "/artifact/"+key+"/"+browserToken+"/index.html", "", "", "", "")
	if artRec.Code != http.StatusOK {
		t.Fatalf("GET /artifact/{key}/{token}/index.html = %d, body=%s", artRec.Code, artRec.Body.String())
	}
	if got := artRec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("artifact Cache-Control = %q, want no-store", got)
	}
	if got := artRec.Header().Get("Content-Security-Policy"); got != "frame-ancestors 'self'" {
		t.Fatalf("artifact CSP = %q", got)
	}

	// Relative sibling file works under capability-in-path
	cssRec := doReq(http.MethodGet, "/artifact/"+key+"/"+browserToken+"/style.css", "", "", "", "")
	if cssRec.Code != http.StatusOK || !strings.Contains(cssRec.Body.String(), "color:#111") {
		t.Fatalf("GET sibling CSS = %d, body=%s", cssRec.Code, cssRec.Body.String())
	}

	// /shutdown is ALWAYS fail-closed even on unauthenticated Handler()
	unauth := Handler(store, watcher)
	sdReq := httptest.NewRequest(http.MethodPost, "/shutdown", nil)
	sdRec := httptest.NewRecorder()
	unauth.ServeHTTP(sdRec, sdReq)
	if sdRec.Code != http.StatusForbidden {
		t.Fatalf("unauthenticated Handler POST /shutdown = %d, want 403 fail-closed", sdRec.Code)
	}
}

func TestHostAllowlistDNSRebindingDefense(t *testing.T) {
	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()

	loopbackHandler := newHandler(store, watcher, serverConfig{
		port:            37917,
		bindAddr:        "127.0.0.1:37917",
		allowedHostsEnv: "dev.internal, extra.local",
		enforceHost:     true,
		hub:             newSessionHub(),
	})

	for _, tc := range []struct {
		host       string
		wantStatus int
	}{
		{"127.0.0.1:37917", http.StatusOK},
		{"localhost:37917", http.StatusOK},
		{"LOCALHOST", http.StatusOK},
		{"[::1]:37917", http.StatusOK},
		{"[::1]", http.StatusOK},
		{"dev.internal:37917", http.StatusOK},
		{"extra.local:37917", http.StatusOK},
		{"evil.example:37917", http.StatusForbidden},
		{"127.0.0.1.evil.example:37917", http.StatusForbidden},
		{"198.51.100.7:37917", http.StatusForbidden},
		{"localhost:999999", http.StatusForbidden},
	} {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		req.Host = tc.host
		rec := httptest.NewRecorder()
		loopbackHandler.ServeHTTP(rec, req)
		if rec.Code != tc.wantStatus {
			t.Fatalf("loopback host %q -> %d, want %d (body=%s)", tc.host, rec.Code, tc.wantStatus, rec.Body.String())
		}
		if tc.wantStatus == http.StatusForbidden {
			var errResp protocol.ErrorResponse
			if err := json.NewDecoder(rec.Body).Decode(&errResp); err != nil || errResp.Code != "INVALID_HOST" {
				t.Fatalf("host %q expected INVALID_HOST JSON, got %+v (err=%v)", tc.host, errResp, err)
			}
		}
	}

	// External mode (0.0.0.0) allows loopback, local interface IPs, os.Hostname(), and INTERPLAN_ALLOWED_HOSTS, while still blocking attacker hosts.
	externalHandler := newHandler(store, watcher, serverConfig{
		port:            37917,
		bindAddr:        "0.0.0.0:37917",
		allowedHostsEnv: "tailnet.example",
		enforceHost:     true,
		hub:             newSessionHub(),
	})

	allowedExternal := []string{"127.0.0.1:37917", "localhost:37917", "[::1]:37917", "tailnet.example:37917"}
	if hn, err := os.Hostname(); err == nil && hn != "" {
		allowedExternal = append(allowedExternal, hn+":37917")
	}
	for ip := range localInterfaceIPs() {
		allowedExternal = append(allowedExternal, net.JoinHostPort(ip, "37917"))
	}
	for _, host := range allowedExternal {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		externalHandler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("external mode rejected allowed host %q: %d (%s)", host, rec.Code, rec.Body.String())
		}
	}
	badReq := httptest.NewRequest(http.MethodGet, "/health", nil)
	badReq.Host = "rebind.attacker.example:37917"
	badRec := httptest.NewRecorder()
	externalHandler.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("external mode allowed attacker host: %d", badRec.Code)
	}
}

func TestArtifactTraversalSymlinkEscapeDirectoryAndValidation(t *testing.T) {
	outsideDir := t.TempDir()
	secretFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(secretFile, []byte("TOP SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}

	artDir := t.TempDir()
	doc := writeTestHTML(t, artDir, "plan.html", "<!doctype html><body><h1>Plan</h1></body>")
	assetsDir := filepath.Join(artDir, "assets")
	if err := os.MkdirAll(filepath.Join(assetsDir, "subdir"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "logo.txt"), []byte("LOGO"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretFile, filepath.Join(assetsDir, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretFile, filepath.Join(artDir, "root-escape.txt")); err != nil {
		t.Fatal(err)
	}

	key := session.Key(doc)
	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()
	sess, err := store.Open(doc, session.URLFor(key, 37917), false)
	if err != nil {
		t.Fatal(err)
	}

	h := Handler(store, watcher)

	// Valid asset and valid capability-in-path index.html work in unauthenticated mode too
	for _, tc := range []struct {
		name       string
		path       string
		wantStatus int
		wantSubstr string
	}{
		{name: "valid assets/logo.txt", path: "/artifact/" + key + "/assets/logo.txt", wantStatus: http.StatusOK, wantSubstr: "LOGO"},
		{name: "valid capability path index.html", path: "/artifact/" + key + "/" + sess.BrowserToken + "/index.html", wantStatus: http.StatusOK, wantSubstr: "<h1>Plan</h1>"},
		{name: "valid capability path assets/logo.txt", path: "/artifact/" + key + "/" + sess.BrowserToken + "/assets/logo.txt", wantStatus: http.StatusOK, wantSubstr: "LOGO"},
		{name: "dotdot traversal", path: "/artifact/" + key + "/assets/../../secret.txt", wantStatus: http.StatusForbidden},
		{name: "encoded dotdot traversal", path: "/artifact/" + key + "/assets/%2e%2e/%2e%2e/secret.txt", wantStatus: http.StatusForbidden},
		{name: "symlink escape in assets", path: "/artifact/" + key + "/assets/escape.txt", wantStatus: http.StatusForbidden},
		{name: "symlink escape in root", path: "/artifact/" + key + "/root-escape.txt", wantStatus: http.StatusForbidden},
		{name: "directory listing rejected", path: "/artifact/" + key + "/assets/subdir", wantStatus: http.StatusNotFound},
		{name: "assets dir itself rejected", path: "/artifact/" + key + "/assets", wantStatus: http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("GET %s = %d, want %d (body=%s)", tc.path, rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantSubstr != "" && !strings.Contains(rec.Body.String(), tc.wantSubstr) {
				t.Fatalf("GET %s body %q missing %q", tc.path, rec.Body.String(), tc.wantSubstr)
			}
		})
	}

	// handleOpen input validation: reject non-html, directories, bad public_host
	txtFile := filepath.Join(artDir, "notes.txt")
	if err := os.WriteFile(txtFile, []byte("plain text"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		body string
	}{
		{"non-html file", `{"file":"` + txtFile + `"}`},
		{"directory", `{"file":"` + artDir + `"}`},
		{"public_host with slash", `{"file":"` + doc + `","public_host":"evil.com/path"}`},
		{"public_host with space", `{"file":"` + doc + `","public_host":"bad host"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/sessions", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s = %d, want 400 (body=%s)", tc.name, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestJSONBodySizeLimit(t *testing.T) {
	dir := t.TempDir()
	doc := writeTestHTML(t, dir, "limit.html", "<h1>Limit</h1>")
	key := session.Key(doc)
	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()
	if _, err := store.Open(doc, session.URLFor(key, 37917), false); err != nil {
		t.Fatal(err)
	}
	h := Handler(store, watcher)

	oversized := `{"prompts":[{"tag":"message","prompt":"` + strings.Repeat("x", (1<<20)+1024) + `"}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/"+key+"/prompts", strings.NewReader(oversized))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized JSON body = %d, want 413 (body=%s)", rec.Code, rec.Body.String())
	}
	var errResp protocol.ErrorResponse
	if err := json.NewDecoder(rec.Body).Decode(&errResp); err != nil || errResp.Code != "BODY_TOO_LARGE" {
		t.Fatalf("expected BODY_TOO_LARGE JSON, got %+v (err=%v)", errResp, err)
	}
}

func TestDeferredShutdownUntilPendingPromptsDrainedAndPoll503(t *testing.T) {
	dir := t.TempDir()
	doc := writeTestHTML(t, dir, "defer.html", "<h1>Defer</h1>")
	key := session.Key(doc)
	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()
	if _, err := store.Open(doc, session.URLFor(key, 37917), false); err != nil {
		t.Fatal(err)
	}

	shutdowns := 0
	hub := newSessionHub()
	h := newHandler(store, watcher, serverConfig{
		shutdown: func() { shutdowns++ },
		hub:      hub,
	})

	// Send & End with 1 pending prompt -> must NOT trigger shutdown before poll drains it!
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/"+key+"/prompts",
		strings.NewReader(`{"prompts":[{"tag":"message","prompt":"Final note"}],"endSession":true}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST prompts = %d, body=%s", rec.Code, rec.Body.String())
	}
	if shutdowns != 0 {
		t.Fatalf("shutdowns while prompt still pending = %d, want 0", shutdowns)
	}

	// Polling drains the final prompt and NOW triggers shutdown!
	pollRec := httptest.NewRecorder()
	pollReq := httptest.NewRequest(http.MethodGet, "/api/poll?file="+url.QueryEscape(doc)+"&timeoutMs=100", nil)
	h.ServeHTTP(pollRec, pollReq)
	if pollRec.Code != http.StatusOK {
		t.Fatalf("GET poll = %d, body=%s", pollRec.Code, pollRec.Body.String())
	}
	var pollOut protocol.PollResponse
	if err := json.NewDecoder(pollRec.Body).Decode(&pollOut); err != nil {
		t.Fatal(err)
	}
	if len(pollOut.Prompts) != 1 || pollOut.Prompts[0].Prompt != "Final note" {
		t.Fatalf("poll prompts = %+v", pollOut.Prompts)
	}
	if shutdowns != 1 {
		t.Fatalf("shutdowns after draining final prompt = %d, want 1", shutdowns)
	}

	// Mid-poll server shutdown returns 503 SERVER_SHUTTING_DOWN instead of silent 200
	if _, err := store.Open(doc, session.URLFor(key, 37917), true); err != nil {
		t.Fatal(err)
	}
	hub2 := newSessionHub()
	ts := httptest.NewServer(newHandler(store, watcher, serverConfig{hub: hub2}))
	defer ts.Close()

	resCh := make(chan struct {
		status int
		body   []byte
	}, 1)
	go func() {
		resp, err := http.Get(ts.URL + "/api/poll?file=" + url.QueryEscape(doc) + "&timeoutMs=5000")
		if err != nil {
			resCh <- struct {
				status int
				body   []byte
			}{}
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		resCh <- struct {
			status int
			body   []byte
		}{status: resp.StatusCode, body: b}
	}()

	waitForPresence(t, ts.URL+"/api/"+key+"/chat", "listening")
	hub2.closeShutdown()

	select {
	case res := <-resCh:
		var errResp protocol.ErrorResponse
		_ = json.Unmarshal(res.body, &errResp)
		if res.status != http.StatusServiceUnavailable || errResp.Code != "SERVER_SHUTTING_DOWN" {
			t.Fatalf("shutdown poll = %d %+v, want 503 SERVER_SHUTTING_DOWN", res.status, errResp)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("poll did not return 503 on server shutdown")
	}
}

func TestPollTakeoverNoPromptLossRace(t *testing.T) {
	dir := t.TempDir()
	doc := writeTestHTML(t, dir, "race.html", "<h1>Race</h1>")
	key := session.Key(doc)
	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()
	if _, err := store.Open(doc, session.URLFor(key, 37917), false); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(Handler(store, watcher))
	defer ts.Close()

	// Repeatedly race takeover + prompt submission and verify EVERY submitted prompt is delivered to exactly one 200 poll!
	for iter := 0; iter < 5; iter++ {
		msg := "prompt-" + strconv.Itoa(iter)
		type pollRes struct {
			status int
			out    protocol.PollResponse
		}
		ch1 := make(chan pollRes, 1)
		ch2 := make(chan pollRes, 1)

		go func() {
			resp, err := http.Get(ts.URL + "/api/poll?file=" + url.QueryEscape(doc) + "&timeoutMs=2000")
			if err != nil {
				ch1 <- pollRes{}
				return
			}
			defer resp.Body.Close()
			var pr protocol.PollResponse
			_ = json.NewDecoder(resp.Body).Decode(&pr)
			ch1 <- pollRes{status: resp.StatusCode, out: pr}
		}()

		waitForPresence(t, ts.URL+"/api/"+key+"/chat", "listening")

		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			resp, err := http.Get(ts.URL + "/api/poll?file=" + url.QueryEscape(doc) + "&timeoutMs=2000&takeover=true")
			if err != nil {
				ch2 <- pollRes{}
				return
			}
			defer resp.Body.Close()
			var pr protocol.PollResponse
			_ = json.NewDecoder(resp.Body).Decode(&pr)
			ch2 <- pollRes{status: resp.StatusCode, out: pr}
		}()
		go func() {
			defer wg.Done()
			resp, err := http.Post(ts.URL+"/api/"+key+"/prompts", "application/json",
				strings.NewReader(`{"prompts":[{"tag":"message","prompt":"`+msg+`"}]}`))
			if err == nil {
				resp.Body.Close()
			}
		}()

		r1 := <-ch1
		r2 := <-ch2
		wg.Wait()

		delivered := 0
		for _, r := range []pollRes{r1, r2} {
			if r.status == http.StatusOK {
				for _, p := range r.out.Prompts {
					if p.Prompt == msg {
						delivered++
					}
				}
			}
		}
		if delivered != 1 {
			t.Fatalf("iter %d: prompt %q delivered %d times (r1=%+v, r2=%+v), want exactly 1", iter, msg, delivered, r1, r2)
		}
	}
}

func TestMultiSessionSafeShutdown(t *testing.T) {
	dir := t.TempDir()
	fileA := writeTestHTML(t, dir, "a.html", "<h1>A</h1>")
	fileB := writeTestHTML(t, dir, "b.html", "<h1>B</h1>")
	keyA := session.Key(fileA)
	keyB := session.Key(fileB)

	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()

	if _, err := store.Open(fileA, session.URLFor(keyA, 37917), false); err != nil {
		t.Fatalf("Open A: %v", err)
	}
	if _, err := store.Open(fileB, session.URLFor(keyB, 37917), false); err != nil {
		t.Fatalf("Open B: %v", err)
	}

	shutdowns := 0
	h := HandlerWithShutdown(store, watcher, func() { shutdowns++ })

	// End A via /api/{key}/prompts with endSession:true while B is still open -> NO shutdown
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/"+keyA+"/prompts", bytes.NewBufferString(`{"prompts":[{"tag":"message","prompt":"Done A"}],"endSession":true}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("end A = %d, body %s", rec.Code, rec.Body.String())
	}
	if shutdowns != 0 {
		t.Fatalf("shutdowns after ending A while B open = %d, want 0", shutdowns)
	}
	// Drain A's prompt so A has no pending prompts.
	if _, err := store.Poll(fileA); err != nil {
		t.Fatal(err)
	}

	// Reopen A and end via /api/end while B is open -> still NO shutdown
	if _, err := store.Open(fileA, session.URLFor(keyA, 37917), true); err != nil {
		t.Fatalf("reopen A: %v", err)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/end", bytes.NewBufferString(`{"file":"`+fileA+`","ended_by":"agent"}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || shutdowns != 0 {
		t.Fatalf("agent end A = %d, shutdowns=%d, want 200 and 0", rec.Code, shutdowns)
	}

	// Now end B (last remaining open session, zero pending prompts) -> shutdown MUST be called once
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/"+keyB+"/end", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("end B = %d, body %s", rec.Code, rec.Body.String())
	}
	if shutdowns != 1 {
		t.Fatalf("shutdowns after ending last session = %d, want 1", shutdowns)
	}
}

func TestIdleAutoShutdownRespectsSSEAndPoll(t *testing.T) {
	t.Setenv("INTERPLAN_IDLE_TIMEOUT", "180ms")
	stateDir := t.TempDir()
	doc := writeTestHTML(t, stateDir, "idle.html", "<h1>Idle</h1>")
	key := session.Key(doc)
	store := session.NewStore(filepath.Join(stateDir, "state.json"))
	sess, err := store.Open(doc, session.URLFor(key, 37917), false)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- Serve("127.0.0.1:0", store)
	}()
	meta, _ := waitForAnyServerMetadata(t, stateDir)
	baseURL := "http://127.0.0.1:" + strconv.Itoa(meta.Port)

	// Connect an authenticated SSE client; server must stay alive longer than idle timeout.
	sseCtx, cancelSSE := context.WithCancel(context.Background())
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, baseURL+"/sse/"+key+"?t="+sess.BrowserToken, nil)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("GET /sse: %v", err)
	}
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /sse status = %d", sseResp.StatusCode)
	}

	time.Sleep(350 * time.Millisecond)
	select {
	case err := <-errCh:
		t.Fatalf("Serve exited while SSE client was connected: %v", err)
	default:
	}

	// Start an authenticated active poll and close SSE; server must still stay alive while poll is active.
	pollCtx, cancelPoll := context.WithCancel(context.Background())
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		req, _ := http.NewRequestWithContext(pollCtx, http.MethodGet, baseURL+"/api/poll?file="+url.QueryEscape(doc)+"&timeoutMs=5000", nil)
		req.Header.Set("X-Interplan-Token", meta.Token)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			resp.Body.Close()
		}
	}()
	time.Sleep(80 * time.Millisecond)
	cancelSSE()
	sseResp.Body.Close()

	time.Sleep(350 * time.Millisecond)
	select {
	case err := <-errCh:
		t.Fatalf("Serve exited while poll listener was active: %v", err)
	default:
	}

	// Cancel poll; now server is idle and should shut down automatically.
	cancelPoll()
	<-pollDone

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Serve returned error on idle shutdown: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Serve did not auto-shutdown after becoming idle")
	}
}

func TestPostEndFeedbackAndLayoutWarningsReturnConflict(t *testing.T) {
	dir := t.TempDir()
	doc := writeTestHTML(t, dir, "postend.html", "<h1>End</h1>")
	key := session.Key(doc)
	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()
	if _, err := store.Open(doc, session.URLFor(key, 37917), false); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := store.End(doc, "user"); err != nil {
		t.Fatalf("End: %v", err)
	}

	h := Handler(store, watcher)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/"+key+"/prompts", bytes.NewBufferString(`{"prompts":[{"tag":"message","prompt":"Late feedback"}]}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409, body=%s", rec.Code, rec.Body.String())
	}
	var errResp protocol.ErrorResponse
	if err := json.NewDecoder(rec.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if errResp.Error != "session_ended" || errResp.Code != "SESSION_ENDED" {
		t.Fatalf("error response = %+v", errResp)
	}

	// Layout warnings on ended session also return 409 SESSION_ENDED
	lwRec := httptest.NewRecorder()
	lwReq := httptest.NewRequest(http.MethodPost, "/api/"+key+"/layout-warnings", bytes.NewBufferString(`{"warnings":[{"key":"k","message":"overflow"}]}`))
	lwReq.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(lwRec, lwReq)
	if lwRec.Code != http.StatusConflict {
		t.Fatalf("layout-warnings on ended session = %d, want 409, body=%s", lwRec.Code, lwRec.Body.String())
	}
}

func TestEventDrivenPollSingleListenerAndTakeover(t *testing.T) {
	dir := t.TempDir()
	doc := writeTestHTML(t, dir, "poll.html", "<h1>Poll</h1>")
	key := session.Key(doc)
	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()
	if _, err := store.Open(doc, session.URLFor(key, 37917), false); err != nil {
		t.Fatalf("Open: %v", err)
	}

	ts := httptest.NewServer(Handler(store, watcher))
	defer ts.Close()

	type pollResult struct {
		status int
		body   []byte
		err    error
	}
	l1Ch := make(chan pollResult, 1)
	go func() {
		resp, err := http.Get(ts.URL + "/api/poll?file=" + url.QueryEscape(doc) + "&timeoutMs=5000")
		if err != nil {
			l1Ch <- pollResult{err: err}
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		l1Ch <- pollResult{status: resp.StatusCode, body: b}
	}()

	waitForPresence(t, ts.URL+"/api/"+key+"/chat", "listening")

	resp2, err := http.Get(ts.URL + "/api/poll?file=" + url.QueryEscape(doc) + "&timeoutMs=5000")
	if err != nil {
		t.Fatalf("poll 2: %v", err)
	}
	var err2 protocol.ErrorResponse
	_ = json.NewDecoder(resp2.Body).Decode(&err2)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusConflict || err2.Code != "LISTENER_ACTIVE" || err2.Error != "listener_active" {
		t.Fatalf("poll 2 = %d %+v, want 409 LISTENER_ACTIVE", resp2.StatusCode, err2)
	}

	l3Ch := make(chan pollResult, 1)
	go func() {
		resp, err := http.Get(ts.URL + "/api/poll?file=" + url.QueryEscape(doc) + "&timeoutMs=5000&takeover=true")
		if err != nil {
			l3Ch <- pollResult{err: err}
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		l3Ch <- pollResult{status: resp.StatusCode, body: b}
	}()

	select {
	case res1 := <-l1Ch:
		if res1.err != nil {
			t.Fatalf("listener 1 error: %v", res1.err)
		}
		var err1 protocol.ErrorResponse
		_ = json.Unmarshal(res1.body, &err1)
		if res1.status != http.StatusConflict || err1.Code != "LISTENER_REPLACED" || err1.Error != "listener_replaced" {
			t.Fatalf("listener 1 = %d %+v, want 409 LISTENER_REPLACED", res1.status, err1)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("listener 1 was not displaced promptly")
	}

	waitForPresence(t, ts.URL+"/api/"+key+"/chat", "listening")
	start := time.Now()
	pResp, err := http.Post(ts.URL+"/api/"+key+"/prompts", "application/json", bytes.NewBufferString(`{"prompts":[{"tag":"message","prompt":"Wake up"}]}`))
	if err != nil {
		t.Fatalf("POST prompts: %v", err)
	}
	pResp.Body.Close()

	select {
	case res3 := <-l3Ch:
		if res3.err != nil {
			t.Fatalf("listener 3 error: %v", res3.err)
		}
		if res3.status != http.StatusOK {
			t.Fatalf("listener 3 status = %d, body=%s", res3.status, string(res3.body))
		}
		var out protocol.PollResponse
		if err := json.Unmarshal(res3.body, &out); err != nil {
			t.Fatalf("decode poll response: %v", err)
		}
		if len(out.Prompts) != 1 || out.Prompts[0].Prompt != "Wake up" {
			t.Fatalf("listener 3 prompts = %+v", out.Prompts)
		}
		if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
			t.Fatalf("event-driven poll took too long: %v", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("listener 3 did not wake up on prompt")
	}
}

func TestChatPresenceReceiptsArtifactVersionAndSSEStateStream(t *testing.T) {
	dir := t.TempDir()
	doc := writeTestHTML(t, dir, "stream.html", "<!doctype html><h1>v1</h1>")
	key := session.Key(doc)
	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()

	ts := httptest.NewServer(Handler(store, watcher))
	defer ts.Close()

	openResp, err := http.Post(ts.URL+"/api/sessions", "application/json", bytes.NewBufferString(`{"file":"`+doc+`"}`))
	if err != nil {
		t.Fatalf("POST /api/sessions: %v", err)
	}
	openResp.Body.Close()

	sseCtx, cancelSSE := context.WithCancel(context.Background())
	defer cancelSSE()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/sse/"+key, nil)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("GET /sse: %v", err)
	}
	defer sseResp.Body.Close()

	type sseEvent struct {
		name string
		data string
	}
	events := make(chan sseEvent, 64)
	go func() {
		scanner := bufio.NewScanner(sseResp.Body)
		var curName, curData string
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "event: ") {
				curName = strings.TrimPrefix(line, "event: ")
			} else if strings.HasPrefix(line, "data: ") {
				curData = strings.TrimPrefix(line, "data: ")
			} else if line == "" && curName != "" {
				events <- sseEvent{name: curName, data: curData}
				curName, curData = "", ""
			}
		}
	}()

	waitSSEState := func(desc string, pred func(protocol.ChatResponse) bool) protocol.ChatResponse {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case ev := <-events:
				if ev.name != "state" {
					continue
				}
				var cr protocol.ChatResponse
				if err := json.Unmarshal([]byte(ev.data), &cr); err != nil {
					t.Fatalf("invalid state JSON %q: %v", ev.data, err)
				}
				if pred(cr) {
					return cr
				}
			case <-deadline:
				t.Fatalf("timed out waiting for SSE state: %s", desc)
			}
		}
	}

	// 1. Initial state is idle with empty chat and populated ArtifactVersion.
	initial := waitSSEState("initial idle", func(cr protocol.ChatResponse) bool {
		return cr.Presence == "idle" && len(cr.Chat) == 0 && !cr.SessionEnded && cr.ArtifactVersion != ""
	})

	// 2. Start waiting poll -> presence becomes "listening".
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		resp, err := http.Get(ts.URL + "/api/poll?file=" + url.QueryEscape(doc) + "&timeoutMs=5000")
		if err == nil {
			resp.Body.Close()
		}
	}()
	waitSSEState("listening", func(cr protocol.ChatResponse) bool {
		return cr.Presence == "listening"
	})

	// 3. Submit user prompt -> poll delivers it -> SeenAt set and presence becomes "working".
	pResp, err := http.Post(ts.URL+"/api/"+key+"/prompts", "application/json", bytes.NewBufferString(`{"prompts":[{"tag":"message","prompt":"Make headline bold"}]}`))
	if err != nil {
		t.Fatalf("POST prompts: %v", err)
	}
	pResp.Body.Close()
	<-pollDone

	waitSSEState("working + seen_at", func(cr protocol.ChatResponse) bool {
		return cr.Presence == "working" && len(cr.Chat) == 1 && cr.Chat[0].SeenAt != nil && cr.Chat[0].WorkingAt == nil && cr.Chat[0].DoneAt == nil
	})

	// 4. Edit artifact file -> FileWatcher calls MarkWorking -> WorkingAt set and ArtifactVersion updated.
	time.Sleep(50 * time.Millisecond)
	if err := os.WriteFile(doc, []byte("<!doctype html><h1><strong>v2</strong></h1>"), 0o600); err != nil {
		t.Fatalf("edit artifact: %v", err)
	}
	updated := waitSSEState("working_at after file edit", func(cr protocol.ChatResponse) bool {
		return len(cr.Chat) == 1 && cr.Chat[0].WorkingAt != nil && cr.Chat[0].DoneAt == nil
	})
	if updated.ArtifactVersion == "" || updated.ArtifactVersion == initial.ArtifactVersion {
		t.Fatalf("ArtifactVersion did not advance: initial=%q updated=%q", initial.ArtifactVersion, updated.ArtifactVersion)
	}

	// 5. Agent reply -> DoneAt set, agent message added, presence returns to "idle".
	rResp, err := http.Post(ts.URL+"/api/agent-reply", "application/json", bytes.NewBufferString(`{"file":"`+doc+`","message":"Made headline bold."}`))
	if err != nil {
		t.Fatalf("POST agent-reply: %v", err)
	}
	rResp.Body.Close()
	waitSSEState("done_at + agent reply + idle", func(cr protocol.ChatResponse) bool {
		return cr.Presence == "idle" && len(cr.Chat) == 2 && cr.Chat[0].DoneAt != nil && cr.Chat[1].Role == "agent" && cr.Chat[1].Message == "Made headline bold."
	})

	chatResp := getChat(t, ts.URL+"/api/"+key+"/chat")
	if chatResp.Presence != "idle" || len(chatResp.Chat) != 2 || chatResp.Chat[0].CreatedAt.IsZero() || chatResp.Chat[0].SeenAt == nil || chatResp.Chat[0].WorkingAt == nil || chatResp.Chat[0].DoneAt == nil {
		t.Fatalf("GET /api/{key}/chat = %+v", chatResp)
	}

	// 6. End session -> SSE broadcasts session_ended: true.
	eResp, err := http.Post(ts.URL+"/api/"+key+"/end", "application/json", nil)
	if err != nil {
		t.Fatalf("POST end: %v", err)
	}
	eResp.Body.Close()
	waitSSEState("session ended", func(cr protocol.ChatResponse) bool {
		return cr.SessionEnded && cr.EndedBy == "user" && cr.Presence == "idle"
	})
}

func TestCSRFOriginRefererSecFetchSiteAndContentTypeGuard(t *testing.T) {
	dir := t.TempDir()
	doc := writeTestHTML(t, dir, "csrf.html", "<h1>CSRF</h1>")
	key := session.Key(doc)
	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()
	sess, err := store.Open(doc, session.URLFor(key, 37917), false)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	h := newHandler(store, watcher, serverConfig{
		port:  37917,
		token: "secret-token",
		hub:   newSessionHub(),
	})

	for _, tc := range []struct {
		name         string
		method       string
		path         string
		host         string
		origins      []string
		referers     []string
		secFetchSite string
		contentType  string
		token        string
		sessionToken string
		body         string
		wantStatus   int
	}{
		{
			name:         "POST without origin or referer allowed with session token and JSON CT",
			method:       http.MethodPost,
			path:         "/api/" + key + "/prompts",
			host:         "127.0.0.1:37917",
			contentType:  "application/json",
			sessionToken: sess.BrowserToken,
			body:         `{"prompts":[{"tag":"message","prompt":"cli"}]}`,
			wantStatus:   http.StatusOK,
		},
		{
			name:         "same-origin POST allowed case-insensitive",
			method:       http.MethodPost,
			path:         "/api/" + key + "/prompts",
			host:         "LOCALHOST:37917",
			origins:      []string{"http://localhost:37917"},
			secFetchSite: "same-origin",
			contentType:  "application/json; charset=utf-8",
			sessionToken: sess.BrowserToken,
			body:         `{"prompts":[{"tag":"message","prompt":"same"}]}`,
			wantStatus:   http.StatusOK,
		},
		{
			name:         "default HTTP port :80 normalized",
			method:       http.MethodPost,
			path:         "/api/" + key + "/prompts",
			host:         "localhost",
			origins:      []string{"http://localhost:80"},
			contentType:  "application/json",
			sessionToken: sess.BrowserToken,
			body:         `{"prompts":[{"tag":"message","prompt":"port80"}]}`,
			wantStatus:   http.StatusOK,
		},
		{
			name:         "Sec-Fetch-Site cross-site rejected",
			method:       http.MethodPost,
			path:         "/api/" + key + "/prompts",
			host:         "127.0.0.1:37917",
			origins:      []string{"http://127.0.0.1:37917"},
			secFetchSite: "cross-site",
			contentType:  "application/json",
			sessionToken: sess.BrowserToken,
			body:         `{"prompts":[{"tag":"message","prompt":"xsite"}]}`,
			wantStatus:   http.StatusForbidden,
		},
		{
			name:         "duplicate Origin headers rejected",
			method:       http.MethodPost,
			path:         "/api/" + key + "/prompts",
			host:         "127.0.0.1:37917",
			origins:      []string{"http://127.0.0.1:37917", "http://evil.example"},
			contentType:  "application/json",
			sessionToken: sess.BrowserToken,
			body:         `{"prompts":[{"tag":"message","prompt":"dup"}]}`,
			wantStatus:   http.StatusForbidden,
		},
		{
			name:         "duplicate Referer headers rejected",
			method:       http.MethodPost,
			path:         "/api/" + key + "/prompts",
			host:         "127.0.0.1:37917",
			referers:     []string{"http://127.0.0.1:37917/session/" + key, "http://evil.example/"},
			contentType:  "application/json",
			sessionToken: sess.BrowserToken,
			body:         `{"prompts":[{"tag":"message","prompt":"dupref"}]}`,
			wantStatus:   http.StatusForbidden,
		},
		{
			name:         "non-JSON Content-Type rejected with 415",
			method:       http.MethodPost,
			path:         "/api/" + key + "/prompts",
			host:         "127.0.0.1:37917",
			origins:      []string{"http://127.0.0.1:37917"},
			contentType:  "text/plain",
			sessionToken: sess.BrowserToken,
			body:         `{"prompts":[{"tag":"message","prompt":"plain"}]}`,
			wantStatus:   http.StatusUnsupportedMediaType,
		},
		{
			name:         "missing Content-Type on non-empty body rejected with 415 in auth mode",
			method:       http.MethodPost,
			path:         "/api/" + key + "/prompts",
			host:         "127.0.0.1:37917",
			sessionToken: sess.BrowserToken,
			body:         `{"prompts":[{"tag":"message","prompt":"noct"}]}`,
			wantStatus:   http.StatusUnsupportedMediaType,
		},
		{
			name:         "cross-origin host rejected",
			method:       http.MethodPost,
			path:         "/api/" + key + "/prompts",
			host:         "127.0.0.1:37917",
			origins:      []string{"http://evil.example"},
			contentType:  "application/json",
			sessionToken: sess.BrowserToken,
			body:         `{"prompts":[{"tag":"message","prompt":"bad"}]}`,
			wantStatus:   http.StatusForbidden,
		},
		{
			name:         "cross-origin port rejected",
			method:       http.MethodPost,
			path:         "/api/" + key + "/prompts",
			host:         "127.0.0.1:37917",
			origins:      []string{"http://127.0.0.1:9999"},
			contentType:  "application/json",
			sessionToken: sess.BrowserToken,
			body:         `{"prompts":[{"tag":"message","prompt":"badport"}]}`,
			wantStatus:   http.StatusForbidden,
		},
		{
			name:         "null origin rejected",
			method:       http.MethodPost,
			path:         "/api/" + key + "/prompts",
			host:         "127.0.0.1:37917",
			origins:      []string{"null"},
			contentType:  "application/json",
			sessionToken: sess.BrowserToken,
			body:         `{"prompts":[{"tag":"message","prompt":"null"}]}`,
			wantStatus:   http.StatusForbidden,
		},
		{
			name:         "bad origin overrides matching referer",
			method:       http.MethodPost,
			path:         "/api/" + key + "/prompts",
			host:         "127.0.0.1:37917",
			origins:      []string{"http://evil.example"},
			referers:     []string{"http://127.0.0.1:37917/session/" + key},
			contentType:  "application/json",
			sessionToken: sess.BrowserToken,
			body:         `{"prompts":[{"tag":"message","prompt":"override"}]}`,
			wantStatus:   http.StatusForbidden,
		},
		{
			name:         "matching referer without origin allowed",
			method:       http.MethodPost,
			path:         "/api/" + key + "/prompts",
			host:         "127.0.0.1:37917",
			referers:     []string{"http://127.0.0.1:37917/session/" + key},
			contentType:  "application/json",
			sessionToken: sess.BrowserToken,
			body:         `{"prompts":[{"tag":"message","prompt":"refok"}]}`,
			wantStatus:   http.StatusOK,
		},
		{
			name:         "mismatched referer without origin rejected",
			method:       http.MethodPost,
			path:         "/api/" + key + "/prompts",
			host:         "127.0.0.1:37917",
			referers:     []string{"https://attacker.test/page"},
			contentType:  "application/json",
			sessionToken: sess.BrowserToken,
			body:         `{"prompts":[{"tag":"message","prompt":"refbad"}]}`,
			wantStatus:   http.StatusForbidden,
		},
		{
			name:       "POST /shutdown rejects cross-origin",
			method:     http.MethodPost,
			path:       "/shutdown",
			host:       "127.0.0.1:37917",
			origins:    []string{"http://evil.example"},
			token:      "secret-token",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "POST /shutdown allows same-origin with valid token",
			method:     http.MethodPost,
			path:       "/shutdown",
			host:       "127.0.0.1:37917",
			origins:    []string{"http://127.0.0.1:37917"},
			token:      "secret-token",
			wantStatus: http.StatusOK,
		},
		{
			name:         "GET /api/{key}/chat ignores cross-origin when session token valid",
			method:       http.MethodGet,
			path:         "/api/" + key + "/chat",
			host:         "127.0.0.1:37917",
			origins:      []string{"http://evil.example"},
			sessionToken: sess.BrowserToken,
			wantStatus:   http.StatusOK,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var bodyReader io.Reader
			if tc.body != "" {
				bodyReader = bytes.NewBufferString(tc.body)
			}
			req := httptest.NewRequest(tc.method, tc.path, bodyReader)
			req.Host = tc.host
			for _, o := range tc.origins {
				req.Header.Add("Origin", o)
			}
			for _, ref := range tc.referers {
				req.Header.Add("Referer", ref)
			}
			if tc.secFetchSite != "" {
				req.Header.Set("Sec-Fetch-Site", tc.secFetchSite)
			}
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			if tc.token != "" {
				req.Header.Set("X-Interplan-Token", tc.token)
			}
			if tc.sessionToken != "" {
				req.Header.Set("X-Interplan-Session", tc.sessionToken)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d, body=%s", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}

func writeTestHTML(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	canon, err := session.CanonicalPath(p)
	if err != nil {
		t.Fatalf("CanonicalPath(%s): %v", p, err)
	}
	return canon
}

func waitForAnyServerMetadata(t *testing.T, stateDir string) (protocol.ServerMetadata, string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		matches, _ := filepath.Glob(filepath.Join(stateDir, "server*.json"))
		for _, path := range matches {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			var meta protocol.ServerMetadata
			if err := json.Unmarshal(data, &meta); err == nil && meta.Port > 0 && meta.Token != "" {
				return meta, path
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for server*.json in %s", stateDir)
	return protocol.ServerMetadata{}, ""
}

func getChat(t *testing.T, endpoint string) protocol.ChatResponse {
	t.Helper()
	resp, err := http.Get(endpoint)
	if err != nil {
		t.Fatalf("GET %s: %v", endpoint, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status = %d", endpoint, resp.StatusCode)
	}
	var out protocol.ChatResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode chat: %v", err)
	}
	return out
}

func waitForPresence(t *testing.T, endpoint, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if getChat(t, endpoint).Presence == want {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for presence %q (got %q)", want, getChat(t, endpoint).Presence)
}

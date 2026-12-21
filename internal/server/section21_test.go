package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/markthebault/interplan/internal/protocol"
	"github.com/markthebault/interplan/internal/session"
)

func TestSection21MinimalProtocol(t *testing.T) {
	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()
	file := "/tmp/doc.html"
	key := session.Key(file)
	if _, err := store.Open(file, session.URLFor(key, 37917), false); err != nil {
		t.Fatalf("Open: %v", err)
	}

	body := bytes.NewBufferString(`{
		"prompts": [{ "tag": "message", "prompt": "Change the title." }],
		"domSnapshot": "h1 Draft",
		"endSession": true
	}`)
	req := httptest.NewRequest(http.MethodPost, "/api/"+key+"/prompts", body)
	rec := httptest.NewRecorder()
	Handler(store, watcher).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/%s/prompts = %d, body %s", key, rec.Code, rec.Body.String())
	}

	poll, err := store.Poll(file)
	if err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if poll.Session.File != file || poll.Session.Status != "feedback" {
		t.Fatalf("session = %+v", poll.Session)
	}
	if !poll.Session.SessionEnded || poll.Session.EndedBy != "user" {
		t.Fatalf("ended state = %+v", poll.Session)
	}
	if poll.DOMSnapshot != "h1 Draft" {
		t.Fatalf("dom snapshot = %q", poll.DOMSnapshot)
	}
	if len(poll.Prompts) != 1 || poll.Prompts[0].Tag != "message" || poll.Prompts[0].Prompt != "Change the title." {
		t.Fatalf("prompts = %+v", poll.Prompts)
	}
	if poll.NextStep != "Apply final feedback, stop polling, do not reopen." {
		t.Fatalf("next step = %q", poll.NextStep)
	}
}

func TestOpenSessionUsesPublicHost(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "doc.html")
	if err := os.WriteFile(file, []byte("<!doctype html><title>Draft</title>"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()
	body := bytes.NewBufferString(`{"file":"` + file + `","public_host":"192.168.1.20","reopen":true}`)
	req := httptest.NewRequest(http.MethodPost, "/api/sessions", body)
	req.Host = "127.0.0.1:49001"
	rec := httptest.NewRecorder()
	Handler(store, watcher).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/sessions = %d, body %s", rec.Code, rec.Body.String())
	}
	var out protocol.SessionResponse
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !strings.HasPrefix(out.Session.URL, "http://192.168.1.20:49001/session/") {
		t.Fatalf("session URL = %q", out.Session.URL)
	}
}

func TestSessionAndArtifactRoutesRender(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "doc.html")
	if err := os.WriteFile(file, []byte("<!doctype html><html><body><h1>Draft</h1></body></html>"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()
	canonical, err := session.CanonicalPath(file)
	if err != nil {
		t.Fatalf("CanonicalPath: %v", err)
	}
	key := session.Key(canonical)
	if _, err := store.Open(canonical, session.URLFor(key, 37917), false); err != nil {
		t.Fatalf("Open: %v", err)
	}

	sessionReq := httptest.NewRequest(http.MethodGet, "/session/"+key, nil)
	sessionRec := httptest.NewRecorder()
	Handler(store, watcher).ServeHTTP(sessionRec, sessionReq)
	body := sessionRec.Body.String()
	if sessionRec.Code != http.StatusOK || !strings.Contains(body, "<iframe") {
		t.Fatalf("session route = %d, body %s", sessionRec.Code, body)
	}
	if !strings.Contains(body, `sandbox="allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox"`) {
		t.Fatalf("session route missing sandboxed iframe attribute")
	}
	if strings.Contains(body, "allow-same-origin") {
		t.Fatalf("session route must not grant allow-same-origin")
	}
	if !strings.Contains(body, `id="annotate"`) || !strings.Contains(body, "queueAnnotation") {
		t.Fatalf("session route did not include annotation UI")
	}
	if !strings.Contains(body, "new EventSource") {
		t.Fatalf("session route did not include SSE connection")
	}
	for _, required := range []string{"friendlyTargetLabel", "displaySnippet", "Text selected:", "Comment on selected text", "Comment on this "} {
		if !strings.Contains(body, required) {
			t.Fatalf("session route did not include friendly annotation copy %q", required)
		}
	}
	for _, required := range []string{"session-ended", "Session ended", "markSessionEnded", "initialSessionEnded"} {
		if !strings.Contains(body, required) {
			t.Fatalf("session route did not include ended-session UI %q", required)
		}
	}
	for _, required := range []string{"interplan:requestInit", "interplan:openAnnotation", "interplan:collectRequest", "interplan:restoreScroll"} {
		if !strings.Contains(body, required) {
			t.Fatalf("session route did not include postMessage bridge %q", required)
		}
	}
	if !containsAny(body, `tag:"text"`, `tag: "text"`) {
		t.Fatalf("session route did not include text prompt tag")
	}
	if !containsAny(body, `kind:"text"`, `kind: "text"`) {
		t.Fatalf("session route did not include text target kind")
	}

	// Annotation picking, hover outline, text selection, and table-cell helpers live in the injected SDK
	artifactReq := httptest.NewRequest(http.MethodGet, "/artifact/"+key+"/index.html", nil)
	artifactRec := httptest.NewRecorder()
	Handler(store, watcher).ServeHTTP(artifactRec, artifactReq)
	artifactBody := artifactRec.Body.String()
	if artifactRec.Code != http.StatusOK {
		t.Fatalf("artifact route = %d, body %s", artifactRec.Code, artifactBody)
	}
	for _, required := range []string{
		"window.interplan",
		"selectorFor",
		"pickAnnotationTarget",
		"maybeCaptureSelection",
		"suppressNextClick",
		"normalizeSelectionText",
		"elementFromSelectionRange",
		"interplan-hover-outline",
		"updateAnnotationHoverOutline",
		"hideAnnotationHoverOutline",
		"selectionIsActive",
		"extractTableTargetMeta",
	} {
		if !strings.Contains(artifactBody, required) {
			t.Fatalf("artifact SDK did not include %q", required)
		}
	}
}

func TestEndSessionRequestsShutdown(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "doc.html")
	if err := os.WriteFile(file, []byte("<!doctype html><title>Draft</title>"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	canonical, err := session.CanonicalPath(file)
	if err != nil {
		t.Fatalf("CanonicalPath: %v", err)
	}
	key := session.Key(canonical)

	t.Run("end button", func(t *testing.T) {
		store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
		watcher := NewFileWatcher(false)
		defer watcher.Stop()
		if _, err := store.Open(canonical, session.URLFor(key, 37917), false); err != nil {
			t.Fatalf("Open: %v", err)
		}
		shutdowns := 0
		h := HandlerWithShutdown(store, watcher, func() { shutdowns++ })
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/"+key+"/end", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("end request = %d, body %s", rec.Code, rec.Body.String())
		}
		if shutdowns != 1 {
			t.Fatalf("shutdown calls = %d, want 1", shutdowns)
		}
		sess, err := store.GetByKey(key)
		if err != nil {
			t.Fatalf("GetByKey: %v", err)
		}
		if sess.Status != "ended" || sess.EndedBy != "user" {
			t.Fatalf("session not ended by user: %+v", sess)
		}
	})

	t.Run("send and end", func(t *testing.T) {
		store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
		watcher := NewFileWatcher(false)
		defer watcher.Stop()
		if _, err := store.Open(canonical, session.URLFor(key, 37917), false); err != nil {
			t.Fatalf("Open: %v", err)
		}
		shutdowns := 0
		h := HandlerWithShutdown(store, watcher, func() { shutdowns++ })

		body := bytes.NewBufferString(`{"prompts":[{"tag":"message","prompt":"Done"}],"endSession":true}`)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/"+key+"/prompts", body))
		if rec.Code != http.StatusOK {
			t.Fatalf("send and end request = %d, body %s", rec.Code, rec.Body.String())
		}

		// Drain the final prompt via /api/poll so deferred shutdown fires once feedback is delivered.
		pollRec := httptest.NewRecorder()
		pollReq := httptest.NewRequest(http.MethodGet, "/api/poll?file="+url.QueryEscape(canonical)+"&timeoutMs=0", nil)
		h.ServeHTTP(pollRec, pollReq)
		if pollRec.Code != http.StatusOK {
			t.Fatalf("poll after send and end = %d, body %s", pollRec.Code, pollRec.Body.String())
		}
		var pollOut protocol.PollResponse
		if err := json.NewDecoder(pollRec.Body).Decode(&pollOut); err != nil {
			t.Fatalf("decode poll response: %v", err)
		}
		if len(pollOut.Prompts) != 1 || pollOut.Prompts[0].Prompt != "Done" || !pollOut.Session.SessionEnded {
			t.Fatalf("unexpected poll response: %+v", pollOut)
		}

		if shutdowns != 1 {
			t.Fatalf("shutdown calls = %d, want 1", shutdowns)
		}
		sess, err := store.GetByKey(key)
		if err != nil {
			t.Fatalf("GetByKey: %v", err)
		}
		if sess.Status != "ended" || sess.EndedBy != "user" {
			t.Fatalf("session not ended by user: %+v", sess)
		}
	})
}

func TestEndedSessionChromeIsDisabled(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "doc.html")
	if err := os.WriteFile(file, []byte("<!doctype html><title>Draft</title>"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	canonical, err := session.CanonicalPath(file)
	if err != nil {
		t.Fatalf("CanonicalPath: %v", err)
	}
	key := session.Key(canonical)
	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()
	if _, err := store.Open(canonical, session.URLFor(key, 37917), false); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := store.End(canonical, "user"); err != nil {
		t.Fatalf("End: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/session/"+key, nil)
	rec := httptest.NewRecorder()
	Handler(store, watcher).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("session route = %d, body %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, required := range []string{`"initialSessionEnded":true`, `class="ended-banner"`, `Session ended`, `markSessionEnded("Session ended.")`} {
		if !strings.Contains(body, required) {
			t.Fatalf("ended session chrome missing %q", required)
		}
	}
}

func containsAny(value string, candidates ...string) bool {
	for _, candidate := range candidates {
		if strings.Contains(value, candidate) {
			return true
		}
	}
	return false
}

package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/markthebault/interplan/internal/protocol"
	"github.com/markthebault/interplan/internal/session"
)

func TestPromptKey(t *testing.T) {
	key, ok := promptKey("/api/abc123/prompts")
	if !ok || key != "abc123" {
		t.Fatalf("promptKey = %q, %v", key, ok)
	}
	if _, ok := promptKey("/api/abc123/nope"); ok {
		t.Fatal("unexpected match")
	}
}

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
	metaPath := filepath.Join(stateDir, "server.json")

	errCh := make(chan error, 1)
	go func() {
		errCh <- Serve("127.0.0.1:0", store)
	}()

	meta := waitForServerMetadata(t, metaPath)
	if meta.PID != os.Getpid() {
		t.Fatalf("meta.PID = %d, want %d", meta.PID, os.Getpid())
	}
	if meta.Port <= 0 {
		t.Fatalf("meta.Port = %d", meta.Port)
	}
	if len(meta.Token) != 64 {
		t.Fatalf("token length = %d, want 64 hex chars", len(meta.Token))
	}
	info, err := os.Stat(metaPath)
	if err != nil {
		t.Fatalf("stat server.json: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("server.json mode = %o, want 0600", perm)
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

	// Valid token -> 200 and graceful shutdown + server.json removed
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
		t.Fatalf("server.json was not removed on graceful shutdown: err=%v", err)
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
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("end A = %d, body %s", rec.Code, rec.Body.String())
	}
	if shutdowns != 0 {
		t.Fatalf("shutdowns after ending A while B open = %d, want 0", shutdowns)
	}

	// Reopen A and end via /api/end while B is open -> still NO shutdown
	if _, err := store.Open(fileA, session.URLFor(keyA, 37917), true); err != nil {
		t.Fatalf("reopen A: %v", err)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/end", bytes.NewBufferString(`{"file":"`+fileA+`","ended_by":"agent"}`))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || shutdowns != 0 {
		t.Fatalf("agent end A = %d, shutdowns=%d, want 200 and 0", rec.Code, shutdowns)
	}

	// Now end B (last remaining open session) -> shutdown MUST be called once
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
	if _, err := store.Open(doc, session.URLFor(key, 37917), false); err != nil {
		t.Fatalf("Open: %v", err)
	}
	metaPath := filepath.Join(stateDir, "server.json")

	errCh := make(chan error, 1)
	go func() {
		errCh <- Serve("127.0.0.1:0", store)
	}()
	meta := waitForServerMetadata(t, metaPath)
	baseURL := "http://127.0.0.1:" + strconv.Itoa(meta.Port)

	// Connect an SSE client; server must stay alive longer than idle timeout.
	sseCtx, cancelSSE := context.WithCancel(context.Background())
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, baseURL+"/sse/"+key, nil)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("GET /sse: %v", err)
	}

	time.Sleep(350 * time.Millisecond)
	select {
	case err := <-errCh:
		t.Fatalf("Serve exited while SSE client was connected: %v", err)
	default:
	}

	// Start an active poll and close SSE; server must still stay alive while poll is active.
	pollCtx, cancelPoll := context.WithCancel(context.Background())
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		req, _ := http.NewRequestWithContext(pollCtx, http.MethodGet, baseURL+"/api/poll?file="+url.QueryEscape(doc)+"&timeoutMs=5000", nil)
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

func TestPostEndFeedbackReturnsConflict(t *testing.T) {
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

	// Start Listener 1 waiting for prompts.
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

	// Wait until presence is "listening".
	waitForPresence(t, ts.URL+"/api/"+key+"/chat", "listening")

	// Listener 2 without takeover -> immediate 409 LISTENER_ACTIVE.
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

	// Listener 3 WITH takeover=true -> displaces Listener 1 (409 LISTENER_REPLACED) and takes over.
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

	// Ensure listener 3 is waiting, then send a prompt and verify immediate wakeup.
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

func TestChatPresenceReceiptsAndSSEStateStream(t *testing.T) {
	dir := t.TempDir()
	doc := writeTestHTML(t, dir, "stream.html", "<!doctype html><h1>v1</h1>")
	key := session.Key(doc)
	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()

	ts := httptest.NewServer(Handler(store, watcher))
	defer ts.Close()

	// Open session through HTTP so FileWatcher tracks it.
	openResp, err := http.Post(ts.URL+"/api/sessions", "application/json", bytes.NewBufferString(`{"file":"`+doc+`"}`))
	if err != nil {
		t.Fatalf("POST /api/sessions: %v", err)
	}
	openResp.Body.Close()

	// Connect SSE client and collect events.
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

	// 1. Initial state is idle with empty chat.
	waitSSEState("initial idle", func(cr protocol.ChatResponse) bool {
		return cr.Presence == "idle" && len(cr.Chat) == 0 && !cr.SessionEnded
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

	// 4. Edit artifact file -> FileWatcher calls MarkWorking -> WorkingAt set via SSE state.
	time.Sleep(50 * time.Millisecond)
	if err := os.WriteFile(doc, []byte("<!doctype html><h1><strong>v2</strong></h1>"), 0o600); err != nil {
		t.Fatalf("edit artifact: %v", err)
	}
	waitSSEState("working_at after file edit", func(cr protocol.ChatResponse) bool {
		return len(cr.Chat) == 1 && cr.Chat[0].WorkingAt != nil && cr.Chat[0].DoneAt == nil
	})

	// 5. Agent reply -> DoneAt set, agent message added, presence returns to "idle".
	rResp, err := http.Post(ts.URL+"/api/agent-reply", "application/json", bytes.NewBufferString(`{"file":"`+doc+`","message":"Made headline bold."}`))
	if err != nil {
		t.Fatalf("POST agent-reply: %v", err)
	}
	rResp.Body.Close()
	waitSSEState("done_at + agent reply + idle", func(cr protocol.ChatResponse) bool {
		return cr.Presence == "idle" && len(cr.Chat) == 2 && cr.Chat[0].DoneAt != nil && cr.Chat[1].Role == "agent" && cr.Chat[1].Message == "Made headline bold."
	})

	// Verify GET /api/{key}/chat matches.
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

func TestCSRFOriginRefererGuard(t *testing.T) {
	dir := t.TempDir()
	doc := writeTestHTML(t, dir, "csrf.html", "<h1>CSRF</h1>")
	key := session.Key(doc)
	store := session.NewStore(filepath.Join(t.TempDir(), "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()
	if _, err := store.Open(doc, session.URLFor(key, 37917), false); err != nil {
		t.Fatalf("Open: %v", err)
	}

	h := newHandler(store, watcher, serverConfig{
		port:  37917,
		token: "secret-token",
		hub:   newSessionHub(),
	})

	for _, tc := range []struct {
		name       string
		method     string
		path       string
		host       string
		origin     string
		referer    string
		token      string
		body       string
		wantStatus int
	}{
		{
			name:       "CLI POST without origin or referer allowed",
			method:     http.MethodPost,
			path:       "/api/" + key + "/prompts",
			host:       "127.0.0.1:37917",
			body:       `{"prompts":[{"tag":"message","prompt":"cli"}]}`,
			wantStatus: http.StatusOK,
		},
		{
			name:       "same-origin POST allowed case-insensitive",
			method:     http.MethodPost,
			path:       "/api/" + key + "/prompts",
			host:       "LOCALHOST:37917",
			origin:     "http://localhost:37917",
			body:       `{"prompts":[{"tag":"message","prompt":"same"}]}`,
			wantStatus: http.StatusOK,
		},
		{
			name:       "cross-origin host rejected",
			method:     http.MethodPost,
			path:       "/api/" + key + "/prompts",
			host:       "127.0.0.1:37917",
			origin:     "http://evil.example",
			body:       `{"prompts":[{"tag":"message","prompt":"bad"}]}`,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "cross-origin port rejected",
			method:     http.MethodPost,
			path:       "/api/" + key + "/prompts",
			host:       "127.0.0.1:37917",
			origin:     "http://127.0.0.1:9999",
			body:       `{"prompts":[{"tag":"message","prompt":"badport"}]}`,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "null origin rejected",
			method:     http.MethodPost,
			path:       "/api/" + key + "/prompts",
			host:       "127.0.0.1:37917",
			origin:     "null",
			body:       `{"prompts":[{"tag":"message","prompt":"null"}]}`,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "bad origin overrides matching referer",
			method:     http.MethodPost,
			path:       "/api/" + key + "/prompts",
			host:       "127.0.0.1:37917",
			origin:     "http://evil.example",
			referer:    "http://127.0.0.1:37917/session/" + key,
			body:       `{"prompts":[{"tag":"message","prompt":"override"}]}`,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "matching referer without origin allowed",
			method:     http.MethodPost,
			path:       "/api/" + key + "/prompts",
			host:       "127.0.0.1:37917",
			referer:    "http://127.0.0.1:37917/session/" + key,
			body:       `{"prompts":[{"tag":"message","prompt":"refok"}]}`,
			wantStatus: http.StatusOK,
		},
		{
			name:       "mismatched referer without origin rejected",
			method:     http.MethodPost,
			path:       "/api/" + key + "/prompts",
			host:       "127.0.0.1:37917",
			referer:    "https://attacker.test/page",
			body:       `{"prompts":[{"tag":"message","prompt":"refbad"}]}`,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "POST /shutdown rejects cross-origin",
			method:     http.MethodPost,
			path:       "/shutdown",
			host:       "127.0.0.1:37917",
			origin:     "http://evil.example",
			token:      "secret-token",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "POST /shutdown allows same-origin with valid token",
			method:     http.MethodPost,
			path:       "/shutdown",
			host:       "127.0.0.1:37917",
			origin:     "http://127.0.0.1:37917",
			token:      "secret-token",
			wantStatus: http.StatusOK,
		},
		{
			name:       "GET /api/{key}/chat ignores cross-origin",
			method:     http.MethodGet,
			path:       "/api/" + key + "/chat",
			host:       "127.0.0.1:37917",
			origin:     "http://evil.example",
			wantStatus: http.StatusOK,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.referer != "" {
				req.Header.Set("Referer", tc.referer)
			}
			if tc.token != "" {
				req.Header.Set("X-Interplan-Token", tc.token)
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

func waitForServerMetadata(t *testing.T, path string) protocol.ServerMetadata {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			var meta protocol.ServerMetadata
			if err := json.Unmarshal(data, &meta); err == nil && meta.Port > 0 && meta.Token != "" {
				return meta
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", path)
	return protocol.ServerMetadata{}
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

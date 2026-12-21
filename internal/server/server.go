package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/markthebault/interplan/internal/protocol"
	"github.com/markthebault/interplan/internal/session"
)

type serverConfig struct {
	port     int
	token    string
	shutdown func()
	hub      *sessionHub
}

type pollListener struct {
	id       uint64
	waiting  bool
	wake     chan struct{}
	replaced chan struct{}
}

type sessionHub struct {
	mu           sync.Mutex
	nextID       uint64
	activePolls  map[string]*pollListener
	working      map[string]bool
	sseClients   map[string]map[chan []byte]struct{}
	shutdownCh   chan struct{}
	shutdownOnce sync.Once
}

var errListenerActive = errors.New("listener already active")

func newSessionHub() *sessionHub {
	return &sessionHub{
		activePolls: make(map[string]*pollListener),
		working:     make(map[string]bool),
		sseClients:  make(map[string]map[chan []byte]struct{}),
		shutdownCh:  make(chan struct{}),
	}
}

func (h *sessionHub) closeShutdown() {
	h.shutdownOnce.Do(func() {
		close(h.shutdownCh)
	})
}

func (h *sessionHub) acquirePoll(key string, takeover bool) (*pollListener, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	replacedWaiting := false
	if existing := h.activePolls[key]; existing != nil {
		if !takeover {
			return nil, false, errListenerActive
		}
		replacedWaiting = existing.waiting
		close(existing.replaced)
	}
	h.nextID++
	l := &pollListener{
		id:       h.nextID,
		wake:     make(chan struct{}, 1),
		replaced: make(chan struct{}),
	}
	h.activePolls[key] = l
	return l, replacedWaiting, nil
}

func (h *sessionHub) markPollWaiting(key string, l *pollListener) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.activePolls[key] != l || l.waiting {
		return false
	}
	l.waiting = true
	return true
}

func (h *sessionHub) releasePoll(key string, l *pollListener) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.activePolls[key] != l {
		return false
	}
	wasWaiting := l.waiting
	delete(h.activePolls, key)
	return wasWaiting
}

func (h *sessionHub) completePoll(key string, l *pollListener, deliveredPrompts, sessionEnded bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	wasWaiting := l.waiting
	if h.activePolls[key] == l {
		delete(h.activePolls, key)
	}
	if sessionEnded {
		delete(h.working, key)
	} else if deliveredPrompts {
		h.working[key] = true
	}
	return wasWaiting
}

func (h *sessionHub) notifyPoll(key string) {
	h.mu.Lock()
	l := h.activePolls[key]
	h.mu.Unlock()
	if l == nil {
		return
	}
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

func (h *sessionHub) setWorking(key string, working bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	prev := h.working[key]
	if working {
		h.working[key] = true
	} else {
		delete(h.working, key)
	}
	return prev != working
}

func (h *sessionHub) presence(key string, sessionEnded bool) string {
	if sessionEnded {
		return "idle"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if l := h.activePolls[key]; l != nil && l.waiting {
		return "listening"
	}
	if h.working[key] {
		return "working"
	}
	return "idle"
}

func (h *sessionHub) subscribeSSE(key string) chan []byte {
	ch := make(chan []byte, 16)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sseClients[key] == nil {
		h.sseClients[key] = make(map[chan []byte]struct{})
	}
	h.sseClients[key][ch] = struct{}{}
	return ch
}

func (h *sessionHub) unsubscribeSSE(key string, ch chan []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if clients := h.sseClients[key]; clients != nil {
		delete(clients, ch)
		if len(clients) == 0 {
			delete(h.sseClients, key)
		}
	}
}

func (h *sessionHub) activeSSECount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	total := 0
	for _, clients := range h.sseClients {
		total += len(clients)
	}
	return total
}

func (h *sessionHub) activePollCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.activePolls)
}

func (h *sessionHub) broadcastState(store *session.Store, key string) {
	if store == nil || key == "" {
		return
	}
	sess, err := store.GetByKey(key)
	if err != nil {
		return
	}
	payload, err := json.Marshal(buildChatResponse(sess, h.presence(key, sess.Status == "ended")))
	if err != nil {
		return
	}
	h.mu.Lock()
	clients := h.sseClients[key]
	for ch := range clients {
		select {
		case ch <- payload:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- payload:
			default:
			}
		}
	}
	h.mu.Unlock()
}

func Serve(addr string, store *session.Store) error {
	idleTimeout, idleEnabled, err := ParseIdleTimeout(os.Getenv("INTERPLAN_IDLE_TIMEOUT"))
	if err != nil {
		return err
	}
	token, err := generateServerToken()
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()

	port := listenerPort(ln, addr)
	startedAt := time.Now().UTC()
	metaPath := serverMetadataPath(store)
	if metaPath != "" {
		binary, _ := os.Executable()
		meta := protocol.ServerMetadata{
			PID:       os.Getpid(),
			Port:      port,
			Token:     token,
			StartedAt: startedAt,
			Binary:    binary,
		}
		if err := writeServerMetadata(metaPath, meta); err != nil {
			return err
		}
		defer removeServerMetadata(metaPath, token)
	}

	debugMode := os.Getenv("INTERPLAN_DEBUG") == "1"
	watcher := NewFileWatcher(debugMode)
	defer watcher.Stop()

	hub := newSessionHub()
	srv := &http.Server{Addr: addr}
	var shutdownOnce sync.Once
	triggerShutdown := func() {
		shutdownOnce.Do(func() {
			go func() {
				time.Sleep(100 * time.Millisecond)
				hub.closeShutdown()
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				if err := srv.Shutdown(ctx); err != nil {
					_ = srv.Close()
				}
			}()
		})
	}
	srv.Handler = newHandler(store, watcher, serverConfig{
		port:     port,
		token:    token,
		shutdown: triggerShutdown,
		hub:      hub,
	})

	stopIdle := make(chan struct{})
	defer close(stopIdle)
	if idleEnabled {
		startIdleMonitor(idleTimeout, startedAt, store, hub, stopIdle, triggerShutdown)
	}

	err = srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func Handler(store *session.Store, watcher *FileWatcher) http.Handler {
	return HandlerWithShutdown(store, watcher, nil)
}

func HandlerWithShutdown(store *session.Store, watcher *FileWatcher, shutdown func()) http.Handler {
	return newHandler(store, watcher, serverConfig{
		shutdown: shutdown,
		hub:      newSessionHub(),
	})
}

func newHandler(store *session.Store, watcher *FileWatcher, cfg serverConfig) http.Handler {
	hub := cfg.hub
	if hub == nil {
		hub = newSessionHub()
	}
	var attachments *attachmentStore
	if store != nil {
		attachments = newAttachmentStore(store.Path())
	}
	if watcher != nil && store != nil {
		watcher.SetOnChange(func(path string) {
			changed, err := store.MarkWorking(path)
			if err == nil && changed {
				hub.broadcastState(store, session.Key(path))
			}
		})
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		port := cfg.port
		if port == 0 {
			port = explicitRequestPort(r)
		}
		writeJSON(w, http.StatusOK, protocol.HealthResponse{
			OK:              true,
			Name:            "interplan",
			ProtocolVersion: 3,
			PID:             os.Getpid(),
			Port:            port,
		})
	})
	mux.HandleFunc("/shutdown", csrfGuard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !validServerToken(cfg.token, r.Header.Get(serverTokenHeader)) {
			writeJSON(w, http.StatusForbidden, protocol.ErrorResponse{
				Error:   "forbidden",
				Code:    "INVALID_TOKEN",
				Message: "Missing or invalid X-Interplan-Token header.",
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		shutdownServer(cfg.shutdown)
	}))
	mux.HandleFunc("/session/", func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/session/")
		if key == "" || strings.Contains(key, "/") {
			http.NotFound(w, r)
			return
		}
		sess, err := store.GetByKey(key)
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeChrome(w, sess)
	})
	mux.HandleFunc("/sse/", func(w http.ResponseWriter, r *http.Request) {
		handleSSE(w, r, store, watcher, hub)
	})
	mux.HandleFunc("/artifact/", func(w http.ResponseWriter, r *http.Request) {
		serveArtifact(w, r, store)
	})
	mux.HandleFunc("/api/", csrfGuard(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/sessions" && r.Method == http.MethodGet {
			handleListSessions(w, r, store)
			return
		}
		if r.URL.Path == "/api/sessions" && r.Method == http.MethodPost {
			handleOpen(w, r, store, watcher, hub)
			return
		}
		if r.URL.Path == "/api/poll" && r.Method == http.MethodGet {
			handlePoll(w, r, store, watcher, hub)
			return
		}
		if r.URL.Path == "/api/end" && r.Method == http.MethodPost {
			handleEnd(w, r, store, watcher, hub, cfg.shutdown)
			return
		}
		if r.URL.Path == "/api/agent-reply" && r.Method == http.MethodPost {
			handleAgentReply(w, r, store, hub)
			return
		}
		if key, ok := keyedAction(r.URL.Path, "chat"); ok && r.Method == http.MethodGet {
			handleChat(w, r, store, hub, key)
			return
		}
		if key, filename, ok := attachmentRoute(r.URL.Path); ok {
			if filename == "" && r.Method == http.MethodPost {
				handleUploadAttachment(w, r, store, attachments, key)
				return
			}
			if filename != "" && r.Method == http.MethodGet {
				handleGetAttachment(w, r, store, attachments, key, filename)
				return
			}
		}
		key, ok := promptKey(r.URL.Path)
		if ok && r.Method == http.MethodPost {
			handlePrompts(w, r, store, watcher, hub, attachments, key, cfg.shutdown)
			return
		}
		if key, ok := keyedAction(r.URL.Path, "layout-warnings"); ok && r.Method == http.MethodPost {
			handleLayoutWarnings(w, r, store, hub, key)
			return
		}
		if key, ok := keyedAction(r.URL.Path, "end"); ok && r.Method == http.MethodPost {
			handleKeyEnd(w, r, store, watcher, hub, key, cfg.shutdown)
			return
		}
		http.NotFound(w, r)
	}))
	return mux
}

func handleSSE(w http.ResponseWriter, r *http.Request, store *session.Store, watcher *FileWatcher, hub *sessionHub) {
	key := strings.TrimPrefix(r.URL.Path, "/sse/")
	if key == "" || strings.Contains(key, "/") {
		http.NotFound(w, r)
		return
	}

	sess, err := store.GetByKey(key)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "SSE not supported", http.StatusInternalServerError)
		return
	}

	stateChan := hub.subscribeSSE(key)
	defer hub.unsubscribeSSE(key, stateChan)

	// Send initial connection event and current session state.
	_, _ = w.Write([]byte("event: connected\ndata: {}\n\n"))
	if initialState, err := json.Marshal(buildChatResponse(sess, hub.presence(key, sess.Status == "ended"))); err == nil {
		_, _ = w.Write([]byte("event: state\ndata: "))
		_, _ = w.Write(initialState)
		_, _ = w.Write([]byte("\n\n"))
	}
	flusher.Flush()

	var changeChan <-chan struct{}
	if watcher != nil {
		changeChan = watcher.Watch(sess.File)
		defer watcher.Unwatch(sess.File, changeChan)
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case <-hub.shutdownCh:
			return
		case payload := <-stateChan:
			_, _ = w.Write([]byte("event: state\ndata: "))
			_, _ = w.Write(payload)
			_, _ = w.Write([]byte("\n\n"))
			flusher.Flush()
		case <-changeChan:
			_, _ = w.Write([]byte("event: reload\ndata: {}\n\n"))
			flusher.Flush()
		}
	}
}

func handleListSessions(w http.ResponseWriter, r *http.Request, store *session.Store) {
	state, err := store.Load()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	out := protocol.SessionListResponse{NextStep: "Run `interplan <artifact.html>` to open a review session."}
	for _, s := range state.Sessions {
		out.Sessions = append(out.Sessions, protocol.SessionInfo{File: s.File, URL: s.URL, Status: s.Status})
	}
	writeJSON(w, http.StatusOK, out)
}

func handleOpen(w http.ResponseWriter, r *http.Request, store *session.Store, watcher *FileWatcher, hub *sessionHub) {
	var req protocol.SessionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.File == "" {
		http.Error(w, "file is required", http.StatusBadRequest)
		return
	}
	file, err := session.CanonicalPath(req.File)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	key := session.Key(file)
	publicHost := req.PublicHost
	if publicHost == "" {
		publicHost = requestHost(r)
	}
	sess, err := store.Open(file, session.URLForHost(key, publicHost, requestPort(r)), req.Reopen)
	var ended session.UserEndedError
	if errors.As(err, &ended) {
		writeJSON(w, http.StatusConflict, protocol.SessionResponse{
			Session:  protocol.SessionInfo{File: ended.Session.File, URL: ended.Session.URL, Status: "user-ended"},
			NextStep: "Review was ended by the user. Pass --reopen only if the user asked to continue.",
		})
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	hub.setWorking(key, false)
	if watcher != nil {
		watcher.Track(sess.File)
	}
	hub.broadcastState(store, key)
	writeJSON(w, http.StatusOK, protocol.SessionResponse{
		Session:  protocol.SessionInfo{File: sess.File, URL: sess.URL, Status: "opened"},
		NextStep: "Run `interplan poll " + sess.File + "`.",
	})
}

func handlePoll(w http.ResponseWriter, r *http.Request, store *session.Store, watcher *FileWatcher, hub *sessionHub) {
	rawFile := r.URL.Query().Get("file")
	if rawFile == "" {
		http.Error(w, "file is required", http.StatusBadRequest)
		return
	}
	file, err := session.CanonicalPath(rawFile)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	key := session.Key(file)
	sess, err := store.GetByKey(key)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if watcher != nil && sess.Status != "ended" {
		watcher.Track(file)
	}

	takeover := parseBoolQuery(r.URL.Query().Get("takeover"))
	listener, replacedWaiting, err := hub.acquirePoll(key, takeover)
	if errors.Is(err, errListenerActive) {
		writeJSON(w, http.StatusConflict, protocol.ErrorResponse{
			Error:   "listener_active",
			Code:    "LISTENER_ACTIVE",
			Message: "Another poll listener is already active. Pass --takeover to replace it.",
		})
		return
	}

	completed := false
	finishWaiting := func() {
		if completed {
			return
		}
		completed = true
		if hub.releasePoll(key, listener) || replacedWaiting {
			hub.broadcastState(store, key)
		}
	}
	defer finishWaiting()

	timeout := parseTimeout(r.URL.Query().Get("timeoutMs"))
	deadline := time.Now().Add(timeout)

	for {
		select {
		case <-listener.replaced:
			completed = true
			writeJSON(w, http.StatusConflict, protocol.ErrorResponse{
				Error:   "listener_replaced",
				Code:    "LISTENER_REPLACED",
				Message: "Poll listener was replaced by another caller.",
			})
			return
		default:
		}

		out, err := store.Poll(file)
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if out.Session.Status != "waiting" {
			deliveredPrompts := len(out.Prompts) > 0
			completed = true
			wasWaiting := hub.completePoll(key, listener, deliveredPrompts, out.Session.SessionEnded)
			if deliveredPrompts || out.Session.SessionEnded || wasWaiting || replacedWaiting {
				hub.broadcastState(store, key)
			}
			writeJSON(w, http.StatusOK, out)
			return
		}
		if timeout == 0 || !time.Now().Before(deadline) {
			finishWaiting()
			writeJSON(w, http.StatusOK, out)
			return
		}

		if hub.markPollWaiting(key, listener) {
			hub.broadcastState(store, key)
		}

		remaining := time.Until(deadline)
		if remaining <= 0 {
			finishWaiting()
			writeJSON(w, http.StatusOK, out)
			return
		}
		timer := time.NewTimer(remaining)
		select {
		case <-listener.replaced:
			timer.Stop()
			completed = true
			writeJSON(w, http.StatusConflict, protocol.ErrorResponse{
				Error:   "listener_replaced",
				Code:    "LISTENER_REPLACED",
				Message: "Poll listener was replaced by another caller.",
			})
			return
		case <-r.Context().Done():
			timer.Stop()
			return
		case <-hub.shutdownCh:
			timer.Stop()
			return
		case <-timer.C:
			finishWaiting()
			writeJSON(w, http.StatusOK, out)
			return
		case <-listener.wake:
			timer.Stop()
		}
	}
}

func handleChat(w http.ResponseWriter, r *http.Request, store *session.Store, hub *sessionHub, key string) {
	sess, err := store.GetByKey(key)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, buildChatResponse(sess, hub.presence(key, sess.Status == "ended")))
}

func buildChatResponse(sess *session.Session, presence string) protocol.ChatResponse {
	entries := make([]protocol.ChatEntry, 0, len(sess.Chat))
	for _, msg := range sess.Chat {
		entries = append(entries, protocol.ChatEntry{
			ID:          msg.ID,
			Role:        msg.Role,
			Tag:         msg.Tag,
			Message:     msg.Message,
			Text:        msg.Text,
			Selector:    msg.Selector,
			Target:      msg.Target,
			Attachments: msg.Attachments,
			CreatedAt:   msg.At,
			SeenAt:      msg.SeenAt,
			WorkingAt:   msg.WorkingAt,
			DoneAt:      msg.DoneAt,
		})
	}
	return protocol.ChatResponse{
		Chat:         entries,
		Presence:     presence,
		SessionEnded: sess.Status == "ended",
		EndedBy:      sess.EndedBy,
	}
}

func handleEnd(w http.ResponseWriter, r *http.Request, store *session.Store, watcher *FileWatcher, hub *sessionHub, shutdown func()) {
	var req struct {
		File    string `json:"file"`
		EndedBy string `json:"ended_by"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.File == "" {
		http.Error(w, "file is required", http.StatusBadRequest)
		return
	}
	file, err := session.CanonicalPath(req.File)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	endedBy := req.EndedBy
	if endedBy == "" {
		endedBy = "agent"
	}
	sess, err := store.End(file, endedBy)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	key := session.Key(file)
	hub.setWorking(key, false)
	if watcher != nil {
		watcher.Untrack(sess.File)
	}
	hub.notifyPoll(key)
	hub.broadcastState(store, key)
	writeJSON(w, http.StatusOK, protocol.SessionResponse{
		Session:  protocol.SessionInfo{File: sess.File, URL: sess.URL, Status: sess.Status},
		NextStep: "Session ended by " + endedBy + ".",
	})
	maybeShutdown(store, shutdown)
}

func handleAgentReply(w http.ResponseWriter, r *http.Request, store *session.Store, hub *sessionHub) {
	var req struct {
		File    string `json:"file"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.File == "" {
		http.Error(w, "file is required", http.StatusBadRequest)
		return
	}
	file, err := session.CanonicalPath(req.File)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := store.AppendAgentReply(file, req.Message); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	key := session.Key(file)
	hub.setWorking(key, false)
	hub.broadcastState(store, key)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func handlePrompts(w http.ResponseWriter, r *http.Request, store *session.Store, watcher *FileWatcher, hub *sessionHub, attachments *attachmentStore, key string, shutdown func()) {
	var post session.PromptPost
	if err := json.NewDecoder(r.Body).Decode(&post); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if attachments != nil {
		if err := attachments.canonicalizePrompts(key, post.Prompts); err != nil {
			writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{
				Error:   "invalid_attachment",
				Code:    "INVALID_ATTACHMENT",
				Message: err.Error(),
			})
			return
		}
	}
	sess, err := store.AddPrompts(key, post)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	var endedErr session.SessionEndedError
	if errors.As(err, &endedErr) {
		writeJSON(w, http.StatusConflict, protocol.ErrorResponse{
			Error:   "session_ended",
			Code:    "SESSION_ENDED",
			Message: "Session has already ended.",
		})
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if sess.Status == "ended" {
		hub.setWorking(key, false)
		if watcher != nil {
			watcher.Untrack(sess.File)
		}
	}
	hub.notifyPoll(key)
	hub.broadcastState(store, key)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"pending_prompts": sess.PendingPrompts,
		"session_ended":   sess.Status == "ended",
	})
	if sess.Status == "ended" {
		maybeShutdown(store, shutdown)
	}
}

func handleLayoutWarnings(w http.ResponseWriter, r *http.Request, store *session.Store, hub *sessionHub, key string) {
	var post session.LayoutWarningPost
	if err := json.NewDecoder(r.Body).Decode(&post); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if _, err := store.AddLayoutWarnings(key, post); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	hub.notifyPoll(key)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func handleKeyEnd(w http.ResponseWriter, r *http.Request, store *session.Store, watcher *FileWatcher, hub *sessionHub, key string, shutdown func()) {
	sess, err := store.GetByKey(key)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if _, err := store.End(sess.File, "user"); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	hub.setWorking(key, false)
	if watcher != nil {
		watcher.Untrack(sess.File)
	}
	hub.notifyPoll(key)
	hub.broadcastState(store, key)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	maybeShutdown(store, shutdown)
}

func shutdownServer(shutdown func()) {
	if shutdown != nil {
		shutdown()
	}
}

func promptKey(path string) (string, bool) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) != 3 || parts[0] != "api" || parts[2] != "prompts" || parts[1] == "" {
		return "", false
	}
	return parts[1], true
}

func keyedAction(path, action string) (string, bool) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) != 3 || parts[0] != "api" || parts[2] != action || parts[1] == "" {
		return "", false
	}
	return parts[1], true
}

func serveArtifact(w http.ResponseWriter, r *http.Request, store *session.Store) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/artifact/"), "/")
	if len(parts) < 2 {
		http.NotFound(w, r)
		return
	}
	key := parts[0]
	sess, err := store.GetByKey(key)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	root := filepath.Dir(sess.File)
	target := sess.File
	if len(parts) > 1 && parts[1] == "assets" {
		rel := filepath.Clean(strings.Join(parts[2:], string(filepath.Separator)))
		target, err = filepath.Abs(filepath.Join(root, rel))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if target != rootAbs && !strings.HasPrefix(target, rootAbs+string(filepath.Separator)) {
			http.Error(w, "asset path escapes artifact directory", http.StatusForbidden)
			return
		}
		http.ServeFile(w, r, target)
		return
	}
	if parts[1] != "index.html" {
		http.NotFound(w, r)
		return
	}
	data, err := os.ReadFile(target)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(injectSDK(data, key))
}

func parseTimeout(raw string) time.Duration {
	if raw == "" {
		return 24 * time.Hour
	}
	ms, err := strconv.Atoi(raw)
	if err != nil || ms <= 0 {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

func parseBoolQuery(raw string) bool {
	return strings.EqualFold(raw, "true") || raw == "1"
}

func requestPort(r *http.Request) int {
	if p := explicitRequestPort(r); p > 0 {
		return p
	}
	return 37917
}

func explicitRequestPort(r *http.Request) int {
	_, port, ok := strings.Cut(r.Host, ":")
	if !ok {
		return 0
	}
	p, err := strconv.Atoi(port)
	if err != nil || p <= 0 {
		return 0
	}
	return p
}

func requestHost(r *http.Request) string {
	host, _, ok := strings.Cut(r.Host, ":")
	if !ok {
		return r.Host
	}
	if host == "" {
		return "127.0.0.1"
	}
	return host
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

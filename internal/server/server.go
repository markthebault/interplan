package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/markthebault/interplan/internal/protocol"
	"github.com/markthebault/interplan/internal/session"
)

func Serve(addr string, store *session.Store) error {
	debugMode := os.Getenv("INTERPLAN_DEBUG") == "1"
	watcher := NewFileWatcher(debugMode)
	defer watcher.Stop()
	srv := &http.Server{Addr: addr}
	srv.Handler = HandlerWithShutdown(store, watcher, func() {
		go func() {
			time.Sleep(100 * time.Millisecond)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = srv.Shutdown(ctx)
		}()
	})
	err := srv.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func Handler(store *session.Store, watcher *FileWatcher) http.Handler {
	return HandlerWithShutdown(store, watcher, nil)
}

func HandlerWithShutdown(store *session.Store, watcher *FileWatcher, shutdown func()) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"name":"interplan","protocol_version":2}`))
	})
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
		handleSSE(w, r, store, watcher)
	})
	mux.HandleFunc("/artifact/", func(w http.ResponseWriter, r *http.Request) {
		serveArtifact(w, r, store)
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/sessions" && r.Method == http.MethodGet {
			handleListSessions(w, r, store)
			return
		}
		if r.URL.Path == "/api/sessions" && r.Method == http.MethodPost {
			handleOpen(w, r, store)
			return
		}
		if r.URL.Path == "/api/poll" && r.Method == http.MethodGet {
			handlePoll(w, r, store)
			return
		}
		if r.URL.Path == "/api/end" && r.Method == http.MethodPost {
			handleEnd(w, r, store, shutdown)
			return
		}
		if r.URL.Path == "/api/agent-reply" && r.Method == http.MethodPost {
			handleAgentReply(w, r, store)
			return
		}
		key, ok := promptKey(r.URL.Path)
		if ok && r.Method == http.MethodPost {
			handlePrompts(w, r, store, key, shutdown)
			return
		}
		if key, ok := keyedAction(r.URL.Path, "layout-warnings"); ok && r.Method == http.MethodPost {
			handleLayoutWarnings(w, r, store, key)
			return
		}
		if key, ok := keyedAction(r.URL.Path, "end"); ok && r.Method == http.MethodPost {
			handleKeyEnd(w, r, store, key, shutdown)
			return
		}
		http.NotFound(w, r)
	})
	return mux
}

func handleSSE(w http.ResponseWriter, r *http.Request, store *session.Store, watcher *FileWatcher) {
	key := strings.TrimPrefix(r.URL.Path, "/sse/")
	if key == "" || strings.Contains(key, "/") {
		http.NotFound(w, r)
		return
	}

	sess, err := store.GetByKey(key)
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

	// Send initial connection event
	_, _ = w.Write([]byte("event: connected\ndata: {}\n\n"))
	flusher.Flush()

	// Watch for file changes
	changeChan := watcher.Watch(sess.File)
	defer watcher.Unwatch(sess.File, changeChan)

	// Send reload events when file changes
	for {
		select {
		case <-r.Context().Done():
			return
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

func handleOpen(w http.ResponseWriter, r *http.Request, store *session.Store) {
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
	writeJSON(w, http.StatusOK, protocol.SessionResponse{
		Session:  protocol.SessionInfo{File: sess.File, URL: sess.URL, Status: "opened"},
		NextStep: "Run `interplan poll " + sess.File + "`.",
	})
}

func handlePoll(w http.ResponseWriter, r *http.Request, store *session.Store) {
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
	timeout := parseTimeout(r.URL.Query().Get("timeoutMs"))
	deadline := time.Now().Add(timeout)
	for {
		out, err := store.Poll(file)
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if out.Session.Status != "waiting" || timeout == 0 || time.Now().After(deadline) {
			writeJSON(w, http.StatusOK, out)
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func handleEnd(w http.ResponseWriter, r *http.Request, store *session.Store, shutdown func()) {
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
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, protocol.SessionResponse{
		Session:  protocol.SessionInfo{File: sess.File, URL: sess.URL, Status: sess.Status},
		NextStep: "Session ended by " + endedBy + ".",
	})
	shutdownServer(shutdown)
}

func handleAgentReply(w http.ResponseWriter, r *http.Request, store *session.Store) {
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
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func handlePrompts(w http.ResponseWriter, r *http.Request, store *session.Store, key string, shutdown func()) {
	var post session.PromptPost
	if err := json.NewDecoder(r.Body).Decode(&post); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	sess, err := store.AddPrompts(key, post)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"pending_prompts": sess.PendingPrompts,
		"session_ended":   sess.Status == "ended",
	})
	if sess.Status == "ended" {
		shutdownServer(shutdown)
	}
}

func handleLayoutWarnings(w http.ResponseWriter, r *http.Request, store *session.Store, key string) {
	var post session.LayoutWarningPost
	if err := json.NewDecoder(r.Body).Decode(&post); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if _, err := store.AddLayoutWarnings(key, post); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func handleKeyEnd(w http.ResponseWriter, r *http.Request, store *session.Store, key string, shutdown func()) {
	sess, err := store.GetByKey(key)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if _, err := store.End(sess.File, "user"); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	shutdownServer(shutdown)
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

func requestPort(r *http.Request) int {
	_, port, ok := strings.Cut(r.Host, ":")
	if !ok {
		return 37917
	}
	p, err := strconv.Atoi(port)
	if err != nil {
		return 37917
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

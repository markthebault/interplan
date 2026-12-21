package server

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/markthebault/interplan/internal/protocol"
	"github.com/markthebault/interplan/internal/session"
)

const sseKeepaliveInterval = 25 * time.Second

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	port := s.port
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
}

func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if !validServerToken(s.token, r.Header.Get(serverTokenHeader)) {
		writeAPIError(w, http.StatusForbidden, "forbidden", "INVALID_TOKEN", "Missing or invalid X-Interplan-Token header.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	shutdownServer(s.shutdown)
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
	key := r.PathValue("key")
	if key == "" {
		http.NotFound(w, r)
		return
	}
	sess, ok := s.loadAuthorizedSession(w, r, key)
	if !ok {
		return
	}
	writeChrome(w, sess)
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if key == "" {
		http.NotFound(w, r)
		return
	}

	// Subscribe before reading initial state so updates in flight are not missed.
	stateChan := s.hub.subscribeSSE(key)
	defer s.hub.unsubscribeSSE(key, stateChan)

	sess, ok := s.loadAuthorizedSession(w, r, key)
	if !ok {
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "sse_unsupported", "SSE_UNSUPPORTED", "SSE not supported.")
		return
	}

	var changeChan <-chan struct{}
	if s.watcher != nil {
		changeChan = s.watcher.Watch(sess.File)
		defer s.watcher.Unwatch(sess.File, changeChan)
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	if err := writeSSEEvent(w, flusher, "connected", []byte("{}")); err != nil {
		return
	}
	if initialState, err := json.Marshal(buildChatResponse(sess, s.hub.presence(key, sess.Status == "ended"))); err == nil {
		if err := writeSSEEvent(w, flusher, "state", initialState); err != nil {
			return
		}
	}

	keepalive := time.NewTicker(sseKeepaliveInterval)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.hub.shutdownCh:
			return
		case payload := <-stateChan:
			if err := writeSSEEvent(w, flusher, "state", payload); err != nil {
				return
			}
		case <-changeChan:
			if err := writeSSEEvent(w, flusher, "reload", []byte("{}")); err != nil {
				return
			}
		case <-keepalive.C:
			if _, err := w.Write([]byte(": keepalive\n\n")); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeSSEEvent(w http.ResponseWriter, flusher http.Flusher, event string, data []byte) error {
	if _, err := w.Write([]byte("event: " + event + "\ndata: ")); err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if _, err := w.Write([]byte("\n\n")); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	state, err := s.store.Load()
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "INTERNAL_ERROR", err.Error())
		return
	}
	out := protocol.SessionListResponse{NextStep: "Run `interplan <artifact.html>` to open a review session."}
	for _, sess := range state.Sessions {
		out.Sessions = append(out.Sessions, protocol.SessionInfo{File: sess.File, URL: sess.URL, Status: sess.Status})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleOpen(w http.ResponseWriter, r *http.Request) {
	var req protocol.SessionRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if req.File == "" {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "FILE_REQUIRED", "file is required")
		return
	}
	if !validatePublicHost(req.PublicHost) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "INVALID_PUBLIC_HOST", "public_host must be a valid IP address or RFC-1123 hostname")
		return
	}
	file, err := session.CanonicalPath(req.File)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "INVALID_FILE", err.Error())
		return
	}
	if _, err := validateArtifactFile(file); err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "INVALID_ARTIFACT", err.Error())
		return
	}
	key := session.Key(file)
	publicHost := req.PublicHost
	if publicHost == "" {
		publicHost = requestHost(r)
	}
	baseURL := session.URLForHost(key, publicHost, requestPort(r))
	sess, err := s.store.Open(file, baseURL, req.Reopen)
	var ended session.UserEndedError
	if errors.As(err, &ended) {
		writeJSON(w, http.StatusConflict, protocol.SessionResponse{
			Session:  protocol.SessionInfo{File: ended.Session.File, URL: ended.Session.URL, Status: "user-ended"},
			NextStep: "Review was ended by the user. Pass --reopen only if the user asked to continue.",
		})
		return
	}
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "INTERNAL_ERROR", err.Error())
		return
	}
	if s.token != "" && sess.BrowserToken != "" {
		tokenizedURL := baseURL + "?t=" + sess.BrowserToken
		if err := s.store.UpdateURL(key, tokenizedURL); err != nil {
			writeAPIError(w, http.StatusInternalServerError, "internal_error", "INTERNAL_ERROR", err.Error())
			return
		}
		sess.URL = tokenizedURL
	}
	s.hub.setWorking(key, false)
	if s.watcher != nil {
		s.watcher.Track(sess.File)
	}
	s.hub.broadcastState(s.store, key)
	writeJSON(w, http.StatusOK, protocol.SessionResponse{
		Session:  protocol.SessionInfo{File: sess.File, URL: sess.URL, Status: "opened"},
		NextStep: "Run `interplan poll " + sess.File + "`.",
	})
}

func (s *Server) handlePoll(w http.ResponseWriter, r *http.Request) {
	rawFile := r.URL.Query().Get("file")
	rawTimeout := r.URL.Query().Get("timeoutMs")
	takeover := parseBoolQuery(r.URL.Query().Get("takeover"))

	if r.Method == http.MethodPost && r.ContentLength != 0 && r.Body != nil && r.Body != http.NoBody {
		var req struct {
			File       string `json:"file"`
			TimeoutMs  *int   `json:"timeout_ms"`
			TimeoutAlt *int   `json:"timeoutMs"`
			Takeover   *bool  `json:"takeover"`
		}
		if !decodeJSONBody(w, r, &req) {
			return
		}
		if req.File != "" {
			rawFile = req.File
		}
		if req.TimeoutMs != nil {
			rawTimeout = strconv.Itoa(*req.TimeoutMs)
		} else if req.TimeoutAlt != nil {
			rawTimeout = strconv.Itoa(*req.TimeoutAlt)
		}
		if req.Takeover != nil {
			takeover = *req.Takeover
		}
	}

	if rawFile == "" {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "FILE_REQUIRED", "file is required")
		return
	}
	file, err := session.CanonicalPath(rawFile)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "INVALID_FILE", err.Error())
		return
	}
	key := session.Key(file)
	sess, err := s.store.GetByKey(key)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "INTERNAL_ERROR", err.Error())
		return
	}
	if s.watcher != nil && sess.Status != "ended" {
		s.watcher.Track(file)
	}

	listener, replacedWaiting, err := s.hub.acquirePoll(key, takeover)
	if errors.Is(err, errListenerActive) {
		writeAPIError(w, http.StatusConflict, "listener_active", "LISTENER_ACTIVE", "Another poll listener is already active. Pass --takeover to replace it.")
		return
	}

	completed := false
	finishWaiting := func() {
		if completed {
			return
		}
		completed = true
		if s.hub.releasePoll(key, listener) || replacedWaiting {
			s.hub.broadcastState(s.store, key)
		}
	}
	defer finishWaiting()

	timeout := parseTimeout(rawTimeout)
	deadline := time.Now().Add(timeout)

	for {
		select {
		case <-listener.replaced:
			completed = true
			writeAPIError(w, http.StatusConflict, "listener_replaced", "LISTENER_REPLACED", "Poll listener was replaced by another caller.")
			return
		case <-s.hub.shutdownCh:
			finishWaiting()
			writeAPIError(w, http.StatusServiceUnavailable, "server_shutting_down", "SERVER_SHUTTING_DOWN", "Server is shutting down.")
			return
		default:
		}

		out, owned, wasWaiting, err := s.hub.pollIfOwned(key, listener, s.store, file)
		if !owned {
			completed = true
			writeAPIError(w, http.StatusConflict, "listener_replaced", "LISTENER_REPLACED", "Poll listener was replaced by another caller.")
			return
		}
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, "internal_error", "INTERNAL_ERROR", err.Error())
			return
		}
		if out.Session.Status != "waiting" {
			deliveredPrompts := len(out.Prompts) > 0
			completed = true
			if deliveredPrompts || out.Session.SessionEnded || wasWaiting || replacedWaiting {
				s.hub.broadcastState(s.store, key)
			}
			writeJSON(w, http.StatusOK, out)
			if out.Session.SessionEnded {
				maybeShutdown(s.store, s.hub, s.shutdown)
			}
			return
		}
		if timeout == 0 || !time.Now().Before(deadline) {
			finishWaiting()
			writeJSON(w, http.StatusOK, out)
			return
		}

		if s.hub.markPollWaiting(key, listener) {
			s.hub.broadcastState(s.store, key)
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
			writeAPIError(w, http.StatusConflict, "listener_replaced", "LISTENER_REPLACED", "Poll listener was replaced by another caller.")
			return
		case <-r.Context().Done():
			timer.Stop()
			return
		case <-s.hub.shutdownCh:
			timer.Stop()
			finishWaiting()
			writeAPIError(w, http.StatusServiceUnavailable, "server_shutting_down", "SERVER_SHUTTING_DOWN", "Server is shutting down.")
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

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	sess, ok := s.loadAuthorizedSession(w, r, key)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, buildChatResponse(sess, s.hub.presence(key, sess.Status == "ended")))
}

func (s *Server) handleEnd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		File    string `json:"file"`
		EndedBy string `json:"ended_by"`
	}
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if req.File == "" {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "FILE_REQUIRED", "file is required")
		return
	}
	file, err := session.CanonicalPath(req.File)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "INVALID_FILE", err.Error())
		return
	}
	endedBy := req.EndedBy
	if endedBy == "" {
		endedBy = "agent"
	}
	sess, err := s.store.End(file, endedBy)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "INTERNAL_ERROR", err.Error())
		return
	}
	key := session.Key(file)
	s.hub.setWorking(key, false)
	if s.watcher != nil {
		s.watcher.Untrack(sess.File)
	}
	s.hub.notifyPoll(key)
	s.hub.broadcastState(s.store, key)
	writeJSON(w, http.StatusOK, protocol.SessionResponse{
		Session:  protocol.SessionInfo{File: sess.File, URL: sess.URL, Status: sess.Status},
		NextStep: "Session ended by " + endedBy + ".",
	})
	maybeShutdown(s.store, s.hub, s.shutdown)
}

func (s *Server) handleAgentReply(w http.ResponseWriter, r *http.Request) {
	var req struct {
		File    string `json:"file"`
		Message string `json:"message"`
	}
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if req.File == "" {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "FILE_REQUIRED", "file is required")
		return
	}
	file, err := session.CanonicalPath(req.File)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "INVALID_FILE", err.Error())
		return
	}
	if err := s.store.AppendAgentReply(file, req.Message); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "INTERNAL_ERROR", err.Error())
		return
	}
	key := session.Key(file)
	s.hub.setWorking(key, false)
	s.hub.broadcastState(s.store, key)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePrompts(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if _, ok := s.loadAuthorizedSession(w, r, key); !ok {
		return
	}
	var post session.PromptPost
	if !decodeJSONBody(w, r, &post) {
		return
	}
	if s.attachments != nil {
		if err := s.attachments.canonicalizePrompts(key, post.Prompts); err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_attachment", "INVALID_ATTACHMENT", err.Error())
			return
		}
	}
	sess, err := s.store.AddPrompts(key, post)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	var endedErr session.SessionEndedError
	if errors.As(err, &endedErr) {
		writeAPIError(w, http.StatusConflict, "session_ended", "SESSION_ENDED", "Session has already ended.")
		return
	}
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "INTERNAL_ERROR", err.Error())
		return
	}
	if sess.Status == "ended" {
		s.hub.setWorking(key, false)
		if s.watcher != nil {
			s.watcher.Untrack(sess.File)
		}
	}
	s.hub.notifyPoll(key)
	s.hub.broadcastState(s.store, key)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"pending_prompts": sess.PendingPrompts,
		"session_ended":   sess.Status == "ended",
	})
	if sess.Status == "ended" {
		maybeShutdown(s.store, s.hub, s.shutdown)
	}
}

func (s *Server) handleLayoutWarnings(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if _, ok := s.loadAuthorizedSession(w, r, key); !ok {
		return
	}
	var post session.LayoutWarningPost
	if !decodeJSONBody(w, r, &post) {
		return
	}
	if _, err := s.store.AddLayoutWarnings(key, post); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		var endedErr session.SessionEndedError
		if errors.As(err, &endedErr) {
			writeAPIError(w, http.StatusConflict, "session_ended", "SESSION_ENDED", "Session has already ended.")
			return
		}
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "INTERNAL_ERROR", err.Error())
		return
	}
	s.hub.notifyPoll(key)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleKeyEnd(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	sess, ok := s.loadAuthorizedSession(w, r, key)
	if !ok {
		return
	}
	if _, err := s.store.End(sess.File, "user"); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "INTERNAL_ERROR", err.Error())
		return
	}
	s.hub.setWorking(key, false)
	if s.watcher != nil {
		s.watcher.Untrack(sess.File)
	}
	s.hub.notifyPoll(key)
	s.hub.broadcastState(s.store, key)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	maybeShutdown(s.store, s.hub, s.shutdown)
}

func (s *Server) loadAuthorizedSession(w http.ResponseWriter, r *http.Request, key string) (*session.Session, bool) {
	sess, err := s.store.GetByKey(key)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return nil, false
	}
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "INTERNAL_ERROR", err.Error())
		return nil, false
	}
	if s.token != "" {
		if !validServerToken(sess.BrowserToken, providedBrowserToken(r)) {
			writeAPIError(w, http.StatusForbidden, "forbidden", "INVALID_SESSION_TOKEN", "Missing or invalid session capability token.")
			return nil, false
		}
	}
	return sess, true
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeAPIError(w, http.StatusRequestEntityTooLarge, "body_too_large", "BODY_TOO_LARGE", "Request body exceeds 1 MiB limit.")
			return false
		}
		if errors.Is(err, io.EOF) {
			writeAPIError(w, http.StatusBadRequest, "bad_request", "EMPTY_BODY", "Request body is required.")
			return false
		}
		writeAPIError(w, http.StatusBadRequest, "bad_request", "INVALID_JSON", err.Error())
		return false
	}
	return true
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
	return protocol.DefaultPort
}

func explicitRequestPort(r *http.Request) int {
	_, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		return 0
	}
	p, err := strconv.Atoi(port)
	if err != nil || p <= 0 {
		return 0
	}
	return p
}

func requestHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.Host)
	if err == nil {
		if host == "" {
			return "127.0.0.1"
		}
		return host
	}
	h := strings.TrimSpace(r.Host)
	if h == "" {
		return "127.0.0.1"
	}
	if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		return h[1 : len(h)-1]
	}
	return h
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeAPIError(w http.ResponseWriter, status int, errKind, code, message string) {
	writeJSON(w, status, protocol.ErrorResponse{
		Error:   errKind,
		Code:    code,
		Message: message,
	})
}

func shutdownServer(shutdown func()) {
	if shutdown != nil {
		shutdown()
	}
}

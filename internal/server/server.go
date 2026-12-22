package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/markthebault/interplan/internal/protocol"
	"github.com/markthebault/interplan/internal/session"
)

type serverConfig struct {
	port            int
	token           string
	bindAddr        string
	allowedHostsEnv string
	enforceHost     bool
	shutdown        func()
	hub             *sessionHub
}

type Server struct {
	store         *session.Store
	watcher       *FileWatcher
	hub           *sessionHub
	attachments   *attachmentStore
	port          int
	token         string
	shutdown      func()
	hostAllowlist *hostAllowlist
	enforceHost   bool
	handler       http.Handler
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
	metaPath := serverMetadataPath(store, port)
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
	srv := &http.Server{
		Addr:              addr,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	var shutdownOnce sync.Once
	shutdownDone := make(chan struct{})
	var shutdownTriggered atomic.Bool
	triggerShutdown := func() {
		shutdownOnce.Do(func() {
			shutdownTriggered.Store(true)
			go func() {
				defer close(shutdownDone)
				time.Sleep(100 * time.Millisecond)
				hub.closeShutdown()
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := srv.Shutdown(ctx); err != nil {
					_ = srv.Close()
				}
			}()
		})
	}

	srv.Handler = newHandler(store, watcher, serverConfig{
		port:            port,
		token:           token,
		bindAddr:        addr,
		allowedHostsEnv: os.Getenv("INTERPLAN_ALLOWED_HOSTS"),
		enforceHost:     true,
		shutdown:        triggerShutdown,
		hub:             hub,
	})

	sigCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	stopSignalWatch := make(chan struct{})
	defer close(stopSignalWatch)
	go func() {
		select {
		case <-sigCtx.Done():
			triggerShutdown()
		case <-stopSignalWatch:
		}
	}()

	stopIdle := make(chan struct{})
	defer close(stopIdle)
	if idleEnabled {
		startIdleMonitor(idleTimeout, startedAt, store, hub, stopIdle, triggerShutdown)
	}

	err = srv.Serve(ln)
	if shutdownTriggered.Load() {
		<-shutdownDone
	}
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
	return newServer(store, watcher, cfg).handler
}

func newServer(store *session.Store, watcher *FileWatcher, cfg serverConfig) *Server {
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

	s := &Server{
		store:       store,
		watcher:     watcher,
		hub:         hub,
		attachments: attachments,
		port:        cfg.port,
		token:       cfg.token,
		shutdown:    cfg.shutdown,
		enforceHost: cfg.enforceHost,
	}
	if cfg.enforceHost {
		s.hostAllowlist = newHostAllowlist(cfg.bindAddr, cfg.allowedHostsEnv)
	}
	s.handler = s.buildHandler()
	return s
}

func (s *Server) buildHandler() http.Handler {
	mux := http.NewServeMux()

	// Health & lifecycle
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("POST /shutdown", csrfGuard(s.requireJSONContentType(s.handleShutdown)))

	// Browser review chrome, SSE stream, and artifact serving
	mux.HandleFunc("GET /session/{key}", s.handleSession)
	mux.HandleFunc("GET /sse/{key}", s.handleSSE)
	mux.HandleFunc("GET /artifact/{path...}", s.handleArtifact)

	// CLI control API
	mux.HandleFunc("GET /api/sessions", s.requireCLIToken(s.handleListSessions))
	mux.HandleFunc("POST /api/sessions", csrfGuard(s.requireCLIToken(s.requireJSONContentType(s.handleOpen))))
	mux.HandleFunc("GET /api/poll", s.requireCLIToken(s.handlePoll))
	mux.HandleFunc("POST /api/poll", csrfGuard(s.requireCLIToken(s.requireJSONContentType(s.handlePoll))))
	mux.HandleFunc("POST /api/end", csrfGuard(s.requireCLIToken(s.requireJSONContentType(s.handleEnd))))
	mux.HandleFunc("POST /api/agent-reply", csrfGuard(s.requireCLIToken(s.requireJSONContentType(s.handleAgentReply))))

	// Browser session API
	mux.HandleFunc("GET /api/{key}/chat", s.handleChat)
	mux.HandleFunc("POST /api/{key}/prompts", csrfGuard(s.requireJSONContentType(s.handlePrompts)))
	mux.HandleFunc("POST /api/{key}/layout-warnings", csrfGuard(s.requireJSONContentType(s.handleLayoutWarnings)))
	mux.HandleFunc("POST /api/{key}/end", csrfGuard(s.requireJSONContentType(s.handleKeyEnd)))
	mux.HandleFunc("POST /api/{key}/attachments", csrfGuard(s.handleUploadAttachment))
	mux.HandleFunc("GET /api/{key}/attachments/{filename}", s.handleGetAttachment)

	var h http.Handler = rejectArtifactTraversal(mux)
	if s.enforceHost {
		h = hostGuard(s.hostAllowlist, h)
	}
	h = securityHeaders(h)
	return h
}

func rejectArtifactTraversal(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/artifact/") {
			raw := strings.ToLower(r.URL.EscapedPath())
			if strings.Contains(r.URL.Path, "..") || strings.Contains(raw, "%2e%2e") {
				w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
				writeAPIError(w, http.StatusForbidden, "forbidden", "INVALID_PATH", "Asset path escapes artifact directory.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

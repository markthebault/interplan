package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/markthebault/interplan/internal/platform"
	"github.com/markthebault/interplan/internal/protocol"
	"github.com/markthebault/interplan/internal/session"
)

const (
	defaultIdleTimeout = 30 * time.Minute
	serverTokenHeader  = "X-Interplan-Token"
)

func ParseIdleTimeout(raw string) (time.Duration, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return defaultIdleTimeout, true, nil
	}
	if trimmed == "0" || strings.EqualFold(trimmed, "off") {
		return 0, false, nil
	}
	d, err := time.ParseDuration(trimmed)
	if err != nil {
		return 0, false, fmt.Errorf("invalid INTERPLAN_IDLE_TIMEOUT %q: %w", raw, err)
	}
	if d < 0 {
		return 0, false, fmt.Errorf("invalid INTERPLAN_IDLE_TIMEOUT %q: must be non-negative", raw)
	}
	if d == 0 {
		return 0, false, nil
	}
	return d, true, nil
}

func generateServerToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

func validServerToken(expected, actual string) bool {
	if expected == "" || actual == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) == 1
}

func serverMetadataPath(store *session.Store, port int) string {
	if store == nil || store.Path() == "" {
		return ""
	}
	return platform.ServerMetaPath(store.Path(), port)
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func writeServerMetadata(path string, meta protocol.ServerMetadata) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return atomicWriteFile(path, data, 0o600)
}

func removeServerMetadata(path, token string) {
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var meta protocol.ServerMetadata
	if err := json.Unmarshal(data, &meta); err == nil && meta.Token != "" && token != "" && meta.Token != token {
		return
	}
	_ = os.Remove(path)
}

func listenerPort(ln net.Listener, fallbackAddr string) int {
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok && tcpAddr.Port > 0 {
		return tcpAddr.Port
	}
	_, portStr, err := net.SplitHostPort(fallbackAddr)
	if err != nil {
		return 0
	}
	p, err := strconv.Atoi(portStr)
	if err != nil || p < 0 {
		return 0
	}
	return p
}

func idleCheckInterval(timeout time.Duration) time.Duration {
	interval := timeout / 2
	if interval > 5*time.Second {
		return 5 * time.Second
	}
	if interval < 20*time.Millisecond {
		return 20 * time.Millisecond
	}
	return interval
}

func startIdleMonitor(timeout time.Duration, startedAt time.Time, store *session.Store, hub *sessionHub, stop <-chan struct{}, shutdown func()) {
	ticker := time.NewTicker(idleCheckInterval(timeout))
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-ticker.C:
				if isServerIdle(now.UTC(), timeout, startedAt, store, hub) {
					shutdownServer(shutdown)
					return
				}
			}
		}
	}()
}

func isServerIdle(now time.Time, timeout time.Duration, startedAt time.Time, store *session.Store, hub *sessionHub) bool {
	if hub.activeSSECount() > 0 || hub.activePollCount() > 0 {
		return false
	}
	if now.Sub(startedAt) < timeout {
		return false
	}
	if store == nil {
		return true
	}
	state, err := store.Load()
	if err != nil {
		return false
	}
	for _, sess := range state.Sessions {
		if sess != nil && !sess.UpdatedAt.IsZero() && now.Sub(sess.UpdatedAt) < timeout {
			return false
		}
	}
	return true
}

func maybeShutdown(store *session.Store, hub *sessionHub, shutdown func()) {
	if shutdown == nil {
		return
	}
	if hub != nil && hub.activePollCount() > 0 {
		return
	}
	if store == nil {
		shutdown()
		return
	}
	hasOpen, err := store.HasOpenSessions()
	if err != nil || hasOpen {
		return
	}
	hasPending, err := store.HasPendingPrompts()
	if err != nil || hasPending {
		return
	}
	shutdown()
}

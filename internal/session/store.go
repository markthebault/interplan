package session

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/markthebault/interplan/internal/protocol"
)

const (
	maxChatEntries      = 200
	maxDOMSnapshotBytes = 16 * 1024
	maxLayoutWarnings   = 100
)

type Store struct {
	path          string
	mu            sync.RWMutex
	cached        *State
	cachedModTime time.Time
	cachedSize    int64
	cachedExists  bool
}

type UserEndedError struct {
	Session *Session
}

func (e UserEndedError) Error() string {
	return "session was ended by user; pass --reopen to open it again"
}

type SessionEndedError struct {
	Session *Session
}

func (e SessionEndedError) Error() string {
	return "session has already ended"
}

func NewStore(path string) *Store {
	return &Store{path: path}
}

func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

func (s *Store) Load() (State, error) {
	var out State
	err := s.withReadState(func(state *State) {
		out = cloneState(*state)
	})
	return out, err
}

func (s *Store) HasOpenSessions() (bool, error) {
	hasOpen := false
	err := s.withReadState(func(state *State) {
		for _, sess := range state.Sessions {
			if sess != nil && sess.Status != "ended" {
				hasOpen = true
				return
			}
		}
	})
	return hasOpen, err
}

func (s *Store) HasPendingPrompts() (bool, error) {
	hasPending := false
	err := s.withReadState(func(state *State) {
		for _, sess := range state.Sessions {
			if sess != nil && (sess.PendingPrompts > 0 || len(sess.Prompts) > 0) {
				hasPending = true
				return
			}
		}
	})
	return hasPending, err
}

func (s *Store) Open(file, url string, reopen bool) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return nil, err
	}
	key := Key(file)
	existing := s.cached.Sessions[key]
	if existing != nil && existing.Status == "ended" && existing.EndedBy == "user" && !reopen {
		return nil, UserEndedError{Session: cloneSession(existing)}
	}
	now := time.Now().UTC()
	if existing == nil {
		tok, err := newBrowserToken()
		if err != nil {
			return nil, err
		}
		existing = &Session{
			Key:          key,
			BrowserToken: tok,
			File:         file,
			URL:          url,
			Status:       "open",
			UpdatedAt:    now,
		}
		s.cached.Sessions[key] = existing
	} else {
		if existing.BrowserToken == "" {
			tok, err := newBrowserToken()
			if err != nil {
				return nil, err
			}
			existing.BrowserToken = tok
		}
		existing.File = file
		existing.URL = url
		existing.Status = "open"
		existing.EndedBy = ""
		existing.UpdatedAt = now
	}
	cp := cloneSession(existing)
	return cp, s.saveLocked()
}

func (s *Store) UpdateURL(key, url string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	sess := s.cached.Sessions[key]
	if sess == nil {
		return os.ErrNotExist
	}
	if sess.URL == url {
		return nil
	}
	sess.URL = url
	return s.saveLocked()
}

func (s *Store) AddPrompts(key string, post PromptPost) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return nil, err
	}
	sess := s.cached.Sessions[key]
	if sess == nil {
		return nil, os.ErrNotExist
	}
	if sess.Status == "ended" {
		return nil, SessionEndedError{Session: cloneSession(sess)}
	}
	now := time.Now().UTC()
	sess.Prompts = append(sess.Prompts, post.Prompts...)
	sess.PendingPrompts = len(sess.Prompts)
	sess.DOMSnapshot = truncateUTF8(post.DOMSnapshot, maxDOMSnapshotBytes)
	for _, p := range post.Prompts {
		sess.Chat = append(sess.Chat, ChatMessage{
			ID:          newChatMessageID(),
			Role:        "user",
			Tag:         p.Tag,
			Message:     p.Prompt,
			Text:        p.Text,
			Selector:    p.Selector,
			Target:      p.Target,
			Attachments: append([]protocol.Attachment(nil), p.Attachments...),
			At:          now,
		})
	}
	sess.Chat = trimChat(sess.Chat)
	if post.EndSession {
		sess.Status = "ended"
		sess.EndedBy = "user"
	}
	sess.UpdatedAt = now
	cp := cloneSession(sess)
	return cp, s.saveLocked()
}

func (s *Store) AddLayoutWarnings(key string, post LayoutWarningPost) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return nil, err
	}
	sess := s.cached.Sessions[key]
	if sess == nil {
		return nil, os.ErrNotExist
	}
	if sess.Status == "ended" {
		return nil, SessionEndedError{Session: cloneSession(sess)}
	}
	sess.LayoutWarnings = append(sess.LayoutWarnings, post.Warnings...)
	if len(sess.LayoutWarnings) > maxLayoutWarnings {
		sess.LayoutWarnings = append([]protocol.LayoutWarning(nil), sess.LayoutWarnings[len(sess.LayoutWarnings)-maxLayoutWarnings:]...)
	}
	sess.UpdatedAt = time.Now().UTC()
	cp := cloneSession(sess)
	return cp, s.saveLocked()
}

func (s *Store) Poll(file string) (protocol.PollResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return protocol.PollResponse{}, err
	}
	key := Key(file)
	sess := s.cached.Sessions[key]
	if sess == nil {
		return protocol.PollResponse{}, os.ErrNotExist
	}
	status := "waiting"
	next := "No feedback yet. Poll again after the user sends comments."
	if len(sess.Prompts) > 0 || len(sess.LayoutWarnings) > 0 {
		status = "feedback"
		next = "Apply feedback, then poll again."
	} else if sess.Status == "ended" {
		status = "ended"
		next = "Session ended. Stop polling."
	}
	if sess.Status == "ended" && sess.EndedBy == "user" {
		next = "Apply final feedback, stop polling, do not reopen."
		if len(sess.Prompts) == 0 && len(sess.LayoutWarnings) == 0 {
			next = "Session ended by user. Stop polling."
		}
	}
	out := protocol.PollResponse{
		Session: protocol.PollSessionInfo{
			File:         sess.File,
			Status:       status,
			SessionEnded: sess.Status == "ended",
			EndedBy:      sess.EndedBy,
		},
		DOMSnapshot: sess.DOMSnapshot,
		Prompts:     append([]protocol.Prompt(nil), sess.Prompts...),
		Layout:      append([]protocol.LayoutWarning(nil), sess.LayoutWarnings...),
		NextStep:    next,
	}
	hadPrompts := len(sess.Prompts) > 0
	hadChanges := hadPrompts || len(sess.LayoutWarnings) > 0 || sess.PendingPrompts != 0
	if hadPrompts {
		now := time.Now().UTC()
		for i := range sess.Chat {
			if sess.Chat[i].Role == "user" && sess.Chat[i].SeenAt == nil {
				t := now
				sess.Chat[i].SeenAt = &t
			}
		}
		sess.UpdatedAt = now
	} else if hadChanges {
		sess.UpdatedAt = time.Now().UTC()
	}
	sess.Prompts = nil
	sess.LayoutWarnings = nil
	sess.PendingPrompts = 0
	if !hadChanges {
		return out, nil
	}
	return out, s.saveLocked()
}

func (s *Store) MarkWorking(file string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return false, err
	}
	key := Key(file)
	sess := s.cached.Sessions[key]
	if sess == nil {
		return false, os.ErrNotExist
	}
	now := time.Now().UTC()
	changed := false
	for i := range sess.Chat {
		if sess.Chat[i].Role == "user" && sess.Chat[i].SeenAt != nil && sess.Chat[i].WorkingAt == nil && sess.Chat[i].DoneAt == nil {
			t := now
			sess.Chat[i].WorkingAt = &t
			changed = true
		}
	}
	if !changed {
		return false, nil
	}
	sess.UpdatedAt = now
	if err := s.saveLocked(); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) GetByKey(key string) (*Session, error) {
	var out *Session
	err := s.withReadState(func(state *State) {
		if sess := state.Sessions[key]; sess != nil {
			out = cloneSession(sess)
		}
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		return nil, os.ErrNotExist
	}
	return out, nil
}

func (s *Store) End(file, endedBy string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return nil, err
	}
	key := Key(file)
	sess := s.cached.Sessions[key]
	if sess == nil {
		return nil, os.ErrNotExist
	}
	sess.Status = "ended"
	sess.EndedBy = endedBy
	sess.UpdatedAt = time.Now().UTC()
	cp := cloneSession(sess)
	return cp, s.saveLocked()
}

func (s *Store) AppendAgentReply(file, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	key := Key(file)
	sess := s.cached.Sessions[key]
	if sess == nil {
		return os.ErrNotExist
	}
	now := time.Now().UTC()
	for i := range sess.Chat {
		if sess.Chat[i].Role == "user" && sess.Chat[i].SeenAt != nil && sess.Chat[i].DoneAt == nil {
			t := now
			sess.Chat[i].DoneAt = &t
		}
	}
	sess.Chat = append(sess.Chat, ChatMessage{
		ID:      newChatMessageID(),
		Role:    "agent",
		Message: message,
		At:      now,
	})
	sess.Chat = trimChat(sess.Chat)
	sess.UpdatedAt = now
	return s.saveLocked()
}

func trimChat(chat []ChatMessage) []ChatMessage {
	if len(chat) <= maxChatEntries {
		return chat
	}
	return append([]ChatMessage(nil), chat[len(chat)-maxChatEntries:]...)
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func newBrowserToken() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

func newChatMessageID() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err == nil {
		return "msg_" + hex.EncodeToString(buf[:])
	}
	return fmt.Sprintf("msg_%d", time.Now().UTC().UnixNano())
}

func cloneState(st State) State {
	out := State{Sessions: make(map[string]*Session, len(st.Sessions))}
	for k, v := range st.Sessions {
		if v != nil {
			out.Sessions[k] = cloneSession(v)
		}
	}
	return out
}

func cloneSession(sess *Session) *Session {
	if sess == nil {
		return nil
	}
	cp := *sess
	if sess.Prompts != nil {
		cp.Prompts = make([]protocol.Prompt, len(sess.Prompts))
		for i, p := range sess.Prompts {
			p.Attachments = append([]protocol.Attachment(nil), p.Attachments...)
			cp.Prompts[i] = p
		}
	}
	if sess.LayoutWarnings != nil {
		cp.LayoutWarnings = append([]protocol.LayoutWarning(nil), sess.LayoutWarnings...)
	}
	if sess.Chat != nil {
		cp.Chat = make([]ChatMessage, len(sess.Chat))
		for i, m := range sess.Chat {
			m.Attachments = append([]protocol.Attachment(nil), m.Attachments...)
			if m.SeenAt != nil {
				t := *m.SeenAt
				m.SeenAt = &t
			}
			if m.WorkingAt != nil {
				t := *m.WorkingAt
				m.WorkingAt = &t
			}
			if m.DoneAt != nil {
				t := *m.DoneAt
				m.DoneAt = &t
			}
			cp.Chat[i] = m
		}
	}
	return &cp
}

func (s *Store) withReadState(fn func(state *State)) error {
	s.mu.RLock()
	if s.cacheValidLocked() {
		fn(s.cached)
		s.mu.RUnlock()
		return nil
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.cacheValidLocked() {
		if err := s.loadFromDiskLocked(); err != nil {
			return err
		}
	}
	fn(s.cached)
	return nil
}

func (s *Store) ensureLoadedLocked() error {
	if s.cacheValidLocked() {
		return nil
	}
	return s.loadFromDiskLocked()
}

func (s *Store) cacheValidLocked() bool {
	if s.cached == nil {
		return false
	}
	info, err := os.Stat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return !s.cachedExists
	}
	if err != nil {
		return false
	}
	return s.cachedExists && info.Size() == s.cachedSize && info.ModTime().Equal(s.cachedModTime)
}

func (s *Store) loadFromDiskLocked() error {
	empty := &State{Sessions: map[string]*Session{}}
	f, err := os.Open(s.path)
	if errors.Is(err, os.ErrNotExist) {
		s.cached = empty
		s.cachedExists = false
		s.cachedSize = 0
		s.cachedModTime = time.Time{}
		return nil
	}
	if err != nil {
		return err
	}
	info, statErr := f.Stat()
	data, readErr := io.ReadAll(f)
	_ = f.Close()
	if statErr != nil {
		return statErr
	}
	if readErr != nil {
		return readErr
	}
	if len(bytes.TrimSpace(data)) == 0 {
		s.cached = empty
		s.cachedExists = true
		s.cachedSize = info.Size()
		s.cachedModTime = info.ModTime()
		return nil
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		corruptPath := fmt.Sprintf("%s.corrupt.%d", s.path, time.Now().UTC().UnixNano())
		_ = os.Rename(s.path, corruptPath)
		s.cached = empty
		s.cachedExists = false
		s.cachedSize = 0
		s.cachedModTime = time.Time{}
		return nil
	}
	if state.Sessions == nil {
		state.Sessions = map[string]*Session{}
	}
	s.cached = &state
	s.cachedExists = true
	s.cachedSize = info.Size()
	s.cachedModTime = info.ModTime()
	return nil
}

func (s *Store) saveLocked() error {
	data, err := json.Marshal(s.cached)
	if err != nil {
		s.cached = nil
		return err
	}
	data = append(data, '\n')
	if err := atomicWriteFile(s.path, data, 0o600); err != nil {
		s.cached = nil
		return err
	}
	if info, err := os.Stat(s.path); err == nil {
		s.cachedExists = true
		s.cachedSize = info.Size()
		s.cachedModTime = info.ModTime()
	} else {
		s.cached = nil
	}
	return nil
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

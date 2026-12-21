package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/markthebault/interplan/internal/protocol"
)

const maxChatEntries = 200

type Store struct {
	path string
	mu   sync.Mutex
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
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

func (s *Store) HasOpenSessions() (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.loadLocked()
	if err != nil {
		return false, err
	}
	for _, sess := range state.Sessions {
		if sess != nil && sess.Status != "ended" {
			return true, nil
		}
	}
	return false, nil
}

func (s *Store) Open(file, url string, reopen bool) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	key := Key(file)
	existing := state.Sessions[key]
	if existing != nil && existing.Status == "ended" && existing.EndedBy == "user" && !reopen {
		return nil, UserEndedError{Session: existing}
	}
	now := time.Now().UTC()
	if existing == nil {
		existing = &Session{Key: key, File: file, URL: url, Status: "open", UpdatedAt: now}
		state.Sessions[key] = existing
	} else {
		existing.File = file
		existing.URL = url
		existing.Status = "open"
		existing.EndedBy = ""
		existing.UpdatedAt = now
	}
	return existing, s.saveLocked(state)
}

func (s *Store) AddPrompts(key string, post PromptPost) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	sess := state.Sessions[key]
	if sess == nil {
		return nil, os.ErrNotExist
	}
	if sess.Status == "ended" {
		return nil, SessionEndedError{Session: sess}
	}
	now := time.Now().UTC()
	sess.Prompts = append(sess.Prompts, post.Prompts...)
	sess.PendingPrompts = len(sess.Prompts)
	sess.DOMSnapshot = post.DOMSnapshot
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
	return sess, s.saveLocked(state)
}

func (s *Store) AddLayoutWarnings(key string, post LayoutWarningPost) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	sess := state.Sessions[key]
	if sess == nil {
		return nil, os.ErrNotExist
	}
	sess.LayoutWarnings = append(sess.LayoutWarnings, post.Warnings...)
	sess.UpdatedAt = time.Now().UTC()
	return sess, s.saveLocked(state)
}

func (s *Store) Poll(file string) (protocol.PollResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.loadLocked()
	if err != nil {
		return protocol.PollResponse{}, err
	}
	key := Key(file)
	sess := state.Sessions[key]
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
	return out, s.saveLocked(state)
}

func (s *Store) MarkWorking(file string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.loadLocked()
	if err != nil {
		return false, err
	}
	key := Key(file)
	sess := state.Sessions[key]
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
	if err := s.saveLocked(state); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) GetByKey(key string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	sess := state.Sessions[key]
	if sess == nil {
		return nil, os.ErrNotExist
	}
	cp := *sess
	cp.Prompts = append([]protocol.Prompt(nil), sess.Prompts...)
	cp.LayoutWarnings = append([]protocol.LayoutWarning(nil), sess.LayoutWarnings...)
	cp.Chat = append([]ChatMessage(nil), sess.Chat...)
	return &cp, nil
}

func (s *Store) End(file, endedBy string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	key := Key(file)
	sess := state.Sessions[key]
	if sess == nil {
		return nil, os.ErrNotExist
	}
	sess.Status = "ended"
	sess.EndedBy = endedBy
	sess.UpdatedAt = time.Now().UTC()
	return sess, s.saveLocked(state)
}

func (s *Store) AppendAgentReply(file, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.loadLocked()
	if err != nil {
		return err
	}
	key := Key(file)
	sess := state.Sessions[key]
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
	return s.saveLocked(state)
}

func trimChat(chat []ChatMessage) []ChatMessage {
	if len(chat) <= maxChatEntries {
		return chat
	}
	return append([]ChatMessage(nil), chat[len(chat)-maxChatEntries:]...)
}

func newChatMessageID() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err == nil {
		return "msg_" + hex.EncodeToString(buf[:])
	}
	return fmt.Sprintf("msg_%d", time.Now().UTC().UnixNano())
}

func (s *Store) loadLocked() (State, error) {
	state := State{Sessions: map[string]*Session{}}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if len(data) == 0 {
		return state, nil
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return state, err
	}
	if state.Sessions == nil {
		state.Sessions = map[string]*Session{}
	}
	return state, nil
}

func (s *Store) saveLocked(state State) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

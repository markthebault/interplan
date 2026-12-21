package server

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"sync"

	"github.com/markthebault/interplan/internal/protocol"
	"github.com/markthebault/interplan/internal/session"
)

type pollListener struct {
	id       uint64
	waiting  bool
	wake     chan struct{}
	replaced chan struct{}
}

type sessionHub struct {
	mu             sync.Mutex
	nextID         uint64
	activePolls    map[string]*pollListener
	working        map[string]bool
	sseClients     map[string]map[chan []byte]struct{}
	drainLocks     map[string]*sync.Mutex
	broadcastLocks map[string]*sync.Mutex
	shutdownCh     chan struct{}
	shutdownOnce   sync.Once
}

var errListenerActive = errors.New("listener already active")

func newSessionHub() *sessionHub {
	return &sessionHub{
		activePolls:    make(map[string]*pollListener),
		working:        make(map[string]bool),
		sseClients:     make(map[string]map[chan []byte]struct{}),
		drainLocks:     make(map[string]*sync.Mutex),
		broadcastLocks: make(map[string]*sync.Mutex),
		shutdownCh:     make(chan struct{}),
	}
}

func (h *sessionHub) closeShutdown() {
	h.shutdownOnce.Do(func() {
		close(h.shutdownCh)
	})
}

func (h *sessionHub) getDrainMu(key string) *sync.Mutex {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.drainLocks[key]
	if m == nil {
		m = &sync.Mutex{}
		h.drainLocks[key] = m
	}
	return m
}

func (h *sessionHub) getBroadcastMu(key string) *sync.Mutex {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.broadcastLocks[key]
	if m == nil {
		m = &sync.Mutex{}
		h.broadcastLocks[key] = m
	}
	return m
}

func (h *sessionHub) acquirePoll(key string, takeover bool) (*pollListener, bool, error) {
	drainMu := h.getDrainMu(key)
	drainMu.Lock()
	defer drainMu.Unlock()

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

// pollIfOwned atomically checks listener ownership, drains store.Poll, and completes
// the listener if feedback or session-end was delivered — all serialized under the
// per-key drain mutex so a displaced listener can never steal prompts from a takeover.
func (h *sessionHub) pollIfOwned(key string, l *pollListener, store *session.Store, file string) (out protocol.PollResponse, owned bool, wasWaiting bool, err error) {
	drainMu := h.getDrainMu(key)
	drainMu.Lock()
	defer drainMu.Unlock()

	h.mu.Lock()
	if h.activePolls[key] != l {
		h.mu.Unlock()
		return protocol.PollResponse{}, false, false, nil
	}
	h.mu.Unlock()

	out, err = store.Poll(file)
	if err != nil {
		return protocol.PollResponse{}, true, false, err
	}
	if out.Session.Status != "waiting" {
		deliveredPrompts := len(out.Prompts) > 0
		wasWaiting = h.completePoll(key, l, deliveredPrompts, out.Session.SessionEnded)
	}
	return out, true, wasWaiting, nil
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
	isOwner := h.activePolls[key] == l
	wasWaiting := l.waiting
	if isOwner {
		delete(h.activePolls, key)
	}
	if sessionEnded {
		delete(h.working, key)
	} else if deliveredPrompts && isOwner {
		h.working[key] = true
	}
	return wasWaiting && isOwner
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
	bMu := h.getBroadcastMu(key)
	bMu.Lock()
	defer bMu.Unlock()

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

func artifactVersion(file string) string {
	if file == "" {
		return ""
	}
	info, err := os.Stat(file)
	if err != nil {
		return ""
	}
	return strconv.FormatInt(info.ModTime().UTC().UnixNano(), 10) + ":" + strconv.FormatInt(info.Size(), 10)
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
		Chat:            entries,
		Presence:        presence,
		SessionEnded:    sess.Status == "ended",
		EndedBy:         sess.EndedBy,
		ArtifactVersion: artifactVersion(sess.File),
	}
}

package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/markthebault/interplan/internal/protocol"
)

func TestStoreOpenPollAndUserEndedGate(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "state.json"))
	file := "/tmp/doc.html"
	sess, err := store.Open(file, URLFor(Key(file), 37917), false)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if len(sess.BrowserToken) != 32 {
		t.Fatalf("BrowserToken length = %d, want 32", len(sess.BrowserToken))
	}
	firstTok := sess.BrowserToken
	if _, err := store.AddPrompts(Key(file), PromptPost{
		Prompts:     []protocol.Prompt{{Tag: "message", Prompt: "Change the title."}},
		DOMSnapshot: "h1 Draft",
		EndSession:  true,
	}); err != nil {
		t.Fatalf("AddPrompts: %v", err)
	}
	poll, err := store.Poll(file)
	if err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if poll.Session.Status != "feedback" || !poll.Session.SessionEnded || poll.Session.EndedBy != "user" {
		t.Fatalf("Poll session = %+v", poll.Session)
	}
	if len(poll.Prompts) != 1 || poll.Prompts[0].Prompt != "Change the title." {
		t.Fatalf("Prompts = %+v", poll.Prompts)
	}
	nextPoll, err := store.Poll(file)
	if err != nil {
		t.Fatalf("second Poll: %v", err)
	}
	if nextPoll.Session.Status != "ended" || !nextPoll.Session.SessionEnded || nextPoll.Session.EndedBy != "user" {
		t.Fatalf("second poll session = %+v", nextPoll.Session)
	}
	if _, err := store.Open(file, URLFor(Key(file), 37917), false); err == nil {
		t.Fatal("Open without --reopen succeeded after user-ended session")
	}
	reopened, err := store.Open(file, URLFor(Key(file), 37917), true)
	if err != nil {
		t.Fatalf("Open with --reopen: %v", err)
	}
	if reopened.BrowserToken != firstTok {
		t.Fatalf("reopened BrowserToken changed: got %q, want %q", reopened.BrowserToken, firstTok)
	}
}

func TestAgentEndedSessionCanReopenNormally(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "state.json"))
	file := "/tmp/doc.html"
	if _, err := store.Open(file, URLFor(Key(file), 37917), false); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := store.End(file, "agent"); err != nil {
		t.Fatalf("End: %v", err)
	}
	reopened, err := store.Open(file, URLFor(Key(file), 37917), false)
	if err != nil {
		t.Fatalf("agent-ended session should reopen normally: %v", err)
	}
	if reopened.EndedBy != "" || reopened.Status != "open" {
		t.Fatalf("reopened = %+v", reopened)
	}
}

func TestStructuredPromptAndLayoutWarningFieldsSurvivePoll(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "state.json"))
	file := "/tmp/doc.html"
	key := Key(file)
	if _, err := store.Open(file, URLFor(key, 37917), false); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := store.AddPrompts(key, PromptPost{
		Prompts: []protocol.Prompt{{
			UID:      "p_mermaid_1",
			Tag:      "mermaid-node",
			Prompt:   "Mention retry behavior.",
			QueueKey: "checkout-flow-PaymentFailed",
			Target: map[string]any{
				"kind":       "mermaid-node",
				"diagram_id": "checkout-flow",
				"node_id":    "PaymentFailed",
			},
			Value: map[string]any{"selected": true},
		}},
	}); err != nil {
		t.Fatalf("AddPrompts: %v", err)
	}
	if _, err := store.AddLayoutWarnings(key, LayoutWarningPost{
		Warnings: []protocol.LayoutWarning{{
			Key:        "overflow-main",
			Kind:       "horizontal-overflow",
			Severity:   "error",
			Message:    "Document overflows horizontally.",
			Selector:   "main",
			OverflowPx: 24,
			Viewport:   map[string]any{"width": 390},
			Persistent: true,
		}},
	}); err != nil {
		t.Fatalf("AddLayoutWarnings: %v", err)
	}
	poll, err := store.Poll(file)
	if err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if got := poll.Prompts[0].Target["node_id"]; got != "PaymentFailed" {
		t.Fatalf("node_id = %v", got)
	}
	if got := poll.Layout[0].OverflowPx; got != 24 {
		t.Fatalf("overflow = %d", got)
	}
}

func TestTextAnnotationPromptFieldsSurvivePoll(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "state.json"))
	file := "/tmp/doc.html"
	key := Key(file)
	if _, err := store.Open(file, URLFor(key, 37917), false); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := store.AddPrompts(key, PromptPost{
		Prompts: []protocol.Prompt{{
			Tag:      "text",
			Prompt:   "Tighten this sentence.",
			Text:     "selected quote",
			Selector: "p:nth-of-type(2)",
			Target: map[string]any{
				"kind":     "text",
				"selector": "p:nth-of-type(2)",
				"tag":      "p",
				"text":     "selected quote",
				"context":  "A paragraph with selected quote inside it.",
			},
		}},
	}); err != nil {
		t.Fatalf("AddPrompts: %v", err)
	}
	poll, err := store.Poll(file)
	if err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if len(poll.Prompts) != 1 {
		t.Fatalf("Prompts = %+v", poll.Prompts)
	}
	prompt := poll.Prompts[0]
	if prompt.Tag != "text" || prompt.Text != "selected quote" || prompt.Selector != "p:nth-of-type(2)" {
		t.Fatalf("text prompt = %+v", prompt)
	}
	if got := prompt.Target["kind"]; got != "text" {
		t.Fatalf("target kind = %v", got)
	}
	if got := prompt.Target["context"]; got != "A paragraph with selected quote inside it." {
		t.Fatalf("target context = %v", got)
	}
}

func TestStorePathAndHasOpenSessions(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state.json")
	store := NewStore(statePath)
	if got := store.Path(); got != statePath {
		t.Fatalf("Path() = %q, want %q", got, statePath)
	}
	hasOpen, err := store.HasOpenSessions()
	if err != nil || hasOpen {
		t.Fatalf("empty HasOpenSessions = (%v, %v), want (false, nil)", hasOpen, err)
	}
	if _, err := store.Open("/tmp/a.html", URLFor(Key("/tmp/a.html"), 37917), false); err != nil {
		t.Fatalf("Open a: %v", err)
	}
	if _, err := store.Open("/tmp/b.html", URLFor(Key("/tmp/b.html"), 37917), false); err != nil {
		t.Fatalf("Open b: %v", err)
	}
	hasOpen, err = store.HasOpenSessions()
	if err != nil || !hasOpen {
		t.Fatalf("two open HasOpenSessions = (%v, %v), want (true, nil)", hasOpen, err)
	}
	if _, err := store.End("/tmp/a.html", "agent"); err != nil {
		t.Fatalf("End a: %v", err)
	}
	hasOpen, err = store.HasOpenSessions()
	if err != nil || !hasOpen {
		t.Fatalf("one open HasOpenSessions = (%v, %v), want (true, nil)", hasOpen, err)
	}
	if _, err := store.End("/tmp/b.html", "user"); err != nil {
		t.Fatalf("End b: %v", err)
	}
	hasOpen, err = store.HasOpenSessions()
	if err != nil || hasOpen {
		t.Fatalf("all ended HasOpenSessions = (%v, %v), want (false, nil)", hasOpen, err)
	}
}

func TestAddPromptsRejectsEndedSession(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "state.json"))
	file := "/tmp/ended.html"
	key := Key(file)
	if _, err := store.Open(file, URLFor(key, 37917), false); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := store.AddPrompts(key, PromptPost{
		Prompts:    []protocol.Prompt{{Tag: "message", Prompt: "Final note"}},
		EndSession: true,
	}); err != nil {
		t.Fatalf("final AddPrompts: %v", err)
	}
	_, err := store.AddPrompts(key, PromptPost{
		Prompts: []protocol.Prompt{{Tag: "message", Prompt: "Too late"}},
	})
	var endedErr SessionEndedError
	if !errors.As(err, &endedErr) {
		t.Fatalf("expected SessionEndedError, got %v", err)
	}
	sess, err := store.GetByKey(key)
	if err != nil {
		t.Fatalf("GetByKey: %v", err)
	}
	if len(sess.Chat) != 1 || sess.Chat[0].Message != "Final note" {
		t.Fatalf("unexpected chat after rejected post-end prompt: %+v", sess.Chat)
	}

	// Reopening allows prompts again.
	if _, err := store.Open(file, URLFor(key, 37917), true); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if _, err := store.AddPrompts(key, PromptPost{
		Prompts: []protocol.Prompt{{Tag: "message", Prompt: "Back again"}},
	}); err != nil {
		t.Fatalf("AddPrompts after reopen: %v", err)
	}
}

func TestStoreCapsAndEndedLayoutWarnings(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "state.json"))
	file := "/tmp/caps.html"
	key := Key(file)
	if _, err := store.Open(file, URLFor(key, 37917), false); err != nil {
		t.Fatalf("Open: %v", err)
	}

	// DOMSnapshot truncated to 16 KB
	hugeSnapshot := strings.Repeat("a", 20*1024)
	sess, err := store.AddPrompts(key, PromptPost{
		Prompts:     []protocol.Prompt{{Tag: "message", Prompt: "hello"}},
		DOMSnapshot: hugeSnapshot,
	})
	if err != nil {
		t.Fatalf("AddPrompts: %v", err)
	}
	if len(sess.DOMSnapshot) != maxDOMSnapshotBytes {
		t.Fatalf("DOMSnapshot len = %d, want %d", len(sess.DOMSnapshot), maxDOMSnapshotBytes)
	}

	// LayoutWarnings capped to 100
	warnings := make([]protocol.LayoutWarning, 130)
	for i := range warnings {
		warnings[i] = protocol.LayoutWarning{Key: fmt.Sprintf("w-%d", i), Message: "overflow"}
	}
	sess, err = store.AddLayoutWarnings(key, LayoutWarningPost{Warnings: warnings})
	if err != nil {
		t.Fatalf("AddLayoutWarnings: %v", err)
	}
	if len(sess.LayoutWarnings) != maxLayoutWarnings {
		t.Fatalf("LayoutWarnings len = %d, want %d", len(sess.LayoutWarnings), maxLayoutWarnings)
	}
	if sess.LayoutWarnings[0].Key != "w-30" || sess.LayoutWarnings[99].Key != "w-129" {
		t.Fatalf("LayoutWarnings window = [%q .. %q]", sess.LayoutWarnings[0].Key, sess.LayoutWarnings[99].Key)
	}

	// AddLayoutWarnings rejected on ended session
	if _, err := store.End(file, "user"); err != nil {
		t.Fatalf("End: %v", err)
	}
	_, err = store.AddLayoutWarnings(key, LayoutWarningPost{
		Warnings: []protocol.LayoutWarning{{Key: "late", Message: "too late"}},
	})
	var endedErr SessionEndedError
	if !errors.As(err, &endedErr) {
		t.Fatalf("expected SessionEndedError on ended layout warnings, got %v", err)
	}
}

func TestStoreCorruptStateQuarantineAndExternalReload(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	if err := os.WriteFile(statePath, []byte("{this is corrupt json"), 0o600); err != nil {
		t.Fatal(err)
	}

	store := NewStore(statePath)
	st, err := store.Load()
	if err != nil {
		t.Fatalf("Load on corrupt state.json returned error: %v", err)
	}
	if len(st.Sessions) != 0 {
		t.Fatalf("expected empty sessions after quarantine, got %+v", st.Sessions)
	}

	// Verify corrupt file was quarantined to state.json.corrupt.*
	matches, err := filepath.Glob(statePath + ".corrupt.*")
	if err != nil || len(matches) != 1 {
		t.Fatalf("expected 1 quarantined corrupt file, got %v (err=%v)", matches, err)
	}

	// Opening a new session writes a clean state.json
	if _, err := store.Open("/tmp/clean.html", URLFor(Key("/tmp/clean.html"), 37917), false); err != nil {
		t.Fatalf("Open after quarantine: %v", err)
	}

	// External edit to state.json invalidates cache
	otherStore := NewStore(statePath)
	time.Sleep(15 * time.Millisecond)
	if _, err := otherStore.Open("/tmp/external.html", URLFor(Key("/tmp/external.html"), 37917), false); err != nil {
		t.Fatalf("external Open: %v", err)
	}
	got, err := store.GetByKey(Key("/tmp/external.html"))
	if err != nil {
		t.Fatalf("store did not detect external state.json update: %v", err)
	}
	if got.File != "/tmp/external.html" {
		t.Fatalf("got.File = %q", got.File)
	}
}

func TestUnifiedChatReceiptsAndCap(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "state.json"))
	file := "/tmp/receipts.html"
	key := Key(file)
	if _, err := store.Open(file, URLFor(key, 37917), false); err != nil {
		t.Fatalf("Open: %v", err)
	}

	if _, err := store.AddPrompts(key, PromptPost{
		Prompts: []protocol.Prompt{{
			Tag:      "text",
			Prompt:   "Clarify step 2",
			Text:     "step 2",
			Selector: "p.step2",
			Target:   map[string]any{"kind": "text"},
		}},
	}); err != nil {
		t.Fatalf("AddPrompts: %v", err)
	}

	// Before Poll: SeenAt/WorkingAt/DoneAt must all be nil.
	changed, err := store.MarkWorking(file)
	if err != nil || changed {
		t.Fatalf("MarkWorking before poll = (%v, %v), want (false, nil)", changed, err)
	}
	sess, err := store.GetByKey(key)
	if err != nil {
		t.Fatalf("GetByKey: %v", err)
	}
	if len(sess.Chat) != 1 {
		t.Fatalf("chat len = %d, want 1", len(sess.Chat))
	}
	u1 := sess.Chat[0]
	if u1.ID == "" || u1.Role != "user" || u1.Tag != "text" || u1.Message != "Clarify step 2" || u1.Text != "step 2" || u1.Selector != "p.step2" {
		t.Fatalf("unexpected user chat message: %+v", u1)
	}
	if u1.SeenAt != nil || u1.WorkingAt != nil || u1.DoneAt != nil {
		t.Fatalf("expected all receipts nil before poll: %+v", u1)
	}

	// Poll delivers prompt -> SeenAt set.
	poll, err := store.Poll(file)
	if err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if len(poll.Prompts) != 1 {
		t.Fatalf("Poll prompts = %+v", poll.Prompts)
	}
	sess, _ = store.GetByKey(key)
	if sess.Chat[0].SeenAt == nil || sess.Chat[0].WorkingAt != nil || sess.Chat[0].DoneAt != nil {
		t.Fatalf("expected only SeenAt set after poll: %+v", sess.Chat[0])
	}
	firstSeen := *sess.Chat[0].SeenAt

	// MarkWorking after Poll -> WorkingAt set; second call is idempotent.
	changed, err = store.MarkWorking(file)
	if err != nil || !changed {
		t.Fatalf("MarkWorking after poll = (%v, %v), want (true, nil)", changed, err)
	}
	changed, err = store.MarkWorking(file)
	if err != nil || changed {
		t.Fatalf("second MarkWorking = (%v, %v), want (false, nil)", changed, err)
	}
	sess, _ = store.GetByKey(key)
	if sess.Chat[0].WorkingAt == nil || sess.Chat[0].DoneAt != nil {
		t.Fatalf("expected WorkingAt set and DoneAt nil: %+v", sess.Chat[0])
	}

	// AppendAgentReply -> appends agent message and sets DoneAt on seen user messages.
	if err := store.AppendAgentReply(file, "Clarified step 2."); err != nil {
		t.Fatalf("AppendAgentReply: %v", err)
	}
	sess, _ = store.GetByKey(key)
	if len(sess.Chat) != 2 {
		t.Fatalf("chat len = %d, want 2", len(sess.Chat))
	}
	if sess.Chat[0].DoneAt == nil {
		t.Fatalf("expected DoneAt set after agent reply: %+v", sess.Chat[0])
	}
	if !sess.Chat[0].SeenAt.Equal(firstSeen) {
		t.Fatalf("SeenAt changed unexpectedly")
	}
	if sess.Chat[1].Role != "agent" || sess.Chat[1].ID == "" || sess.Chat[1].ID == sess.Chat[0].ID || sess.Chat[1].Message != "Clarified step 2." {
		t.Fatalf("unexpected agent chat message: %+v", sess.Chat[1])
	}

	// Second user message + reply without file edit -> DoneAt set, subsequent MarkWorking returns false.
	if _, err := store.AddPrompts(key, PromptPost{
		Prompts: []protocol.Prompt{{Tag: "message", Prompt: "Looks good"}},
	}); err != nil {
		t.Fatalf("AddPrompts 2: %v", err)
	}
	if _, err := store.Poll(file); err != nil {
		t.Fatalf("Poll 2: %v", err)
	}
	if err := store.AppendAgentReply(file, "Thanks!"); err != nil {
		t.Fatalf("AppendAgentReply 2: %v", err)
	}
	changed, err = store.MarkWorking(file)
	if err != nil || changed {
		t.Fatalf("MarkWorking after DoneAt = (%v, %v), want (false, nil)", changed, err)
	}

	// Cap at last 200 chat entries.
	batch := make([]protocol.Prompt, 210)
	for i := range batch {
		batch[i] = protocol.Prompt{Tag: "message", Prompt: fmt.Sprintf("msg-%d", i)}
	}
	if _, err := store.AddPrompts(key, PromptPost{Prompts: batch}); err != nil {
		t.Fatalf("AddPrompts batch: %v", err)
	}
	sess, _ = store.GetByKey(key)
	if len(sess.Chat) != 200 {
		t.Fatalf("chat len = %d, want 200", len(sess.Chat))
	}
	if sess.Chat[0].Message != "msg-10" || sess.Chat[199].Message != "msg-209" {
		t.Fatalf("chat window = [%q .. %q], want [msg-10 .. msg-209]", sess.Chat[0].Message, sess.Chat[199].Message)
	}
	ids := make(map[string]bool, len(sess.Chat))
	for _, msg := range sess.Chat {
		if msg.ID == "" || ids[msg.ID] {
			t.Fatalf("duplicate or empty chat ID: %q", msg.ID)
		}
		ids[msg.ID] = true
	}
}

package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/markthebault/interplan/internal/protocol"
	"github.com/markthebault/interplan/internal/session"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 37, G: 99, B: 235, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestAttachmentUploadServePromptCanonicalizationAndPoll(t *testing.T) {
	dir := t.TempDir()
	stateFile := filepath.Join(dir, "state.json")
	store := session.NewStore(stateFile)
	watcher := NewFileWatcher(false)
	defer watcher.Stop()

	file := filepath.Join(dir, "doc.html")
	if err := os.WriteFile(file, []byte("<!doctype html><html><body><h1>Hi</h1></body></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	canonical, err := session.CanonicalPath(file)
	if err != nil {
		t.Fatal(err)
	}
	key := session.Key(canonical)
	if _, err := store.Open(canonical, session.URLFor(key, 37917), false); err != nil {
		t.Fatal(err)
	}
	h := Handler(store, watcher)

	// 1. Multipart PNG upload
	pngBytes := makeTestPNG(t, 12, 8)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "screenshot.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(pngBytes); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	uploadReq := httptest.NewRequest(http.MethodPost, "/api/"+key+"/attachments", &body)
	uploadReq.Header.Set("Content-Type", mw.FormDataContentType())
	uploadRec := httptest.NewRecorder()
	h.ServeHTTP(uploadRec, uploadReq)
	if uploadRec.Code != http.StatusOK {
		t.Fatalf("upload status = %d, body = %s", uploadRec.Code, uploadRec.Body.String())
	}

	var att protocol.Attachment
	if err := json.NewDecoder(uploadRec.Body).Decode(&att); err != nil {
		t.Fatalf("decode attachment: %v", err)
	}
	if att.ID == "" || att.MimeType != "image/png" || att.Width != 12 || att.Height != 8 || att.Bytes != int64(len(pngBytes)) {
		t.Fatalf("unexpected attachment: %+v", att)
	}
	if !strings.HasPrefix(att.URL, "/api/"+key+"/attachments/") {
		t.Fatalf("unexpected attachment url: %q", att.URL)
	}
	if _, err := os.Stat(att.Path); err != nil {
		t.Fatalf("attachment file missing on disk at %q: %v", att.Path, err)
	}

	// 2. GET serves image with nosniff
	getReq := httptest.NewRequest(http.MethodGet, att.URL, nil)
	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET attachment = %d, body = %s", getRec.Code, getRec.Body.String())
	}
	if got := getRec.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := getRec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	if !bytes.Equal(getRec.Body.Bytes(), pngBytes) {
		t.Fatal("served PNG bytes differ from uploaded bytes")
	}

	// 3. Submit prompt with spoofed path — server must canonicalize path from attachment ID
	promptBody := bytes.NewBufferString(`{
		"prompts": [{
			"tag": "element",
			"prompt": "",
			"selector": "h1",
			"attachments": [{"id": "` + att.ID + `", "path": "/etc/passwd", "filename": "screenshot.png"}]
		}]
	}`)
	promptReq := httptest.NewRequest(http.MethodPost, "/api/"+key+"/prompts", promptBody)
	promptRec := httptest.NewRecorder()
	h.ServeHTTP(promptRec, promptReq)
	if promptRec.Code != http.StatusOK {
		t.Fatalf("POST prompts = %d, body = %s", promptRec.Code, promptRec.Body.String())
	}

	// 4. Poll returns canonical local path, mime_type, dimensions, and default image prompt text
	poll, err := store.Poll(canonical)
	if err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if len(poll.Prompts) != 1 || len(poll.Prompts[0].Attachments) != 1 {
		t.Fatalf("expected 1 prompt with 1 attachment, got %+v", poll.Prompts)
	}
	gotAtt := poll.Prompts[0].Attachments[0]
	if gotAtt.Path != att.Path || gotAtt.Path == "/etc/passwd" {
		t.Fatalf("canonicalized path = %q, want %q", gotAtt.Path, att.Path)
	}
	if poll.Prompts[0].Prompt != "[image attachment]" {
		t.Fatalf("image-only prompt text = %q", poll.Prompts[0].Prompt)
	}

	// 5. Chat endpoint returns the attachment URL for browser thumbnail rendering
	chatReq := httptest.NewRequest(http.MethodGet, "/api/"+key+"/chat", nil)
	chatRec := httptest.NewRecorder()
	h.ServeHTTP(chatRec, chatReq)
	if chatRec.Code != http.StatusOK {
		t.Fatalf("GET chat = %d", chatRec.Code)
	}
	var chatResp protocol.ChatResponse
	if err := json.NewDecoder(chatRec.Body).Decode(&chatResp); err != nil {
		t.Fatal(err)
	}
	if len(chatResp.Chat) != 1 || len(chatResp.Chat[0].Attachments) != 1 || chatResp.Chat[0].Attachments[0].URL != att.URL {
		t.Fatalf("chat attachments = %+v", chatResp.Chat)
	}
}

func TestAttachmentValidationAndSecurity(t *testing.T) {
	dir := t.TempDir()
	store := session.NewStore(filepath.Join(dir, "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()

	file := filepath.Join(dir, "doc.html")
	if err := os.WriteFile(file, []byte("<!doctype html><body>hi</body>"), 0o600); err != nil {
		t.Fatal(err)
	}
	canonical, _ := session.CanonicalPath(file)
	key := session.Key(canonical)
	if _, err := store.Open(canonical, session.URLFor(key, 37917), false); err != nil {
		t.Fatal(err)
	}
	h := Handler(store, watcher)

	// Reject non-image payload
	badReq := httptest.NewRequest(http.MethodPost, "/api/"+key+"/attachments", strings.NewReader("not an image at all"))
	badReq.Header.Set("Content-Type", "image/png")
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("non-image upload status = %d, want 400", badRec.Code)
	}

	// Reject unknown attachment ID on prompt submit
	unknownPrompt := httptest.NewRequest(http.MethodPost, "/api/"+key+"/prompts", strings.NewReader(`{
		"prompts": [{"tag":"message","prompt":"hi","attachments":[{"id":"deadbeefdeadbeefdeadbeefdeadbeef"}]}]
	}`))
	unknownRec := httptest.NewRecorder()
	h.ServeHTTP(unknownRec, unknownPrompt)
	if unknownRec.Code != http.StatusBadRequest {
		t.Fatalf("unknown attachment status = %d, want 400", unknownRec.Code)
	}

	// Reject invalid/traversal attachment filename on GET
	travReq := httptest.NewRequest(http.MethodGet, "/api/"+key+"/attachments/..state.json", nil)
	travRec := httptest.NewRecorder()
	h.ServeHTTP(travRec, travReq)
	if travRec.Code != http.StatusBadRequest {
		t.Fatalf("traversal filename status = %d, want 400", travRec.Code)
	}

	// Reject cross-origin upload (CSRF)
	pngBytes := makeTestPNG(t, 4, 4)
	csrfReq := httptest.NewRequest(http.MethodPost, "/api/"+key+"/attachments", bytes.NewReader(pngBytes))
	csrfReq.Host = "127.0.0.1:37917"
	csrfReq.Header.Set("Origin", "https://evil.example")
	csrfRec := httptest.NewRecorder()
	h.ServeHTTP(csrfRec, csrfReq)
	if csrfRec.Code != http.StatusForbidden {
		t.Fatalf("CSRF attachment upload status = %d, want 403", csrfRec.Code)
	}

	// Reject upload after session ended
	if _, err := store.End(canonical, "user"); err != nil {
		t.Fatal(err)
	}
	endedReq := httptest.NewRequest(http.MethodPost, "/api/"+key+"/attachments", bytes.NewReader(pngBytes))
	endedRec := httptest.NewRecorder()
	h.ServeHTTP(endedRec, endedReq)
	if endedRec.Code != http.StatusConflict {
		t.Fatalf("ended-session upload status = %d, want 409", endedRec.Code)
	}
}

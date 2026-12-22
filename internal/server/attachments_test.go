package server

import (
	"bytes"
	"encoding/binary"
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
	"time"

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

func makeTestWebPVP8X(w, h int) []byte {
	data := make([]byte, 30)
	copy(data[0:4], "RIFF")
	binary.LittleEndian.PutUint32(data[4:8], 22)
	copy(data[8:12], "WEBP")
	copy(data[12:16], "VP8X")
	binary.LittleEndian.PutUint32(data[16:20], 10)
	wm1 := w - 1
	hm1 := h - 1
	data[24] = byte(wm1)
	data[25] = byte(wm1 >> 8)
	data[26] = byte(wm1 >> 16)
	data[27] = byte(hm1)
	data[28] = byte(hm1 >> 8)
	data[29] = byte(hm1 >> 16)
	return data
}

func makeTestWebPVP8(w, h int) []byte {
	data := make([]byte, 30)
	copy(data[0:4], "RIFF")
	binary.LittleEndian.PutUint32(data[4:8], 22)
	copy(data[8:12], "WEBP")
	copy(data[12:16], "VP8 ")
	binary.LittleEndian.PutUint32(data[16:20], 10)
	data[23] = 0x9d
	data[24] = 0x01
	data[25] = 0x2a
	binary.LittleEndian.PutUint16(data[26:28], uint16(w))
	binary.LittleEndian.PutUint16(data[28:30], uint16(h))
	return data
}

func makeTestWebPVP8L(w, h int) []byte {
	data := make([]byte, 25)
	copy(data[0:4], "RIFF")
	binary.LittleEndian.PutUint32(data[4:8], 17)
	copy(data[8:12], "WEBP")
	copy(data[12:16], "VP8L")
	binary.LittleEndian.PutUint32(data[16:20], 5)
	data[20] = 0x2f
	bits := uint32((w-1)&0x3fff) | (uint32((h-1)&0x3fff) << 14)
	binary.LittleEndian.PutUint32(data[21:25], bits)
	return data
}

func TestDecodeWebPDimensions(t *testing.T) {
	cases := []struct {
		name  string
		data  []byte
		wantW int
		wantH int
	}{
		// 256 has wm1 = 255 (0xFF), which triggered the old operator-precedence bug (1 + 255 | 0 = 256, 512 had wm1 = 0x01FF -> 1+255 | 0x100 = 256!).
		{name: "VP8X 512x1024", data: makeTestWebPVP8X(512, 1024), wantW: 512, wantH: 1024},
		{name: "VP8X 256x256", data: makeTestWebPVP8X(256, 256), wantW: 256, wantH: 256},
		{name: "VP8X 1920x1080", data: makeTestWebPVP8X(1920, 1080), wantW: 1920, wantH: 1080},
		{name: "VP8 640x480", data: makeTestWebPVP8(640, 480), wantW: 640, wantH: 480},
		{name: "VP8L 800x600", data: makeTestWebPVP8L(800, 600), wantW: 800, wantH: 600},
		{name: "too short", data: []byte("RIFF\x00\x00\x00\x00WEBP"), wantW: 0, wantH: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, h := decodeWebPDimensions(tc.data)
			if w != tc.wantW || h != tc.wantH {
				t.Fatalf("decodeWebPDimensions = (%d, %d), want (%d, %d)", w, h, tc.wantW, tc.wantH)
			}
		})
	}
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
	// Stored scoped per session key: <state-dir>/attachments/<sessionKey>/<id>.<ext>
	if !strings.Contains(att.Path, filepath.Join("attachments", key)) {
		t.Fatalf("attachment path not scoped per session key: %q", att.Path)
	}
	if _, err := os.Stat(att.Path); err != nil {
		t.Fatalf("attachment file missing on disk at %q: %v", att.Path, err)
	}

	// 2. GET serves image with nosniff and CSP default-src 'none'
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
	if got := getRec.Header().Get("Content-Security-Policy"); got != "default-src 'none'" {
		t.Fatalf("Content-Security-Policy = %q, want default-src 'none'", got)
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
	promptReq.Header.Set("Content-Type", "application/json")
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
	if gotAtt.Path != att.Path || gotAtt.Path == "/etc/passwd" || gotAtt.Width != 12 || gotAtt.Height != 8 {
		t.Fatalf("canonicalized attachment = %+v, want path %q 12x8", gotAtt, att.Path)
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

func TestAttachmentCrossSessionIsolation(t *testing.T) {
	dir := t.TempDir()
	store := session.NewStore(filepath.Join(dir, "state.json"))
	watcher := NewFileWatcher(false)
	defer watcher.Stop()

	fileA := writeTestHTML(t, dir, "a.html", "<h1>A</h1>")
	fileB := writeTestHTML(t, dir, "b.html", "<h1>B</h1>")
	keyA := session.Key(fileA)
	keyB := session.Key(fileB)
	if _, err := store.Open(fileA, session.URLFor(keyA, 37917), false); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(fileB, session.URLFor(keyB, 37917), false); err != nil {
		t.Fatal(err)
	}
	h := Handler(store, watcher)

	// Upload PNG to session A
	pngBytes := makeTestPNG(t, 16, 16)
	upReq := httptest.NewRequest(http.MethodPost, "/api/"+keyA+"/attachments", bytes.NewReader(pngBytes))
	upReq.Header.Set("Content-Type", "image/png")
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK {
		t.Fatalf("upload A = %d, body = %s", upRec.Code, upRec.Body.String())
	}
	var att protocol.Attachment
	if err := json.NewDecoder(upRec.Body).Decode(&att); err != nil {
		t.Fatal(err)
	}
	storedName := filepath.Base(att.Path)

	// Session B cannot GET session A's attachment (no cross-session IDOR)
	crossGetReq := httptest.NewRequest(http.MethodGet, "/api/"+keyB+"/attachments/"+storedName, nil)
	crossGetRec := httptest.NewRecorder()
	h.ServeHTTP(crossGetRec, crossGetReq)
	if crossGetRec.Code != http.StatusNotFound {
		t.Fatalf("cross-session GET = %d, want 404", crossGetRec.Code)
	}

	// Session B cannot reference session A's attachment ID in prompts
	crossPromptReq := httptest.NewRequest(http.MethodPost, "/api/"+keyB+"/prompts", strings.NewReader(`{
		"prompts": [{"tag":"message","prompt":"steal","attachments":[{"id":"`+att.ID+`"}]}]
	}`))
	crossPromptReq.Header.Set("Content-Type", "application/json")
	crossPromptRec := httptest.NewRecorder()
	h.ServeHTTP(crossPromptRec, crossPromptReq)
	if crossPromptRec.Code != http.StatusBadRequest {
		t.Fatalf("cross-session prompt reference = %d, want 400", crossPromptRec.Code)
	}
}

func TestAttachmentDedupTouchesModTimeForLRU(t *testing.T) {
	dir := t.TempDir()
	as := newAttachmentStore(filepath.Join(dir, "state.json"))
	pngBytes := makeTestPNG(t, 10, 10)

	att1, err := as.save("sess1", "first.png", pngBytes)
	if err != nil {
		t.Fatalf("first save: %v", err)
	}
	oldTime := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(att1.Path, oldTime, oldTime); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}

	att2, err := as.save("sess1", "second.png", pngBytes)
	if err != nil {
		t.Fatalf("dedup save: %v", err)
	}
	if att2.Path != att1.Path {
		t.Fatalf("dedup path mismatch: %q vs %q", att2.Path, att1.Path)
	}
	info, err := os.Stat(att2.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().After(oldTime) {
		t.Fatalf("dedup save did not touch modTime: got %v, old %v", info.ModTime(), oldTime)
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
	unknownPrompt.Header.Set("Content-Type", "application/json")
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

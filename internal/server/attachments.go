package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/markthebault/interplan/internal/protocol"
)

const (
	defaultMaxAttachmentBytes       int64 = 10 << 20  // 10 MiB per image
	defaultMaxAttachmentsPerPrompt        = 4         // max images per prompt
	defaultMaxPromptAttachmentBytes int64 = 25 << 20  // 25 MiB per prompt
	defaultMaxAttachmentDiskBytes   int64 = 512 << 20 // 512 MiB total cache
)

var (
	errAttachmentTooLarge = errors.New("image exceeds maximum allowed size")
	errUnsupportedImage   = errors.New("unsupported image type; allowed: PNG, JPEG, WebP, GIF")
	errAttachmentNotFound = errors.New("referenced image attachment not found")

	validAttachmentFilename = regexp.MustCompile(`^[a-f0-9]{16,64}\.(png|jpg|webp|gif)$`)
	validAttachmentID       = regexp.MustCompile(`^[a-f0-9]{16,64}$`)
	validSessionKey         = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
)

type attachmentStore struct {
	dir           string
	maxFileBytes  int64
	maxPerPrompt  int
	maxPromptSize int64
	maxDiskBytes  int64
	mu            sync.Mutex
}

func newAttachmentStore(statePath string) *attachmentStore {
	baseDir := ""
	if statePath != "" {
		baseDir = filepath.Join(filepath.Dir(statePath), "attachments")
	}
	return &attachmentStore{
		dir:           baseDir,
		maxFileBytes:  defaultMaxAttachmentBytes,
		maxPerPrompt:  defaultMaxAttachmentsPerPrompt,
		maxPromptSize: defaultMaxPromptAttachmentBytes,
		maxDiskBytes:  defaultMaxAttachmentDiskBytes,
	}
}

func (a *attachmentStore) sessionDir(sessionKey string) (string, error) {
	if a == nil || a.dir == "" {
		return "", fmt.Errorf("attachment storage is not configured")
	}
	if !validSessionKey.MatchString(sessionKey) {
		return "", os.ErrInvalid
	}
	return filepath.Join(a.dir, sessionKey), nil
}

func (a *attachmentStore) save(sessionKey, filename string, data []byte) (protocol.Attachment, error) {
	sessDir, err := a.sessionDir(sessionKey)
	if err != nil {
		return protocol.Attachment{}, err
	}
	if len(data) == 0 {
		return protocol.Attachment{}, fmt.Errorf("image payload is empty")
	}
	if int64(len(data)) > a.maxFileBytes {
		return protocol.Attachment{}, fmt.Errorf("%w (%d MB max)", errAttachmentTooLarge, a.maxFileBytes>>20)
	}
	mimeType, ext, ok := detectSupportedImage(data)
	if !ok {
		return protocol.Attachment{}, errUnsupportedImage
	}

	w, h := decodeImageDimensions(data, mimeType)
	sum := sha256.Sum256(data)
	id := hex.EncodeToString(sum[:16])
	storedName := id + ext

	a.mu.Lock()
	defer a.mu.Unlock()

	if err := os.MkdirAll(sessDir, 0o700); err != nil {
		return protocol.Attachment{}, err
	}
	fullPath := filepath.Join(sessDir, storedName)
	if _, err := os.Stat(fullPath); errors.Is(err, os.ErrNotExist) {
		a.enforceDiskCapLocked(int64(len(data)))
		if err := atomicWriteFile(fullPath, data, 0o600); err != nil {
			return protocol.Attachment{}, err
		}
	} else if err != nil {
		return protocol.Attachment{}, err
	} else {
		// Touch mtime on dedup hit so LRU eviction treats it as recently used.
		now := time.Now()
		_ = os.Chtimes(fullPath, now, now)
	}

	absPath, err := filepath.Abs(fullPath)
	if err != nil {
		absPath = fullPath
	}

	cleanName := sanitizeAttachmentFilename(filename, storedName)
	return protocol.Attachment{
		ID:       id,
		Path:     absPath,
		URL:      "/api/" + sessionKey + "/attachments/" + storedName,
		MimeType: mimeType,
		Filename: cleanName,
		Bytes:    int64(len(data)),
		Width:    w,
		Height:   h,
	}, nil
}

func (a *attachmentStore) resolveFilename(sessionKey, filename string) (string, string, error) {
	sessDir, err := a.sessionDir(sessionKey)
	if err != nil {
		return "", "", os.ErrNotExist
	}
	if !validAttachmentFilename.MatchString(filename) {
		return "", "", os.ErrInvalid
	}
	fullPath := filepath.Join(sessDir, filename)
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() {
		return "", "", os.ErrNotExist
	}
	ext := strings.ToLower(filepath.Ext(filename))
	return fullPath, mimeForExt(ext), nil
}

// canonicalizePrompts verifies and re-resolves every attachment referenced in prompts
// against the session's attachment directory so clients cannot spoof arbitrary paths
// or reference another session's attachments.
func (a *attachmentStore) canonicalizePrompts(sessionKey string, prompts []protocol.Prompt) error {
	for i := range prompts {
		atts := prompts[i].Attachments
		if len(atts) == 0 {
			continue
		}
		if len(atts) > a.maxPerPrompt {
			return fmt.Errorf("too many image attachments (max %d per prompt)", a.maxPerPrompt)
		}
		var totalBytes int64
		resolved := make([]protocol.Attachment, 0, len(atts))
		for _, att := range atts {
			canonical, err := a.lookupByID(sessionKey, att.ID, att.Filename)
			if err != nil {
				return err
			}
			totalBytes += canonical.Bytes
			if totalBytes > a.maxPromptSize {
				return fmt.Errorf("prompt image attachments exceed %d MB total limit", a.maxPromptSize>>20)
			}
			resolved = append(resolved, canonical)
		}
		prompts[i].Attachments = resolved
		if strings.TrimSpace(prompts[i].Prompt) == "" {
			prompts[i].Prompt = "[image attachment]"
		}
	}
	return nil
}

func (a *attachmentStore) lookupByID(sessionKey, id, filename string) (protocol.Attachment, error) {
	sessDir, err := a.sessionDir(sessionKey)
	if err != nil || !validAttachmentID.MatchString(id) {
		return protocol.Attachment{}, errAttachmentNotFound
	}
	for _, ext := range []string{".png", ".jpg", ".webp", ".gif"} {
		storedName := id + ext
		fullPath := filepath.Join(sessDir, storedName)
		info, err := os.Stat(fullPath)
		if err != nil || info.IsDir() || !info.Mode().IsRegular() {
			continue
		}
		mimeType := mimeForExt(ext)
		w, h := decodeImageDimensionsFromFile(fullPath, mimeType)
		absPath, err := filepath.Abs(fullPath)
		if err != nil {
			absPath = fullPath
		}
		return protocol.Attachment{
			ID:       id,
			Path:     absPath,
			URL:      "/api/" + sessionKey + "/attachments/" + storedName,
			MimeType: mimeType,
			Filename: sanitizeAttachmentFilename(filename, storedName),
			Bytes:    info.Size(),
			Width:    w,
			Height:   h,
		}, nil
	}
	return protocol.Attachment{}, errAttachmentNotFound
}

func (a *attachmentStore) enforceDiskCapLocked(incomingBytes int64) {
	if a.maxDiskBytes <= 0 {
		return
	}
	type fileEntry struct {
		path    string
		size    int64
		modTime time.Time
	}
	var files []fileEntry
	var total int64

	_ = filepath.WalkDir(a.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".tmp-") || strings.HasSuffix(name, ".tmp") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		total += info.Size()
		files = append(files, fileEntry{
			path:    path,
			size:    info.Size(),
			modTime: info.ModTime(),
		})
		return nil
	})

	if total+incomingBytes <= a.maxDiskBytes {
		return
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].modTime.Before(files[j].modTime)
	})
	for _, f := range files {
		if total+incomingBytes <= a.maxDiskBytes {
			break
		}
		if err := os.Remove(f.path); err == nil {
			total -= f.size
		}
	}
}

func detectSupportedImage(data []byte) (mimeType, ext string, ok bool) {
	if len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return "image/webp", ".webp", true
	}
	detected := http.DetectContentType(data)
	switch detected {
	case "image/png":
		return "image/png", ".png", true
	case "image/jpeg":
		return "image/jpeg", ".jpg", true
	case "image/gif":
		return "image/gif", ".gif", true
	default:
		return "", "", false
	}
}

func mimeForExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return "application/octet-stream"
	}
}

func decodeImageDimensions(data []byte, mimeType string) (int, int) {
	if mimeType == "image/webp" {
		return decodeWebPDimensions(data)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

func decodeImageDimensionsFromFile(path, mimeType string) (int, int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	if mimeType == "image/webp" {
		var hdr [30]byte
		n, err := io.ReadFull(f, hdr[:])
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
			return 0, 0
		}
		return decodeWebPDimensions(hdr[:n])
	}
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

func decodeWebPDimensions(data []byte) (int, int) {
	if len(data) < 25 || !bytes.Equal(data[:4], []byte("RIFF")) || !bytes.Equal(data[8:12], []byte("WEBP")) {
		return 0, 0
	}
	chunk := string(data[12:16])
	switch chunk {
	case "VP8X":
		if len(data) < 30 {
			return 0, 0
		}
		w := 1 + (int(data[24]) | int(data[25])<<8 | int(data[26])<<16)
		h := 1 + (int(data[27]) | int(data[28])<<8 | int(data[29])<<16)
		return w, h
	case "VP8 ":
		if len(data) < 30 || data[23] != 0x9d || data[24] != 0x01 || data[25] != 0x2a {
			return 0, 0
		}
		w := int(binary.LittleEndian.Uint16(data[26:28]) & 0x3fff)
		h := int(binary.LittleEndian.Uint16(data[28:30]) & 0x3fff)
		return w, h
	case "VP8L":
		if len(data) < 25 || data[20] != 0x2f {
			return 0, 0
		}
		bits := binary.LittleEndian.Uint32(data[21:25])
		w := int(bits&0x3fff) + 1
		h := int((bits>>14)&0x3fff) + 1
		return w, h
	default:
		return 0, 0
	}
}

func sanitizeAttachmentFilename(raw, fallback string) string {
	base := strings.TrimSpace(filepath.Base(strings.ReplaceAll(raw, "\\", "/")))
	if base == "" || base == "." || base == "/" {
		return fallback
	}
	if len(base) > 120 {
		base = base[:120]
	}
	return base
}

func (s *Server) handleUploadAttachment(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	sess, ok := s.loadAuthorizedSession(w, r, key)
	if !ok {
		return
	}
	if sess.Status == "ended" {
		writeAPIError(w, http.StatusConflict, "session_ended", "SESSION_ENDED", "Session has already ended.")
		return
	}

	maxBody := s.attachments.maxFileBytes + (1 << 20)
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)

	var data []byte
	var filename string
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(s.attachments.maxFileBytes + (256 << 10)); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeAPIError(w, http.StatusRequestEntityTooLarge, "attachment_too_large", "ATTACHMENT_TOO_LARGE",
					fmt.Sprintf("Image exceeds %d MB limit.", s.attachments.maxFileBytes>>20))
				return
			}
			writeAPIError(w, http.StatusBadRequest, "invalid_upload", "INVALID_UPLOAD", "Could not read multipart image upload.")
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		file, header, err := r.FormFile("file")
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "missing_file", "MISSING_FILE", `Expected multipart field "file".`)
			return
		}
		defer file.Close()
		if header != nil {
			filename = header.Filename
		}
		data, err = io.ReadAll(io.LimitReader(file, s.attachments.maxFileBytes+1))
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_upload", "INVALID_UPLOAD", err.Error())
			return
		}
	} else {
		filename = r.Header.Get("X-Filename")
		var err error
		data, err = io.ReadAll(io.LimitReader(r.Body, s.attachments.maxFileBytes+1))
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeAPIError(w, http.StatusRequestEntityTooLarge, "attachment_too_large", "ATTACHMENT_TOO_LARGE",
					fmt.Sprintf("Image exceeds %d MB limit.", s.attachments.maxFileBytes>>20))
				return
			}
			writeAPIError(w, http.StatusBadRequest, "invalid_upload", "INVALID_UPLOAD", err.Error())
			return
		}
	}

	att, err := s.attachments.save(key, filename, data)
	if err != nil {
		switch {
		case errors.Is(err, errAttachmentTooLarge):
			writeAPIError(w, http.StatusRequestEntityTooLarge, "attachment_too_large", "ATTACHMENT_TOO_LARGE", err.Error())
		case errors.Is(err, errUnsupportedImage):
			writeAPIError(w, http.StatusBadRequest, "unsupported_image", "UNSUPPORTED_IMAGE", err.Error())
		default:
			writeAPIError(w, http.StatusBadRequest, "attachment_error", "ATTACHMENT_ERROR", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, att)
}

func (s *Server) handleGetAttachment(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	filename := r.PathValue("filename")
	if _, ok := s.loadAuthorizedSession(w, r, key); !ok {
		return
	}
	fullPath, mimeType, err := s.attachments.resolveFilename(key, filename)
	if errors.Is(err, os.ErrInvalid) {
		writeAPIError(w, http.StatusBadRequest, "invalid_attachment", "INVALID_ATTACHMENT", "Invalid attachment filename.")
		return
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, fullPath)
}

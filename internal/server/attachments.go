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
	"github.com/markthebault/interplan/internal/session"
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

func (a *attachmentStore) save(sessionKey, filename string, data []byte) (protocol.Attachment, error) {
	if a == nil || a.dir == "" {
		return protocol.Attachment{}, fmt.Errorf("attachment storage is not configured")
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

	if err := os.MkdirAll(a.dir, 0o700); err != nil {
		return protocol.Attachment{}, err
	}
	fullPath := filepath.Join(a.dir, storedName)
	if _, err := os.Stat(fullPath); errors.Is(err, os.ErrNotExist) {
		a.enforceDiskCapLocked(int64(len(data)))
		tmp := fullPath + ".tmp"
		if err := os.WriteFile(tmp, data, 0o600); err != nil {
			return protocol.Attachment{}, err
		}
		if err := os.Rename(tmp, fullPath); err != nil {
			_ = os.Remove(tmp)
			return protocol.Attachment{}, err
		}
	} else if err != nil {
		return protocol.Attachment{}, err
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

func (a *attachmentStore) resolveFilename(filename string) (string, string, error) {
	if a == nil || a.dir == "" {
		return "", "", os.ErrNotExist
	}
	if !validAttachmentFilename.MatchString(filename) {
		return "", "", os.ErrInvalid
	}
	fullPath := filepath.Join(a.dir, filename)
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		return "", "", os.ErrNotExist
	}
	ext := strings.ToLower(filepath.Ext(filename))
	return fullPath, mimeForExt(ext), nil
}

// canonicalizePrompts verifies and re-resolves every attachment referenced in prompts
// against the server's attachment directory so clients cannot spoof arbitrary paths.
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
	if a == nil || a.dir == "" || !validAttachmentID.MatchString(id) {
		return protocol.Attachment{}, errAttachmentNotFound
	}
	for _, ext := range []string{".png", ".jpg", ".webp", ".gif"} {
		storedName := id + ext
		fullPath := filepath.Join(a.dir, storedName)
		info, err := os.Stat(fullPath)
		if err != nil || info.IsDir() {
			continue
		}
		data, err := os.ReadFile(fullPath)
		if err != nil {
			continue
		}
		mimeType := mimeForExt(ext)
		w, h := decodeImageDimensions(data, mimeType)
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
	entries, err := os.ReadDir(a.dir)
	if err != nil {
		return
	}
	type fileEntry struct {
		path    string
		size    int64
		modTime time.Time
	}
	var files []fileEntry
	var total int64
	for _, entry := range entries {
		if entry.IsDir() || strings.HasSuffix(entry.Name(), ".tmp") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		total += info.Size()
		files = append(files, fileEntry{
			path:    filepath.Join(a.dir, entry.Name()),
			size:    info.Size(),
			modTime: info.ModTime(),
		})
	}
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

func decodeWebPDimensions(data []byte) (int, int) {
	if len(data) < 30 || !bytes.Equal(data[:4], []byte("RIFF")) || !bytes.Equal(data[8:12], []byte("WEBP")) {
		return 0, 0
	}
	chunk := string(data[12:16])
	switch chunk {
	case "VP8X":
		if len(data) < 30 {
			return 0, 0
		}
		w := 1 + int(data[24]) | int(data[25])<<8 | int(data[26])<<16
		h := 1 + int(data[27]) | int(data[28])<<8 | int(data[29])<<16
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

func attachmentRoute(path string) (key, filename string, ok bool) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 3 && parts[0] == "api" && parts[2] == "attachments" && parts[1] != "" {
		return parts[1], "", true
	}
	if len(parts) == 4 && parts[0] == "api" && parts[2] == "attachments" && parts[1] != "" && parts[3] != "" {
		return parts[1], parts[3], true
	}
	return "", "", false
}

func handleUploadAttachment(w http.ResponseWriter, r *http.Request, store *session.Store, attachments *attachmentStore, key string) {
	sess, err := store.GetByKey(key)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if sess.Status == "ended" {
		writeJSON(w, http.StatusConflict, protocol.ErrorResponse{
			Error:   "session_ended",
			Code:    "SESSION_ENDED",
			Message: "Session has already ended.",
		})
		return
	}

	maxBody := attachments.maxFileBytes + (1 << 20)
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)

	var data []byte
	var filename string
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(attachments.maxFileBytes + (256 << 10)); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeJSON(w, http.StatusRequestEntityTooLarge, protocol.ErrorResponse{
					Error:   "attachment_too_large",
					Code:    "ATTACHMENT_TOO_LARGE",
					Message: fmt.Sprintf("Image exceeds %d MB limit.", attachments.maxFileBytes>>20),
				})
				return
			}
			writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{
				Error:   "invalid_upload",
				Code:    "INVALID_UPLOAD",
				Message: "Could not read multipart image upload.",
			})
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{
				Error:   "missing_file",
				Code:    "MISSING_FILE",
				Message: "Expected multipart field \"file\".",
			})
			return
		}
		defer file.Close()
		if header != nil {
			filename = header.Filename
		}
		data, err = io.ReadAll(io.LimitReader(file, attachments.maxFileBytes+1))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	} else {
		filename = r.Header.Get("X-Filename")
		data, err = io.ReadAll(io.LimitReader(r.Body, attachments.maxFileBytes+1))
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeJSON(w, http.StatusRequestEntityTooLarge, protocol.ErrorResponse{
					Error:   "attachment_too_large",
					Code:    "ATTACHMENT_TOO_LARGE",
					Message: fmt.Sprintf("Image exceeds %d MB limit.", attachments.maxFileBytes>>20),
				})
				return
			}
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}

	att, err := attachments.save(key, filename, data)
	if err != nil {
		switch {
		case errors.Is(err, errAttachmentTooLarge):
			writeJSON(w, http.StatusRequestEntityTooLarge, protocol.ErrorResponse{
				Error:   "attachment_too_large",
				Code:    "ATTACHMENT_TOO_LARGE",
				Message: err.Error(),
			})
		case errors.Is(err, errUnsupportedImage):
			writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{
				Error:   "unsupported_image",
				Code:    "UNSUPPORTED_IMAGE",
				Message: err.Error(),
			})
		default:
			writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{
				Error:   "attachment_error",
				Code:    "ATTACHMENT_ERROR",
				Message: err.Error(),
			})
		}
		return
	}
	writeJSON(w, http.StatusOK, att)
}

func handleGetAttachment(w http.ResponseWriter, r *http.Request, store *session.Store, attachments *attachmentStore, key, filename string) {
	if _, err := store.GetByKey(key); errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	fullPath, mimeType, err := attachments.resolveFilename(filename)
	if errors.Is(err, os.ErrInvalid) {
		http.Error(w, "invalid attachment name", http.StatusBadRequest)
		return
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, fullPath)
}

package platform

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/markthebault/interplan/internal/protocol"
)

func TestStateFile(t *testing.T) {
	tmp := t.TempDir()
	switch runtime.GOOS {
	case "darwin":
		t.Setenv("HOME", tmp)
	case "windows":
		t.Setenv("LocalAppData", tmp)
	default:
		t.Setenv("XDG_STATE_HOME", tmp)
	}

	got, err := StateFile()
	if err != nil {
		t.Fatalf("StateFile(): %v", err)
	}
	wantSuffix := filepath.Join("interplan", "state.json")
	if !strings.HasSuffix(got, wantSuffix) {
		t.Fatalf("StateFile() = %q, want suffix %q", got, wantSuffix)
	}
	if !strings.HasPrefix(got, tmp) {
		t.Fatalf("StateFile() = %q, want prefix %q", got, tmp)
	}
}

func TestServerMetaPath(t *testing.T) {
	stateFile := filepath.Join("/tmp", "interplan", "state.json")

	cases := []struct {
		port int
		want string
	}{
		{0, filepath.Join("/tmp", "interplan", "server.json")},
		{-1, filepath.Join("/tmp", "interplan", "server.json")},
		{protocol.DefaultPort, filepath.Join("/tmp", "interplan", "server.json")},
		{41234, filepath.Join("/tmp", "interplan", "server-41234.json")},
		{8080, filepath.Join("/tmp", "interplan", "server-8080.json")},
	}
	for _, tc := range cases {
		if got := ServerMetaPath(stateFile, tc.port); got != tc.want {
			t.Fatalf("ServerMetaPath(%q, %d) = %q, want %q", stateFile, tc.port, got, tc.want)
		}
	}
}

func TestValidateBrowserURLAndOpenBrowserRejectsUnsafeURLs(t *testing.T) {
	invalid := []struct {
		name string
		raw  string
	}{
		{"empty", ""},
		{"file scheme", "file:///etc/passwd"},
		{"javascript scheme", "javascript:alert(1)"},
		{"data scheme", "data:text/html,<script>alert(1)</script>"},
		{"ftp scheme", "ftp://127.0.0.1/file"},
		{"unc path", `\\unc\path`},
		{"backslash in http url", `http://127.0.0.1:37917/session\abc`},
		{"leading flag", "-flag"},
		{"double dash flag", "--new-window"},
		{"space in url", "http://127.0.0.1:37917/session/abc def"},
		{"leading space", " http://127.0.0.1:37917/session/abc"},
		{"trailing newline", "http://127.0.0.1:37917/session/abc\n"},
		{"tab character", "http://127.0.0.1:37917/session/\tabc"},
		{"nul byte", "http://127.0.0.1:37917/session/abc\x00"},
		{"empty host", "http:///session/abc"},
		{"port without host", "http://:37917/session/abc"},
		{"opaque http", "http:127.0.0.1:37917/session/abc"},
	}

	for _, tc := range invalid {
		t.Run("reject_"+tc.name, func(t *testing.T) {
			if err := ValidateBrowserURL(tc.raw); err == nil {
				t.Fatalf("ValidateBrowserURL(%q) = nil, want error", tc.raw)
			}
			// OpenBrowser must reject before attempting to execute any process.
			if err := OpenBrowser(tc.raw); err == nil {
				t.Fatalf("OpenBrowser(%q) = nil, want error", tc.raw)
			}
		})
	}

	valid := []string{
		"http://127.0.0.1:37917/session/abc",
		"http://100.117.73.4:37917/session/abc?t=xyz",
		"https://127.0.0.1:37917/session/abc",
		"http://[::1]:37917/session/abc",
	}
	for _, raw := range valid {
		t.Run("accept_"+raw, func(t *testing.T) {
			if err := ValidateBrowserURL(raw); err != nil {
				t.Fatalf("ValidateBrowserURL(%q) unexpected error: %v", raw, err)
			}
		})
	}
}

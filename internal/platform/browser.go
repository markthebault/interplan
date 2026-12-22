package platform

import (
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"unicode"
)

// ValidateBrowserURL ensures rawURL is a well-formed http or https URL with a
// non-empty host and no control characters, whitespace, or path-injection tokens.
func ValidateBrowserURL(rawURL string) error {
	if rawURL == "" {
		return fmt.Errorf("empty URL")
	}
	if strings.HasPrefix(rawURL, "-") {
		return fmt.Errorf("invalid URL %q: must not start with '-'", rawURL)
	}
	for _, r := range rawURL {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return fmt.Errorf("invalid URL: contains whitespace or control character")
		}
		if r == '\\' {
			return fmt.Errorf("invalid URL: contains backslash")
		}
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported URL scheme %q: only http and https are allowed", u.Scheme)
	}
	if u.Opaque != "" {
		return fmt.Errorf("invalid URL: opaque URLs are not allowed")
	}
	if u.Host == "" || u.Hostname() == "" {
		return fmt.Errorf("invalid URL: host is required")
	}
	return nil
}

func OpenBrowser(rawURL string) error {
	if err := ValidateBrowserURL(rawURL); err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", rawURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	default:
		cmd = exec.Command("xdg-open", rawURL)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

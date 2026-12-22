package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/markthebault/interplan/internal/protocol"
)

func StateFile() (string, error) {
	var dir string
	switch runtime.GOOS {
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, "Library", "Application Support", "interplan")
	case "windows":
		dir = os.Getenv("LocalAppData")
		if dir == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			dir = filepath.Join(home, "AppData", "Local")
		}
		dir = filepath.Join(dir, "interplan")
	default:
		dir = os.Getenv("XDG_STATE_HOME")
		if dir == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			dir = filepath.Join(home, ".local", "state")
		}
		dir = filepath.Join(dir, "interplan")
	}
	return filepath.Join(dir, "state.json"), nil
}

// ServerMetaPath returns the metadata file path for the given state file and port.
// The default port uses server.json; custom ports use server-<port>.json so
// concurrent servers on different ports do not overwrite each other's tokens.
func ServerMetaPath(stateFile string, port int) string {
	dir := filepath.Dir(stateFile)
	if port <= 0 || port == protocol.DefaultPort {
		return filepath.Join(dir, "server.json")
	}
	return filepath.Join(dir, "server-"+strconv.Itoa(port)+".json")
}

package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileWatcherDetectsChanges(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "test.html")
	if err := os.WriteFile(file, []byte("<!doctype html><h1>v1</h1>"), 0o600); err != nil {
		t.Fatal(err)
	}

	watcher := NewFileWatcher(false)
	defer watcher.Stop()

	changeChan := watcher.Watch(file)
	defer watcher.Unwatch(file, changeChan)

	time.Sleep(100 * time.Millisecond)

	if err := os.WriteFile(file, []byte("<!doctype html><h1>v2</h1>"), 0o600); err != nil {
		t.Fatal(err)
	}

	select {
	case <-changeChan:
	case <-time.After(2 * time.Second):
		t.Fatal("Did not receive change notification within 2 seconds")
	}
}

func TestFileWatcherDetectsBackwardModTimeChange(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "backtime.html")
	if err := os.WriteFile(file, []byte("<!doctype html><h1>v1</h1>"), 0o600); err != nil {
		t.Fatal(err)
	}

	watcher := NewFileWatcher(false)
	defer watcher.Stop()

	changeChan := watcher.Watch(file)
	defer watcher.Unwatch(file, changeChan)

	time.Sleep(100 * time.Millisecond)

	// Set modTime to an earlier timestamp with the exact same byte length (e.g., git checkout / restore).
	older := time.Now().Add(-10 * time.Minute)
	if err := os.Chtimes(file, older, older); err != nil {
		t.Fatal(err)
	}

	select {
	case <-changeChan:
	case <-time.After(2 * time.Second):
		t.Fatal("Did not detect backward modTime change within 2 seconds")
	}
}

func TestFileWatcherTrackAndOnChangeCallback(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "tracked.html")
	if err := os.WriteFile(file, []byte("<!doctype html><h1>v1</h1>"), 0o600); err != nil {
		t.Fatal(err)
	}

	watcher := NewFileWatcher(false)
	defer watcher.Stop()

	notified := make(chan string, 1)
	watcher.SetOnChange(func(path string) {
		select {
		case notified <- path:
		default:
		}
	})
	watcher.Track(file)
	defer watcher.Untrack(file)

	time.Sleep(50 * time.Millisecond)
	if err := os.WriteFile(file, []byte("<!doctype html><h1>v2 updated</h1>"), 0o600); err != nil {
		t.Fatal(err)
	}

	select {
	case got := <-notified:
		if got != file {
			t.Fatalf("OnChange path = %q, want %q", got, file)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Did not receive OnChange callback within 2 seconds")
	}
}

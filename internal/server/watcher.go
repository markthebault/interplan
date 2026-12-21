package server

import (
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type fileStat struct {
	modTime time.Time
	size    int64
}

type FileWatcher struct {
	mu        sync.RWMutex
	watchers  map[string][]chan struct{}
	tracked   map[string]bool
	stats     map[string]fileStat
	onChange  func(path string)
	stopChan  chan struct{}
	stopOnce  sync.Once
	debugMode bool
}

func NewFileWatcher(debugMode bool) *FileWatcher {
	w := &FileWatcher{
		watchers:  make(map[string][]chan struct{}),
		tracked:   make(map[string]bool),
		stats:     make(map[string]fileStat),
		stopChan:  make(chan struct{}),
		debugMode: debugMode,
	}
	go w.watchLoop()
	return w
}

func (w *FileWatcher) SetOnChange(fn func(path string)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.onChange = fn
}

func (w *FileWatcher) Track(path string) {
	if path == "" {
		return
	}
	info, statErr := os.Stat(path)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tracked[path] = true
	if _, exists := w.stats[path]; !exists {
		if statErr == nil {
			w.stats[path] = fileStat{modTime: info.ModTime(), size: info.Size()}
		} else {
			w.stats[path] = fileStat{}
		}
	}
}

func (w *FileWatcher) Untrack(path string) {
	if path == "" {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.tracked, path)
	if len(w.watchers[path]) == 0 {
		delete(w.stats, path)
	}
}

func (w *FileWatcher) Watch(path string) <-chan struct{} {
	info, statErr := os.Stat(path)
	w.mu.Lock()
	defer w.mu.Unlock()

	if _, exists := w.stats[path]; !exists {
		if statErr == nil {
			w.stats[path] = fileStat{modTime: info.ModTime(), size: info.Size()}
		} else {
			w.stats[path] = fileStat{}
		}
	}

	ch := make(chan struct{}, 1)
	w.watchers[path] = append(w.watchers[path], ch)

	if w.debugMode {
		log.Printf("[watcher] added watch for %s (total watchers: %d)", path, len(w.watchers[path]))
	}

	return ch
}

func (w *FileWatcher) Unwatch(path string, ch <-chan struct{}) {
	w.mu.Lock()
	defer w.mu.Unlock()

	channels := w.watchers[path]
	for i, c := range channels {
		if c == ch {
			w.watchers[path] = append(channels[:i], channels[i+1:]...)
			close(c)
			break
		}
	}

	if len(w.watchers[path]) == 0 {
		delete(w.watchers, path)
		if !w.tracked[path] {
			delete(w.stats, path)
		}
		if w.debugMode {
			log.Printf("[watcher] removed all watches for %s", path)
		}
	}
}

func (w *FileWatcher) watchLoop() {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-w.stopChan:
			return
		case <-ticker.C:
			w.checkFiles()
		}
	}
}

func (w *FileWatcher) checkFiles() {
	type snapshotEntry struct {
		path string
		prev fileStat
	}

	w.mu.RLock()
	onChange := w.onChange
	snapshot := make([]snapshotEntry, 0, len(w.stats))
	for path, prev := range w.stats {
		snapshot = append(snapshot, snapshotEntry{path: path, prev: prev})
	}
	w.mu.RUnlock()

	if len(snapshot) == 0 {
		return
	}

	type changedEntry struct {
		path string
		next fileStat
	}
	var changed []changedEntry
	for _, entry := range snapshot {
		info, err := os.Stat(entry.path)
		if err != nil {
			if w.debugMode {
				log.Printf("[watcher] stat error for %s: %v", entry.path, err)
			}
			continue
		}
		currentMod := info.ModTime()
		currentSize := info.Size()
		if !currentMod.Equal(entry.prev.modTime) || currentSize != entry.prev.size {
			changed = append(changed, changedEntry{
				path: entry.path,
				next: fileStat{modTime: currentMod, size: currentSize},
			})
			if w.debugMode {
				log.Printf("[watcher] detected change in %s", filepath.Base(entry.path))
			}
		}
	}

	if len(changed) == 0 {
		return
	}

	var activeChanged []string
	w.mu.Lock()
	for _, item := range changed {
		if _, exists := w.stats[item.path]; !exists {
			continue
		}
		w.stats[item.path] = item.next
		activeChanged = append(activeChanged, item.path)
		for _, ch := range w.watchers[item.path] {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
	w.mu.Unlock()

	if onChange != nil {
		for _, path := range activeChanged {
			go onChange(path)
		}
	}
}

func (w *FileWatcher) Stop() {
	w.stopOnce.Do(func() {
		close(w.stopChan)
	})
}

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
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tracked[path] = true
	if _, exists := w.stats[path]; !exists {
		if info, err := os.Stat(path); err == nil {
			w.stats[path] = fileStat{modTime: info.ModTime(), size: info.Size()}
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
	w.mu.Lock()
	defer w.mu.Unlock()

	// Initialize file stat if not tracking yet
	if _, exists := w.stats[path]; !exists {
		if info, err := os.Stat(path); err == nil {
			w.stats[path] = fileStat{modTime: info.ModTime(), size: info.Size()}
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
	var changed []string
	var onChange func(string)

	w.mu.Lock()
	onChange = w.onChange
	for path, prev := range w.stats {
		info, err := os.Stat(path)
		if err != nil {
			if w.debugMode {
				log.Printf("[watcher] stat error for %s: %v", path, err)
			}
			continue
		}

		currentMod := info.ModTime()
		currentSize := info.Size()
		if currentMod.After(prev.modTime) || currentSize != prev.size {
			w.stats[path] = fileStat{modTime: currentMod, size: currentSize}
			changed = append(changed, path)
			if w.debugMode {
				log.Printf("[watcher] detected change in %s", filepath.Base(path))
			}
		}
	}
	w.mu.Unlock()

	if len(changed) == 0 {
		return
	}

	if onChange != nil {
		for _, path := range changed {
			onChange(path)
		}
	}

	w.mu.RLock()
	for _, path := range changed {
		for _, ch := range w.watchers[path] {
			select {
			case ch <- struct{}{}:
			default:
				// Channel already has pending notification
			}
		}
	}
	w.mu.RUnlock()
}

func (w *FileWatcher) Stop() {
	w.stopOnce.Do(func() {
		close(w.stopChan)
	})
}

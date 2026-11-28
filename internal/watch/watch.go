// Package watch reports changes to markdown files under a directory.
package watch

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Sink receives what the watcher sees. Paths are slash-separated and
// relative to the root.
type Sink interface {
	FileChanged(rel string) error
	FileRemoved(rel string) error
	DirRemoved(rel string) error
}

const (
	// settle is how long a file must be quiet before it is reported. An
	// editor's save is often several events; this folds them into one.
	settle = 60 * time.Millisecond
	// emptySettle is the longer wait given to a file that is empty. A
	// writer that truncates and rewrites leaves it empty for a moment, and
	// reading it then would look like everything had been deleted.
	emptySettle = 250 * time.Millisecond
	// shrinkSettle is the same idea for a file that is suddenly less than
	// half its size: it may be partway through being rewritten. A real
	// deletion of half a document costs this much extra delay.
	shrinkSettle = 300 * time.Millisecond
)

// Watcher watches a directory tree.
type Watcher struct {
	root   string
	fs     *fsnotify.Watcher
	sink   Sink
	accept func(name string) bool
	skip   func(dir string) bool
	report func(error)

	mu     sync.Mutex
	timers map[string]*time.Timer
	// dirs are the directories being watched, so that the removal of
	// some other non-markdown name is not taken for one.
	dirs map[string]bool
	// sizes are the sizes of files as last reported.
	sizes map[string]int64
}

// Options configures a Watcher.
type Options struct {
	Root string
	Sink Sink
	// Accept says which file names are reported.
	Accept func(name string) bool
	// Skip says which directory names are not descended into.
	Skip   func(name string) bool
	Report func(error)
}

// New starts watching every directory under the root.
func New(o Options) (*Watcher, error) {
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, fmt.Errorf("failed to create watcher: %w", err)
	}
	w := &Watcher{
		root: o.Root, fs: fw, sink: o.Sink, accept: o.Accept, skip: o.Skip, report: o.Report,
		timers: map[string]*time.Timer{}, dirs: map[string]bool{}, sizes: map[string]int64{},
	}
	if err := w.addTree(o.Root, false); err != nil {
		fw.Close()
		return nil, err
	}
	return w, nil
}

/*
addTree watches dir and everything below it. With announce set it also
reports the files it finds: a directory that appears already populated (moved
in, or created and filled before the watch was in place) produces no events
for its contents.
*/
func (w *Watcher) addTree(dir string, announce bool) error {
	return filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if e.IsDir() {
			if path != w.root && w.skip(e.Name()) {
				return filepath.SkipDir
			}
			if err := w.fs.Add(path); err != nil {
				return fmt.Errorf("failed to watch %s: %w", path, err)
			}
			w.dirs[path] = true
			return nil
		}
		if !w.accept(e.Name()) {
			return nil
		}
		if announce {
			w.schedule(path, settle)
		} else if info, err := e.Info(); err == nil {
			w.mu.Lock()
			w.sizes[path] = info.Size()
			w.mu.Unlock()
		}
		return nil
	})
}

// Run processes events until ctx is done.
func (w *Watcher) Run(ctx context.Context) {
	defer w.fs.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-w.fs.Events:
			if !ok {
				return
			}
			w.handle(ev)
		case err, ok := <-w.fs.Errors:
			if !ok {
				return
			}
			w.report(fmt.Errorf("failed to watch files: %w", err))
		}
	}
}

func (w *Watcher) handle(ev fsnotify.Event) {
	name := filepath.Base(ev.Name)
	if w.accept(name) {
		w.schedule(ev.Name, settle)
		return
	}
	if ev.Has(fsnotify.Create) {
		if info, err := os.Lstat(ev.Name); err == nil && info.IsDir() && !w.skip(name) {
			if err := w.addTree(ev.Name, true); err != nil {
				w.report(err)
			}
		}
		return
	}
	if (ev.Has(fsnotify.Remove) || ev.Has(fsnotify.Rename)) && w.dirs[ev.Name] {
		w.forget(ev.Name)
		if rel, ok := w.rel(ev.Name); ok {
			w.check(w.sink.DirRemoved(rel))
		}
	}
}

// forget drops a removed directory and everything that was under it.
func (w *Watcher) forget(dir string) {
	for d := range w.dirs {
		if d == dir || strings.HasPrefix(d, dir+string(filepath.Separator)) {
			delete(w.dirs, d)
			_ = w.fs.Remove(d)
		}
	}
}

func (w *Watcher) rel(path string) (string, bool) {
	rel, err := filepath.Rel(w.root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

func (w *Watcher) check(err error) {
	if err != nil {
		w.report(err)
	}
}

// schedule reports path once it has been quiet for delay.
func (w *Watcher) schedule(path string, delay time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if t, ok := w.timers[path]; ok {
		t.Stop()
	}
	w.timers[path] = time.AfterFunc(delay, func() { w.fire(path, delay) })
}

func (w *Watcher) fire(path string, waited time.Duration) {
	w.mu.Lock()
	delete(w.timers, path)
	last := w.sizes[path]
	w.mu.Unlock()
	rel, ok := w.rel(path)
	if !ok {
		return
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		w.forgetSize(path)
		w.check(w.sink.FileRemoved(rel))
		return
	}
	if wait := unsettled(info.Size(), last); wait > waited {
		w.schedule(path, wait)
		return
	}
	w.mu.Lock()
	w.sizes[path] = info.Size()
	w.mu.Unlock()
	w.check(w.sink.FileChanged(rel))
}

// unsettled is how long a file of this size should have been quiet before
// it is believed, given the size it had when last reported.
func unsettled(size, last int64) time.Duration {
	switch {
	case size == 0:
		return emptySettle
	case size*2 < last:
		return shrinkSettle
	}
	return settle
}

func (w *Watcher) forgetSize(path string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.sizes, path)
}

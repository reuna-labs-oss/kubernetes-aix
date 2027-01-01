/*
Copyright 2027 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package pluginwatcher

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// dirWatcher reports the files that are created in and removed from the
// directories that were added to it.
type dirWatcher struct {
	events <-chan fsnotify.Event
	errors <-chan error
	add    func(dir string) error
	close  func() error
}

// pollPeriod is how long a pollWatcher waits between two looks at a directory.
const pollPeriod = time.Second

// newDirWatcher returns a dirWatcher that uses fsnotify, or that polls on AIX,
// which fsnotify does not support.
func newDirWatcher() (*dirWatcher, error) {
	if runtime.GOOS == "aix" {
		return newPollWatcher(pollPeriod), nil
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	return &dirWatcher{events: w.Events, errors: w.Errors, add: w.Add, close: w.Close}, nil
}

// pollWatcher finds out what has changed by listing the directories.
type pollWatcher struct {
	events chan fsnotify.Event
	errors chan error
	done   chan struct{}

	lock sync.Mutex
	// dirs holds the files that were last seen in each directory.
	dirs map[string]map[string]os.FileInfo
}

func newPollWatcher(period time.Duration) *dirWatcher {
	w := &pollWatcher{
		events: make(chan fsnotify.Event),
		errors: make(chan error),
		done:   make(chan struct{}),
		dirs:   map[string]map[string]os.FileInfo{},
	}
	go func() {
		ticker := time.NewTicker(period)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				w.poll()
			case <-w.done:
				return
			}
		}
	}()
	closeOnce := sync.OnceFunc(func() { close(w.done) })
	return &dirWatcher{
		events: w.events,
		errors: w.errors,
		add:    w.add,
		close:  func() error { closeOnce(); return nil },
	}
}

// add starts to watch a directory. What is in it already is not reported.
func (w *pollWatcher) add(dir string) error {
	files, err := listFiles(dir)
	if err != nil {
		return err
	}
	w.lock.Lock()
	defer w.lock.Unlock()
	w.dirs[dir] = files
	return nil
}

func (w *pollWatcher) poll() {
	events, errs := w.findChanges()
	// Send without the lock, because the receiver calls add.
	for _, event := range events {
		select {
		case w.events <- event:
		case <-w.done:
			return
		}
	}
	for _, err := range errs {
		select {
		case w.errors <- err:
		case <-w.done:
			return
		}
	}
}

func (w *pollWatcher) findChanges() (events []fsnotify.Event, errs []error) {
	w.lock.Lock()
	defer w.lock.Unlock()
	for dir, seen := range w.dirs {
		files, err := listFiles(dir)
		if errors.Is(err, fs.ErrNotExist) {
			// Like inotify, stop watching it. If it is created again, the event
			// for its parent directory tells.
			delete(w.dirs, dir)
		} else if err != nil {
			errs = append(errs, err)
			continue
		} else {
			w.dirs[dir] = files
		}
		for name, old := range seen {
			if file, ok := files[name]; !ok || replaced(old, file) {
				events = append(events, fsnotify.Event{Name: filepath.Join(dir, name), Op: fsnotify.Remove})
			}
		}
		for name, file := range files {
			if old, ok := seen[name]; !ok || replaced(old, file) {
				events = append(events, fsnotify.Event{Name: filepath.Join(dir, name), Op: fsnotify.Create})
			}
		}
	}
	return events, errs
}

// replaced tells if a file was removed and created again. The new one may get
// the inode of the old one, but it has another modification time. That of a
// directory also changes with what is in it, which is not reported here.
func replaced(old, new os.FileInfo) bool {
	return !os.SameFile(old, new) || old.Mode().Type() != new.Mode().Type() ||
		!new.IsDir() && !old.ModTime().Equal(new.ModTime())
}

func listFiles(dir string) (map[string]os.FileInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	files := make(map[string]os.FileInfo, len(entries))
	for _, entry := range entries {
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue // removed in the meantime
		}
		if err != nil {
			return nil, err
		}
		files[entry.Name()] = info
	}
	return files, nil
}

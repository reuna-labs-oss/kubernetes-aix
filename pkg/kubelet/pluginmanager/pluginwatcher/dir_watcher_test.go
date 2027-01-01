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
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/util/wait"
)

func TestPollWatcher(t *testing.T) {
	root := t.TempDir()
	w := newPollWatcher(20 * time.Millisecond)
	defer w.close()

	expect := func(op fsnotify.Op, name string) {
		t.Helper()
		select {
		case event := <-w.events:
			require.Equal(t, fsnotify.Event{Name: filepath.Join(root, name), Op: op}, event)
		case err := <-w.errors:
			require.NoError(t, err)
		case <-time.After(wait.ForeverTestTimeout):
			t.Fatalf("no event for %s", name)
		}
	}
	expectNothing := func() {
		t.Helper()
		select {
		case event := <-w.events:
			t.Fatalf("unexpected event %s", event)
		case err := <-w.errors:
			require.NoError(t, err)
		case <-time.After(100 * time.Millisecond):
		}
	}
	create := func(name string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(root, name), nil, 0644))
	}
	remove := func(name string) {
		t.Helper()
		require.NoError(t, os.RemoveAll(filepath.Join(root, name)))
	}

	create("old")
	require.NoError(t, w.add(root))
	expectNothing()

	create("new")
	expect(fsnotify.Create, "new")
	remove("old")
	expect(fsnotify.Remove, "old")

	// Replaced by another file, as when a plugin restarts.
	other := filepath.Join(t.TempDir(), "other")
	require.NoError(t, os.WriteFile(other, nil, 0644))
	require.NoError(t, os.Rename(other, filepath.Join(root, "new")))
	expect(fsnotify.Remove, "new")
	expect(fsnotify.Create, "new")
	expectNothing()

	// What happens in a subdirectory is only reported once it is added.
	require.NoError(t, os.Mkdir(filepath.Join(root, "sub"), 0755))
	expect(fsnotify.Create, "sub")
	create("sub/ignored")
	expectNothing()
	require.NoError(t, w.add(filepath.Join(root, "sub")))
	create("sub/file")
	expect(fsnotify.Create, "sub/file")

	// A watched directory can go away and come back.
	remove("sub/ignored")
	expect(fsnotify.Remove, "sub/ignored")
	remove("sub/file")
	expect(fsnotify.Remove, "sub/file")
	remove("sub")
	expect(fsnotify.Remove, "sub")
	require.NoError(t, os.Mkdir(filepath.Join(root, "sub"), 0755))
	expect(fsnotify.Create, "sub")
	require.NoError(t, w.add(filepath.Join(root, "sub")))
	create("sub/file")
	expect(fsnotify.Create, "sub/file")

	require.Error(t, w.add(filepath.Join(root, "missing")))
}

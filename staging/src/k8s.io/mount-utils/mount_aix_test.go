//go:build aix
// +build aix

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

package mount

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// vmountEntry encodes a struct vmount. Every string is followed by what the
// kernel leaves behind in its buffer, which must not be read.
func vmountEntry(gfsType uint32, object, stub, host, args string) []byte {
	entry := make([]byte, 72)
	binary.BigEndian.PutUint32(entry[vmountGfsType:], gfsType)
	for index, value := range map[int]string{vmtObject: object, vmtStub: stub, vmtHost: host, vmtArgs: args} {
		data := value + "\x00rs"
		for len(data)%4 != 0 {
			data += "x"
		}
		binary.BigEndian.PutUint16(entry[vmountData+4*index:], uint16(len(entry)))
		binary.BigEndian.PutUint16(entry[vmountData+4*index+2:], uint16(len(data)))
		entry = append(entry, data...)
	}
	binary.BigEndian.PutUint32(entry[vmountLength:], uint32(len(entry)))
	return entry
}

func TestParseMountTable(t *testing.T) {
	var buf []byte
	buf = append(buf, vmountEntry(0, "/dev/hd4", "/", "-", "rw,log=/dev/hd8")...)
	buf = append(buf, vmountEntry(1, "/data/a b", "/mnt/c d", "-", "ro,nodev,nosuid")...)
	buf = append(buf, vmountEntry(18, "/export", "/nfs", "server", "rw")...)
	buf = append(buf, vmountEntry(99, "x", "/new", "-", "")...)
	full := len(buf)
	buf = append(buf, make([]byte, 100)...) // the unused rest of the buffer

	got, err := parseMountTable(buf, 4)
	if err != nil {
		t.Fatal(err)
	}
	want := []MountPoint{
		{Device: "/dev/hd4", Path: "/", Type: "jfs2", Opts: []string{"rw", "log=/dev/hd8"}},
		{Device: "/data/a b", Path: "/mnt/c d", Type: "namefs", Opts: []string{"ro", "nodev", "nosuid"}},
		{Device: "server:/export", Path: "/nfs", Type: "nfs3", Opts: []string{"rw"}},
		{Device: "x", Path: "/new", Type: "gfs99"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}

	if _, err := parseMountTable(buf[:full-1], 4); err == nil {
		t.Error("no error for a truncated table")
	}
	if _, err := parseMountTable(buf, 5); err == nil {
		t.Error("no error for an entry without a length")
	}
}

func TestFindMountRefs(t *testing.T) {
	mps := []MountPoint{
		{Device: "/dev/hd4", Path: "/", Type: "jfs2"},
		{Device: "/dev/lv0", Path: "/var/lib/kubelet", Type: "jfs2"},
		{Device: "/dev/lv1", Path: "/var/lib/kubelet/global", Type: "jfs2"},
		{Device: "/var/lib/kubelet/global", Path: "/pod1/mount", Type: "namefs"},
		{Device: "/pod1/mount", Path: "/pod2/mount", Type: "namefs"},
		{Device: "/pod2/mount/sub", Path: "/pod3/sub", Type: "namefs"},
		{Device: "/var/lib/kubelet/globalother", Path: "/pod4", Type: "namefs"},
		{Device: "/self", Path: "/self", Type: "namefs"},
	}
	tests := map[string][]string{
		"/var/lib/kubelet/global":     {"/pod1/mount", "/pod2/mount"},
		"/pod1/mount":                 {"/var/lib/kubelet/global", "/pod2/mount"},
		"/var/lib/kubelet/global/sub": {"/pod3/sub"},
		"/pod3/sub":                   {},
		"/self":                       {},
		"/not/mounted":                {},
	}
	for path, want := range tests {
		if got := findMountRefs(mps, path); !reflect.DeepEqual(got, want) {
			t.Errorf("findMountRefs(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestAIXMountArgs(t *testing.T) {
	tests := []struct {
		name      string
		fstype    string
		options   []string
		sensitive []string
		want      string
		wantLog   string
		wantErr   bool
	}{
		{name: "bind", options: []string{"bind"}, want: "-v namefs src dst"},
		{name: "read-only bind", options: []string{"bind", "ro", "nosuid"}, want: "-v namefs -o ro,nosuid src dst"},
		{name: "bind of a typed volume", fstype: "jfs2", options: []string{"bind"}, want: "-v namefs src dst"},
		{name: "file system", fstype: "jfs2", options: []string{"defaults", "log=INLINE"}, want: "-v jfs2 -o log=INLINE src dst"},
		{name: "no type", want: "src dst"},
		{name: "sensitive options", fstype: "cifs", options: []string{"ro"}, sensitive: []string{"pw=x"},
			want: "-v cifs -o ro,pw=x src dst", wantLog: "-v cifs -o ro,<masked> src dst"},
		{name: "recursive bind", options: []string{"rbind"}, wantErr: true},
		{name: "bind remount", options: []string{"bind", "remount", "ro"}, wantErr: true},
		{name: "unknown bind option", options: []string{"bind", "no-such-option"}, wantErr: true},
		{name: "noexec", fstype: "jfs2", options: []string{"noexec"}, wantErr: true},
		{name: "tmpfs", fstype: "tmpfs", wantErr: true},
		{name: "hugetlbfs", fstype: "hugetlbfs", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fstype, options, err := aixMountType(tc.fstype, tc.options)
			if tc.wantErr {
				if err == nil {
					t.Fatal("no error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			args, log := makeAIXMountArgs("src", "dst", fstype, options, tc.sensitive, nil)
			if got := strings.Join(args, " "); got != tc.want {
				t.Errorf("arguments %q, want %q", got, tc.want)
			}
			if tc.wantLog == "" {
				tc.wantLog = tc.want
			}
			if log != tc.wantLog {
				t.Errorf("logged arguments %q, want %q", log, tc.wantLog)
			}
		})
	}
}

// TestBindMount makes real mounts.
func TestBindMount(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("needs root")
	}
	t.Setenv("LANG", "en_US") // the default on AIX
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mounter := New("")
	path := func(name string) string { return filepath.Join(tmp, name) }
	for _, dir := range []string{"src", "src/sub", "a b", "ro", "chain"} {
		if err := os.Mkdir(path(dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"src/file", "file"} {
		if err := os.WriteFile(path(file), []byte(file), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(path("a b"), path("link")); err != nil {
		t.Fatal(err)
	}

	checkMounted := func(name string, want bool) {
		t.Helper()
		if got, err := mounter.IsMountPoint(path(name)); err != nil || got != want {
			t.Errorf("IsMountPoint(%s) = %v, %v, want %v", name, got, err, want)
		}
		if got, err := mounter.IsLikelyNotMountPoint(path(name)); err != nil || got != !want {
			t.Errorf("IsLikelyNotMountPoint(%s) = %v, %v, want %v", name, got, err, !want)
		}
	}
	mount := func(source, target string, options ...string) {
		t.Helper()
		if err := mounter.Mount(path(source), path(target), "", append([]string{"bind"}, options...)); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := mounter.Unmount(path(target)); err != nil {
				t.Error(err)
			}
			checkMounted(target, false)
		})
		checkMounted(target, true)
	}

	if _, err := mounter.IsLikelyNotMountPoint(path("missing")); !os.IsNotExist(err) {
		t.Errorf("IsLikelyNotMountPoint of a missing path: %v, want a not-exist error", err)
	}
	checkMounted("src", false)
	checkMounted("link", false)

	mount("src", "link") // through a symlink
	checkMounted("a b", true)
	checkMounted("src", false)
	mount("src/file", "file")
	mount("src", "ro", "ro", "nosuid", "nodev")
	mount("a b", "chain")

	if data, err := os.ReadFile(path("file")); err != nil || string(data) != "src/file" {
		t.Errorf("bind mounted file: %q, %v", data, err)
	}
	if err := os.WriteFile(path("ro/new"), nil, 0644); err == nil {
		t.Error("could write to a read-only bind mount")
	}
	if err := os.WriteFile(path("chain/new"), nil, 0644); err != nil {
		t.Error(err)
	}

	refs, err := mounter.GetMountRefs(path("src"))
	if want := []string{path("a b"), path("ro"), path("chain")}; err != nil || !reflect.DeepEqual(refs, want) {
		t.Errorf("GetMountRefs = %v, %v, want %v", refs, err, want)
	}

	// src is not mounted, but umount would find it as what is mounted on ro.
	if err := mounter.Unmount(path("src")); err != nil {
		t.Errorf("unmount of a path that is not mounted: %v", err)
	}
	// Mounted on by chain.
	if err := mounter.Unmount(path("a b")); err == nil {
		t.Error("no error for the unmount of a busy mount")
	}
	checkMounted("a b", true)

	if err := mounter.Mount("tmpfs", path("src/sub"), "tmpfs", nil); err == nil {
		t.Error("no error for a tmpfs mount")
	}

	table, err := mounter.List()
	if err != nil {
		t.Fatal(err)
	}
	if table[0].Path != "/" || table[0].Type != "jfs2" {
		t.Errorf("first mount is %+v", table[0])
	}
	for _, mp := range table {
		if mp.Path == path("ro") {
			if want := []string{"ro", "nodev", "nosuid"}; mp.Device != path("src") || !reflect.DeepEqual(mp.Opts, want) {
				t.Errorf("read-only mount is %+v", mp)
			}
		}
	}
}

func TestCleanupMountPointAIX(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("needs root")
	}
	tmp := t.TempDir()
	src, dst := filepath.Join(tmp, "src"), filepath.Join(tmp, "dst")
	for _, dir := range []string{src, dst} {
		if err := os.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(src, "keep"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	mounter := New("")
	if err := mounter.Mount(src, dst, "", []string{"bind"}); err != nil {
		t.Fatal(err)
	}
	if err := CleanupMountPoint(dst, mounter, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Errorf("mount point still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(src, "keep")); err != nil {
		t.Errorf("source was changed: %v", err)
	}
}

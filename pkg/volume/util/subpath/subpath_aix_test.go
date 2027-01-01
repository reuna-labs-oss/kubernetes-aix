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

package subpath

import (
	"os"
	"path/filepath"
	"testing"

	"k8s.io/mount-utils"
)

// replacingMounter replaces a directory just before it is mounted, as a user
// who can write to the volume might.
type replacingMounter struct {
	mount.Interface
	replace func() error
}

func (m *replacingMounter) Mount(source, target, fstype string, options []string) error {
	if err := m.replace(); err != nil {
		return err
	}
	return m.Interface.Mount(source, target, fstype, options)
}

func TestBindMountFD(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("needs root")
	}
	for _, attack := range []bool{false, true} {
		for _, name := range []string{"dir", "file"} {
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			volume, secret, podDir := filepath.Join(base, "volume"), filepath.Join(base, "secret"), filepath.Join(base, "pod")
			for _, dir := range []string{"volume/dir", "secret/dir", "pod"} {
				if err := os.MkdirAll(filepath.Join(base, dir), 0755); err != nil {
					t.Fatal(err)
				}
			}
			for _, file := range []string{"volume/file", "volume/dir/data", "secret/file", "secret/dir/data"} {
				if err := os.WriteFile(filepath.Join(base, file), []byte(file), 0644); err != nil {
					t.Fatal(err)
				}
			}

			mounter := &replacingMounter{Interface: mount.New(""), replace: func() error {
				if !attack {
					return nil
				}
				if err := os.Rename(volume, volume+".old"); err != nil {
					return err
				}
				return os.Symlink(secret, volume)
			}}
			sp := New(mounter)
			target, _, err := sp.PrepareSafeSubpath(Subpath{
				Path:          filepath.Join(volume, name),
				VolumeName:    "vol",
				VolumePath:    volume,
				PodDir:        podDir,
				ContainerName: "c",
			})
			if attack {
				if err == nil {
					t.Errorf("%s: mounted a path that was replaced", name)
				}
			} else if err != nil {
				t.Errorf("%s: %v", name, err)
			} else {
				file, want := target, "volume/file"
				if name == "dir" {
					file, want = filepath.Join(target, "data"), "volume/dir/data"
				}
				if data, err := os.ReadFile(file); err != nil || string(data) != want {
					t.Errorf("%s: read %q, %v, want %q", name, data, err, want)
				}
				if err := sp.CleanSubPaths(podDir, "vol"); err != nil {
					t.Errorf("%s: %v", name, err)
				}
			}
			if entries, err := os.ReadDir(podDir); err != nil || len(entries) != 0 {
				t.Errorf("%s: pod directory has %v, %v after the cleanup", name, entries, err)
			}
			mps, err := mounter.List()
			if err != nil {
				t.Fatal(err)
			}
			for _, mp := range mps {
				if mount.PathWithinBase(mp.Path, base) {
					t.Errorf("%s: %s is still mounted", name, mp.Path)
				}
			}
		}
	}
}

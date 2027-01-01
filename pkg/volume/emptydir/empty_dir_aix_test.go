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

package emptydir

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/mount-utils"

	"k8s.io/kubernetes/pkg/volume"
	volumetest "k8s.io/kubernetes/pkg/volume/testing"
)

// TestMediumMemory checks that a secret can be set up without a tmpfs, and that
// a pod that asks for memory itself gets an error instead of a disk.
func TestMediumMemory(t *testing.T) {
	tests := []struct {
		volName string
		wantErr string
	}{
		{volName: "wrapped_secret"},
		{volName: "cache", wantErr: "not supported on AIX"},
	}
	for _, tc := range tests {
		t.Run(tc.volName, func(t *testing.T) {
			root := t.TempDir()
			plugMgr := volume.VolumePluginMgr{}
			if err := plugMgr.InitPlugins(ProbeVolumePlugins(), nil, volumetest.NewFakeVolumeHost(t, root, nil, nil)); err != nil {
				t.Fatal(err)
			}
			plug, err := plugMgr.FindPluginByName(emptyDirPluginName)
			if err != nil {
				t.Fatal(err)
			}
			pod := &v1.Pod{ObjectMeta: metav1.ObjectMeta{UID: types.UID("poduid")}}
			spec := volume.NewSpecFromVolume(&v1.Volume{
				Name:         tc.volName,
				VolumeSource: v1.VolumeSource{EmptyDir: &v1.EmptyDirVolumeSource{Medium: v1.StorageMediumMemory}},
			})
			mounter := mount.New("")
			vol, err := plug.(*emptyDirPlugin).newMounterInternal(spec, pod, mounter, &realMountDetector{mounter})
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(root, "volume")
			gid := int64(1234)
			err = vol.SetUpAt(dir, volume.MounterArgs{FsGroup: &gid})
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("got error %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(dir)
			if err != nil {
				t.Fatal(err)
			}
			if want := os.ModeDir | os.ModeSetgid | 0777; info.Mode() != want {
				t.Errorf("mode is %v, want %v", info.Mode(), want)
			}
		})
	}
}

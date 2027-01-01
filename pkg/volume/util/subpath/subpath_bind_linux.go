//go:build linux
// +build linux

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
	"fmt"
	"os"

	"golang.org/x/sys/unix"
	"k8s.io/klog/v2"
	"k8s.io/mount-utils"
)

// openPathFlags opens a file only to refer to it.
const openPathFlags = unix.O_PATH

// bindMountFD bind-mounts the file or directory that fd refers to over target.
// It mounts /proc/<pid of kubelet>/fd/<fd>, which a user can't change to point
// to a bad place.
func bindMountFD(mounter mount.Interface, fd int, path, target string) error {
	kubeletPid := os.Getpid()
	mountSource := fmt.Sprintf("/proc/%d/fd/%v", kubeletPid, fd)

	options := []string{"bind"}
	mountFlags := []string{"--no-canonicalize"}
	klog.V(5).Infof("bind mounting %q at %q", mountSource, target)
	return mounter.MountSensitiveWithoutSystemdWithMountFlags(mountSource, target, "" /*fstype*/, options, nil /* sensitiveOptions */, mountFlags)
}

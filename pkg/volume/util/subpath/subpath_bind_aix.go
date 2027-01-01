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
	"fmt"

	"golang.org/x/sys/unix"
	"k8s.io/klog/v2"
	"k8s.io/mount-utils"
)

// openPathFlags opens a file only to refer to it. AIX has no O_PATH;
// O_NONBLOCK prevents hangs on a fifo.
const openPathFlags = unix.O_RDONLY | unix.O_NONBLOCK

// bindMountFD bind-mounts the file or directory that fd refers to over target.
//
// AIX cannot mount what a file descriptor refers to, so a user could replace a
// part of path after it was opened. Nothing uses the mount before this function
// returns, so look at what was mounted: a bind mount keeps the device and inode
// of its source. The caller unmounts the target if there is an error.
func bindMountFD(mounter mount.Interface, fd int, path, target string) error {
	klog.V(5).Infof("bind mounting %q at %q", path, target)
	if err := mounter.Mount(path, target, "" /*fstype*/, []string{"bind"}); err != nil {
		return err
	}
	var opened, mounted unix.Stat_t
	if err := unix.Fstat(fd, &opened); err != nil {
		return fmt.Errorf("error running fstat on %s: %w", path, err)
	}
	if err := unix.Lstat(target, &mounted); err != nil {
		return fmt.Errorf("error running lstat on %s: %w", target, err)
	}
	if opened.Dev != mounted.Dev || opened.Ino != mounted.Ino {
		return fmt.Errorf("%s was replaced while it was mounted", path)
	}
	return nil
}

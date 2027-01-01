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
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"k8s.io/klog/v2"
)

const (
	mountCommand  = "/usr/sbin/mount"
	umountCommand = "/usr/sbin/umount"

	// namefs is the AIX file system that mounts a directory or a file over
	// another one: a bind mount. Like a plain bind mount on Linux it does not
	// include what is mounted below the source.
	namefs = "namefs"

	// statFlagMount is FS_MOUNT in the st_flag of a struct stat: the file is
	// the root of a mount. It is set for namefs mounts too, although these
	// keep the st_dev and st_ino of their source.
	statFlagMount = 0x1
)

// Mounter implements mount.Interface for AIX.
type Mounter struct {
	mounterPath string
}

// New returns a mount.Interface for the current system.
// mounterPath is not used: AIX needs no alternative to /usr/sbin/mount.
func New(mounterPath string) Interface {
	return &Mounter{
		mounterPath: mounterPath,
	}
}

// Mount mounts source to target as fstype with given options. With the option
// "bind", or with the type "namefs", it makes a namefs mount.
func (mounter *Mounter) Mount(source string, target string, fstype string, options []string) error {
	return mounter.MountSensitive(source, target, fstype, options, nil)
}

// MountSensitive is the same as Mount() but never logs sensitiveOptions.
func (mounter *Mounter) MountSensitive(source string, target string, fstype string, options []string, sensitiveOptions []string) error {
	return mounter.MountSensitiveWithoutSystemdWithMountFlags(source, target, fstype, options, sensitiveOptions, nil /* mountFlags */)
}

// MountSensitiveWithoutSystemd is the same as MountSensitive() on AIX.
func (mounter *Mounter) MountSensitiveWithoutSystemd(source string, target string, fstype string, options []string, sensitiveOptions []string) error {
	return mounter.MountSensitiveWithoutSystemdWithMountFlags(source, target, fstype, options, sensitiveOptions, nil /* mountFlags */)
}

// MountSensitiveWithoutSystemdWithMountFlags is the same as MountSensitive() with additional flags for the mount command.
func (mounter *Mounter) MountSensitiveWithoutSystemdWithMountFlags(source string, target string, fstype string, options []string, sensitiveOptions []string, mountFlags []string) error {
	fstype, options, err := aixMountType(fstype, options)
	if err != nil {
		return fmt.Errorf("cannot mount %s on %s: %w", source, target, err)
	}

	// The mount table must hold the real paths, because that is what Unmount
	// and GetMountRefs look for.
	target, err = filepath.EvalSymlinks(target)
	if err != nil {
		return fmt.Errorf("cannot mount %s: %w", source, err)
	}
	if fstype == namefs {
		if source, err = filepath.EvalSymlinks(source); err != nil {
			return fmt.Errorf("cannot mount on %s: %w", target, err)
		}
		if !filepath.IsAbs(source) || !filepath.IsAbs(target) {
			return fmt.Errorf("cannot mount %s on %s: the paths must be absolute", source, target)
		}
	}

	args, logArgs := makeAIXMountArgs(source, target, fstype, options, sensitiveOptions, mountFlags)
	klog.V(4).Infof("Mounting cmd (%s) with arguments (%s)", mountCommand, logArgs)
	if output, err := runInCLocale(mountCommand, args...); err != nil {
		klog.Errorf("Mount failed: %v\nMounting command: %s\nMounting arguments: %s\nOutput: %s\n", err, mountCommand, logArgs, output)
		return fmt.Errorf("mount failed: %v\nMounting command: %s\nMounting arguments: %s\nOutput: %s",
			err, mountCommand, logArgs, output)
	}
	return nil
}

// aixMountType translates the file system type and options of a caller that
// knows the Linux mount command into those of AIX. It returns an error for
// what AIX does not have, instead of mounting something else.
func aixMountType(fstype string, options []string) (string, []string, error) {
	bind := fstype == namefs
	var aixOptions []string
	for _, option := range options {
		switch option {
		case "bind":
			bind = true
		case "rbind":
			return "", nil, fmt.Errorf("AIX has no recursive bind mounts")
		case "noexec":
			return "", nil, fmt.Errorf("AIX has no mount option %q", option)
		case "", "defaults", "_netdev":
			// No meaning on AIX, and nothing is lost without them.
		default:
			aixOptions = append(aixOptions, option)
		}
	}
	if bind {
		for _, option := range aixOptions {
			switch option {
			case "ro", "rw", "nosuid", "nodev":
			default:
				// The mount command ignores options that namefs does not know.
				return "", nil, fmt.Errorf("AIX does not support the option %q for bind mounts", option)
			}
		}
		return namefs, aixOptions, nil
	}
	switch fstype {
	case "tmpfs", "hugetlbfs":
		return "", nil, fmt.Errorf("AIX has no %s file system", fstype)
	}
	return fstype, aixOptions, nil
}

// makeAIXMountArgs makes the arguments of the mount command, and the same as a
// string for the log without the sensitive options:
//
//	mount [$mountFlags] [-v $fstype] [-o $options] [$source] $target
func makeAIXMountArgs(source, target, fstype string, options, sensitiveOptions, mountFlags []string) ([]string, string) {
	args := append([]string{}, mountFlags...)
	if fstype != "" {
		args = append(args, "-v", fstype)
	}
	logArgs := append([]string{}, args...)
	if len(options)+len(sensitiveOptions) > 0 {
		all := append(append([]string{}, options...), sensitiveOptions...)
		args = append(args, "-o", strings.Join(all, ","))
		logArgs = append(logArgs, "-o", sanitizedOptionsForLogging(options, sensitiveOptions))
	}
	if source != "" {
		args = append(args, source)
		logArgs = append(logArgs, source)
	}
	args = append(args, target)
	logArgs = append(logArgs, target)
	return args, strings.Join(logArgs, " ")
}

// runInCLocale runs a command, whose messages would otherwise depend on the
// locale, and returns its output.
func runInCLocale(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	output, err := cmd.CombinedOutput()
	return string(output), err
}

// Unmount unmounts the target. It is not an error if nothing is mounted there.
func (mounter *Mounter) Unmount(target string) error {
	klog.V(4).Infof("Unmounting %s", target)
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		if os.IsNotExist(err) {
			return err
		}
		// A stale mount cannot be looked at, but its parent can.
		parent, parentErr := filepath.EvalSymlinks(filepath.Dir(target))
		if parentErr != nil {
			return err
		}
		realTarget = filepath.Join(parent, filepath.Base(target))
	}

	// umount also takes the name of a device or of any other mounted object,
	// so make sure that it cannot find anything but the target.
	mountPoints, err := mounter.List()
	if err != nil {
		return err
	}
	mounted := false
	for i := range mountPoints {
		if mountPoints[i].Path == realTarget {
			mounted = true
			break
		}
	}
	if !mounted {
		klog.V(4).Infof("ignoring unmount of %s: not mounted", target)
		return nil
	}

	if output, err := runInCLocale(umountCommand, realTarget); err != nil {
		return fmt.Errorf("unmount failed: %v\nUnmounting arguments: %s\nOutput: %s", err, realTarget, output)
	}
	return nil
}

// List returns a list of all mounted filesystems, oldest first.
func (*Mounter) List() ([]MountPoint, error) {
	buf, count, err := queryMountTable()
	if err != nil {
		return nil, err
	}
	return parseMountTable(buf, count)
}

// IsLikelyNotMountPoint determines if a file or directory is not a mount
// point. On AIX the answer is exact, for bind mounts too.
func (mounter *Mounter) IsLikelyNotMountPoint(file string) (bool, error) {
	stat, err := os.Stat(file)
	if err != nil {
		return true, err
	}
	return stat.Sys().(*syscall.Stat_t).Flag&statFlagMount == 0, nil
}

// CanSafelySkipMountPointCheck returns true, because Unmount does not fail if
// nothing is mounted on its target.
func (mounter *Mounter) CanSafelySkipMountPointCheck() bool {
	return true
}

// IsMountPoint determines if a file or directory is a mount point.
func (mounter *Mounter) IsMountPoint(file string) (bool, error) {
	notMnt, err := mounter.IsLikelyNotMountPoint(file)
	if err != nil {
		return false, err
	}
	return !notMnt, nil
}

// GetMountRefs finds all mount points that show the same directory or file as
// pathname, which does not have to be a mount point itself.
func (mounter *Mounter) GetMountRefs(pathname string) ([]string, error) {
	pathExists, pathErr := PathExists(pathname)
	if !pathExists {
		return []string{}, nil
	} else if IsCorruptedMnt(pathErr) {
		klog.Warningf("GetMountRefs found corrupted mount at %s, treating as unmounted path", pathname)
		return []string{}, nil
	} else if pathErr != nil {
		return nil, fmt.Errorf("error checking path %s: %v", pathname, pathErr)
	}
	realpath, err := filepath.EvalSymlinks(pathname)
	if err != nil {
		return nil, err
	}
	mountPoints, err := mounter.List()
	if err != nil {
		return nil, err
	}
	return findMountRefs(mountPoints, realpath), nil
}

// findMountRefs returns the mount points, other than realpath, that show the
// same directory or file as realpath.
func findMountRefs(mountPoints []MountPoint, realpath string) []string {
	origin, rel := mountOrigin(mountPoints, realpath)
	refs := []string{}
	for i := range mountPoints {
		if mountPoints[i].Path == realpath {
			continue
		}
		o, r := i, "."
		if mountPoints[i].Type == namefs {
			o, r = mountOrigin(mountPoints[:i], mountPoints[i].Device)
		}
		if o == origin && r == rel {
			refs = append(refs, mountPoints[i].Path)
		}
	}
	return refs
}

// mountOrigin follows path through the bind mounts it is on. It returns the
// index of the mount that holds the data, or -1, and the path relative to it.
// mountPoints must be ordered from the oldest to the newest: a bind mount shows
// what was at its source when it was made.
func mountOrigin(mountPoints []MountPoint, path string) (int, string) {
	for {
		found, rel := -1, path
		for i := range mountPoints {
			if !PathWithinBase(path, mountPoints[i].Path) {
				continue
			}
			if found >= 0 && len(mountPoints[i].Path) < len(mountPoints[found].Path) {
				continue
			}
			if r, err := filepath.Rel(mountPoints[i].Path, path); err == nil {
				found, rel = i, r
			}
		}
		if found < 0 || mountPoints[found].Type != namefs {
			return found, rel
		}
		path = filepath.Join(mountPoints[found].Device, rel)
		mountPoints = mountPoints[:found]
	}
}

// formatAndMountSensitive mounts a disk that is formatted already.
func (mounter *SafeFormatAndMount) formatAndMountSensitive(source string, target string, fstype string, options []string, sensitiveOptions []string, formatOptions []string) error {
	if err := mounter.MountSensitive(source, target, fstype, options, sensitiveOptions); err != nil {
		return NewMountError(UnknownMountError, "failed to mount %s (an unformatted volume must be formatted first, which is not implemented on AIX): %v", source, err)
	}
	return nil
}

func (mounter *SafeFormatAndMount) diskLooksUnformatted(disk string) (bool, error) {
	return false, fmt.Errorf("cannot tell if %s is formatted: not implemented on AIX", disk)
}

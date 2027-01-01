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
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

// golang.org/x/sys/unix does not wrap mntctl(2), so bind it the way that
// package binds libc functions without cgo.

//go:cgo_import_dynamic libc_mntctl mntctl "libc.a/shr_64.o"
//go:linkname libc_mntctl libc_mntctl
var libc_mntctl uintptr

//go:linkname syscall6 syscall.syscall6
func syscall6(trap, nargs, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err syscall.Errno)

const (
	// mctlQuery is MCTL_QUERY: return the mount table.
	mctlQuery = 2

	// Offsets in the struct vmount of a 64-bit process.
	vmountLength     = 4
	vmountGfsType    = 40
	vmountData       = 44 // array of {int16 offset, int16 size}
	vmountHeaderSize = 68

	// Indexes into the data array.
	vmtObject = 0
	vmtStub   = 1
	vmtHost   = 2
	vmtArgs   = 5
)

// gfsTypeNames maps the file system type numbers of AIX to names as in
// /etc/vfs.
var gfsTypeNames = map[uint32]string{
	0:  "jfs2",
	1:  "namefs",
	2:  "nfs",
	3:  "jfs",
	5:  "cdrfs",
	6:  "procfs",
	16: "sfs",
	17: "cachefs",
	18: "nfs3",
	19: "autofs",
	32: "vxfs",
	34: "udfs",
	35: "nfs4",
	37: "cifs",
	39: "ahafs",
	40: "stnfs",
}

// queryMountTable returns the mount table as an array of struct vmount and
// the number of its entries.
func queryMountTable() ([]byte, int, error) {
	// The table can grow between two calls, so retry with the size that the
	// kernel asks for.
	buf := make([]byte, 16*1024)
	for i := 0; i < 10; i++ {
		r, _, errno := syscall6(uintptr(unsafe.Pointer(&libc_mntctl)), 3,
			mctlQuery, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])), 0, 0, 0)
		n := int32(r)
		switch {
		case n < 0:
			return nil, 0, os.NewSyscallError("mntctl", errno)
		case n > 0:
			return buf, int(n), nil
		}
		// 0: the buffer is too small, and its first word is the size needed.
		buf = make([]byte, int(binary.BigEndian.Uint32(buf))+4096)
	}
	return nil, 0, fmt.Errorf("mntctl: the mount table keeps growing")
}

// parseMountTable decodes the count entries of a mount table, oldest first.
func parseMountTable(buf []byte, count int) ([]MountPoint, error) {
	mps := make([]MountPoint, 0, count)
	for i := 0; i < count; i++ {
		if len(buf) < vmountHeaderSize {
			return nil, fmt.Errorf("mount table entry %d is truncated", i)
		}
		length := int(binary.BigEndian.Uint32(buf[vmountLength:]))
		if length < vmountHeaderSize || length > len(buf) {
			return nil, fmt.Errorf("mount table entry %d has an invalid length %d", i, length)
		}
		entry := buf[:length]
		buf = buf[length:]

		field := func(index int) (string, error) {
			offset := int(binary.BigEndian.Uint16(entry[vmountData+4*index:]))
			size := int(binary.BigEndian.Uint16(entry[vmountData+4*index+2:]))
			if offset+size > len(entry) {
				return "", fmt.Errorf("mount table entry %d has field %d out of bounds", i, index)
			}
			value, _, _ := bytes.Cut(entry[offset:offset+size], []byte{0})
			return string(value), nil
		}
		var values [vmtArgs + 1]string
		for _, index := range []int{vmtObject, vmtStub, vmtHost, vmtArgs} {
			value, err := field(index)
			if err != nil {
				return nil, err
			}
			values[index] = value
		}

		gfsType := binary.BigEndian.Uint32(entry[vmountGfsType:])
		fstype, ok := gfsTypeNames[gfsType]
		if !ok {
			fstype = fmt.Sprintf("gfs%d", gfsType)
		}
		mp := MountPoint{Device: values[vmtObject], Path: values[vmtStub], Type: fstype}
		// Local mounts have "-" as their host.
		if host := values[vmtHost]; host != "" && host != "-" {
			mp.Device = host + ":" + mp.Device
		}
		if values[vmtArgs] != "" {
			mp.Opts = strings.Split(values[vmtArgs], ",")
		}
		mps = append(mps, mp)
	}
	return mps, nil
}

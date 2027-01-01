//go:build aix && ppc64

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

package aixstats

import (
	"encoding/binary"
	"fmt"
	"sync"
	"syscall"
	"unsafe"
)

// Bind libperfstat without cgo, the way golang.org/x/sys/unix binds libc.
// vmstat, which this package runs, needs that library too.

//go:cgo_import_dynamic libperfstat_cpu_total perfstat_cpu_total "libperfstat.a/shr_64.o"
//go:linkname libperfstat_cpu_total libperfstat_cpu_total
var libperfstat_cpu_total uintptr

//go:linkname syscall6 syscall.syscall6
func syscall6(trap, nargs, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err syscall.Errno)

const (
	// The size of perfstat_cpu_total_t and the offsets of its fields that count
	// the clock ticks of all logical CPUs in user and in system mode.
	perfstatCPUTotalSize = 696
	perfstatCPUTotalUser = 80
	perfstatCPUTotalSys  = 88
)

var perfstatMutex sync.Mutex

// cpuTicks returns the clock ticks that the logical CPUs of the node have spent
// in user and in system mode since it booted.
func cpuTicks() (user, system uint64, err error) {
	perfstatMutex.Lock()
	defer perfstatMutex.Unlock()
	buf := make([]byte, perfstatCPUTotalSize)
	r, _, errno := syscall6(uintptr(unsafe.Pointer(&libperfstat_cpu_total)), 4,
		0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 1, 0, 0)
	if n := int32(r); n != 1 {
		return 0, 0, fmt.Errorf("perfstat_cpu_total returned %d: %w", n, errno)
	}
	return binary.BigEndian.Uint64(buf[perfstatCPUTotalUser:]), binary.BigEndian.Uint64(buf[perfstatCPUTotalSys:]), nil
}

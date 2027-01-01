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
	"sync"
	"time"
)

// clockTick is the unit in which AIX counts CPU time: sysconf(_SC_CLK_TCK) is 100.
const clockTick = 10 * time.Millisecond

// minCPUInterval is the shortest time over which a CPU usage rate is computed.
// Over less than that, the clock ticks are too coarse.
const minCPUInterval = 5 * time.Second

// CPUUsage is the CPU use of the node. Like the number of CPUs in MachineInfo,
// it is in terms of logical CPUs.
type CPUUsage struct {
	// User and System are the CPU time since the node booted, in nanoseconds.
	User, System uint64
	// NanoCores is the recent rate of use, or nil if it is not known yet.
	NanoCores *uint64
}

// CPUMeter reads the CPU use of the node. It keeps an earlier reading, from which
// it computes the rate.
type CPUMeter struct {
	read func() (user, system uint64, err error)

	mu        sync.Mutex
	lastTime  time.Time
	lastTotal uint64
	nanoCores *uint64
}

// Usage returns the CPU use at the time now.
func (m *CPUMeter) Usage(now time.Time) (CPUUsage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	user, system, err := m.read()
	if err != nil {
		return CPUUsage{}, err
	}
	usage := CPUUsage{User: user * uint64(clockTick), System: system * uint64(clockTick)}
	total := usage.User + usage.System
	elapsed := now.Sub(m.lastTime)
	switch {
	case m.lastTime.IsZero() || total < m.lastTotal || elapsed < 0:
		m.lastTime, m.lastTotal, m.nanoCores = now, total, nil
	case elapsed >= minCPUInterval:
		rate := uint64(float64(total-m.lastTotal) / elapsed.Seconds())
		m.lastTime, m.lastTotal, m.nanoCores = now, total, &rate
	}
	usage.NanoCores = m.nanoCores
	return usage, nil
}

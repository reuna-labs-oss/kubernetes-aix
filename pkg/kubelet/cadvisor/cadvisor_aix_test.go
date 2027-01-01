//go:build aix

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

package cadvisor

import (
	"testing"
	"time"

	cadvisorapiv2 "github.com/google/cadvisor/info/v2"
	"k8s.io/klog/v2"
)

// TestNodeStats reads the stats of the machine that runs the test. The eviction
// manager needs all of them.
func TestNodeStats(t *testing.T) {
	c, err := New(klog.Background(), nil, t.TempDir(), nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	infos, err := c.ContainerInfoV2("/", cadvisorapiv2.RequestOptions{})
	if err != nil {
		t.Fatal(err)
	}
	root := infos["/"]
	if !root.Spec.HasMemory || len(root.Stats) != 1 || root.Stats[0].Memory == nil {
		t.Fatalf("no memory stats: %+v", root)
	}
	limit, memory := root.Spec.Memory.Limit, root.Stats[0].Memory
	if memory.RSS == 0 || memory.RSS > memory.WorkingSet || memory.WorkingSet > memory.Usage || memory.Usage >= limit {
		t.Errorf("implausible memory stats: limit %d, usage %d, working set %d, RSS %d", limit, memory.Usage, memory.WorkingSet, memory.RSS)
	}

	if !root.Spec.HasCpu || root.Stats[0].Cpu == nil {
		t.Fatalf("no CPU stats: %+v", root)
	}
	// Keep one CPU busy: the usage has to grow by about that.
	before := root.Stats[0]
	for time.Since(before.Timestamp) < 6*time.Second {
	}
	infos, err = c.ContainerInfoV2("/", cadvisorapiv2.RequestOptions{})
	if err != nil {
		t.Fatal(err)
	}
	after := infos["/"].Stats[0]
	elapsed := after.Timestamp.Sub(before.Timestamp)
	mi, err := c.MachineInfo()
	if err != nil {
		t.Fatal(err)
	}
	used, capacity := time.Duration(after.Cpu.Usage.Total-before.Cpu.Usage.Total), elapsed*time.Duration(mi.NumCores)
	if used < elapsed/2 || used > capacity+capacity/10 {
		t.Errorf("implausible CPU usage: %v in %v on %d CPUs", used, elapsed, mi.NumCores)
	}
	if after.CpuInst == nil || after.CpuInst.Usage.Total < 5e8 || after.CpuInst.Usage.Total > uint64(mi.NumCores)*11e8 {
		t.Errorf("implausible CPU usage rate: %+v", after.CpuInst)
	}

	fs, err := c.RootFsInfo()
	if err != nil {
		t.Fatal(err)
	}
	if fs.Capacity == 0 || fs.Available == 0 || fs.Available+fs.Usage > fs.Capacity {
		t.Errorf("implausible file system stats: %+v", fs)
	}
	if fs.Inodes == nil || fs.InodesFree == nil || *fs.InodesFree == 0 || *fs.InodesFree > *fs.Inodes {
		t.Errorf("implausible inode stats: %+v", fs)
	}
}

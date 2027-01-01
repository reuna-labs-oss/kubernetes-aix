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
	"errors"
	"testing"
	"time"
)

func TestCPUMeter(t *testing.T) {
	var user, system uint64
	var readErr error
	m := &CPUMeter{read: func() (uint64, uint64, error) { return user, system, readErr }}
	start := time.Now()
	const unknown = -1
	for _, step := range []struct {
		name         string
		after        time.Duration // since start
		user, system uint64        // clock ticks
		want         int64         // nanocores
	}{
		{"first reading", 0, 1000, 500, unknown},
		{"too soon", time.Second, 1100, 500, unknown},
		{"one and a half CPUs for 10 s", 10 * time.Second, 2000, 1000, 1_500_000_000},
		{"too soon, the last rate stays", 11 * time.Second, 2000, 1000, 1_500_000_000},
		{"idle", 20 * time.Second, 2000, 1000, 0},
		{"the counter went back", 30 * time.Second, 100, 100, unknown},
		{"a quarter of a CPU", 40 * time.Second, 300, 150, 250_000_000},
		{"the clock went back", 35 * time.Second, 300, 150, unknown},
	} {
		user, system = step.user, step.system
		usage, err := m.Usage(start.Add(step.after))
		if err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if usage.User != step.user*10_000_000 || usage.System != step.system*10_000_000 {
			t.Errorf("%s: got user %d and system %d ns", step.name, usage.User, usage.System)
		}
		got := int64(unknown)
		if usage.NanoCores != nil {
			got = int64(*usage.NanoCores)
		}
		if got != step.want {
			t.Errorf("%s: got %d nanocores, want %d", step.name, got, step.want)
		}
	}

	readErr = errors.New("failed")
	if _, err := m.Usage(start.Add(time.Minute)); !errors.Is(err, readErr) {
		t.Errorf("got error %v, want %v", err, readErr)
	}
}

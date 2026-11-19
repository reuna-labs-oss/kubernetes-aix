//go:build aix

/*
Copyright 2026 The Kubernetes Authors.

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

package kubelet

import (
	"testing"

	v1 "k8s.io/api/core/v1"
	"k8s.io/kubernetes/pkg/kubelet/lifecycle"
)

// The AIX kubelet must refuse a Linux pod before any other handler sees it.
func TestPlatformPodAdmitHandlersAIX(t *testing.T) {
	handlers := platformPodAdmitHandlers()
	if len(handlers) == 0 {
		t.Fatal("no platform admit handlers on aix")
	}
	pod := &v1.Pod{Spec: v1.PodSpec{Containers: []v1.Container{{Name: "c", Image: "i"}}}}
	got := handlers[0].Admit(&lifecycle.PodAdmitAttributes{Pod: pod})
	if got.Admit || got.Reason != lifecycle.NotAIXPodReason {
		t.Errorf("Admit = %+v, want a %s rejection", got, lifecycle.NotAIXPodReason)
	}
}

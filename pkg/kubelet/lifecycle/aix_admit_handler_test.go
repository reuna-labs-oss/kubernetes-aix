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

package lifecycle

import (
	"strings"
	"testing"

	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
)

func TestAIXPodAdmitHandler(t *testing.T) {
	pod := func(hostNetwork bool, runtimeClass *string) *v1.Pod {
		return &v1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "ns"},
			Spec: v1.PodSpec{
				HostNetwork:      hostNetwork,
				RuntimeClassName: runtimeClass,
				Containers:       []v1.Container{{Name: "c", Image: "i"}},
			},
		}
	}
	for _, tc := range []struct {
		name        string
		pod         *v1.Pod
		admit       bool
		messageHas  []string
		messageNots []string
	}{
		{name: "wpar", pod: pod(true, ptr.To(AIXWPARRuntimeClass)), admit: true},
		{name: "host", pod: pod(true, ptr.To(AIXHostRuntimeClass)), admit: true},
		{
			name:        "pod network",
			pod:         pod(false, ptr.To(AIXWPARRuntimeClass)),
			messageHas:  []string{"spec.hostNetwork is not true"},
			messageNots: []string{"runtimeClassName is \"", "is not set"},
		},
		{
			name:        "no runtime class",
			pod:         pod(true, nil),
			messageHas:  []string{"spec.runtimeClassName is not set"},
			messageNots: []string{"hostNetwork is not true"},
		},
		{
			name:       "empty runtime class",
			pod:        pod(true, ptr.To("")),
			messageHas: []string{"spec.runtimeClassName is not set"},
		},
		{
			name:       "linux runtime class",
			pod:        pod(true, ptr.To("runc")),
			messageHas: []string{`spec.runtimeClassName is "runc"`},
		},
		{
			// e.g. a tolerate-everything CSI node DaemonSet with no OS selector
			name:       "linux daemonset pod",
			pod:        pod(false, nil),
			messageHas: []string{"spec.hostNetwork is not true and spec.runtimeClassName is not set"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, op := range []Operation{AddOperation, ResizeOperation} {
				got := NewAIXPodAdmitHandler().Admit(&PodAdmitAttributes{Pod: tc.pod, Operation: op})
				if got.Admit != tc.admit {
					t.Fatalf("%s: Admit = %v, want %v (%s)", op, got.Admit, tc.admit, got.Message)
				}
				if tc.admit {
					if got.Reason != "" || got.Message != "" {
						t.Errorf("%s: admitted with reason %q, message %q", op, got.Reason, got.Message)
					}
					continue
				}
				if got.Reason != NotAIXPodReason {
					t.Errorf("%s: Reason = %q, want %q", op, got.Reason, NotAIXPodReason)
				}
				for _, s := range tc.messageHas {
					if !strings.Contains(got.Message, s) {
						t.Errorf("%s: Message %q does not contain %q", op, got.Message, s)
					}
				}
				for _, s := range tc.messageNots {
					if strings.Contains(got.Message, s) {
						t.Errorf("%s: Message %q contains %q", op, got.Message, s)
					}
				}
			}
		})
	}
}

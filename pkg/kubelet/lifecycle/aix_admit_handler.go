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
	"fmt"
	"strings"
)

const (
	// AIXWPARRuntimeClass is the RuntimeClass that runs a pod in an AIX
	// workload partition.
	AIXWPARRuntimeClass = "aix-wpar"
	// AIXHostRuntimeClass is the RuntimeClass that runs a pod directly on the
	// AIX host.
	AIXHostRuntimeClass = "aix-host"

	// NotAIXPodReason is the reason an AIX kubelet gives when it refuses a pod
	// that was not written for AIX.
	NotAIXPodReason = "NotAIXPod"
)

// aixPodAdmitHandler refuses every pod that is not an AIX pod: one with
// spec.hostNetwork true and spec.runtimeClassName aix-wpar or aix-host.
//
// The cluster keeps other pods off AIX nodes with a ValidatingAdmissionPolicy
// and node selectors, but neither binds a pod that names spec.nodeName itself,
// nor a DaemonSet that tolerates every taint and selects no OS; OpenShift's
// payload has such DaemonSets. This handler is the node's own check, so a Linux
// pod that reaches an AIX node fails admission with a clear reason instead of
// being handed to the AIX container runtime.
type aixPodAdmitHandler struct{}

var _ PodAdmitHandler = aixPodAdmitHandler{}

// NewAIXPodAdmitHandler returns the admit handler an AIX kubelet runs first.
func NewAIXPodAdmitHandler() PodAdmitHandler {
	return aixPodAdmitHandler{}
}

// Admit rejects a pod unless it uses the host network and an AIX RuntimeClass.
// Both fields are immutable, so a resize cannot change the answer.
func (aixPodAdmitHandler) Admit(attrs *PodAdmitAttributes) PodAdmitResult {
	pod := attrs.Pod
	var problems []string
	if !pod.Spec.HostNetwork {
		problems = append(problems, "spec.hostNetwork is not true")
	}
	switch rc := pod.Spec.RuntimeClassName; {
	case rc == nil || *rc == "":
		problems = append(problems, "spec.runtimeClassName is not set")
	case *rc != AIXWPARRuntimeClass && *rc != AIXHostRuntimeClass:
		problems = append(problems, fmt.Sprintf("spec.runtimeClassName is %q", *rc))
	}
	if len(problems) == 0 {
		return PodAdmitResult{Admit: true}
	}
	return PodAdmitResult{
		Admit:  false,
		Reason: NotAIXPodReason,
		Message: fmt.Sprintf("Pod is not an AIX pod: an AIX node runs only pods with spec.hostNetwork: true and spec.runtimeClassName %q or %q, but %s",
			AIXWPARRuntimeClass, AIXHostRuntimeClass, strings.Join(problems, " and ")),
	}
}

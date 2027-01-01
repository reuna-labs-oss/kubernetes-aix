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

package kuberuntime

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	runtimeapi "k8s.io/cri-api/pkg/apis/runtime/v1"
	"k8s.io/kubernetes/pkg/kubelet/allocation"
	kubecontainer "k8s.io/kubernetes/pkg/kubelet/container"
	"k8s.io/kubernetes/test/utils/ktesting"
)

// The AIX container runtime reads the user, groups, read-only root,
// no_new_privs and privileged fields of the Linux security context; without
// them every container would run as root.
func TestGenerateContainerConfigAIXSecurityContext(t *testing.T) {
	tCtx := ktesting.Init(t)
	_, _, m, err := createTestRuntimeManager(tCtx)
	require.NoError(t, err)

	runAsUser := int64(1000680000)
	runAsGroup := int64(1000680000)
	fsGroup := int64(1000680001)
	readOnly := true
	allowEscalation := false
	pod := &v1.Pod{
		ObjectMeta: metav1.ObjectMeta{UID: "12345678", Name: "bar", Namespace: "new"},
		Spec: v1.PodSpec{
			SecurityContext: &v1.PodSecurityContext{
				FSGroup:            &fsGroup,
				SupplementalGroups: []int64{2000},
			},
			Containers: []v1.Container{{
				Name:    "foo",
				Image:   "busybox",
				Command: []string{"testCommand"},
				SecurityContext: &v1.SecurityContext{
					RunAsUser:                &runAsUser,
					RunAsGroup:               &runAsGroup,
					ReadOnlyRootFilesystem:   &readOnly,
					AllowPrivilegeEscalation: &allowEscalation,
					Capabilities:             &v1.Capabilities{Drop: []v1.Capability{"ALL"}},
				},
			}},
		},
	}

	config, _, err := m.generateContainerConfig(tCtx, &pod.Spec.Containers[0], pod, 0, "", pod.Spec.Containers[0].Image, []string{}, nil, nil)
	require.NoError(t, err)
	sc := config.GetLinux().GetSecurityContext()
	require.NotNil(t, sc)
	assert.Equal(t, runAsUser, sc.GetRunAsUser().GetValue())
	assert.Equal(t, runAsGroup, sc.GetRunAsGroup().GetValue())
	assert.ElementsMatch(t, []int64{fsGroup, 2000}, sc.GetSupplementalGroups())
	assert.True(t, sc.GetReadonlyRootfs())
	assert.True(t, sc.GetNoNewPrivs())
	assert.False(t, sc.GetPrivileged())
	assert.Equal(t, []string{"ALL"}, sc.GetCapabilities().GetDropCapabilities())
}

func resourceList(cpu, memory string) v1.ResourceList {
	list := v1.ResourceList{}
	if cpu != "" {
		list[v1.ResourceCPU] = resource.MustParse(cpu)
	}
	if memory != "" {
		list[v1.ResourceMemory] = resource.MustParse(memory)
	}
	return list
}

// The runtime cannot enforce a limit, or refuse it, if it is not told.
func TestGenerateConfigAIXResources(t *testing.T) {
	const period = 100000
	tests := []struct {
		name          string
		noCPUQuota    bool
		containers    []v1.ResourceRequirements
		wantContainer *runtimeapi.LinuxContainerResources // of the first container
		wantSandbox   *runtimeapi.LinuxContainerResources
	}{
		{
			name:          "no resources",
			containers:    []v1.ResourceRequirements{{}},
			wantContainer: &runtimeapi.LinuxContainerResources{CpuShares: 2, CpuPeriod: period},
			wantSandbox:   &runtimeapi.LinuxContainerResources{CpuShares: 2, CpuPeriod: period},
		},
		{
			name:          "requests and limits",
			containers:    []v1.ResourceRequirements{{Requests: resourceList("500m", "64Mi"), Limits: resourceList("1500m", "128Mi")}},
			wantContainer: &runtimeapi.LinuxContainerResources{CpuShares: 512, CpuPeriod: period, CpuQuota: 150000, MemoryLimitInBytes: 128 << 20},
			wantSandbox:   &runtimeapi.LinuxContainerResources{CpuShares: 512, CpuPeriod: period, CpuQuota: 150000, MemoryLimitInBytes: 128 << 20},
		},
		{
			name:          "the request defaults to the limit, the quota has a minimum",
			containers:    []v1.ResourceRequirements{{Limits: resourceList("5m", "")}},
			wantContainer: &runtimeapi.LinuxContainerResources{CpuShares: 5, CpuPeriod: period, CpuQuota: 1000},
			wantSandbox:   &runtimeapi.LinuxContainerResources{CpuShares: 2, CpuPeriod: period, CpuQuota: 1000},
		},
		{
			name:          "a pod with an unlimited container is not limited",
			containers:    []v1.ResourceRequirements{{Limits: resourceList("1", "1Gi")}, {Limits: resourceList("1", "")}},
			wantContainer: &runtimeapi.LinuxContainerResources{CpuShares: 1024, CpuPeriod: period, CpuQuota: period, MemoryLimitInBytes: 1 << 30},
			wantSandbox:   &runtimeapi.LinuxContainerResources{CpuShares: 2, CpuPeriod: period, CpuQuota: 2 * period},
		},
		{
			name:          "cpuCFSQuota is off",
			noCPUQuota:    true,
			containers:    []v1.ResourceRequirements{{Limits: resourceList("1", "1Gi")}},
			wantContainer: &runtimeapi.LinuxContainerResources{CpuShares: 1024, MemoryLimitInBytes: 1 << 30},
			wantSandbox:   &runtimeapi.LinuxContainerResources{CpuShares: 2, MemoryLimitInBytes: 1 << 30},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tCtx := ktesting.Init(t)
			_, _, m, err := createTestRuntimeManager(tCtx)
			require.NoError(t, err)
			m.cpuCFSQuota = !tc.noCPUQuota
			m.cpuCFSQuotaPeriod = metav1.Duration{Duration: period * time.Microsecond}

			pod := &v1.Pod{ObjectMeta: metav1.ObjectMeta{UID: "12345678", Name: "bar", Namespace: "new"}}
			for _, resources := range tc.containers {
				pod.Spec.Containers = append(pod.Spec.Containers, v1.Container{Name: "foo", Image: "busybox", Resources: resources})
			}
			container := &pod.Spec.Containers[0]
			config, _, err := m.generateContainerConfig(tCtx, container, pod, 0, "", container.Image, []string{}, nil, nil)
			require.NoError(t, err)
			assert.Equal(t, tc.wantContainer, config.GetLinux().GetResources())

			sandbox, err := m.generatePodSandboxConfig(tCtx, pod, 0)
			require.NoError(t, err)
			assert.Equal(t, tc.wantSandbox, sandbox.GetLinux().GetResources())
		})
	}
}

func TestUpdateResourcesAIX(t *testing.T) {
	tCtx := ktesting.Init(t)
	_, _, m, err := createTestRuntimeManager(tCtx)
	require.NoError(t, err)
	pod := &v1.Pod{Spec: v1.PodSpec{Containers: []v1.Container{{Name: "foo"}}}}
	allowed, _, _ := allocation.IsInPlacePodVerticalScalingAllowed(pod)
	assert.False(t, allowed)
	assert.Error(t, m.updateContainerResources(tCtx, pod, &pod.Spec.Containers[0], kubecontainer.ContainerID{ID: "id"}))
	assert.Error(t, m.updatePodSandboxResources(tCtx, "id", pod, nil))
}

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
	"context"

	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	utilfeature "k8s.io/apiserver/pkg/util/feature"
	resourcehelper "k8s.io/component-helpers/resource"
	runtimeapi "k8s.io/cri-api/pkg/apis/runtime/v1"
	kubefeatures "k8s.io/kubernetes/pkg/features"
	"k8s.io/kubernetes/pkg/kubelet/cm"
	kubecontainer "k8s.io/kubernetes/pkg/kubelet/container"
	"k8s.io/kubernetes/pkg/kubelet/types"
)

// applyPlatformSpecificContainerConfig applies platform specific configurations to runtimeapi.ContainerConfig.
//
// AIX is a Unix, and the container runtime reads the user, groups,
// supplemental group policy, read-only root, no_new_privs, privileged and
// capability fields of the Linux security context with their Linux meaning.
// Sending the effective security context is what lets the runtime run a
// container as the user the pod and its SCC chose, instead of as root. The
// runtime refuses what it cannot honour (added capabilities on an
// unprivileged container, privilege its handler does not grant), and ignores
// the Linux-only mechanisms (seccomp, AppArmor, SELinux, namespaces, masked
// paths).
//
// AIX has no cgroups, but the runtime can limit the CPU and memory of a WPAR.
// The limits are sent in the Linux fields too; a runtime handler that cannot
// enforce a limit refuses the container.
func (m *kubeGenericRuntimeManager) applyPlatformSpecificContainerConfig(ctx context.Context, config *runtimeapi.ContainerConfig, container *v1.Container, pod *v1.Pod, uid *int64, username string, nsTarget *kubecontainer.ContainerID) error {
	sc, err := m.determineEffectiveSecurityContext(ctx, pod, container, uid, username)
	if err != nil {
		return err
	}
	config.Linux = &runtimeapi.LinuxContainerConfig{
		Resources:       m.calculateAIXContainerResources(pod, container),
		SecurityContext: sc,
	}
	return nil
}

// calculateAIXContainerResources returns the resources of a container. As on
// Linux, a container without a limit of its own gets the limit of its pod.
// There is no OOM score, swap limit or huge page limit on AIX.
func (m *kubeGenericRuntimeManager) calculateAIXContainerResources(pod *v1.Pod, container *v1.Container) *runtimeapi.LinuxContainerResources {
	requests, limits := container.Resources.Requests, container.Resources.Limits
	cpuLimit, memoryLimit := limits.Cpu(), limits.Memory()
	if utilfeature.DefaultFeatureGate.Enabled(kubefeatures.PodLevelResources) && resourcehelper.IsPodLevelResourcesSet(pod) {
		if cpuLimit.IsZero() {
			cpuLimit = pod.Spec.Resources.Limits.Cpu()
		}
		if memoryLimit.IsZero() {
			memoryLimit = pod.Spec.Resources.Limits.Memory()
		}
	}
	// Like the API server, let the request default to the limit.
	cpuRequest := cpuLimit
	if request, ok := requests[v1.ResourceCPU]; ok {
		cpuRequest = &request
	}
	return m.calculateAIXResources(cpuRequest, cpuLimit, memoryLimit)
}

// calculateAIXResources converts a CPU request and limits to CRI resources. A
// zero limit means no limit: the runtime gets no quota or memory limit then.
func (m *kubeGenericRuntimeManager) calculateAIXResources(cpuRequest, cpuLimit, memoryLimit *resource.Quantity) *runtimeapi.LinuxContainerResources {
	resources := &runtimeapi.LinuxContainerResources{
		CpuShares:          int64(cm.MilliCPUToShares(cpuRequest.MilliValue())),
		MemoryLimitInBytes: memoryLimit.Value(),
	}
	if m.cpuCFSQuota {
		resources.CpuPeriod = cm.QuotaPeriod
		if utilfeature.DefaultFeatureGate.Enabled(kubefeatures.CPUCFSQuotaPeriod) {
			resources.CpuPeriod = m.cpuCFSQuotaPeriod.Microseconds()
		}
		resources.CpuQuota = cm.MilliCPUToQuota(cpuLimit.MilliValue(), resources.CpuPeriod)
	}
	return resources
}

// applySandboxResources tells the runtime the resources of the whole pod.
func (m *kubeGenericRuntimeManager) applySandboxResources(ctx context.Context, pod *v1.Pod, config *runtimeapi.PodSandboxConfig) error {
	if config.Linux == nil {
		return nil
	}
	opts := resourcehelper.PodResourcesOptions{
		ExcludeOverhead:       true,
		SkipPodLevelResources: !utilfeature.DefaultFeatureGate.Enabled(kubefeatures.PodLevelResources),
	}
	requests, limits := resourcehelper.PodRequests(pod, opts), resourcehelper.PodLimits(pod, opts)
	// PodLimits adds up the limits that there are. The pod as a whole only has a
	// limit if it is set for the pod or for each of its containers.
	limit := func(name v1.ResourceName) *resource.Quantity {
		quantity := limits[name]
		if !opts.SkipPodLevelResources && pod.Spec.Resources != nil && !pod.Spec.Resources.Limits.Name(name, resource.DecimalSI).IsZero() {
			return &quantity
		}
		for _, containers := range [][]v1.Container{pod.Spec.InitContainers, pod.Spec.Containers} {
			for i := range containers {
				if containers[i].Resources.Limits.Name(name, resource.DecimalSI).IsZero() {
					return &resource.Quantity{}
				}
			}
		}
		return &quantity
	}
	config.Linux.Resources = m.calculateAIXResources(requests.Cpu(), limit(v1.ResourceCPU), limit(v1.ResourceMemory))
	config.Linux.Overhead = &runtimeapi.LinuxContainerResources{}
	if overhead := pod.Spec.Overhead; overhead != nil {
		config.Linux.Overhead = m.calculateAIXResources(overhead.Cpu(), overhead.Cpu(), overhead.Memory())
	}
	return nil
}

// generateContainerResources would generate the resources for an update of a
// running container. It returns nil, which makes the update fail: see
// allocation.IsInPlacePodVerticalScalingAllowed.
func (m *kubeGenericRuntimeManager) generateContainerResources(ctx context.Context, pod *v1.Pod, container *v1.Container) *runtimeapi.ContainerResources {
	return nil
}

// generateUpdatePodSandboxResourcesRequest returns nil, which makes the update
// fail, like generateContainerResources.
func (m *kubeGenericRuntimeManager) generateUpdatePodSandboxResourcesRequest(sandboxID string, pod *v1.Pod, podResources *cm.ResourceConfig) *runtimeapi.UpdatePodSandboxResourcesRequest {
	return nil
}

func toKubeContainerResources(statusResources *runtimeapi.ContainerResources) *kubecontainer.ContainerResources {
	status := statusResources.GetLinux()
	resources := &kubecontainer.ContainerResources{}
	if milliCPU := cm.QuotaToMilliCPU(status.GetCpuQuota(), status.GetCpuPeriod()); milliCPU > 0 {
		resources.CPULimit = resource.NewMilliQuantity(milliCPU, resource.DecimalSI)
	}
	if milliCPU := cm.SharesToMilliCPU(status.GetCpuShares()); milliCPU > 0 {
		resources.CPURequest = resource.NewMilliQuantity(milliCPU, resource.DecimalSI)
	}
	if limit := status.GetMemoryLimitInBytes(); limit > 0 {
		resources.MemoryLimit = resource.NewQuantity(limit, resource.BinarySI)
	}
	if *resources == (kubecontainer.ContainerResources{}) {
		return nil
	}
	return resources
}

func toKubeContainerUser(statusUser *runtimeapi.ContainerUser) *kubecontainer.ContainerUser {
	if statusUser == nil {
		return nil
	}
	user := &kubecontainer.ContainerUser{}
	if status := statusUser.GetLinux(); status != nil {
		user.Linux = &kubecontainer.LinuxContainerUser{
			UID:                status.GetUid(),
			GID:                status.GetGid(),
			SupplementalGroups: status.GetSupplementalGroups(),
		}
	}
	return user
}

func (m *kubeGenericRuntimeManager) GetContainerSwapBehavior(pod *v1.Pod, container *v1.Container) types.SwapBehavior {
	return types.NoSwap
}

// initSwapControllerAvailabilityCheck returns a function that always returns false on unsupported platforms
func initSwapControllerAvailabilityCheck(ctx context.Context) func() bool {
	return func() bool { return false }
}

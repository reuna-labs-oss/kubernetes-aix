//go:build aix
// +build aix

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

package validation_test

import (
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	utilfeature "k8s.io/apiserver/pkg/util/feature"
	kubeletconfig "k8s.io/kubernetes/pkg/kubelet/apis/config"
	"k8s.io/kubernetes/pkg/kubelet/apis/config/validation"
)

func init() {
	// A configuration that is valid on aix has no graceful node shutdown, no
	// topology manager and no limits for the system.
	successConfig.EnforceNodeAllocatable = []string{"pods"}
	successConfig.ShutdownGracePeriod = metav1.Duration{}
	successConfig.ShutdownGracePeriodCriticalPods = metav1.Duration{}
	successConfig.TopologyManagerPolicy = kubeletconfig.NoneTopologyManagerPolicy
}

func TestValidateKubeletConfigurationAIX(t *testing.T) {
	minute := metav1.Duration{Duration: time.Minute}
	for name, change := range map[string]func(*kubeletconfig.KubeletConfiguration){
		"shutdownGracePeriod":             func(kc *kubeletconfig.KubeletConfiguration) { kc.ShutdownGracePeriod = minute },
		"shutdownGracePeriodCriticalPods": func(kc *kubeletconfig.KubeletConfiguration) { kc.ShutdownGracePeriodCriticalPods = minute },
		"shutdownGracePeriodByPodPriority": func(kc *kubeletconfig.KubeletConfiguration) {
			kc.ShutdownGracePeriodByPodPriority = []kubeletconfig.ShutdownGracePeriodByPodPriority{{ShutdownGracePeriodSeconds: 10}}
		},
		"enforceNodeAllocatable": func(kc *kubeletconfig.KubeletConfiguration) {
			kc.EnforceNodeAllocatable = []string{"pods", "kube-reserved"}
			kc.KubeReservedCgroup = "/kube"
		},
		"cpuManagerPolicy":        func(kc *kubeletconfig.KubeletConfiguration) { kc.CPUManagerPolicy = "static" },
		"memoryManagerPolicy":     func(kc *kubeletconfig.KubeletConfiguration) { kc.MemoryManagerPolicy = "Static" },
		"topologyManagerPolicy":   func(kc *kubeletconfig.KubeletConfiguration) { kc.TopologyManagerPolicy = "restricted" },
		"kernelMemcgNotification": func(kc *kubeletconfig.KubeletConfiguration) { kc.KernelMemcgNotification = true },
	} {
		kc := successConfig.DeepCopy()
		change(kc)
		err := validation.ValidateKubeletConfiguration(kc, utilfeature.DefaultFeatureGate)
		if err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "not supported on aix") {
			t.Errorf("%s: got error %v, want that it is not supported on aix", name, err)
		}
	}
}

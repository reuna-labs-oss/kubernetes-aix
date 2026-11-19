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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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
	assert.Nil(t, config.GetLinux().GetResources(), "AIX has no cgroups to apply resources to")
}

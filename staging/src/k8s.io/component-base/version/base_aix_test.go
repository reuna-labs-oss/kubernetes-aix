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

package version

import (
	"testing"

	utilversion "k8s.io/apimachinery/pkg/util/version"
)

func TestUnversionedFallback(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"v0.0.0-master+$Format:%H$", "v1.36.0+unversioned"},
		{"v1.36.6", "v1.36.6"},
		{"v1.36.6-dirty", "v1.36.6-dirty"},
	} {
		if got := unversionedFallback(tc.in, "1.36"); got != tc.want {
			t.Errorf("unversionedFallback(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// The version this binary reports must parse as a semantic version, whether
// or not it was built with the version -ldflags.
func TestGetIsSemantic(t *testing.T) {
	v := Get().GitVersion
	parsed, err := utilversion.ParseSemantic(v)
	if err != nil {
		t.Fatalf("Get().GitVersion = %q does not parse: %v", v, err)
	}
	binary := utilversion.MustParseMajorMinor(DefaultKubeBinaryVersion)
	if parsed.Major() != binary.Major() || parsed.Minor() != binary.Minor() {
		t.Errorf("Get().GitVersion = %q, want %s.x", v, DefaultKubeBinaryVersion)
	}
}

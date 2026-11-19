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

import "strings"

// The AIX kubelet is built outside the hyperkube image, so a plain
// `go build` that forgets the version -ldflags would report the
// "v0.0.0-master+$Format:%H$" placeholder as node.status.nodeInfo.kubeletVersion.
// That is not a semantic version: OpenShift's KubeletVersionSkewController
// cannot parse it and reports Upgradeable=Unknown, and a bare v0.0.0 would read
// as a kubelet 36 minors behind. Fall back to the binary's own minor version,
// with build metadata saying it is unversioned. Build metadata does not affect
// precedence, so version checks against this kubelet still see vMAJOR.MINOR.0.
func init() {
	gitVersion = unversionedFallback(gitVersion, DefaultKubeBinaryVersion)
	dynamicGitVersion.Store(gitVersion)
}

func unversionedFallback(version, binaryVersion string) string {
	if !strings.Contains(version, "$Format") {
		return version
	}
	return "v" + binaryVersion + ".0+unversioned"
}

#!/usr/bin/env bash

# Builds the AIX kubelet with the version the OpenShift hyperkube kubelet
# reports, e.g. v1.36.6.
#
# `make WHAT=cmd/kubelet` cannot do this: hack/lib/golang.sh drops platforms
# outside KUBE_SUPPORTED_NODE_PLATFORMS, and aix/ppc64 is not one. This script
# derives the version the same way hack/lib/version.sh does in this fork (from
# the io.openshift.build.versions label of the hyperkube Dockerfile), so the
# AIX kubelet and the RHCOS kubelet of the same release report the same
# node.status.nodeInfo.kubeletVersion. It runs under macOS's bash 3.2.
#
# Output: _output/local/bin/aix/ppc64/kubelet. Extra `go build` flags may be
# passed as arguments.

set -o errexit
set -o nounset
set -o pipefail

KUBE_ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "${KUBE_ROOT}"

version=$(sed -En 's/.*io\.openshift\.build\.versions="kubernetes=([0-9]+\.[0-9]+\.[0-9]+)".*/v\1/p' \
  openshift-hack/images/hyperkube/Dockerfile.rhel)
if [[ ! "${version}" =~ ^v([0-9]+)\.([0-9]+)\.[0-9]+$ ]]; then
  echo "cannot read the kubernetes version from openshift-hack/images/hyperkube/Dockerfile.rhel" >&2
  exit 1
fi
major=${BASH_REMATCH[1]}
minor=${BASH_REMATCH[2]}

commit=$(git rev-parse "HEAD^{commit}")
if [[ -z "$(git status --porcelain)" ]]; then
  tree_state=clean
else
  # As hack/lib/version.sh does. Still a valid semantic version.
  tree_state=dirty
  version+="-dirty"
fi

if [[ -n "${SOURCE_DATE_EPOCH:-}" ]]; then
  build_date=$(date -u -d "@${SOURCE_DATE_EPOCH}" +'%Y-%m-%dT%H:%M:%SZ' 2>/dev/null ||
    date -u -r "${SOURCE_DATE_EPOCH}" +'%Y-%m-%dT%H:%M:%SZ')
else
  build_date=$(date -u +'%Y-%m-%dT%H:%M:%SZ')
fi

ldflags=""
for pkg in k8s.io/component-base/version k8s.io/client-go/pkg/version; do
  ldflags+=" -X ${pkg}.gitVersion=${version}"
  ldflags+=" -X ${pkg}.gitMajor=${major}"
  ldflags+=" -X ${pkg}.gitMinor=${minor}"
  ldflags+=" -X ${pkg}.gitCommit=${commit}"
  ldflags+=" -X ${pkg}.gitTreeState=${tree_state}"
  ldflags+=" -X ${pkg}.buildDate=${build_date}"
done

out=_output/local/bin/aix/ppc64
mkdir -p "${out}"
echo "building ${out}/kubelet ${version} (${commit:0:12}, ${tree_state})"
GOOS=aix GOARCH=ppc64 CGO_ENABLED=0 go build -trimpath -ldflags "${ldflags# }" -o "${out}/kubelet" "$@" ./cmd/kubelet

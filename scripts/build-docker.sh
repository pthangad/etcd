#!/usr/bin/env bash
# Copyright 2025 The etcd Authors
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
# http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.
#
# Build container images from repo root using Dockerfile (BUILD_DIR + VERSION).
# When REGISTRY is set (e.g. Cloud Build / CI), push to that registry with
# Docker schema v2 manifests (oci-mediatypes=false). See etcd-io/etcd#21007.

set -euo pipefail

source ./scripts/test_lib.sh

VERSION=${1:-}
if [ -z "${VERSION}" ]; then
  echo "Usage: ${0} VERSION [PLATFORMS]" >&2
  exit 1
fi

PLATFORMS=${2:-"linux/amd64,linux/arm64,linux/ppc64le,linux/s390x"}
BUILD_DIR=${BUILD_DIR:-release}

export BUILDX_NO_DEFAULT_ATTESTATIONS=${BUILDX_NO_DEFAULT_ATTESTATIONS:-1}

if [ -n "${CI:-}" ]; then
  docker run --privileged --rm tonistiigi/binfmt --install all
  docker buildx rm multiarch-multiplatform-builder 2>/dev/null || true
  docker buildx create \
    --name multiarch-multiplatform-builder \
    --driver docker-container \
    --bootstrap --use
fi

if [ -z "${REGISTRY:-}" ]; then
  log_callout "Building container images locally (per-arch, ${PLATFORMS})..."
  for arch in amd64 arm64 ppc64le s390x; do
    log_callout "Building ${arch} docker image..."
    DOCKER_BUILDKIT=1 docker buildx build \
      --build-arg "VERSION=${VERSION}" \
      --build-arg "BUILD_DIR=${BUILD_DIR}" \
      --platform "linux/${arch}" \
      --provenance=false \
      --sbom=false \
      -t "gcr.io/etcd-development/etcd:${VERSION}-${arch}" \
      -t "quay.io/coreos/etcd:${VERSION}-${arch}" \
      --load \
      -f Dockerfile \
      .
  done
else
  log_callout "Pushing multi-arch image to ${REGISTRY}/etcd:${VERSION}..."
  DOCKER_BUILDKIT=1 docker buildx build \
    --build-arg "VERSION=${VERSION}" \
    --build-arg "BUILD_DIR=${BUILD_DIR}" \
    --platform "${PLATFORMS}" \
    --provenance=false \
    --sbom=false \
    --output "type=image,oci-mediatypes=false,compression=gzip,name=${REGISTRY}/etcd:${VERSION},push=true" \
    -f Dockerfile \
    .

  for arch in amd64 arm64 ppc64le s390x; do
    log_callout "Pushing ${arch} image to ${REGISTRY}..."
    DOCKER_BUILDKIT=1 docker buildx build \
      --build-arg "VERSION=${VERSION}" \
      --build-arg "BUILD_DIR=${BUILD_DIR}" \
      --platform "linux/${arch}" \
      --provenance=false \
      --sbom=false \
      --output "type=image,oci-mediatypes=false,compression=gzip,name=${REGISTRY}/etcd:${VERSION}-${arch},push=true" \
      -f Dockerfile \
      .
  done
fi

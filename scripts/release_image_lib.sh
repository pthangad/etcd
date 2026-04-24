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
# Shared helpers for etcd release container images. Sourced by other scripts;
# do not execute this file directly.
#
# Ensures multi-arch tags use Docker distribution manifest list v2, matching
# Kubernetes ecosystem tooling expectations. See https://github.com/etcd-io/etcd/issues/21007

# Top-level media type for multi-arch tags (manifest list / image index).
ETCD_DOCKER_MANIFEST_LIST_MEDIATYPE='application/vnd.docker.distribution.manifest.list.v2+json'

# etcd_assert_docker_release_toolchain verifies docker buildx is available for
# registry pushes that pin Docker schema v2 manifest media types.
function etcd_assert_docker_release_toolchain() {
  if ! command -v docker >/dev/null; then
    echo "ERROR: docker not found in PATH" >&2
    return 1
  fi
  if ! docker buildx version >/dev/null 2>&1; then
    echo "ERROR: 'docker buildx' is required to publish etcd release images with consistent manifest media types." >&2
    echo "       Install a current Docker Engine / Docker CLI with Buildx, then retry." >&2
    return 1
  fi
}

# etcd_verify_multiarch_manifest_mediatype checks the registry tag resolves to a
# manifest list with the Docker distribution v2 media type.
function etcd_verify_multiarch_manifest_mediatype() {
  local image=${1:?image reference}
  local mt
  mt=$(docker buildx imagetools inspect "${image}" 2>/dev/null | awk -F': ' '/^MediaType:/ { print $2; exit }')
  if [[ "${mt}" != "${ETCD_DOCKER_MANIFEST_LIST_MEDIATYPE}" ]]; then
    echo "ERROR: expected top-level MediaType ${ETCD_DOCKER_MANIFEST_LIST_MEDIATYPE} for ${image}, got '${mt}'." >&2
    echo "       See https://github.com/etcd-io/etcd/issues/21007" >&2
    return 1
  fi
}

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
# Build all release binaries and images to directory ./release.
# Run from repository root.
#
set -euo pipefail

source ./scripts/test_lib.sh

VERSION=${1:-}
if [ -z "${VERSION}" ]; then
  if [ -n "${CI:-}" ]; then
    VERSION=$(git describe --tags --always --dirty)
  else
    echo "Usage: ${0} VERSION" >>/dev/stderr
    exit 255
  fi
fi

if ! command -v docker >/dev/null; then
  echo "cannot find docker"
  exit 1
fi

if [ -n "${CI:-}" ]; then
  # busybox tar in some CI images lacks flags used for reproducible archives
  apk --no-cache add zip tar || true
fi

ETCD_ROOT=$(dirname "${BASH_SOURCE[0]}")/..

pushd "${ETCD_ROOT}" >/dev/null
log_callout "Building etcd binary..."
./scripts/build-binary.sh "${VERSION}"

# When ETCD_SKIP_IMAGE_BUILD=1, release.sh builds and pushes images with explicit
# Docker schema v2 manifests (see etcd-io/etcd#21007).
if [ "${ETCD_SKIP_IMAGE_BUILD:-0}" != "1" ]; then
  BUILD_DIR=${BUILD_DIR:-release} ./scripts/build-docker.sh "${VERSION}"
else
  log_callout "Skipping local docker image build (ETCD_SKIP_IMAGE_BUILD=1); images will be produced during registry push."
fi

if [ -n "${CI:-}" ]; then
  pushd release >/dev/null
  # Match release.sh artifact hashing (shasum) for consistency.
  # shellcheck disable=SC2010
  ls . | grep -E '\.tar.gz$|\.zip$' | xargs shasum -a 256 >./SHA256SUMS
  popd >/dev/null
  log_callout "Copying release artifacts to release/cloudbuild/${VERSION}"
  mkdir -p "release/cloudbuild/${VERSION}"
  cp release/SHA256SUMS "release/cloudbuild/${VERSION}/SHA256SUMS"
  cp release/*.zip "release/cloudbuild/${VERSION}/"
  cp release/*.tar.gz "release/cloudbuild/${VERSION}/"
  gcloud storage cp --recursive "release/cloudbuild" "gs://${GCS_LOCATION}"
fi
popd >/dev/null

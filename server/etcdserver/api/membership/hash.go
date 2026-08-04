// Copyright 2026 The etcd Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package membership

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"

	"go.etcd.io/etcd/client/pkg/v3/types"
)

// idHash derives a 64-bit ID from b. By default it uses SHA-1, matching
// etcd's historical Member ID and Cluster ID derivation. When
// fipsCompatibleHashing is true, it uses SHA-256 instead, which is
// FIPS-140 approved and allows etcd to run under GODEBUG=fips140=only
// (Go's native FIPS mode panics on crypto/sha1 use). See
// Documentation/keps/21673-native-fips-compatible-hashing.md.
func idHash(fipsCompatibleHashing bool, b []byte) types.ID {
	var digest []byte
	if fipsCompatibleHashing {
		sum := sha256.Sum256(b)
		digest = sum[:]
	} else {
		sum := sha1.Sum(b)
		digest = sum[:]
	}
	return types.ID(binary.BigEndian.Uint64(digest[:8]))
}

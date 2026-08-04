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

type MemberOptions struct {
	fipsCompatibleHashing bool
}

// MemberOption are options which can be applied when creating a Member.
type MemberOption func(*MemberOptions)

func newMemberOpts(opts ...MemberOption) *MemberOptions {
	mo := &MemberOptions{}
	mo.applyOpts(opts)
	return mo
}

func (mo *MemberOptions) applyOpts(opts []MemberOption) {
	for _, opt := range opts {
		opt(mo)
	}
}

// WithMemberFIPSCompatibleHashing derives the new Member's ID using a
// FIPS-140 approved hash (SHA-256) instead of SHA-1, allowing etcd to run
// under GODEBUG=fips140=only. It is always safe to enable or disable this
// per member-add operation: the resulting Member ID is minted locally and
// gossiped to the rest of the cluster as opaque data, so peers never need
// to agree on, or even know, which algorithm produced it. See
// Documentation/keps/21673-native-fips-compatible-hashing.md.
func WithMemberFIPSCompatibleHashing(enabled bool) MemberOption {
	return func(mo *MemberOptions) {
		mo.fipsCompatibleHashing = enabled
	}
}

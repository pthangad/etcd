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
	"net/url"
	"testing"

	"go.etcd.io/etcd/client/pkg/v3/types"
)

func TestIdHash(t *testing.T) {
	b := []byte("some-deterministic-input")

	// Gate off must reproduce today's SHA-1-derived behavior exactly, so
	// existing Member IDs and Cluster IDs never change for users who don't
	// opt in.
	got := idHash(false, b)
	want := types.ID(0xd29d70070954e6db)
	if got != want {
		t.Fatalf("idHash(false, ...) = %v, want %v (SHA-1 derivation must not change)", got, want)
	}

	// Gate on must produce a different, but still deterministic, ID.
	gotFIPS := idHash(true, b)
	wantFIPS := types.ID(0xd46bc42a67ca868)
	if gotFIPS != wantFIPS {
		t.Fatalf("idHash(true, ...) = %v, want %v (SHA-256 derivation)", gotFIPS, wantFIPS)
	}

	if got == gotFIPS {
		t.Fatalf("idHash(false, ...) and idHash(true, ...) unexpectedly produced the same ID")
	}
}

func TestComputeMemberIDFIPSCompatibleHashing(t *testing.T) {
	peerURLs := types.URLs([]url.URL{{Scheme: "http", Host: "10.0.0.8:2379"}})

	legacy := computeMemberID(peerURLs, "", nil, false)
	fips := computeMemberID(peerURLs, "", nil, true)

	if legacy == fips {
		t.Fatalf("expected different Member IDs for legacy vs FIPS-compatible hashing, got the same ID %v", legacy)
	}

	// Determinism: same inputs, same gate setting, same output.
	if again := computeMemberID(peerURLs, "", nil, true); again != fips {
		t.Fatalf("computeMemberID with FIPS-compatible hashing is not deterministic: %v != %v", again, fips)
	}
}

func TestNewMemberFIPSCompatibleHashingOption(t *testing.T) {
	peerURLs := types.URLs([]url.URL{{Scheme: "http", Host: "10.0.0.8:2379"}})

	defaultMember := NewMember("mem1", peerURLs, "", nil)
	fipsMember := NewMember("mem1", peerURLs, "", nil, WithMemberFIPSCompatibleHashing(true))

	if defaultMember.ID == fipsMember.ID {
		t.Fatalf("expected WithMemberFIPSCompatibleHashing to change the derived Member ID")
	}

	// Explicitly disabling reproduces the default (SHA-1) behavior.
	explicitlyOff := NewMember("mem1", peerURLs, "", nil, WithMemberFIPSCompatibleHashing(false))
	if explicitlyOff.ID != defaultMember.ID {
		t.Fatalf("WithMemberFIPSCompatibleHashing(false) should match default hashing: got %v, want %v", explicitlyOff.ID, defaultMember.ID)
	}
}

func TestGenIDFIPSCompatibleHashing(t *testing.T) {
	urlsmap, err := types.NewURLsMap("mem1=http://10.0.0.8:2379")
	if err != nil {
		t.Fatal(err)
	}

	legacyCluster, err := NewClusterFromURLsMap(nil, "token", urlsmap)
	if err != nil {
		t.Fatal(err)
	}

	fipsCluster, err := NewClusterFromURLsMap(nil, "token", urlsmap, WithFIPSCompatibleHashing(true))
	if err != nil {
		t.Fatal(err)
	}

	if legacyCluster.ID() == fipsCluster.ID() {
		t.Fatalf("expected WithFIPSCompatibleHashing to change the derived Cluster ID")
	}

	// Founding members computing the Cluster ID independently from the same
	// member set and the same gate setting must agree (green-field
	// requirement documented in the KEP).
	fipsClusterAgain, err := NewClusterFromURLsMap(nil, "token", urlsmap, WithFIPSCompatibleHashing(true))
	if err != nil {
		t.Fatal(err)
	}
	if fipsClusterAgain.ID() != fipsCluster.ID() {
		t.Fatalf("two independent bootstraps with the same gate setting produced different Cluster IDs: %v != %v", fipsClusterAgain.ID(), fipsCluster.ID())
	}
}

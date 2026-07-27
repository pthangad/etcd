// Copyright 2015 The etcd Authors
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
	"crypto/sha256"
	"encoding/binary"
	"net/url"
	"reflect"
	"testing"
	"time"

	"go.etcd.io/etcd/client/pkg/v3/types"
)

func timeParse(value string) *time.Time {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return &t
}

func TestMemberTime(t *testing.T) {
	tests := []struct {
		mem *Member
		id  types.ID
	}{
		{NewMember("mem1", []url.URL{{Scheme: "http", Host: "10.0.0.8:2379"}}, "", nil), 0x3ae2020070ca7dda},
		// Same ID, different name (names shouldn't matter)
		{NewMember("memfoo", []url.URL{{Scheme: "http", Host: "10.0.0.8:2379"}}, "", nil), 0x3ae2020070ca7dda},
		// Same ID, different Time
		{NewMember("mem1", []url.URL{{Scheme: "http", Host: "10.0.0.8:2379"}}, "", timeParse("1984-12-23T15:04:05Z")), 0x58d2a3405376a89e},
		// Different cluster name
		{NewMember("mcm1", []url.URL{{Scheme: "http", Host: "10.0.0.8:2379"}}, "etcd", timeParse("1984-12-23T15:04:05Z")), 0xcf35c483be18507c},
		{NewMember("mem1", []url.URL{{Scheme: "http", Host: "10.0.0.1:2379"}}, "", timeParse("1984-12-23T15:04:05Z")), 0xd8b21972666e52c3},
		// Order shouldn't matter
		{NewMember("mem1", []url.URL{{Scheme: "http", Host: "10.0.0.1:2379"}, {Scheme: "http", Host: "10.0.0.2:2379"}}, "", nil), 0xb79f6fbcad1c043b},
		{NewMember("mem1", []url.URL{{Scheme: "http", Host: "10.0.0.2:2379"}, {Scheme: "http", Host: "10.0.0.1:2379"}}, "", nil), 0xb79f6fbcad1c043b},
	}
	for i, tt := range tests {
		if tt.mem.ID != tt.id {
			t.Errorf("#%d: mem.ID = %v, want %v", i, tt.mem.ID, tt.id)
		}
	}
}

// TestComputeMemberIDUsesSHA256 pins computeMemberID to SHA-256 (FIPS
// 140-3 approved), rather than relying solely on the golden values in
// TestMemberTime to catch a regression to a non-approved algorithm such
// as SHA-1.
func TestComputeMemberIDUsesSHA256(t *testing.T) {
	urls, err := types.NewURLs([]string{"http://10.0.0.8:2379"})
	if err != nil {
		t.Fatal(err)
	}

	got := computeMemberID(urls, "clustername", nil)

	want := sha256.Sum256([]byte("http://10.0.0.8:2379clustername"))
	wantID := types.ID(binary.BigEndian.Uint64(want[:8]))

	if got != wantID {
		t.Errorf("computeMemberID() = %v, want %v (sha256-derived)", got, wantID)
	}
}

func TestMemberClone(t *testing.T) {
	tests := []*Member{
		newTestMember(1, nil, "abc", nil),
		newTestMember(1, []string{"http://a"}, "abc", nil),
		newTestMember(1, nil, "abc", []string{"http://b"}),
		newTestMember(1, []string{"http://a"}, "abc", []string{"http://b"}),
	}
	for i, tt := range tests {
		nm := tt.Clone()
		if nm == tt {
			t.Errorf("#%d: the pointers are the same, and clone doesn't happen", i)
		}
		if !reflect.DeepEqual(nm, tt) {
			t.Errorf("#%d: member = %+v, want %+v", i, nm, tt)
		}
	}
}

func newTestMember(id uint64, peerURLs []string, name string, clientURLs []string) *Member {
	return &Member{
		ID:             types.ID(id),
		RaftAttributes: RaftAttributes{PeerURLs: peerURLs},
		Attributes:     Attributes{Name: name, ClientURLs: clientURLs},
	}
}

func newTestMemberAsLearner(id uint64, peerURLs []string, name string, clientURLs []string) *Member {
	return &Member{
		ID:             types.ID(id),
		RaftAttributes: RaftAttributes{PeerURLs: peerURLs, IsLearner: true},
		Attributes:     Attributes{Name: name, ClientURLs: clientURLs},
	}
}

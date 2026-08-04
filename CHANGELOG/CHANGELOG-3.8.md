Previous change logs can be found at [CHANGELOG-3.7](https://github.com/etcd-io/etcd/blob/main/CHANGELOG/CHANGELOG-3.7.md).

---

## v3.8.0 (TBC)

### etcd server

- Add `FIPSCompatibleHashing` Alpha feature gate: derives Member IDs and the Cluster ID using a FIPS-140 approved hash (SHA-256) instead of SHA-1, allowing etcd to run under `GODEBUG=fips140=only`. See [Documentation/keps/21673-native-fips-compatible-hashing.md](https://github.com/etcd-io/etcd/blob/main/Documentation/keps/21673-native-fips-compatible-hashing.md).

### Dependencies

- Compile binaries using [go 1.26.5](https://github.com/etcd-io/etcd/pull/22062).

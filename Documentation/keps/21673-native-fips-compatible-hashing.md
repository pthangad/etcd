# KEP-21673: Native FIPS-Compatible Member/Cluster ID Hashing

<!-- Modeled on the Kubernetes KEP template, adapted to etcd's existing
     feature-gate and design-proposal conventions (see
     server/features/etcd_features.go). -->

* **Status**: Draft / Proposed
* **Tracking issue**: https://github.com/etcd-io/etcd/issues/21673
* **Authors**: TBD (Broadcom cayman_etcd team, upstream contributor(s))
* **Target release**: next unreleased minor (feature gates are never
  backported to a stable branch — see [Non-Goals](#non-goals))

## Summary

Go 1.24+ ships a native FIPS 140-3 mode, enabled at runtime with
`GODEBUG=fips140=only` (or a `GOFIPS140`-built toolchain). In that mode, the
Go standard library panics if a non-FIPS-approved primitive is invoked.
etcd calls `crypto/sha1.Sum` in exactly two places — both on the cluster
bootstrap / membership path — and both calls panic under
`fips140=only`, making it impossible to run etcd at all with native FIPS
enforcement on.

This KEP proposes a new, Alpha, opt-in etcd **feature gate**,
`FIPSCompatibleHashing`, that swaps the hash primitive used to derive
Member IDs and the Cluster ID from SHA-1 to a FIPS-approved primitive
(SHA-256, truncated to the same 8 bytes used today), without changing the
on-disk ID format, without requiring a backport to any stable release, and
without introducing a flag that is unsafe to turn on for existing clusters.

## Motivation

### Problem statement

```
server/etcdserver/api/membership/member.go:74   hash := sha1.Sum(b)   // computeMemberID
server/etcdserver/api/membership/cluster.go:237  hash := sha1.Sum(b)   // RaftCluster.genID
```

* `computeMemberID` hashes `sort(peerURLs) + clusterName [+ bootstrap
  timestamp]` and truncates the digest to a `uint64` Member ID. It runs
  every time a member is created — initial static bootstrap
  (`NewClusterFromURLsMap`) and `MemberAdd`/`MemberAddAsLearner`
  (`server/etcdserver/api/v3rpc/member.go`).
* `genID` hashes the concatenation of all sorted Member IDs in the cluster
  and truncates the digest to a `uint64` Cluster ID. It runs only once, at
  the moment a brand-new cluster is statically bootstrapped
  (`NewClusterFromURLsMap`).

Under `GODEBUG=fips140=only`, both `sha1.Sum` calls panic, so etcd cannot
start a new cluster, add a member, or (depending on Go's fips140
enforcement point) even open an existing one, whenever a consumer's
platform policy mandates native FIPS mode. This is the concrete blocker
reported in
[etcd-io/etcd#21673](https://github.com/etcd-io/etcd/issues/21673).

This is treated here as a **feature request**, not a bug fix: correct
behavior for the vast majority of users (non-FIPS deployments) does not
change, and the request is to let FIPS-constrained consumers opt in.

### Why this is safe to make opt-in (and why it must be)

Two structural facts about how these IDs are used make an opt-in,
per-process feature gate viable:

1. **Member ID generation is local, not negotiated.** Whichever member
   serves a `MemberAdd` RPC computes the new Member ID itself and proposes
   it through a Raft `ConfChange` that carries the fully-formed `Member`
   struct (including its ID) as opaque data. Other members never
   recompute or verify that hash — they just apply the `Member` object
   they receive. This means the hash *algorithm* used to mint a new Member
   ID does not need to match across members, only across replays of the
   same operation on the same node. A cluster with a mix of
   gate-enabled and gate-disabled members can freely add members using
   either algorithm without any incompatibility.

2. **Cluster ID generation is local *and* must match across founding
   members, but only once, at green-field bootstrap.** `genID` is called
   independently by every member of a brand-new static cluster from the
   same `initial-cluster` configuration. All founding members must derive
   the *same* Cluster ID from the same member set, or they will reject
   each other's Raft/peer traffic (`X-Etcd-Cluster-ID` header check —
   `server/etcdserver/api/rafthttp/http.go`,
   `server/etcdserver/cluster_util.go`,
   `rpctypes.ErrClusterIDMismatch`). After bootstrap, the Cluster ID is
   persisted (backend + WAL) and never recomputed, so it is a one-time,
   green-field-only cross-member agreement requirement — it does not
   recur on every restart, upgrade, or membership change of an existing
   cluster.

These two facts are the basis for the design: (1) makes the feature safe
to enable independently per-node for brownfield clusters and member-add
operations; (2) is the one case that needs an explicit operational
constraint and test coverage (see [Risks](#risks-and-mitigations)).

### Goals

* Allow a consumer to run etcd under `GODEBUG=fips140=only` without any
  `crypto/sha1` panics originating from etcd's own code.
* Preserve exact backward compatibility of the Member ID / Cluster ID
  *type* (`uint64`, wire format, storage format) — only the derivation
  function changes, and only when explicitly enabled.
* Support enabling the feature on a **brownfield** (already-running,
  already-bootstrapped) cluster with zero disruption to existing member
  or cluster IDs.
* Support enabling the feature for a **greenfield** (brand-new) cluster,
  with a documented operational requirement and defense-in-depth checks
  so that misconfiguration fails loudly (`ErrClusterIDMismatch`) rather
  than silently.
* Provide a safe, tested rollback path.
* Follow etcd's existing `featuregate.FeatureGate` mechanism
  (`server/features/etcd_features.go`) rather than inventing a new
  flag category.

### Non-Goals

* **Full FIPS 140-3 module validation/certification of etcd.** This KEP
  only removes etcd's own use of a non-FIPS-approved primitive so that
  Go's native `fips140=only` mode does not panic. It makes no claim about
  formal certification, and does not audit third-party dependencies for
  algorithm choices (see the [bcrypt caveat](#known-limitation-bcrypt)
  below).
* **Backporting to any stable release branch (e.g. release-3.5,
  release-3.6).** Per project convention and explicit constraint from
  this request, feature gates are introduced only on `main`, ship first
  as Alpha in the next minor, and are never cherry-picked into a released
  minor's patch stream.
* **Auto-detecting `GODEBUG=fips140=only` from the environment and
  silently switching hash algorithms.** Rejected — see
  [Alternatives](#alternatives-considered).
* **Changing bcrypt-based password hashing in `server/auth/store.go`.**
  Out of scope for this KEP; tracked as a separate, follow-on concern
  (see [Known limitation](#known-limitation-bcrypt)).
* **Renegotiating the Member ID / Cluster ID wire format.** Both remain
  8-byte-truncated `uint64` values; no protobuf/schema change.

## Proposal

### New feature gate: `FIPSCompatibleHashing`

Add to `server/features/etcd_features.go`, following the existing
convention:

```go
// FIPSCompatibleHashing switches Member ID and Cluster ID derivation from
// SHA-1 to a FIPS-140-approved primitive (SHA-256, truncated), allowing
// etcd to run under GODEBUG=fips140=only.
// owner: TBD
// alpha: v3.8 (next unreleased minor)
// issue: https://github.com/etcd-io/etcd/issues/21673
FIPSCompatibleHashing featuregate.Feature = "FIPSCompatibleHashing"
```

```go
var DefaultEtcdServerFeatureGates = map[featuregate.Feature]featuregate.FeatureSpec{
    ...
    FIPSCompatibleHashing: {Default: false, PreRelease: featuregate.Alpha},
}
```

Enabled the same way every other etcd feature gate is enabled today:

```
etcd --feature-gates=FIPSCompatibleHashing=true ...
```

No new top-level flag is introduced — this deliberately reuses etcd's
existing, already-reviewed feature-gate lifecycle (Alpha → Beta → GA),
which directly satisfies the constraint "we don't add a flag which can't
be safely enabled": the gate defaults to off, can be toggled per-process
at any time in Alpha/Beta, and only locks to `true` once the project is
confident enough to promote it to GA.

### Behavioral change when enabled

```go
func idHash(gate featuregate.FeatureGate, b []byte) [8]byte {
    if gate.Enabled(features.FIPSCompatibleHashing) {
        sum := sha256.Sum256(b)
        var out [8]byte
        copy(out[:], sum[:8])
        return out
    }
    sum := sha1.Sum(b)
    return sum[:8] // truncate identically to today
}
```

`computeMemberID` and `RaftCluster.genID` call this helper instead of
`sha1.Sum` directly, threading the server's `featuregate.FeatureGate`
through (both functions already have a natural call path from
`etcdserver`/`membership` construction where the gate is available;
`RaftCluster` already accepts functional options (`ClusterOption`), so the
gate can be injected the same way).

Both hash functions produce a `uint64`, so:

* No change to `types.ID`, WAL records, backend schema, gRPC wire types,
  or `member list` output formatting.
* No change to anything downstream that treats the ID as an opaque
  64-bit identifier (which is everything — Raft, storage keys, gRPC
  headers, metrics labels).

### Compatibility matrix

| Scenario | Behavior |
|---|---|
| **Brownfield**: existing cluster, gate OFF everywhere (default) | No change. |
| **Brownfield**: existing cluster, gate turned ON on all members (rolling) | Existing Member IDs / Cluster ID are already persisted and are **never recomputed** — untouched. Any *new* `MemberAdd` issued after a given member has the gate on computes that new Member ID with SHA-256. Peers accept it as opaque data — no mismatch possible (see Motivation, fact 1). |
| **Brownfield**: existing cluster, gate ON on *some* members only (mid-rollout) | Safe. Whichever member happens to serve the `MemberAdd` RPC decides the hash algorithm for that one new member. No cross-member agreement is required for Member ID minting. |
| **Greenfield**: brand-new static cluster, gate ON on *all* initial members | All founding members compute the Cluster ID with SHA-256 from the same `initial-cluster` member set → consistent Cluster ID, cluster forms normally. |
| **Greenfield**: brand-new static cluster, gate ON on *some* initial members, OFF on others (misconfiguration) | **Unsafe** — different founders compute different Cluster IDs from the same member set and will reject each other's peer traffic with `ErrClusterIDMismatch`. This must be called out prominently in documentation and caught early (see Risks). This is the one case in the whole design that requires operator discipline rather than being automatically safe. |
| **Rollback**: gate turned back OFF after being on | Always safe. Already-minted IDs (of either algorithm) are immutable and persisted; only future `MemberAdd` calls revert to SHA-1. The Cluster ID of an already-bootstrapped cluster is untouched either way. |
| **Mixed etcd binary versions** (rolling upgrade) | Safe regardless of gate state, because the gate only governs local ID *minting*, and older binaries have no notion of the gate at all — they simply never call the new code path. There is no version-skew negotiation to perform. |

## Design Details

### Code changes

1. `server/features/etcd_features.go`: add `FIPSCompatibleHashing` gate,
   Alpha, default `false`.
2. `server/etcdserver/api/membership/member.go`: extract `idHash(...)`
   helper; `computeMemberID` accepts (or closes over) the feature gate.
3. `server/etcdserver/api/membership/cluster.go`: `RaftCluster.genID`
   uses the same helper; the gate is passed in via the existing
   `ClusterOption` mechanism (`WithFeatureGate` or similar, following the
   pattern already used for other options on `RaftCluster`).
4. `server/etcdserver/api/v3rpc/member.go`: pass the server's feature
   gate through to `membership.NewMember` / `NewMemberAsLearner` (small
   signature change, all call sites are internal).
5. No changes to `api/`, `client/`, protobuf definitions, or WAL/backend
   schema.
6. Documentation:
   * `Documentation/op-guide/configuration.md` — document the new
     feature gate.
   * A new **migration guide** (`Documentation/op-guide/fips.md`, see
     [Migration Guide](#migration-guide) below).

### Preventing the one unsafe scenario (mixed founders at green-field bootstrap)

Since etcd cannot literally see other founding members' flags before
Raft is up, full prevention isn't possible, but the design adds
defense-in-depth:

* **Documentation-level guardrail**: the migration guide states, in bold,
  that `FIPSCompatibleHashing` must be set identically on every member
  listed in `--initial-cluster` before first start of a new cluster.
* **Fail loud, not silent**: this is already etcd's existing behavior —
  a Cluster ID mismatch among founders surfaces immediately as
  `ErrClusterIDMismatch` on the peer HTTP layer and the cluster simply
  fails to form, rather than forming a split-brain. No new failure mode
  is introduced; this KEP relies on and tests that existing safety net
  under the new scenario.
* **Startup log line**: log the effective hash algorithm and the
  resulting Cluster ID at bootstrap (`INFO` level) so operators/CI can
  assert on it before declaring a cluster healthy.
* Optional stretch goal (Beta+ graduation criterion, not required for
  Alpha): a small preflight CLI check (`etcdutl check fips-consistency`
  or similar) that fetches `--initial-cluster` and warns if it cannot
  verify identical gate settings across peers — best-effort only, since
  etcd has no pre-Raft peer discovery of flags today.

### Known limitation: bcrypt

`server/auth/store.go` uses `golang.org/x/crypto/bcrypt` for password
hashing. This is a pure Go (non-stdlib) implementation, so
`GODEBUG=fips140=only` does not intercept or panic on it — it is outside
Go's `crypto/fips140` enforcement boundary entirely. It is **not** a
blocker for running under `fips140=only`, but it is a gap if a consumer's
compliance posture requires all cryptographic primitives (not just
Go-runtime-enforced ones) to be FIPS-approved. This is called out as a
known limitation and explicitly left as **out of scope** for this KEP;
worth its own follow-up issue/KEP if a consumer needs it.

## Test Plan

### Unit tests

* `server/etcdserver/api/membership/member_test.go`: table-driven test
  asserting `computeMemberID` is deterministic and produces the existing
  SHA-1-derived value with the gate off, and a SHA-256-derived value with
  the gate on, for fixed inputs (regression-pin both algorithms so a
  future accidental change to either is caught).
* Same pattern for `RaftCluster.genID` in `cluster_test.go`.
* Verify gate-off path byte-for-byte matches current `sha1.Sum` output
  (no behavior change for the default-off case).

### Integration tests (`tests/integration`)

* Start a 3-node cluster with the gate **off**, then issue `MemberAdd`
  with the gate turned **on** for the member serving the request only →
  assert the new member joins successfully and the Cluster ID is
  unchanged.
* Start a 3-node cluster with **mixed** gate settings across members,
  issue several `MemberAdd`/`MemberRemove` cycles from different members
  → assert no `ErrClusterIDMismatch` occurs and cluster health remains
  green throughout (validates fact 1 from Motivation).
* Negative test: attempt a green-field static bootstrap with
  intentionally mismatched gate settings across `--initial-cluster`
  peers → assert the cluster fails to form with a clear
  `ErrClusterIDMismatch`-based error rather than a silent split-brain or
  partial quorum.

### End-to-end tests (`tests/e2e`)

* **Greenfield**: bootstrap a brand-new 3/5-member cluster with
  `FIPSCompatibleHashing=true` on all members and the process itself run
  under `GODEBUG=fips140=only`. Assert: process starts without panic,
  cluster reaches quorum, basic `put`/`get`/`member list` succeed.
* **Brownfield upgrade**: start a cluster with the gate off (simulating
  an existing production cluster), perform a rolling restart flipping the
  gate on one member at a time (standard etcd feature-gate rollout
  pattern), then `member add` a new node once fully rolled out. Assert
  existing Member IDs/Cluster ID are byte-identical before and after the
  rollout, and the newly added member gets a valid ID.
* **Rollback**: from the brownfield-upgraded state above, roll the gate
  back to off one member at a time; assert cluster health and existing
  IDs are unaffected throughout.
* **Native FIPS smoke test**: add a CI job variant that runs the existing
  e2e suite (or a representative subset) with
  `GODEBUG=fips140=only` and the gate enabled, to catch any other
  latent non-FIPS-approved primitive usage introduced in the future
  (regression guard beyond this specific SHA-1 fix).
* **Mixed etcd binary version**: rolling upgrade from the previous minor
  (gate does not exist / is a no-op) to the new minor with the gate
  enabled only on the newer binaries mid-rollout; assert no disruption
  (validates the "mixed etcd binary versions" row of the compatibility
  matrix).

### Robustness tests

* Add the gate as a dimension to the existing `tests/robustness` fault
  injection matrix (network partition / process kill during a
  `MemberAdd` while the gate is enabled) to confirm no interaction with
  existing linearizability/consistency guarantees — expected result:
  none, since the change is confined to ID minting, not the Raft data
  path.

## Graduation Criteria

Following etcd's standard feature-gate lifecycle
(`pkg/featuregate`):

* **Alpha (v3.8, next minor)**
  * Gate exists, defaults to `false`.
  * All tests in the [Test Plan](#test-plan) above pass in CI, including
    the dedicated `GODEBUG=fips140=only` smoke job.
  * Migration guide published.
* **Beta (target: v3.9, one minor later, pending no `main`-only bugs
  reported)**
  * Default remains `false` (per etcd convention this can be revisited
    based on user feedback; FIPS is a niche, deployment-specific need so
    defaulting to `true` at Beta is not obviously correct the way it is
    for e.g. `FastLeaseKeepAlive` — recommend keeping default `false`
    through Beta and deciding at the GA proposal based on adoption
    signal).
  * At least one real consumer (e.g. a FIPS-mandated deployment) has
    exercised the brownfield upgrade + rollback path outside of CI.
  * Optional preflight consistency check (stretch goal above)
    implemented if there is operator demand.
* **GA**
  * No open bugs against the gate.
  * `LockToDefault` semantics per `pkg/featuregate` applied once the
    project is comfortable; whether GA default is `true` or `false` is a
    separate decision to be made at that time based on how the FIPS
    ecosystem around etcd has evolved (not committed to in this KEP).

Per the stated constraint, **none of these stages are backported** — each
graduation step lands on `main` and ships in the next minor's initial
release, exactly like every other feature gate in
`server/features/etcd_features.go`.

## Upgrade / Downgrade / Version Skew Strategy

* **Upgrade**: standard etcd feature-gate rollout — upgrade binaries
  first (gate off), then enable the gate member-by-member via a rolling
  restart with `--feature-gates=FIPSCompatibleHashing=true`. No data
  migration step exists or is needed, because no persisted data changes
  shape.
* **Downgrade/Rollback**: roll the gate back off member-by-member (or
  downgrade the binary entirely, for Alpha features, per etcd's normal
  Alpha-feature downgrade policy). Always safe per the compatibility
  matrix — no persisted state depends on which algorithm was used to
  mint a given ID.
* **Version skew**: safe in both directions with no negotiation required
  (see Motivation, fact 1, and the compatibility matrix's "Mixed etcd
  binary versions" row).

## Migration Guide

*(To be published as `Documentation/op-guide/fips.md`; summarized here.)*

### Enabling native FIPS mode on a new (greenfield) cluster

1. Build/deploy an etcd binary from a release that includes the
   `FIPSCompatibleHashing` feature gate (v3.8+).
2. On **every** member listed in `--initial-cluster`, set:
   ```
   --feature-gates=FIPSCompatibleHashing=true
   ```
   This must be identical across all founding members — see
   [Risks](#risks-and-mitigations).
3. Run the etcd process under native FIPS enforcement, e.g.:
   ```
   GODEBUG=fips140=only ./etcd --feature-gates=FIPSCompatibleHashing=true ...
   ```
4. Verify cluster health as usual (`etcdctl endpoint health`,
   `etcdctl member list`) and confirm the startup log line reporting the
   hash algorithm/Cluster ID matches across all members.

### Enabling native FIPS mode on an existing (brownfield) cluster

1. Upgrade all members to a binary that includes the feature gate
   (standard etcd rolling-upgrade procedure), gate left **off**.
2. Roll the gate on, one member at a time:
   ```
   --feature-gates=FIPSCompatibleHashing=true
   ```
   Existing Member IDs and the Cluster ID are untouched — this step is
   purely enabling the *capability* to mint new IDs safely.
3. Once fully rolled out, the cluster may be run under
   `GODEBUG=fips140=only`. Any subsequent `member add` will mint new
   Member IDs using the FIPS-approved hash automatically.
4. No data migration, snapshot, or WAL change is required at any point.

### Rolling back

1. Roll the gate back to `false` member-by-member (or downgrade the
   binary, if still within the Alpha-feature downgrade window).
2. Stop running with `GODEBUG=fips140=only`.
3. No cleanup step is required — existing Member/Cluster IDs, regardless
   of which algorithm minted them, remain valid indefinitely.

## Risks and Mitigations

| Risk | Mitigation |
|---|---|
| Operator enables the gate on only some founding members of a *new* cluster → Cluster ID mismatch, cluster fails to form. | Documented prominently; existing `ErrClusterIDMismatch` fails loudly rather than silently forming a split-brain; startup log line reports the effective algorithm/Cluster ID for operators/CI to assert on; optional preflight check considered for Beta. |
| Users interpret this KEP as "etcd is now FIPS 140-3 certified." | Explicit Non-Goal and repeated framing throughout docs: this removes a specific Go-runtime `fips140=only` panic, it is not a certification claim. |
| `bcrypt` remains non-FIPS-module code. | Documented as a known limitation, explicitly out of scope, candidate for a follow-up KEP. |
| Future code adds a new non-FIPS-approved primitive, regressing FIPS-mode support. | Dedicated CI job running (a subset of) the e2e suite under `GODEBUG=fips140=only` with the gate enabled catches this going forward. |
| Confusion about whether the flag is safe to flip on a running production cluster. | Compatibility matrix + migration guide are explicit that brownfield rollout/rollback is always safe; only green-field bootstrap requires founder consistency. |

## Alternatives Considered

* **A. Unconditionally replace SHA-1 with SHA-256, no feature gate.**
  Simpler code, but forces the ID-derivation change on every user with
  no opt-out, and — more importantly — silently changes Cluster ID
  values for anyone forming a *new* cluster on the new version even if
  they never asked for FIPS support, with no way to pin the old
  behavior. Rejected in favor of an explicit, reviewable, individually
  toggleable gate, consistent with "we don't add a flag which can't be
  safely enabled" (the flip side: don't make an unflagged change either
  when a flag can express the same capability more safely).
* **B. Auto-detect `GODEBUG=fips140=only` from the environment and
  silently switch hash algorithms.** Rejected — implicit, environment-
  driven behavior is hard to audit, hard to test deterministically, and
  reintroduces exactly the "inconsistent founders" risk *without* the
  operator ever making an explicit, visible choice (they could
  inconsistently set `GODEBUG` across founding members just as easily as
  inconsistently setting a flag, but with far less discoverability from
  etcd's own config/logs).
* **C. Ship a separate FIPS-only build (build tag), analogous to the
  Broadcom BoringCrypto downstream build.** Heavier: requires
  maintaining and distributing a second binary/artifact stream upstream,
  which is a much bigger commitment than a feature gate and doesn't
  compose with the existing feature-gate-based release process. A
  feature gate achieves the same outcome with a single binary.
* **D. Keep SHA-1 but see if Go's `fips140` mode allows an HMAC-SHA1
  construction (HMAC-SHA1 remains FIPS-approved for some legacy
  purposes even though raw SHA-1 hashing is not).** Investigated as a
  way to avoid any ID-value change at all. Rejected: Go's `fips140=only`
  enforcement blocks the `crypto/sha1` package's primitives at the API
  level regardless of the calling context (it has no notion of "this
  particular use of SHA-1 is a non-security identifier derivation, not a
  signature"), so wrapping in HMAC would still require moving off
  `crypto/sha1.Sum` and does not avoid an algorithm/value change; it just
  substitutes a different approved primitive than SHA-256 for no
  additional benefit.

## Open Questions

* Should the GA default be `true` or `false`? Deferred to the GA
  graduation proposal once real-world adoption signal exists (see
  Graduation Criteria).
* Should the optional preflight consistency checker
  (`etcdutl check fips-consistency`) be built at all, or is
  documentation + fail-loud behavior sufficient? Deferred to Beta
  planning based on user feedback after Alpha ships.

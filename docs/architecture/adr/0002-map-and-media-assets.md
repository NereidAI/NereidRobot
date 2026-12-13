<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# ADR-0002: Map and media asset reference contract

Date: 2026-12-13. Status: Accepted.

## 1. Verdict

Maps, photos, and point clouds never travel through the EdgeX readings
path. The device service emits small **asset reference events** (storage
key, size, hash, content type, retrieval locator); NereidEdge owns object
storage credentials and performs every byte transfer. Map assets use
immutable, versioned site-level keys, and both PGM/YAML grids and PCD
point clouds are first-class map formats.

## 2. Context

- A readings payload cannot carry multi-megabyte binaries: occupancy grids
  and camera images would blow message limits, cache budgets, and the
  MinInterval/MinDelta filtering model.
- WP-04 (media bypass and binary asset codecs) needs a fixed cross-repo
  contract before code is written, and it spans three components: the
  robot-local producer, the NereidRobot service, and NereidEdge.
- The robot must never hold cloud credentials. The service is a generic
  transport and must not grow object-storage clients or upload queues.
- Cameras exist both as ROS Image topics and as RTSP streams; acquisition
  mode is an integration property, not a new service capability.

## 3. Decision

### 3.1 Object storage key conventions

Maps use site-level, immutable, monotonic versions:

```text
maps/<site>/<floor>/<map>/v<n>/map.pgm
maps/<site>/<floor>/<map>/v<n>/map.yaml
maps/<site>/<floor>/<map>/v<n>/map.pcd
```

- `<site>`, `<floor>`, `<map>` are lowercase slug identifiers; `v<n>`
  starts at `v1` and never overwrites an existing version.
- PGM plus its YAML companion is the grid format consumed by nav2/AMCL;
  PCD is the first-class point-cloud map format. A version may carry any
  subset, but a PGM without its YAML companion is invalid.
- Photos follow the same versioning pattern under a separate root:
  `photos/<site>/<mission>/<capture>/v<n>/<file>.<ext>`. Point clouds
  produced outside mapping reuse `maps/` or a future `clouds/` root via a
  later revision; no root is added without an ADR.

### 3.2 Asset reference event

The service resource value is one JSON document, carried as a String
reading, never the asset bytes:

```json
{
  "asset_id": "uuid",
  "kind": "map",
  "storage_key": "maps/site-a/floor-1/lobby/v3/map.pgm",
  "content_type": "image/x-portable-graymap",
  "size_bytes": 1284506,
  "sha256": "hex digest",
  "staging_url": "http://robot-host:8501/stage/9f3c/map.pgm",
  "metadata": {
    "site": "site-a",
    "floor": "floor-1",
    "map": "lobby",
    "version": 3
  }
}
```

- `kind` is one of `map`, `photo`, `pointcloud`.
- `storage_key` follows section 3.1 and is the permanent object-storage
  key once NereidEdge completes the upload.
- `staging_url` is a short-lived, network-scoped locator on the robot
  host; NereidEdge pulls the bytes through it. The service only reports
  the locator the robot-side producer registers; it does not serve files.
- `sha256` and `size_bytes` are mandatory so uploads are verifiable
  end-to-end; `content_type` uses registered MIME types (PGM is
  `image/x-portable-graymap`, PCD is `model/pcd`).
- WP-04 implements the thin reference codec for this document. The
  neutral `Binary` value type remains reserved for small in-band payloads
  and is never used for map or image assets.

### 3.3 Credential and transfer ownership

1. A trigger resource (for example MapSave or Capture) starts the
   robot-side production step; the service invokes it through the normal
   generic write/action path, with no vendor vocabulary in the profile.
2. The robot-side producer stages files locally and reports the
   `staging_url` plus size and hash back through the service.
3. The service emits the reference event and caches nothing large.
4. NereidEdge consumes the event, fetches from `staging_url`, uploads to
   object storage using credentials that exist only in NereidEdge, and
   records the finalized `storage_key`.

### 3.4 RTSP as an acquisition mode

A camera may be acquired via RTSP instead of a ROS Image topic. The
service contracts no new resource for this: RTSP URLs belong in the
vendor template or mission configuration, the sidecar or robot-side
stack handles the stream, and a capture still produces the same reference
event. The service never proxies, transcodes, or mirrors video.

## 4. Consequences

- WP-04 is unblocked: it builds trigger resources and the reference
  codec against this document shape, plus hardware-in-the-loop transfer
  validation rather than binary unit tests.
- Lifelong map gating and map acceptance compare immutable versions
  instead of mutating a single map file.
- Object-storage outages cannot block the robot: the artifact stays
  staged locally while NereidEdge retries the transfer.
- Any future asset root or reference field is an additive, ADR-gated
  change, matching the additive contract rule.

## 5. References

- Work package definitions and dependency order:
  `../../development/integration-workplan.md` (WP-04, WP-08).
- Scope boundary that forbids storage clients and robot behavior in the
  service: `../scope.md`.

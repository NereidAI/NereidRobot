#!/bin/sh
# Copyright (C) 2026 NereidAI
# SPDX-License-Identifier: Apache-2.0
#
# Render the host-side bridge configuration for the co-located EdgeX
# deployment (ADR-003). The tracked template bridge.edgex.json5 contains no
# addresses, only the __EDGEX_GATEWAY__ placeholder. This script discovers
# the EdgeX network gateway through Docker and writes a local, git-ignored
# bridge.edgex.runtime.json5 that the bridge container mounts. Re-run it
# whenever the EdgeX network is re-created or re-addressed.
set -eu

cd "$(dirname "$0")"

network="${EDGEX_NETWORK:-edgex_edgex-network}"
gateway=$(docker network inspect "$network" -f '{{(index .IPAM.Config 0).Gateway}}' 2>/dev/null || true)

if [ -z "$gateway" ]; then
    echo "render-bridge-config: cannot determine the gateway of Docker network \"$network\"" >&2
    echo "render-bridge-config: start the EdgeX stack first, or set EDGEX_NETWORK" >&2
    exit 1
fi

# This deployment only supports IPv4 EdgeX networks; reject anything else
# explicitly rather than emitting a broken Zenoh endpoint.
case "$gateway" in
    *.*.*.*) ;;
    *)
        echo "render-bridge-config: unexpected gateway \"$gateway\" (an IPv4 address is required)" >&2
        exit 1
        ;;
esac

sed "s|__EDGEX_GATEWAY__|$gateway|g" bridge.edgex.json5 > bridge.edgex.runtime.json5
echo "render-bridge-config: wrote bridge.edgex.runtime.json5 ($network gateway $gateway)"

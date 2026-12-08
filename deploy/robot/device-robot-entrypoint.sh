#!/bin/sh
# Copyright (C) 2026 NereidAI
# SPDX-License-Identifier: Apache-2.0
#
# Image entrypoint: give the host-network Zenoh bridge a stable name without
# baking any subnet-specific address into the image or the device document.
#
# The zenoh-bridge container runs with network_mode: host because DDS
# discovery cannot cross a Docker network namespace, so Docker DNS cannot
# register it on the EdgeX user-defined network. From this container the
# bridge is reachable at the default-route gateway (the host itself).
# Discover that address at start time and publish it under the
# "zenoh-bridge" name used by the device Endpoint (tcp/zenoh-bridge:7447).
# The same image then works on any subnet and survives re-addressing.
#
# Set ZENOH_BRIDGE_HOSTNAME to another name, or to an empty string, to
# disable the mapping (for example a mock-only deployment).
set -u

NAME="${ZENOH_BRIDGE_HOSTNAME:-zenoh-bridge}"

if [ -n "$NAME" ]; then
    gateway=""
    if command -v ip >/dev/null 2>&1; then
        gateway=$(ip route show default 2>/dev/null | awk '{print $3; exit}')
    fi
    if [ -z "$gateway" ] && [ -r /proc/net/route ]; then
        # Fallback with no external binaries: /proc/net/route encodes the
        # default-route gateway as a little-endian hexadecimal word whose
        # four octets are stored in reverse order.
        hex=$(awk '$2 == "00000000" {print $3; exit}' /proc/net/route 2>/dev/null)
        if [ -n "$hex" ]; then
            o1=$((0x$(printf '%s' "$hex" | cut -c7-8)))
            o2=$((0x$(printf '%s' "$hex" | cut -c5-6)))
            o3=$((0x$(printf '%s' "$hex" | cut -c3-4)))
            o4=$((0x$(printf '%s' "$hex" | cut -c1-2)))
            gateway="$o1.$o2.$o3.$o4"
        fi
    fi

    if [ -n "$gateway" ]; then
        # Replace rather than append, so recreating the container never
        # accumulates stale entries on a persistent /etc/hosts.
        sed -i "/[[:space:]]${NAME}\$/d" /etc/hosts 2>/dev/null || true
        printf '%s %s\n' "$gateway" "$NAME" >> /etc/hosts
        echo "device-robot-entrypoint: mapped $NAME -> $gateway (default-route gateway)"
    else
        # A mock-only deployment has no bridge; warn instead of failing so
        # the service still starts in hardware-free test environments.
        echo "device-robot-entrypoint: warning: no default route found; \"$NAME\" was not mapped" >&2
    fi
fi

exec /device-robot "$@"

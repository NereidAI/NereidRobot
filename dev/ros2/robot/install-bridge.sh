#!/usr/bin/env bash
# Copyright (C) 2026 NereidAI
# SPDX-License-Identifier: Apache-2.0
#
# Install zenoh-bridge-ros2dds into $HOME on a robot, without root: the robots
# we attach to usually have no Docker and no passwordless sudo.
#
# Run it on the robot (see docs/development/local-ros2.md for the full flow):
#   scp dev/ros2/robot/{install-bridge.sh,bridge.json5} \
#       zenoh-plugin-ros2dds-<version>-aarch64-unknown-linux-gnu-standalone.zip \
#       sha256sums.txt <robot-user>@<robot>:~/
#   ssh <robot-user>@<robot> \
#       'ZENOH_BRIDGE_ARCHIVE=$HOME/zenoh-plugin-ros2dds-<version>-aarch64-unknown-linux-gnu-standalone.zip bash ~/install-bridge.sh'
#
# Environment overrides:
#   ZENOH_BRIDGE_VERSION   release to install            (default: 1.10.2)
#   ZENOH_BRIDGE_TARGET    release target triple         (default: aarch64-unknown-linux-gnu)
#   ZENOH_BRIDGE_BASE_URL  release download directory    (default: Eclipse download area)
#   ZENOH_BRIDGE_CONFIG    config file to install        (default: ./bridge.json5 next to this script)
#   ZENOH_BRIDGE_ARCHIVE   install from a local .zip instead of downloading
#                          (robots on an isolated network: fetch it on the
#                          workstation, scp it over, point this at the copy)
#   ZENOH_BRIDGE_SKIP_CONFIG=1  do not install a config file
set -euo pipefail

version=${ZENOH_BRIDGE_VERSION:-1.10.2}
target=${ZENOH_BRIDGE_TARGET:-aarch64-unknown-linux-gnu}
base_url=${ZENOH_BRIDGE_BASE_URL:-https://download.eclipse.org/zenoh/zenoh-plugin-ros2dds/${version}}
asset="zenoh-plugin-ros2dds-${version}-${target}-standalone.zip"

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
config_src=${ZENOH_BRIDGE_CONFIG:-${script_dir}/bridge.json5}

prefix=${HOME}/.local/zenoh-bridge
dest=${prefix}/${version}
bin=${dest}/zenoh-bridge-ros2dds

echo "==> host: $(uname -m) $(uname -s), installing ${version} (${target})"
echo "==> from: ${base_url}/${asset}"

if [ "$(uname -s)" != "Linux" ]; then
  echo "error: this script targets the robot's Linux host" >&2
  exit 1
fi

tmp=$(mktemp -d)
trap 'rm -rf "${tmp}"' EXIT

# sha256sums.txt lists absolute CI build paths, so it cannot be fed to
# `sha256sum -c`; match the asset name and compare the digests by hand.
verify_checksum() {
  local sums=$1 expected actual
  expected=$(grep --fixed-strings -- "/${asset}" "${sums}" | awk 'NR == 1 { print $1 }')
  if [ -z "${expected}" ]; then
    echo "warning: ${asset} is not listed in sha256sums.txt" >&2
    return 0
  fi
  actual=$(sha256sum "${tmp}/${asset}" | awk '{ print $1 }')
  if [ "${expected}" != "${actual}" ]; then
    echo "error: checksum mismatch for ${asset}" >&2
    echo "  expected ${expected}" >&2
    echo "  actual   ${actual}" >&2
    exit 1
  fi
  echo "==> checksum ok: ${actual}"
}

if [ -n "${ZENOH_BRIDGE_ARCHIVE:-}" ]; then
  echo "==> using local archive: ${ZENOH_BRIDGE_ARCHIVE}"
  cp -- "${ZENOH_BRIDGE_ARCHIVE}" "${tmp}/${asset}"
  sums="$(dirname -- "${ZENOH_BRIDGE_ARCHIVE}")/sha256sums.txt"
  if [ -f "${sums}" ]; then
    verify_checksum "${sums}"
  else
    echo "warning: no ${sums}; checksum not verified" >&2
  fi
else
  curl --fail --silent --show-error --location \
    --output "${tmp}/${asset}" "${base_url}/${asset}"
  if curl --fail --silent --show-error --location \
    --output "${tmp}/sha256sums.txt" "${base_url}/sha256sums.txt" 2>/dev/null; then
    verify_checksum "${tmp}/sha256sums.txt"
  else
    echo "warning: no sha256sums.txt published for ${version}; skipping checksum" >&2
  fi
fi

unzip -q -o "${tmp}/${asset}" -d "${tmp}/unpacked"
if [ ! -f "${tmp}/unpacked/zenoh-bridge-ros2dds" ]; then
  echo "error: ${asset} does not contain a zenoh-bridge-ros2dds binary" >&2
  exit 1
fi

# The release ships the bridge plus libzenoh_plugin_ros2dds.so, which the
# binary loads from its own directory (plugin search path: CurrentExeParent).
# Install both side by side; a lone binary fails at startup with a missing
# plugin. current_exe() resolves symlinks, so ~/.local/bin can point here.
mkdir -p "${dest}" "${HOME}/.local/bin"
cp -a "${tmp}/unpacked/." "${dest}/"
chmod 0755 "${dest}/zenoh-bridge-ros2dds"
ln --symbolic --force "${bin}" "${HOME}/.local/bin/zenoh-bridge-ros2dds"

echo "==> installed: ${bin}"
echo "==> on PATH:  ${HOME}/.local/bin/zenoh-bridge-ros2dds"

if [ "${ZENOH_BRIDGE_SKIP_CONFIG:-0}" != "1" ] && [ -f "${config_src}" ]; then
  config_dir=${XDG_CONFIG_HOME:-${HOME}/.config}/zenoh
  mkdir -p "${config_dir}"
  install -m 0644 "${config_src}" "${config_dir}/bridge.json5"
  echo "==> config:    ${config_dir}/bridge.json5"
elif [ "${ZENOH_BRIDGE_SKIP_CONFIG:-0}" != "1" ]; then
  echo "warning: no config found at ${config_src}; not installing one" >&2
fi

echo
echo "Start it in the foreground (ROS_DISTRO matters: the bridge bundles"
echo "message definitions for every distribution and picks by this variable):"
echo "  ROS_DISTRO=${ROS_DISTRO:-humble} ${HOME}/.local/bin/zenoh-bridge-ros2dds -c \${XDG_CONFIG_HOME:-\$HOME/.config}/zenoh/bridge.json5"

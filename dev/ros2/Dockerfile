# Copyright (C) 2026 NereidAI
# SPDX-License-Identifier: Apache-2.0
#
# Local ROS 2 development image. Keep the base tag equal to the robot's ROS 2
# distribution: the arm64 robot runs the same distribution natively, and
# message definitions are not portable across distributions.
#
# This repo's reference robot runs Ubuntu 22.04 + Humble, hence the defaults.

ARG ROS_IMAGE=ros:humble-ros-base
FROM ${ROS_IMAGE}

ARG ROS_DISTRO=humble
ARG DEBIAN_FRONTEND=noninteractive
# Host UID/GID, injected by compose from dev/ros2/.env, so colcon and
# `ros2 pkg create` leave user-owned files in the bind-mounted workspace.
ARG LOCAL_UID=1000
ARG LOCAL_GID=1000

# CycloneDDS is the RMW validated against zenoh-bridge-ros2dds. The demo nodes
# give the container a self-contained talker/listener smoke test; colcon and
# rosdep are the normal package-authoring tools.
RUN apt-get update \
 && apt-get install --yes --no-install-recommends \
      ros-${ROS_DISTRO}-rmw-cyclonedds-cpp \
      ros-${ROS_DISTRO}-demo-nodes-cpp \
      ros-${ROS_DISTRO}-demo-nodes-py \
      python3-colcon-common-extensions \
      python3-rosdep \
 && rm -rf /var/lib/apt/lists/*

# Give the host UID a passwd entry: rclpy resolves the current user (and
# `ros2 pkg create` reads its maintainer name) through getpwuid, which fails
# for a bare numeric UID. Images differ in what they ship (22.04 has no user,
# 24.04 ships `ubuntu` at 1000), so reuse the account when the UID exists.
RUN set -eux; \
    getent group "${LOCAL_GID}" >/dev/null || groupadd --gid "${LOCAL_GID}" dev; \
    if getent passwd "${LOCAL_UID}" >/dev/null; then \
      existing=$(getent passwd "${LOCAL_UID}" | cut -d: -f1); \
      usermod --home /home/dev --move-home --gid "${LOCAL_GID}" "${existing}" \
        || usermod --home /home/dev --gid "${LOCAL_GID}" "${existing}"; \
    else \
      useradd --uid "${LOCAL_UID}" --gid "${LOCAL_GID}" \
        --home-dir /home/dev --create-home --shell /bin/bash dev; \
    fi; \
    mkdir -p /home/dev; \
    chown -R "${LOCAL_UID}:${LOCAL_GID}" /home/dev

ENV RMW_IMPLEMENTATION=rmw_cyclonedds_cpp
ENV HOME=/home/dev
USER ${LOCAL_UID}:${LOCAL_GID}
WORKDIR /ws
CMD ["sleep", "infinity"]

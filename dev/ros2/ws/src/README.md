<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# ROS 2 workspace for the local development container

`src/` is mounted at `/ws/src` in the `ros2` service from
`dev/ros2/compose.yaml`. The container runs as your host UID, so colcon and
`ros2 pkg create` never leave root-owned files here.

Point `ROS2_WS` at an existing workspace to use it instead of this directory:

```bash
ROS2_WS=$HOME/ros2_ws docker compose --profile local up -d
```

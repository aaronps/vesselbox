#!/bin/bash
# Copyright 2026 Aaron Perez Sanchez <aaronperezsanchez@hotmail.com>
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# Example script to create a vesselbox environment with plain docker.
# Deliberately simple: it covers the common case, users with other needs
# can read it and adapt it.

set -e

NAME=
IMAGE=
PORTS=()
RESTART=
INSECURE=
DIND=
VESSELBOX_IMAGE=${VESSELBOX_IMAGE:-}

# fixed options for the environment container; the name options, the signal
# options, the ports and the restart policy are appended to these below
CREATE_ARGS=(
    --cap-add SYS_ADMIN
    --cap-add SYS_NICE
    --cap-add SYS_PTRACE
    --cap-add NET_ADMIN
    --cgroupns=private
    --device /dev/fuse:/dev/fuse
    --read-only
    --tmpfs /tmp
)

while [ $# -ge 1 ]; do case $1 in

    --port=*)
        PORTS+=("${1#*=}")
        shift
        ;;

    --port)
        [ $# -lt 2 ] && { echo "--port requires argument"; exit 1; }
        PORTS+=("$2")
        shift 2
        ;;

    --restart)
        RESTART=always
        shift
        ;;

    --insecure)
        INSECURE=1
        shift
        ;;

    --dind)
        DIND=1
        shift
        ;;

    --systemd)
        CREATE_ARGS+=(-e VESSELBOX_SIGNAL=SIGRTMIN+3)
        shift
        ;;

    --signal=*)
        CREATE_ARGS+=(-e "VESSELBOX_SIGNAL=${1#*=}")
        shift
        ;;

    --signal)
        [ $# -lt 2 ] && { echo "--signal requires argument"; exit 1; }
        CREATE_ARGS+=(-e "VESSELBOX_SIGNAL=$2")
        shift 2
        ;;

    --help)
        echo "Usage: $(basename $0) NAME IMAGE [--systemd|--signal SIGNAL] [--port HOST:CONTAINER]... [--restart] [--insecure] [--dind]"
        echo ""
        echo "Create a vesselbox environment using docker."
        echo ""
        echo "  NAME        name for the vesselbox, shared with the volume, container and hostname"
        echo "  IMAGE       registry image reference to provision from (e.g. ghcr.io/aaronps/vesselbox/ubuntu:24.04)"
        echo "  --dind      use the Dockerd-in-Docker supervisor image"
        echo "  --systemd   force using the systemd exit signal to stop the environment"
        echo "  --signal SIGNAL  use signal SIGNAL to stop the environment (default is autodetect systemd)"
        echo "  --port HOST:CONTAINER  forward a port, may be repeated (e.g. --port 2222:22)"
        echo "  --restart   create the container with --restart always"
        echo "  --insecure  allow insecure registry connections when pulling the image"
        echo "  --help      show this help message"
        echo ""
        echo "If you need to forward more ports after creation, stop the environment"
        echo "then re-run $(basename $0) with the same arguments, adding the new forwarded ports."
        exit 0
        ;;

    *)
        if [ -z "$NAME" ]; then
            NAME=$1
        elif [ -z "$IMAGE" ]; then
            IMAGE=$1
        else
            echo "Unknown argument: $1"
            exit 1
        fi
        shift
        ;;

esac done

if [ -z "$VESSELBOX_IMAGE" ]; then
    if [ -n "$DIND" ]; then
        VESSELBOX_IMAGE=ghcr.io/aaronps/vesselbox/vesselbox:dind
    else
        VESSELBOX_IMAGE=ghcr.io/aaronps/vesselbox/vesselbox:latest
    fi
fi

test -n "$NAME" || { echo "NAME is required (see --help)"; exit 1; }
test -n "$IMAGE" || { echo "IMAGE is required (see --help)"; exit 1; }

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
SECCOMP="$SCRIPT_DIR/../vesselbox.json"
test -f "$SECCOMP" || { echo "Seccomp profile not found: $SECCOMP"; exit 1; }

# --- volume: initialize or reuse ---

INIT_ARGS=(init "--registry=$IMAGE")
[ -n "$INSECURE" ] && INIT_ARGS+=(--insecure)
RUN_INIT=1

if docker volume inspect "$NAME" > /dev/null 2>&1; then
    read -r -p "Volume '$NAME' already exists. Reinitialize it? All data will be lost [yes/no]: " ANSWER
    case "$ANSWER" in
        yes|y|Yes|YES|Y)
            echo "Reinitializing the existing volume"
            INIT_ARGS+=(--force)
            ;;
        *)
            echo "Reusing the existing volume with its data"
            RUN_INIT=
            ;;
    esac
fi

# a leftover container would collide with the new one
if docker container inspect "$NAME" > /dev/null 2>&1; then
    echo "Removing existing container '$NAME'"
    docker rm -f "$NAME" > /dev/null
fi

# --- initialize the volume ---

if [ -n "$RUN_INIT" ]; then
    docker run --rm -it \
        --cap-add SYS_ADMIN \
        --security-opt "seccomp=$SECCOMP" \
        --device /dev/fuse:/dev/fuse \
        --read-only \
        --tmpfs /tmp \
        -v "$NAME:/tenant" \
        --entrypoint vesselbox-setup \
        "${VESSELBOX_IMAGE}" \
        "${INIT_ARGS[@]}"
fi

# --- create the container ---

CREATE_ARGS+=(
    --name "$NAME"
    --hostname "$NAME"
    --security-opt "seccomp=$SECCOMP"
    -v "$NAME:/tenant"
)

for PORT in "${PORTS[@]}"; do
    CREATE_ARGS+=(-p "$PORT")
done

[ -n "$RESTART" ] && CREATE_ARGS+=(--restart "$RESTART")

docker create "${CREATE_ARGS[@]}" "${VESSELBOX_IMAGE}" > /dev/null

echo ""
echo "Vesselbox '$NAME' created."
echo "  Start it: docker start $NAME"
echo "  Stop it:  docker stop $NAME"
echo "  Remove:   docker rm -f $NAME   # volume '$NAME' and its data survive"

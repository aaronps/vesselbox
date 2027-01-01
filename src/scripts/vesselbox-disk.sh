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


# mount $1 (a disk image) on $2 as a loop device. Called without a disk it
# does nothing.

set -eu

DISK="${1:-}"
VOLUME_DIR="${2:-}"
MAX_TRIES=10
LOOPDEV=

cleanup() {
    rc=$?

    [ -n "$LOOPDEV" ] && losetup -d "$LOOPDEV" 2>/dev/null || true
    rm -f /dev/loop-control
    [ -n "$LOOPDEV" ] && rm -f "$LOOPDEV"

    exit "$rc"
}

[ -n "$DISK" ] || exit 0

[ -n "$VOLUME_DIR" ] || { echo "vesselbox-disk: no target directory given"; exit 1; }
[ -e "$DISK" ] || { echo "vesselbox-disk: $DISK does not exist"; exit 1; }
[ -d "$VOLUME_DIR" ] || { echo "vesselbox-disk: $VOLUME_DIR does not exist in the image"; exit 1; }

if mountpoint -q "$VOLUME_DIR"; then
    mounted_source=$(findmnt -n -o SOURCE "$VOLUME_DIR" 2>/dev/null || true)
    mounted_backing=$(cat "/sys/block/${mounted_source#/dev/}/loop/backing_file" 2>/dev/null || true)
    if [ -n "$mounted_backing" ] && [ "$mounted_backing" = "$(realpath "$DISK")" ]; then
        exit 0
    fi
    echo "vesselbox-disk: $VOLUME_DIR has something already mounted"
    exit 1
fi

trap cleanup EXIT

mknod /dev/loop-control c 10 237

try=0
while [ "$try" -lt "$MAX_TRIES" ]; do
    try=$((try + 1))

    dev=$(losetup -f) || { echo "vesselbox-disk: no free loop device"; exit 1; }
    minor=${dev#/dev/loop}

    mknod "$dev" b 7 "$minor"

    if losetup "$dev" "$DISK"; then
        LOOPDEV=$dev
        break
    fi

    rm -f "$dev"
done

[ -n "$LOOPDEV" ] || { echo "vesselbox-disk: could not attach $DISK in $MAX_TRIES tries"; exit 1; }

mount "$LOOPDEV" "$VOLUME_DIR"

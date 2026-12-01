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


# if $VESSELBOX_DISK is defined, mount it to /tenant as a loop device. It is
# automatically freed on container exit

set -eu

VOLUME_DIR=/tenant
MAX_TRIES=10
LOOPDEV=

cleanup() {
    rc=$?

    [ -n "$LOOPDEV" ] && losetup -d "$LOOPDEV" 2>/dev/null || true
    rm -f /dev/loop-control
    [ -n "$LOOPDEV" ] && rm -f "$LOOPDEV"

    exit "$rc"
}

[ -n "${VESSELBOX_DISK:-}" ] || exit 0

[ -e "$VESSELBOX_DISK" ] || { echo "vesselbox-disk: $VESSELBOX_DISK does not exist"; exit 1; }
[ -d "$VOLUME_DIR" ] || { echo "vesselbox-disk: $VOLUME_DIR does not exist in the image"; exit 1; }

if mountpoint -q "$VOLUME_DIR"; then
    echo "vesselbox-disk: $VOLUME_DIR has something already mounted, either don't do it or unset VESSELBOX_DISK"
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

    if losetup "$dev" "$VESSELBOX_DISK"; then
        LOOPDEV=$dev
        break
    fi

    rm -f "$dev"
done

[ -n "$LOOPDEV" ] || { echo "vesselbox-disk: could not attach $VESSELBOX_DISK in $MAX_TRIES tries"; exit 1; }

mount "$LOOPDEV" "$VOLUME_DIR"

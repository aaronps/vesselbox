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

set -e

VOLUME_DIR=/data
RUN_COMMAND="${@:-/usr/sbin/init}"

pre_checks() {
    test -e "$VOLUME_DIR" || { echo "Volume $VOLUME_DIR does not exists"; exit 1; }
    test -d "$VOLUME_DIR" || { echo "Volume $VOLUME_DIR is not a directory"; exit 1; }
}

prepare_volume() {
    cp /etc/hostname $VOLUME_DIR/etc/hostname
    cp /etc/resolv.conf $VOLUME_DIR/etc/resolv.conf

    # "shared" may be needed when/if using DinD as a sibling container.
    # mount --make-shared $VOLUME_DIR

    # They said to mount tmpfs on /tmp, but it works without it.
    # May make this configurable in the future.
    # mount -t tmpfs tmpfs $VOLUME_DIR/tmp

    # ensure mount directories exists
    mkdir -p $VOLUME_DIR/{tmp,run,proc,sys,dev}

    mount -t tmpfs tmpfs $VOLUME_DIR/run
    mkdir $VOLUME_DIR/run/lock
    mount -t tmpfs tmpfs $VOLUME_DIR/run/lock
    mount --bind /proc $VOLUME_DIR/proc
    mount --bind /sys $VOLUME_DIR/sys

    # systemd required: rw cgroups
    mount -o remount,rw /sys/fs/cgroup
    mount --bind /sys/fs/cgroup $VOLUME_DIR/sys/fs/cgroup

    mount --rbind /dev $VOLUME_DIR/dev
    
    # Without utmp you won't see 'who's logged in, touch it for best-effort.
    touch $VOLUME_DIR/run/utmp || true
}

pre_checks

prepare_volume

# Some docs said to add env var container=docker, but I found it works without,
# we will see.
# export container=docker

# Pull the old switcheroo: pivot, priv, exec
exec /usr/local/sbin/vesselbox-init "$VOLUME_DIR" -- "${RUN_COMMAND}"

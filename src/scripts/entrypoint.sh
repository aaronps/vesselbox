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

usage() {
    cat <<'EOF'
Usage: entrypoint.sh [OPTION | COMMAND [ARGS ...]]

Run the vesselbox supervisor, or run operator tasks.

Options:
  --init [ARGS...]      Initialize the tenant volume
  --clone [ARGS...]     Clone into the tenant volume
  --help, -h            Show this help message

Arguments:
  (none)                Boot the tenant OS inside the supervisor
  COMMAND [ARGS...]     Run a one-off command inside the tenant environment

Examples:
  entrypoint.sh
  entrypoint.sh bash
  entrypoint.sh cat /etc/os-release
  entrypoint.sh --init --registry=ghcr.io/aaronps/vesselbox/ubuntu:24.04
  entrypoint.sh --init --force
  entrypoint.sh --clone --clone-source=/images/old.disk
EOF
}

case "${1-}" in
    --init)
        shift
        exec vesselbox-setup init "$@"
        ;;
    --clone)
        shift
        exec vesselbox-setup clone "$@"
        ;;
    --help|-h)
        usage
        exit 0
        ;;
esac

VESSELBOX_SYS_MODE="${VESSELBOX_SYS_MODE:-default}"

VOLUME_DIR=/tenant
DISK_IMG=/config/disk.img

[ -z "${VESSELBOX_DISK+x}" ] || {
    echo "VESSELBOX_DISK is no longer supported; mount the disk image at $DISK_IMG instead" >&2
    exit 1
}

pre_checks() {
    test -e "$VOLUME_DIR" || { echo "Volume $VOLUME_DIR does not exists"; exit 1; }
    test -d "$VOLUME_DIR" || { echo "Volume $VOLUME_DIR is not a directory"; exit 1; }
}

# Merge the container provided /etc/hosts into the vesselbox's one, using a fenced block.
merge_hosts() {
    local hosts=/etc/hosts
    local begin="# BEGIN vesselbox-managed"
    local end="# END vesselbox-managed"
    # keep what the user added outside of the managed block
    local user_entries=$(/usr/local/sbin/chroot-io "$VOLUME_DIR" read /etc/hosts 2>/dev/null | \
        awk -v b="$begin" -v e="$end" '$0 == b {inblk=1; next} $0 == e {inblk=0; next} !inblk'
    )

    {
        echo "$begin"
        cat /etc/hosts
        echo "$end"
        if [ -n "$user_entries" ]; then
            echo "$user_entries"
        fi
    } | /usr/local/sbin/chroot-io "$VOLUME_DIR" write "$hosts"
}

# Manage /etc/resolv.conf: keep updating it as long as it has the marker.
merge_resolv() {
    local resolv=/etc/resolv.conf
    
    local current
    current=$(/usr/local/sbin/chroot-io "$VOLUME_DIR" read "$resolv" 2>/dev/null) || true
    if [ -n "$current" ] && ! grep -q '# Managed-by-vesselbox.' <<< "$current"; then
        return 0
    fi

    {
        echo '# Managed-by-vesselbox. Delete this line to manage yourself.'
        echo '# To restore vesselbox management, delete or truncate this file.'
        grep -vE '^[[:space:]]*(#|;|$)' /etc/resolv.conf || true
    } | /usr/local/sbin/chroot-io "$VOLUME_DIR" write "$resolv"
}

setup_cgroups() {
    mount -o remount,rw /sys/fs/cgroup

    mkdir -p /sys/fs/cgroup/supervisor \
             /sys/fs/cgroup/tenant/main \
             /sys/fs/cgroup/tenant/dind

    local proc
    for proc in $(cat /sys/fs/cgroup/cgroup.procs); do
        { echo "$proc" > /sys/fs/cgroup/supervisor/cgroup.procs; } 2>/dev/null || true
    done

    local avail=$(cat /sys/fs/cgroup/cgroup.controllers)
    for ctrl in cpu cpuset io memory pids; do
        case " $avail " in
            *" $ctrl "*)
                echo "+$ctrl" > /sys/fs/cgroup/cgroup.subtree_control
                ;;
        esac
    done

    # main and dind are the places where processes live; delegate controllers
    # before anything moves into the tenant tree.
    avail=$(cat /sys/fs/cgroup/tenant/cgroup.controllers)
    for ctrl in cpu cpuset io memory pids; do
        case " $avail " in
            *" $ctrl "*)
                echo "+$ctrl" > /sys/fs/cgroup/tenant/cgroup.subtree_control
                ;;
        esac
    done

    # Reserve pids so the tenant cannot starve the supervisor.
    local pids_max=$(cat /sys/fs/cgroup/pids.max)
    if [ "$pids_max" != "max" ]; then
        local tenant_pids=$((pids_max - 64))
        [ "$tenant_pids" -lt 1 ] && tenant_pids=1
        echo "$tenant_pids" > /sys/fs/cgroup/tenant/pids.max
    fi
}

# work in progress
setup_sys_overlay() {
    local sys_overlay=/tmp/.vesselbox-sys

    mkdir -p "$sys_overlay/upper" "$sys_overlay/work"

    mount -t overlay overlay \
        -o "lowerdir=/sys,upperdir=$sys_overlay/upper,workdir=$sys_overlay/work" \
        "$VOLUME_DIR/sys"

    rm -rf "$VOLUME_DIR/sys/firmware" \
           "$VOLUME_DIR/sys/block/*" \
           "$VOLUME_DIR/sys/class/block/*" \
           "$VOLUME_DIR/sys/dev/block/*" 
        #    "$VOLUME_DIR/sys/devices/virtual/block/*"
        #    "$VOLUME_DIR/sys/class/scsi_disk/*" 

}

# Copy readable attribute files of a sysfs tree, skipping symlinks and unreadable.
copy_sysfs_tree() {
    local src="$1" dst="$2" file rel

    find "$src" -type f | while read -r file; do
        rel="${file#$src/}"
        mkdir -p "$dst/$(dirname "$rel")"
        cat "$file" > "$dst/$rel" 2>/dev/null || rm -f "$dst/$rel"
    done
}

findout_cpu_range() {
    local cpus quota period

    cpus=$(nproc)
    read -r quota period < /sys/fs/cgroup/cpu.max 2>/dev/null || true
    if [ -n "$quota" ] && [ "$quota" != "max" ]; then
        quota=$(( (quota + period - 1) / period ))
        [ "$quota" -lt "$cpus" ] && cpus=$quota
    fi

    if [ "$cpus" -ge 2 ]; then
        echo "0-$((cpus - 1))"
    else
        echo 0
    fi
}

setup_sys_fake() {
    mount -t tmpfs tmpfs "$VOLUME_DIR/sys"

    mkdir -p "$VOLUME_DIR/sys/fs/cgroup" \
             "$VOLUME_DIR/sys/dev/block" \
             "$VOLUME_DIR/sys/devices/system/cpu" \
             "$VOLUME_DIR/sys/devices/virtual/net" \
             "$VOLUME_DIR/sys/class/net" \
             "$VOLUME_DIR/sys/kernel"

    local cpu_range="$(findout_cpu_range)"

    echo "$cpu_range" > "$VOLUME_DIR/sys/devices/system/cpu/possible"
    echo "$cpu_range" > "$VOLUME_DIR/sys/devices/system/cpu/present"
    echo "$cpu_range" > "$VOLUME_DIR/sys/devices/system/cpu/online"
    : > "$VOLUME_DIR/sys/devices/system/cpu/offline"

    cp /sys/kernel/cpu_byteorder "$VOLUME_DIR/sys/kernel/cpu_byteorder"

    # network interfaces are namespaced and supposedly safe to expose.
    for iface in /sys/class/net/*; do
        name="${iface##*/}"
        [ -d "/sys/devices/virtual/net/$name" ] || continue
        ln -s "../../devices/virtual/net/$name" \
              "$VOLUME_DIR/sys/class/net/$name"
        copy_sysfs_tree "/sys/devices/virtual/net/$name" \
                        "$VOLUME_DIR/sys/devices/virtual/net/$name"
    done
}

# custom /dev for the tenant
setup_dev() {
    target_dev="$1/dev"

    mount -t tmpfs -o nosuid,noexec,mode=755,size=65536k tmpfs "$target_dev"

    cp -a -x /dev/. "$target_dev/"
    rm -f "$target_dev/fuse"
    
    # special case: console
    [ -e /dev/console ] && {
        rm -f "$target_dev/console"
        touch "$target_dev/console"
        mount --bind /dev/console "$target_dev/console"
    }

    mkdir -p "$target_dev/pts" "$target_dev/shm" "$target_dev/mqueue"
    # devpts created later by vesselbox-init
    # mount -t devpts -o nosuid,noexec,relatime,gid=5,mode=620,ptmxmode=666 devpts "$target_dev/pts"
    if mount --move /dev/shm "$target_dev/shm" 2>/dev/null; then
        # Give the supervisor its own small /dev/shm.
        mount -t tmpfs -o nosuid,nodev,noexec,relatime,size=65536k shm /dev/shm
    else
        # /dev/shm wasn't a separate mountpoint (e.g. non-standard runtime).
        mount -t tmpfs -o nosuid,nodev,noexec,relatime,size=65536k shm "$target_dev/shm"
    fi
    mount -t mqueue -o nosuid,nodev,noexec,relatime mqueue "$target_dev/mqueue"
}

setup_run() {
    # setup tenant /run
    mount -t tmpfs -o nosuid,nodev,noexec,mode=755,size=64m tmpfs $VOLUME_DIR/run
    mkdir $VOLUME_DIR/run/lock
    mount -t tmpfs -o nosuid,nodev,noexec,mode=1777,size=5m tmpfs $VOLUME_DIR/run/lock
    
    # Without utmp you won't see 'who's logged in, touch it for best-effort.
    touch $VOLUME_DIR/run/utmp
}

delete_non_directory() {
    while (($# > 0)); do
        if [ -L "$1" ] || { [ -e "$1" ] && [ ! -d "$1" ]; }; then
            rm -f "$1"
        fi
        shift
    done
}

prepare_volume() {
    # we want the admin to be able to mount things for the tenant at any point
    mount --make-shared $VOLUME_DIR

    /usr/local/sbin/chroot-io "$VOLUME_DIR" write /etc/hostname < /etc/hostname

    # copy cloud-init only if the folder exists
    if /usr/local/sbin/chroot-io "$VOLUME_DIR" isdir /var/lib/cloud/seed/nocloud; then
        local tenant_hostname
        tenant_hostname=$(cat /etc/hostname)
        printf 'instance-id: %s\nlocal-hostname: %s\n' \
            "$tenant_hostname" "$tenant_hostname" \
            | /usr/local/sbin/chroot-io "$VOLUME_DIR" write /var/lib/cloud/seed/nocloud/meta-data
    fi

    merge_resolv

    merge_hosts

    # They said to mount tmpfs on /tmp, but it works without it.
    # May make this configurable in the future.
    # mount -t tmpfs tmpfs $VOLUME_DIR/tmp

    # ensure mount directories exists
    delete_non_directory $VOLUME_DIR/{tmp,run,proc,sys,dev}
    mkdir -p $VOLUME_DIR/{tmp,run,proc,sys,dev}

    setup_run

    # NOTE: proc is setup in vesselbox-init.c
    # setup_proc
    # mount --rbind /proc $VOLUME_DIR/proc

    case "${VESSELBOX_SYS_MODE}" in
        default|fake)
            setup_sys_fake
            ;;

        rbind)
            mount -o remount,rw /sys/fs/cgroup
            mount --rbind /sys $VOLUME_DIR/sys
            ;;

        overlay)
            setup_sys_overlay
            ;;

        *)
            echo "Unknown SYS mode"
            exit 1
            ;;
    esac

    setup_dev $VOLUME_DIR

}

setup_docker() {
    mount -t tmpfs -o nosuid,nodev,noexec,mode=755 tmpfs /run
    mount -t tmpfs -o nosuid,nodev,noexec,mode=755,size=4m tmpfs /etc/docker

    # dockerd writes a couple of sysctls, e.g. disabling IPv6 on the container
    # interfaces it creates.
    mount -t proc -o remount,rw proc /proc/sys \
        || mount -o remount,rw /proc/sys

    # docker storage on tenant but invisible
    # TODO: sanitize $VOLUME_DIR/var/lib/docker in case malicious tenant uses links.
    mkdir -p "$VOLUME_DIR/var/lib/docker" /var/lib/docker
    mount --bind "$VOLUME_DIR/var/lib/docker" /var/lib/docker
    mount --make-private /var/lib/docker
    mount -t tmpfs -o ro,mode=000 tmpfs "$VOLUME_DIR/var/lib/docker"
}

pre_checks

setup_cgroups

if [ -e "$DISK_IMG" ]; then
    [ -f "$DISK_IMG" ] || {
        echo "Tenant disk $DISK_IMG is not a regular file" >&2
        exit 1
    }
    echo "Mounting tenant disk..."
    /usr/local/sbin/vesselbox-disk.sh "$DISK_IMG" "$VOLUME_DIR"
fi

prepare_volume

if command -v dockerd >/dev/null 2>&1; then
    setup_docker
fi

# container=docker may be used by init systems to detect containerization
export container=docker

# vesselbox-console runs when needed and will create a fake console
if [ ! -e /dev/console ]; then
    export TERM=dumb
    /usr/local/sbin/vesselbox-console "$VOLUME_DIR/dev/console" || true
fi

exec /usr/local/sbin/vesselbox-init supervise "$VOLUME_DIR" -- "$@"

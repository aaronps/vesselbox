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

set -eu

VOLUME_DIR=${1:?missing tenant root}
CERT_DIR=/etc/docker/certs.d

mkdir -p "$CERT_DIR"

chroot-io "$VOLUME_DIR" find-files "$CERT_DIR" 2>/dev/null |
while IFS= read -r src; do
    [ -n "$src" ] || continue

    mkdir -p "$(dirname "$src")" || continue

    if ! chroot-io "$VOLUME_DIR" read "$src" > "$src" 2>/dev/null; then
        # if the chroot-io read failed the target file has been already created,
        # so we delete it to avoid empty files
        rm -f "$src"
    fi
done

daemon_json=$(
    chroot-io "$VOLUME_DIR" read /etc/docker/daemon.json 2>/dev/null |
        jq -c -s '
            (if length == 0 then {} else .[0] end)
            | if type == "object" then
                with_entries(select(
                    (.key == "registry-mirrors" or .key == "insecure-registries")
                    and (.value | type == "array" and all(.[]; type == "string"))
                ))
              else {} end
        ' 2>/dev/null
) || true
[ -n "$daemon_json" ] || daemon_json={}

printf '%s' "$daemon_json" > /etc/docker/daemon.json

group=$(
    chroot-io "$VOLUME_DIR" read /etc/docker/daemon.json 2>/dev/null |
        jq -r -s '
            (if length == 0 then null else .[0] end)
            | if type == "object" and (.group | type == "string")
              then .group else empty end
        ' 2>/dev/null
) || true
[ -n "$group" ] || group=docker

gid=
while IFS=: read -r name passwd line_gid members; do
    if [ "$name" = "$group" ]; then
        gid=$line_gid
        break
    fi
done < <(chroot-io "$VOLUME_DIR" read /etc/group 2>/dev/null || true)

case "$gid" in
    # ignore if empty or not numeric value
    ''|*[!0-9]*) ;;

    *) chgrp "$gid" "$VOLUME_DIR/run/docker.sock" || true ;;
esac

SUPERVISOR_IP=$(hostname -i)

socat UDP4-LISTEN:53,bind="$SUPERVISOR_IP",fork,reuseaddr UDP4:127.0.0.11:53 &
socat TCP4-LISTEN:53,bind="$SUPERVISOR_IP",fork,reuseaddr TCP4:127.0.0.11:53 &

exec dockerd \
    --data-root=/var/lib/docker \
    --exec-root=/run/docker \
    --pidfile=/run/docker.pid \
    --dns "$SUPERVISOR_IP" \
    --host=unix:///run/docker.sock

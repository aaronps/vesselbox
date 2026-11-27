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

ARG REGISTRY="docker.io"
ARG CACHE_ID="almalinux10"
ARG ALMA_MIRROR=""
ARG TZ=UTC LANG=C.UTF8

FROM $REGISTRY/library/almalinux:10

ARG TARGETARCH TARGETVARIANT CACHE_ID ALMA_MIRROR TZ LANG

RUN if [ -n "$ALMA_MIRROR" ]; then \
    sed -e "s|^mirrorlist=|#mirrorlist=|g" \
        -e "s|^# baseurl=https://repo.almalinux.org/almalinux|baseurl=$ALMA_MIRROR|g" \
        -i \
        /etc/yum.repos.d/almalinux*.repo; \
fi

ENV TZ=$TZ \
    LANG=$LANG

RUN --mount=type=cache,target=/var/cache/dnf,sharing=locked,id=dnf-cache-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    dnf -y --setopt=keepcache=1 update

RUN --mount=type=cache,target=/var/cache/dnf,sharing=locked,id=dnf-cache-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    dnf -y --setopt=keepcache=1 install openssh-server openssh-clients coreutils-common \
 && : > /etc/machine-id

# needed for running vesselboxes attached to stdin
COPY <<EOF /etc/systemd/system/console-getty.service.d/vesselbox-term.conf
[Service]
ExecStartPre=/bin/sh -c 'stty size < /dev/console 2>/dev/null | grep -qE "^[1-9]" && echo TERM=xterm > /run/console-getty-term.env || true'
EnvironmentFile=-/run/console-getty-term.env
EOF

RUN systemctl set-default multi-user.target \
 && systemctl unmask systemd-logind.service console-getty.service getty.target \
 && systemctl mask `systemctl list-unit-files '*mount' | awk '/mount/{print $1}'`
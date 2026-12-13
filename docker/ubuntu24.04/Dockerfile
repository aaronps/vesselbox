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
ARG CACHE_ID="ubuntu24.04"
ARG UBUNTU_MIRROR=""
ARG TZ=UTC LANG=C.UTF8

FROM $REGISTRY/library/ubuntu:24.04

ARG TARGETARCH TARGETVARIANT CACHE_ID UBUNTU_MIRROR TZ LANG

RUN if [ -n "$UBUNTU_MIRROR" ]; then sed -Ei "s,https?://(archive|security|ports)\.ubuntu\.com/ubuntu,${UBUNTU_MIRROR},g" /etc/apt/sources.list.d/ubuntu.sources; fi

ENV TZ=$TZ \
    LANG=$LANG

# As this instance is intended to be a complete system, and we use build cache for apt, remove the docker optimizations
RUN rm /etc/apt/apt.conf.d/docker-*

RUN --mount=type=cache,target=/var/lib/apt/lists,sharing=locked,id=apt-lists-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    --mount=type=cache,target=/var/cache/apt,sharing=locked,id=apt-cache-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get -y upgrade \
 && echo y | unminimize

RUN --mount=type=cache,target=/var/lib/apt/lists,sharing=locked,id=apt-lists-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    --mount=type=cache,target=/var/cache/apt,sharing=locked,id=apt-cache-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y systemd systemd-sysv dbus openssh-server less cloud-init \
 && systemctl enable cloud-init-local.service cloud-init.service cloud-config.service cloud-final.service \
 && systemctl is-enabled cloud-init-local.service cloud-init.service cloud-config.service cloud-final.service >/dev/null \
 && mkdir -p /var/lib/cloud/seed/nocloud \
 && rm -f /etc/ssh/ssh_host_* /var/lib/dbus/machine-id \
 && : > /etc/machine-id

COPY <<EOF /etc/cloud/cloud.cfg.d/99-vesselbox.cfg
datasource_list: [ NoCloud, None ]
network: { config: disabled }
preserve_hostname: true
EOF

# as ubuntu 24.04 doesn't have sshd-keygen.service unit, we take this from debian 13, modified to run when needed.
COPY <<EOF /etc/systemd/system/sshd-keygen.service
[Unit]
Description=Generate sshd host keys on first boot
ConditionPathIsReadWrite=/etc/ssh
ConditionPathIsSymbolicLink=!/etc/ssh
ConditionPathExists=!/etc/ssh/ssh_host_rsa_key
Before=ssh.service sshd.service sshd@.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=ssh-keygen -A

[Install]
WantedBy=ssh.service sshd.service sshd@.service ssh.socket
EOF

# needed for running vesselboxes attached to stdin
COPY <<EOF /etc/systemd/system/console-getty.service.d/vesselbox-console.conf
[Unit]
ConditionPathExists=!/run/vesselbox-console
EOF

RUN systemctl set-default multi-user.target \
 && systemctl mask systemd-resolved.service networkd-dispatcher.service $(systemctl list-unit-files | awk '/\.mount|.automount/{print $1}') \
 && systemctl enable sshd-keygen

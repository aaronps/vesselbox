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
ARG CACHE_ID="ubuntu26.04"
ARG UBUNTU_MIRROR=""
ARG TZ=UTC LANG=C.UTF8

FROM $REGISTRY/library/ubuntu:26.04

ARG TARGETARCH TARGETVARIANT CACHE_ID UBUNTU_MIRROR TZ LANG

RUN if [ -n "$UBUNTU_MIRROR" ]; then sed -Ei "s,https?://(archive|security|ports)\.ubuntu\.com/ubuntu,${UBUNTU_MIRROR},g" /etc/apt/sources.list.d/ubuntu.sources; fi

ENV TZ=$TZ \
    LANG=$LANG

# As this instance is intended to be a complete system, and we use build cache for apt, remove the docker optimizations
RUN rm /etc/apt/apt.conf.d/docker-*

RUN --mount=type=cache,target=/var/lib/apt/lists,sharing=locked,id=apt-lists-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    --mount=type=cache,target=/var/cache/apt,sharing=locked,id=apt-cache-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get -y upgrade 
#  && echo y | unminimize

RUN --mount=type=cache,target=/var/lib/apt/lists,sharing=locked,id=apt-lists-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    --mount=type=cache,target=/var/cache/apt,sharing=locked,id=apt-cache-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        systemd systemd-sysv dbus openssh-server less cloud-init sudo polkitd pkexec \
        vim nano unzip curl wget ca-certificates xz-utils zstd \
 && systemctl enable cloud-init-main.service cloud-init-local.service cloud-init-network.service cloud-config.service cloud-final.service \
 && systemctl is-enabled cloud-init-main.service cloud-init-local.service cloud-init-network.service cloud-config.service cloud-final.service >/dev/null \
 && mkdir -p /var/lib/cloud/seed/nocloud \
 && rm -f /etc/ssh/ssh_host_* /var/lib/dbus/machine-id \
 && : > /etc/machine-id

RUN if id -u ubuntu >/dev/null 2>&1; then userdel -r ubuntu; fi

COPY <<EOF /etc/cloud/cloud.cfg.d/99-vesselbox.cfg
datasource_list: [ NoCloud, None ]
network: { config: disabled }
preserve_hostname: true
EOF

# Without a default locale file cloud-init's locale module installs locales via apt on first boot.
COPY <<EOF /etc/default/locale
LANG=C.UTF-8
EOF

RUN systemctl set-default multi-user.target \
 && systemctl mask systemd-resolved.service \
                   systemd-resolved-varlink.socket \
                   systemd-resolved-monitor.socket \
                   netplan-configure.service \
                   tmp.mount

# Keep this line after all the `apt install` runs
RUN rm -f /usr/sbin/policy-rc.d

RUN mkdir -p /etc/systemd/system/service.d
# common context is provided by --build-context common=docker/common
COPY --from=common --chmod=644 systemd/service.d/99-vesselbox.conf /etc/systemd/system/service.d/99-vesselbox.conf

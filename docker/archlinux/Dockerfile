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
ARG CACHE_ID="archlinux"
ARG ARCH_MIRROR=""
ARG TZ=UTC LANG=en_US.UTF-8

FROM $REGISTRY/library/archlinux:latest

ARG TARGETARCH TARGETVARIANT CACHE_ID ARCH_MIRROR TZ LANG

RUN if [ -n "$ARCH_MIRROR" ]; then printf 'Server = %s/$repo/os/$arch\n' "$ARCH_MIRROR" > /etc/pacman.d/mirrorlist; fi

ENV TZ=$TZ \
    LANG=$LANG

RUN --mount=type=cache,target=/var/cache/pacman/pkg,sharing=locked,id=pacman-pkg-${CACHE_ID}-${TARGETARCH} \
    --mount=type=cache,target=/var/lib/pacman/sync,sharing=locked,id=pacman-sync-${CACHE_ID}-${TARGETARCH} \
    pacman -Syu --noconfirm

RUN --mount=type=cache,target=/var/cache/pacman/pkg,sharing=locked,id=pacman-pkg-${CACHE_ID}-${TARGETARCH} \
    --mount=type=cache,target=/var/lib/pacman/sync,sharing=locked,id=pacman-sync-${CACHE_ID}-${TARGETARCH} \
    pacman -S --needed --noconfirm \
        openssh less cloud-init sudo polkit \
        vim ex-vi-compat nano unzip curl wget ca-certificates xz zstd \
 && systemctl enable sshd \
 && systemctl enable cloud-init-local.service cloud-init-main.service cloud-init-network.service cloud-config.service cloud-final.service \
 && systemctl is-enabled cloud-init-local.service cloud-init-main.service cloud-init-network.service cloud-config.service cloud-final.service >/dev/null \
 && mkdir -p /var/lib/cloud/seed/nocloud \
 && rm -f /etc/ssh/ssh_host_* \
 && : > /etc/machine-id

COPY <<EOF /etc/cloud/cloud.cfg.d/99-vesselbox.cfg
datasource_list: [ NoCloud, None ]
network: { config: disabled }
preserve_hostname: true
EOF

RUN systemctl set-default multi-user.target \
 && systemctl mask tmp.mount

RUN mkdir -p /etc/systemd/system/service.d
# common context is provided by --build-context common=docker/common
COPY --from=common --chmod=644 systemd/service.d/99-vesselbox.conf /etc/systemd/system/service.d/99-vesselbox.conf

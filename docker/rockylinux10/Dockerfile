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
ARG CACHE_ID="rockylinux10"
ARG ROCKY_MIRROR=""
ARG TZ=UTC LANG=C.UTF8

FROM $REGISTRY/rockylinux/rockylinux:10

ARG TARGETARCH TARGETVARIANT CACHE_ID ROCKY_MIRROR TZ LANG

RUN if [ -n "$ROCKY_MIRROR" ]; then \
    sed -e "s|^mirrorlist=|#mirrorlist=|g" \
        -e "s|^#baseurl=http://dl.rockylinux.org/\$contentdir|baseurl=$ROCKY_MIRROR|g" \
        -i \
        /etc/yum.repos.d/rocky*.repo; \
fi

ENV TZ=$TZ \
    LANG=$LANG

# when installing packages, also install documentation, like real server
RUN sed -i 's/tsflags=nodocs/#tsflags=nodocs/' /etc/dnf/dnf.conf

RUN --mount=type=cache,target=/var/cache/dnf,sharing=locked,id=dnf-cache-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    dnf -y --setopt=keepcache=1 update

RUN --mount=type=cache,target=/var/cache/dnf,sharing=locked,id=dnf-cache-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    dnf -y --setopt=keepcache=1 install \
        systemd openssh-server openssh-clients less coreutils-common cloud-init sudo polkit \
        vim-enhanced nano unzip curl wget ca-certificates xz zstd \
 && systemctl enable cloud-init-local.service cloud-init.service cloud-config.service cloud-final.service \
 && systemctl is-enabled cloud-init-local.service cloud-init.service cloud-config.service cloud-final.service >/dev/null \
 && mkdir -p /var/lib/cloud/seed/nocloud \
 && : > /etc/machine-id

COPY <<EOF /etc/cloud/cloud.cfg.d/99-vesselbox.cfg
datasource_list: [ NoCloud, None ]
network: { config: disabled }
preserve_hostname: true
EOF

# without chmod 400 /etc/shadow systemd --user fails for root
RUN systemctl set-default multi-user.target \
 && chmod 400 /etc/shadow

RUN mkdir -p /etc/systemd/system/service.d
# common context is provided by --build-context common=docker/common
COPY --from=common --chmod=644 systemd/service.d/99-vesselbox.conf /etc/systemd/system/service.d/99-vesselbox.conf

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
ARG CACHE_ID="alpine3.25"
ARG ALPINE_MIRROR=""

# --------------- build vesselbox-init and vesselbox-console --------------- #

FROM $REGISTRY/library/alpine:3.25 AS c-builder

ARG TARGETARCH TARGETVARIANT CACHE_ID ALPINE_MIRROR

RUN if [ -n "$ALPINE_MIRROR" ]; then sed -Ei "s,https?://cdn.alpinelinux.org,${ALPINE_MIRROR},g" /etc/apk/repositories; fi

RUN --mount=type=cache,target=/var/cache/apk,sharing=locked,id=apk-cache-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    apk update \
 && apk add gcc make musl-dev linux-headers

COPY src/c /src

RUN make -C /src

# ------------------------------- build lxcfs ------------------------------- #

FROM $REGISTRY/library/alpine:3.25 AS lxcfs-builder

ARG TARGETARCH TARGETVARIANT CACHE_ID ALPINE_MIRROR

RUN if [ -n "$ALPINE_MIRROR" ]; then sed -Ei "s,https?://cdn.alpinelinux.org,${ALPINE_MIRROR},g" /etc/apk/repositories; fi

RUN --mount=type=cache,target=/var/cache/apk,sharing=locked,id=apk-cache-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    apk update \
 && apk add build-base ca-certificates fuse3-dev linux-headers meson patch py3-jinja2 wget

COPY docker/vesselbox/lxcfs-no-personality.patch /tmp/

RUN mkdir -p /usr/src \
 && wget -qO- https://linuxcontainers.org/downloads/lxcfs/lxcfs-6.0.1.tar.gz \
        | tar -xz -C /usr/src \
 && patch -d /usr/src/lxcfs-6.0.1 -p1 < /tmp/lxcfs-no-personality.patch \
 && meson setup /usr/src/build /usr/src/lxcfs-6.0.1 \
        --prefix=/usr --buildtype=release -Dinit-script=[] -Ddocs=false \
 && meson compile -C /usr/src/build

# --------------------------- build dind helpers --------------------------- #

FROM $REGISTRY/library/alpine:3.25 AS go-builder

ARG TARGETARCH TARGETVARIANT CACHE_ID ALPINE_MIRROR

RUN if [ -n "$ALPINE_MIRROR" ]; then sed -Ei "s,https?://cdn.alpinelinux.org,${ALPINE_MIRROR},g" /etc/apk/repositories; fi

RUN --mount=type=cache,target=/var/cache/apk,sharing=locked,id=apk-cache-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    apk update \
 && apk add go

COPY src/go /src

RUN --mount=type=cache,target=/root/.cache/go-build,id=go-cache-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    cd /src \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /vssbox-container-shim .

# ------------------------------ default image ------------------------------ #

FROM $REGISTRY/library/alpine:3.25 AS vesselbox

ARG TARGETARCH TARGETVARIANT CACHE_ID ALPINE_MIRROR

RUN if [ -n "$ALPINE_MIRROR" ]; then sed -Ei "s,https?://cdn.alpinelinux.org,${ALPINE_MIRROR},g" /etc/apk/repositories; fi

RUN --mount=type=cache,target=/var/cache/apk,sharing=locked,id=apk-cache-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    apk update \
 && apk add bash crane coreutils findmnt fuse3-libs jq libgcc mount

# cleanup root groups, useful when admin execs in
RUN sed -i -E '/^root:/! { s/root,//g; s/,root//g; s/:root$/:/ }' /etc/group

COPY --from=c-builder --chmod=500 /src/build/ /usr/local/sbin/

COPY --from=lxcfs-builder --chmod=755 /usr/src/build/lxcfs /usr/bin/lxcfs
COPY --from=lxcfs-builder --chmod=755 /usr/src/build/liblxcfs.so /usr/lib/lxcfs/liblxcfs.so

COPY --chmod=500 src/scripts/ /usr/local/sbin/
COPY --chmod=644 docker/vesselbox/user-data.yaml /usr/share/vesselbox/user-data.tpl

COPY <<'EOF' /etc/bash/99-vesselbox.sh
case $- in
    *i*)
        case "${PS1-}" in
            "[vesselbox]"*) ;;
            *) PS1="[vesselbox] ${PS1-}" ;;
        esac
        ;;
esac
EOF

# /tmp/lxcfs must exist on the rootfs: lxcfs bind-mounts / non-recursively
# into its runtime root, which hides the /tmp tmpfs, and the rootfs is read-only.
RUN mkdir -p /tenant /config /usr/lib/lxcfs /var/lib/lxcfs /tmp/lxcfs

ENTRYPOINT [ "entrypoint.sh" ]

# ------------------------------ dind variant ------------------------------ #

FROM vesselbox AS dind

ARG TARGETARCH TARGETVARIANT CACHE_ID ALPINE_MIRROR

RUN if [ -n "$ALPINE_MIRROR" ]; then sed -Ei "s,https?://cdn.alpinelinux.org,${ALPINE_MIRROR},g" /etc/apk/repositories; fi

RUN --mount=type=cache,target=/var/cache/apk,sharing=locked,id=apk-cache-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    apk update \
 && apk add docker-engine docker-cli iptables ip6tables

# need this for docker
RUN mkdir -p /var/lib/docker

RUN mv /usr/bin/runc /usr/bin/runc.real \
 && ln -s /usr/local/sbin/vssbox-container-shim /usr/bin/runc \
 && ln -s vssbox-container-shim /usr/local/sbin/vesselbox-dapiproxy

# docker packages may add groups; re-cleanup
RUN sed -i -E '/^root:/! { s/root,//g; s/,root//g; s/:root$/:/ }' /etc/group

COPY --from=go-builder --chmod=500 \
    /vssbox-container-shim \
    /usr/local/sbin/

# ---------------- this FROM defines the default image built ---------------- #

FROM vesselbox AS default

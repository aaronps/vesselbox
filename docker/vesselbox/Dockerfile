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
ARG CACHE_ID="alpine3.24"
ARG ALPINE_MIRROR=""

# build vesselbox-init
FROM $REGISTRY/library/alpine:3.24.2 AS builder

ARG TARGETARCH TARGETVARIANT CACHE_ID ALPINE_MIRROR

RUN if [ -n "$ALPINE_MIRROR" ]; then sed -i "s#https\?://dl-cdn.alpinelinux.org/alpine#${ALPINE_MIRROR}#g" /etc/apk/repositories; fi

RUN --mount=type=cache,target=/var/cache/apk,sharing=locked,id=apt-lists-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    apk update \
 && apk add --no-cache gcc musl-dev linux-headers

COPY docker/vesselbox/vesselbox-init.c docker/vesselbox/vesselbox-console.c /src/

RUN gcc -O2 -static -s -Wall -Wextra -o /vesselbox-init /src/vesselbox-init.c \
 && gcc -O2 -static -s -Wall -Wextra -o /vesselbox-console /src/vesselbox-console.c

# main result
FROM $REGISTRY/library/alpine:3.24.2

ARG TARGETARCH TARGETVARIANT CACHE_ID ALPINE_MIRROR

RUN if [ -n "$ALPINE_MIRROR" ]; then sed -i "s#https\?://dl-cdn.alpinelinux.org/alpine#${ALPINE_MIRROR}#g" /etc/apk/repositories; fi

RUN --mount=type=cache,target=/var/cache/apk,sharing=locked,id=apt-lists-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    apk update \
 && apk add bash crane coreutils findmnt

# cleanup root groups, useful when admin execs in
RUN sed -i -E '/^root:/! { s/root,//g; s/,root//g; s/:root$/:/ }' /etc/group

COPY --from=builder --chmod=500 \
    /vesselbox-init \
    /vesselbox-console \
    /usr/local/sbin/

COPY --chmod=500 \
    scripts/entrypoint.sh \
    scripts/vesselbox-setup \
    scripts/vesselbox-disk.sh \
    scripts/vesselbox-tenant \
    /usr/local/sbin/

RUN mkdir /tenant

ENTRYPOINT [ "entrypoint.sh" ]

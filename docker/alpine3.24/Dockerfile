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
ARG TZ=UTC LANG=C.UTF8

# ----------------------- build alpine-detaching-init ----------------------- #

FROM $REGISTRY/library/alpine:3.24 AS c-builder

ARG TARGETARCH TARGETVARIANT CACHE_ID ALPINE_MIRROR

RUN if [ -n "$ALPINE_MIRROR" ]; then sed -Ei "s,https?://dl-cdn\.alpinelinux\.org/alpine,${ALPINE_MIRROR},g" /etc/apk/repositories; fi

RUN --mount=type=cache,target=/var/cache/apk,sharing=locked,id=apk-cache-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    apk update \
 && apk add gcc make musl-dev

COPY src/c /src

RUN make -C /src alpine-detaching-init

# ------------------------------ default image ------------------------------ #

FROM $REGISTRY/library/alpine:3.24

ARG TARGETARCH TARGETVARIANT CACHE_ID ALPINE_MIRROR TZ LANG

RUN if [ -n "$ALPINE_MIRROR" ]; then sed -Ei "s,https?://dl-cdn\.alpinelinux\.org/alpine,${ALPINE_MIRROR},g" /etc/apk/repositories; fi

ENV TZ=$TZ \
    LANG=$LANG

RUN --mount=type=cache,target=/var/cache/apk,sharing=locked,id=apk-cache-${CACHE_ID}-${TARGETARCH}${TARGETVARIANT} \
    apk update \
 && apk upgrade \
 && apk add openrc openssh busybox-openrc agetty tzdata cloud-init cloud-init-openrc \
 && rm -f /etc/ssh/ssh_host_*

RUN rc-update add mtab boot \
 && rc-update add syslog boot \
 && rc-update add sshd default \
 && rc-update add crond default \
 && rc-update add cloud-init-local default \
 && rc-update add cloud-init default \
 && rc-update add cloud-config default \
 && rc-update add cloud-final default \
 && [ "$(rc-update show | grep -cE '^[[:space:]]*(cloud-init-local|cloud-init|cloud-config|cloud-final)[[:space:]]+\|')" -eq 4 ] \
 && mkdir -p /var/lib/cloud/seed/nocloud \
 && rm -f /etc/init.d/acpid /etc/init.d/watchdog /etc/init.d/hwdrivers /etc/init.d/machine-id

COPY <<EOF /etc/cloud/cloud.cfg.d/99-vesselbox.cfg
datasource_list: [ NoCloud, None ]
network: { config: disabled }
preserve_hostname: true
EOF

RUN sed -i 's/^#rc_cgroup_mode=.*/rc_cgroup_mode="none"/' /etc/rc.conf

# patch alpine's /etc/inittab.
RUN sed -i 's,^tty,#tty,' /etc/inittab \
 && printf '%s\n' \
    '' \
    'console::respawn:/sbin/agetty --noclear console 38400 $TERM' \
    '' \
    >> /etc/inittab

# vesselbox expects /usr/sbin/init
COPY --from=c-builder --chmod=500 /src/build/alpine-detaching-init /usr/sbin/init

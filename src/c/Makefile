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

CC ?= gcc
CFLAGS ?= -O2 -Wall -Wextra
LDFLAGS ?= -s

BUILD_DIR := build

PROGRAMS = vesselbox-init vesselbox-console chroot-io
ALPINE_PROGRAMS = alpine-detaching-init

all: $(addprefix $(BUILD_DIR)/,$(PROGRAMS))

# only the alpine images need this one
$(ALPINE_PROGRAMS): %: $(BUILD_DIR)/%

$(BUILD_DIR)/vesselbox-init: vesselbox-init.c cgroup.c cgroup.h dind.c dind.h suuser.c suuser.h lxcfs.c lxcfs.h | $(BUILD_DIR)
	$(CC) $(CFLAGS) $(LDFLAGS) -o $@ vesselbox-init.c cgroup.c dind.c suuser.c lxcfs.c

$(BUILD_DIR)/%: %.c | $(BUILD_DIR)
	$(CC) $(CFLAGS) $(LDFLAGS) -o $@ $<

$(BUILD_DIR):
	mkdir -p $@

clean:
	rm -rf $(BUILD_DIR)

.PHONY: all clean $(ALPINE_PROGRAMS)

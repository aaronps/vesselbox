/*
 * Copyright 2026 Aaron Perez Sanchez <aaronperezsanchez@hotmail.com>
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */
#ifndef VESSELBOX_SUUSER_H
#define VESSELBOX_SUUSER_H

#include <stddef.h>
#include <sys/types.h>

#define SUUSER_MAX_GROUPS 64

struct suuser {
    uid_t uid;
    gid_t gid;
    char home[512];
    gid_t groups[SUUSER_MAX_GROUPS];
    size_t ngroups;
};

/* 1 = loaded, 0 = no USER directive, -1 = error */
int suuser_load_from_init(const char *path, struct suuser *user);
int suuser_apply(const struct suuser *user);

#endif

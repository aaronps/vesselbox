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

#ifndef VESSELBOX_CGROUP_H
#define VESSELBOX_CGROUP_H

#include <sys/types.h>

#define TENANT_MAIN_CGROUP_PROCS "/sys/fs/cgroup/tenant/main/cgroup.procs"

int move_pid_to_cgroup(pid_t pid, const char *path);

/* returns NULL on success, an error label on failure (errno is preserved) */
const char *move_enter_pid_to_cgroup(pid_t pid);

#endif

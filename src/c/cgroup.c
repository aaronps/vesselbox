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

#include <errno.h>
#include <stdio.h>
#include <sys/stat.h>

#include "cgroup.h"

int move_pid_to_cgroup(pid_t pid, const char *path)
{
    FILE *f = fopen(path, "we");
    if (!f)
        return -1;

    int ret = fprintf(f, "%d\n", (int)pid);
    int saved_errno = errno;

    // this checked fclose is actually VERY important
    if (fclose(f) != 0)
        return -1;

    if (ret < 0) {
        errno = saved_errno;
        return -1;
    }

    return 0;
}

/* if the tenant enabled subtree controllers we create a cgroup and put us in it */
const char *move_enter_pid_to_cgroup(pid_t pid)
{
    static const char enter_dir[] = "/sys/fs/cgroup/tenant/main/vesselbox";
    static const char enter_procs[] = "/sys/fs/cgroup/tenant/main/vesselbox/cgroup.procs";

    if (move_pid_to_cgroup(pid, TENANT_MAIN_CGROUP_PROCS) == 0)
        return NULL;

    if (errno != EBUSY)
        return "write tenant cgroup.procs";

    if (mkdir(enter_dir, 0755) == -1 && errno != EEXIST)
        return "mkdir tenant enter cgroup";

    if (move_pid_to_cgroup(pid, enter_procs) == -1)
        return "write tenant enter cgroup.procs";

    return NULL;
}

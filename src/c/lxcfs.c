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
#include <fcntl.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

#include <sys/mount.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <sys/wait.h>

#include "lxcfs.h"

#define PATHBUF 512
#define ARRAY_SIZE(a) (sizeof(a) / sizeof((a)[0]))

static void die(const char *what)
{
    fprintf(stderr, "vesselbox-init: %s: %s\n", what, strerror(errno));
    _exit(1);
}

void start_lxcfs(void)
{
    if (access("/dev/fuse", F_OK) != 0)
        return;

    if (mkdir("/tmp/lxcfs", 0700) == -1 && errno != EEXIST)
        die("mkdir /tmp/lxcfs");

    pid_t pid = fork();
    if (pid == -1)
        die("fork lxcfs");

    if (pid == 0) {
        if (setsid() == -1)
            die("setsid lxcfs");

        int fd = open("/dev/null", O_RDONLY);
        if (fd == -1)
            _exit(1);
        if (dup2(fd, STDIN_FILENO) == -1)
            _exit(1);
        if (fd > STDERR_FILENO)
            close(fd);

        if (dup2(STDOUT_FILENO, STDERR_FILENO) == -1)
            _exit(1);

        execl("/usr/bin/lxcfs", "lxcfs", "-f",
              "--enable-cfs",
              "--enable-pidfd",
              "--runtime-dir=/tmp/lxcfs",
              "-p", "/tmp/lxcfs/pidfile",
              "/var/lib/lxcfs", (char *)NULL);
        fprintf(stderr, "vesselbox-init: exec lxcfs: %s\n", strerror(errno));
        _exit(1);
    }

    for (int i = 0; i < 100; i++) {
        int status;

        if (waitpid(pid, &status, WNOHANG) == pid) {
            fprintf(stderr, "vesselbox-init: lxcfs failed to start\n");
            _exit(1);
        }

        if (access("/var/lib/lxcfs/proc/meminfo", R_OK) == 0)
            return;

        struct timespec ts = { .tv_sec = 0, .tv_nsec = 100 * 1000 * 1000 };
        nanosleep(&ts, NULL);
    }

    fprintf(stderr, "vesselbox-init: lxcfs did not become ready\n");
    kill(pid, SIGTERM);
    _exit(1);
}

static void bind_lxcfs_file(const char *src, const char *dst)
{
    if (mount(src, dst, NULL, MS_BIND, NULL) == -1)
        die("bind lxcfs file");

    if (mount(NULL, dst, NULL, MS_REMOUNT | MS_BIND | MS_RDONLY, NULL) == -1)
        die("remount lxcfs file read-only");
}

void setup_lxcfs(const char *root)
{
    static const char *proc_files[] = {
        "cpuinfo", "diskstats", "loadavg", "meminfo", "stat", "swaps", "uptime",
    };
    char src[PATHBUF], dst[PATHBUF];

    if (access("/var/lib/lxcfs/proc/meminfo", R_OK) != 0)
        return;

    for (size_t i = 0; i < ARRAY_SIZE(proc_files); i++) {
        snprintf(src, sizeof(src), "/var/lib/lxcfs/proc/%s", proc_files[i]);
        snprintf(dst, sizeof(dst), "%s/proc/%s", root, proc_files[i]);
        bind_lxcfs_file(src, dst);
    }

    // disable online, let's see how it works
    // snprintf(src, sizeof(src), "/var/lib/lxcfs/sys/devices/system/cpu/online");
    // snprintf(dst, sizeof(dst), "%s/sys/devices/system/cpu/online", root);
    // bind_lxcfs_file(src, dst);
}

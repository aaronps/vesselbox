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

#define _GNU_SOURCE

#include <errno.h>
#include <fcntl.h>
#include <signal.h>
#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

#include <sched.h>
#include <sys/mount.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <sys/wait.h>

#include "cgroup.h"
#include "dind.h"
#include "lxcfs.h"

#define PATHBUF 512

#define DOCKER_PROXY_SOCK "/run/vesselbox-docker.sock"
#define TENANT_DIND_CGROUP_PROCS "/sys/fs/cgroup/tenant/dind/cgroup.procs"

static bool is_executable(const char *path)
{
    struct stat st;

    return stat(path, &st) == 0 && S_ISREG(st.st_mode) && access(path, X_OK) == 0;
}

bool has_dockerd(void)
{
    const char *path = getenv("PATH");
    char candidate[PATHBUF];

    if (!path || !*path)
        path = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin";

    const char *p = path;
    for (;;) {
        const char *colon = strchr(p, ':');
        size_t len = colon ? (size_t)(colon - p) : strlen(p);

        if (len > 0 && len + sizeof("/dockerd") <= sizeof(candidate)) {
            memcpy(candidate, p, len);
            memcpy(candidate + len, "/dockerd", sizeof("/dockerd"));
            if (is_executable(candidate))
                return true;
        }

        if (!colon)
            break;
        p = colon + 1;
    }

    return false;
}

static void reset_child_signals(void)
{
    sigset_t empty;

    sigemptyset(&empty);
    if (sigprocmask(SIG_SETMASK, &empty, NULL) == -1)
        _exit(1);
}

static void redirect_stdin_null(void)
{
    int fd = open("/dev/null", O_RDONLY);
    if (fd == -1)
        _exit(1);

    if (dup2(fd, STDIN_FILENO) == -1)
        _exit(1);

    if (fd > STDERR_FILENO)
        close(fd);
}

static pid_t start_proxy_process(void)
{
    pid_t pid = fork();
    if (pid == -1)
        return -1;

    if (pid == 0) {
        reset_child_signals();
        if (setsid() == -1)
            _exit(1);
        redirect_stdin_null();

        execl("/usr/local/sbin/vesselbox-dapiproxy",
              "vesselbox-dapiproxy", (char *)NULL);
        fprintf(stderr, "vesselbox-init: exec vesselbox-dapiproxy: %s\n", strerror(errno));
        _exit(127);
    }

    return pid;
}

static bool wait_for_proxy_socket(const char *path, pid_t pid)
{
    struct timespec delay = { .tv_sec = 0, .tv_nsec = 100 * 1000 * 1000 };

    for (int i = 0; i < 100; i++) {
        struct stat st;
        int status;

        if (stat(path, &st) == 0 && S_ISSOCK(st.st_mode))
            return true;

        if (waitpid(pid, &status, WNOHANG) == pid) {
            fprintf(stderr, "vesselbox-init: vesselbox-dapiproxy exited before creating %s\n", path);
            return false;
        }

        nanosleep(&delay, NULL);
    }

    fprintf(stderr, "vesselbox-init: vesselbox-dapiproxy did not create %s\n", path);
    return false;
}

static bool mount_docker_socket(const char *root)
{
    char dst[PATHBUF];
    int fd;

    snprintf(dst, sizeof(dst), "%s/run/docker.sock", root);

    fd = open(dst, O_WRONLY | O_CREAT | O_CLOEXEC, 0644);
    if (fd == -1) {
        fprintf(stderr, "vesselbox-init: create %s: %s\n", dst, strerror(errno));
        return false;
    }
    close(fd);

    if (mount(DOCKER_PROXY_SOCK, dst, NULL, MS_BIND, NULL) == -1) {
        fprintf(stderr, "vesselbox-init: bind %s to %s: %s\n",
                DOCKER_PROXY_SOCK, dst, strerror(errno));
        return false;
    }

    return true;
}

bool start_dind_proxy(const char *root)
{
    pid_t pid = start_proxy_process();

    if (pid == -1) {
        fprintf(stderr, "vesselbox-init: fork vesselbox-dapiproxy: %s\n", strerror(errno));
        return false;
    }

    if (!wait_for_proxy_socket(DOCKER_PROXY_SOCK, pid))
        return false;

    return mount_docker_socket(root);
}

void start_dind_server(void)
{
    pid_t pid = fork();
    if (pid == -1) {
        fprintf(stderr, "vesselbox-init: fork dockerd: %s\n", strerror(errno));
        return;
    }

    if (pid == 0) {
        reset_child_signals();

        if (move_pid_to_cgroup(0, TENANT_DIND_CGROUP_PROCS) == -1) {
            fprintf(stderr, "vesselbox-init: move dockerd to tenant/dind cgroup: %s\n",
                    strerror(errno));
            _exit(1);
        }

        if (unshare(CLONE_NEWNS) == -1) {
            fprintf(stderr, "vesselbox-init: dockerd unshare mount namespace: %s\n",
                    strerror(errno));
            _exit(1);
        }

        if (mount(NULL, "/", NULL, MS_REC | MS_PRIVATE, NULL) == -1) {
            fprintf(stderr, "vesselbox-init: dockerd make mounts private: %s\n",
                    strerror(errno));
            _exit(1);
        }

        setup_lxcfs("/");

        if (setsid() == -1)
            _exit(1);

        redirect_stdin_null();

        execlp("dockerd", "dockerd",
               "--data-root=/var/lib/docker",
               "--exec-root=/run/docker",
               "--pidfile=/run/docker.pid",
               "--host=unix:///run/docker.sock",
               (char *)NULL);
        fprintf(stderr, "vesselbox-init: exec dockerd: %s\n", strerror(errno));
        _exit(127);
    }
}

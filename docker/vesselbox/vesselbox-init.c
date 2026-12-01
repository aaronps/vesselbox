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
 *
 * vesselbox-init: pivot or chroot into the new-root filesystem and drop the
 * bootstrap capabilities before exec'ing PID 1. May require custom seccomp.
 *
 * Usage: vesselbox-init pivot|chroot <new-root> -- <command> [args...]
 *
 */
#define _GNU_SOURCE

#include <errno.h>
#include <grp.h>
#include <stdio.h>
#include <stdbool.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#include <sys/mount.h>
#include <sys/prctl.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/types.h>

#include <linux/capability.h>
#include <linux/securebits.h>

/* allowed capabilities (ambient, inheritable, permitted and effective) */
static const int allowed_capabilities[] = {
    CAP_CHOWN,
    CAP_DAC_OVERRIDE,
    CAP_FOWNER,
    CAP_FSETID,
    CAP_KILL,
    CAP_SETGID,
    CAP_SETUID,
    CAP_SETPCAP,
    CAP_NET_BIND_SERVICE,
    CAP_NET_RAW,
    CAP_SYS_CHROOT,
    CAP_AUDIT_WRITE,
};

/* extra capabilities kept in the bounding set: setfcap may be needed for package
 * post-installs within the environments */
static const int extra_bounding_capabilities[] = {
    CAP_SETFCAP,
};

#define ARRAY_SIZE(a) (sizeof(a) / sizeof((a)[0]))

static void die(const char *what)
{
    fprintf(stderr, "vesselbox-init: %s: %s\n", what, strerror(errno));
    _exit(1);
}

static bool is_listed_capability(int cap)
{
    size_t i;

    for (i = 0; i < ARRAY_SIZE(allowed_capabilities); i++)
        if (allowed_capabilities[i] == cap)
            return true;

    for (i = 0; i < ARRAY_SIZE(extra_bounding_capabilities); i++)
        if (extra_bounding_capabilities[i] == cap)
            return true;

    return false;
}

static void drop_unlisted_capabilities(void)
{
    int last = CAP_LAST_CAP;

    FILE *f = fopen("/proc/sys/kernel/cap_last_cap", "re");
    if (f) {
        if (fscanf(f, "%d", &last) != 1)
            last = CAP_LAST_CAP;
        fclose(f);
    }

    for (int cap = 0; cap <= last; cap++) {
        if ( ! is_listed_capability(cap) ) {
            if (prctl(PR_CAPBSET_DROP, cap, 0, 0, 0) == -1 && errno != EINVAL)
                die("PR_CAPBSET_DROP");
        }
    }
}

static void setup_capabilities(void)
{
    struct __user_cap_header_struct hdr = {
        .version = _LINUX_CAPABILITY_VERSION_3,
        .pid = 0,
    };
    struct __user_cap_data_struct data[2];
    size_t i;

    memset(data, 0, sizeof(data));

    drop_unlisted_capabilities();

    for (i = 0; i < ARRAY_SIZE(allowed_capabilities); i++) {
        int cap = allowed_capabilities[i];

        data[cap >> 5].effective   |= 1u << (cap & 31);
        data[cap >> 5].permitted   |= 1u << (cap & 31);
        data[cap >> 5].inheritable |= 1u << (cap & 31);
    }

    if (syscall(SYS_capset, &hdr, data) == -1)
        die("capset");

    /* ambient caps survive execve() and keep PID 1's effective set; this is
     * what makes dbus' AmbientCapabilities=CAP_AUDIT_WRITE work */
    if (prctl(PR_CAP_AMBIENT, PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0) == -1)
        die("PR_CAP_AMBIENT_CLEAR_ALL");

    for (i = 0; i < ARRAY_SIZE(allowed_capabilities); i++)
        if (prctl(PR_CAP_AMBIENT, PR_CAP_AMBIENT_RAISE, allowed_capabilities[i], 0, 0) == -1)
            die("PR_CAP_AMBIENT_RAISE");
}

static void pivot_into(const char *new_root)
{
    struct stat stat_before, stat_after;
    if (stat(new_root, &stat_before) == -1)
        die("stat new root");

    if (chdir(new_root) == -1)
        die("chdir new root");

    /* the new root is tenant controlled, so do not create anything in it: with
     * put_old == new_root the old root is stacked on top of "/" and can be
     * lazily unmounted from the current directory. the unmount has to happen
     * before chdir("/") because until then "/" still is the old root. */
    if (syscall(SYS_pivot_root, ".", ".") == -1) {
        if (errno == EPERM)
            fprintf(stderr,"vesselbox-init: pivot_root: EPERM - is the seccomp profile applied?\n");

        die("pivot_root");
    }

    if (umount2(".", MNT_DETACH) == -1)
        die("umount2 old root");

    if (chdir("/") == -1)
        die("chdir /");

    /* if the old root is still stacked on top of / (by weird chance) the user
     * might be able to see the outer filesystem (the vesselbox image). */
    if (stat("/", &stat_after) == -1)
        die("stat /");

    if (stat_after.st_dev != stat_before.st_dev) {
        fprintf(stderr,
            "vesselbox-init: old root still visible after pivot_root "
            "(st_dev %lu != %lu), refusing to start\n",
            (unsigned long)stat_after.st_dev, (unsigned long)stat_before.st_dev);
        _exit(1);
    }
}

static void chroot_into(const char *new_root)
{
    if (chroot(new_root) == -1)
        die("chroot");

    if (chdir("/") == -1)
        die("chdir /");
}

static void usage(void)
{
    fprintf(stderr, "usage: vesselbox-init pivot|chroot <new-root> -- <command> [args...]\n");
    _exit(2);
}

int main(int argc, char **argv)
{
    if (argc < 5 || strcmp(argv[3], "--") != 0)
        usage();

    if (strcmp(argv[1], "pivot") == 0)
        pivot_into(argv[2]);
    else if (strcmp(argv[1], "chroot") == 0)
        chroot_into(argv[2]);
    else
        usage();

    // this is --securebits=+noroot
    if (prctl(PR_SET_SECUREBITS, SECBIT_NOROOT) == -1)
        die("PR_SET_SECUREBITS");

    setup_capabilities();

    execvp(argv[4], &argv[4]);

    fprintf(stderr, "vesselbox-init: execvp %s: %s\n", argv[4], strerror(errno));
    return 127;
}

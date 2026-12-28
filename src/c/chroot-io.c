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
#include <ftw.h>
#include <limits.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>

#include <sys/stat.h>

static void usage(void)
{
    fprintf(stderr,
        "usage: chroot-io <new-root> <command> <target>\n"
        "       commands: read, write, isdir, find-files\n");
    _exit(2);
}

static void die(const char *what)
{
    fprintf(stderr, "chroot-io: %s: %s\n", what, strerror(errno));
    _exit(1);
}

static void write_all(int fd, const char *buf, size_t len)
{
    while (len > 0) {
        ssize_t n = write(fd, buf, len);

        if (n == -1)
            die("write");

        buf += n;
        len -= n;
    }
}

static int print_file(const char *path, const struct stat *st, int type, struct FTW *ftw)
{
    (void)st;
    (void)ftw;

    // Links are listed as entries and never followed.
    if (type != FTW_F && type != FTW_SL)
        return 0;

    write_all(STDOUT_FILENO, path, strlen(path));
    write_all(STDOUT_FILENO, "\n", 1);
    return 0;
}

static void do_find_files(const char *target)
{
    char cwd[PATH_MAX];

    if (chdir(target) == -1 || getcwd(cwd, sizeof(cwd)) == NULL)
        _exit(0);

    nftw(cwd, print_file, 64, FTW_PHYS);
    _exit(0);
}

static void do_read(const char *target)
{
    char buf[4096];
    int fd = open(target, O_RDONLY);

    if (fd == -1)
        die("open");

    for (;;) {
        ssize_t n = read(fd, buf, sizeof(buf));

        if (n == -1)
            die("read");

        if (n == 0)
            break;

        write_all(STDOUT_FILENO, buf, n);
    }

    close(fd);
    _exit(0);
}

static void do_write(const char *target)
{
    char buf[4096];
    int fd = open(target, O_WRONLY | O_CREAT | O_TRUNC, 0644);

    if (fd == -1)
        die("open");

    for (;;) {
        ssize_t n = read(STDIN_FILENO, buf, sizeof(buf));

        if (n == -1)
            die("read");

        if (n == 0)
            break;

        write_all(fd, buf, n);
    }

    close(fd);
    _exit(0);
}

static void do_isdir(const char *target)
{
    struct stat st;

    if (stat(target, &st) == -1 || !S_ISDIR(st.st_mode))
        _exit(1);

    _exit(0);
}

int main(int argc, char **argv)
{
    if (argc != 4)
        usage();

    const char *new_root = argv[1];
    const char *target = argv[3];

    if (chroot(new_root) == -1)
        die("chroot");

    if (chdir("/") == -1)
        die("chdir /");

    if (strcmp(argv[2], "read") == 0)
        do_read(target);
    else if (strcmp(argv[2], "write") == 0)
        do_write(target);
    else if (strcmp(argv[2], "isdir") == 0)
        do_isdir(target);
    else if (strcmp(argv[2], "find-files") == 0)
        do_find_files(target);
    else
        usage();

    return 1;
}

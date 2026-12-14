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
 * vesselbox-console: a fake console for containers without tty.
 *
 * Usage:
 *   vesselbox-console <console-path>
 */

#define _GNU_SOURCE

#include <errno.h>
#include <fcntl.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <unistd.h>

#include <sys/ioctl.h>
#include <sys/mount.h>

#define CONSOLE_COLS 80
#define CONSOLE_ROWS 24

/* cat master > slave */
static void du_hast_do_cat(int master, int slave)
{
    char buf[4096];
    ssize_t n;

    (void)slave;

    signal(SIGPIPE, SIG_IGN);

    /* no controlling terminal: a ^C on the container's tty must not reach us */
    if (setsid() == -1)
        _exit(1);

    if (master != STDIN_FILENO)
        close(STDIN_FILENO);

    for (;;) {
        n = read(master, buf, sizeof(buf));

        /* 0 or EIO: the tenant closed its console */
        if (n <= 0)
            break;

        if (write(STDOUT_FILENO, buf, n) != n)
            break;
    }

    _exit(0);
}

int main(int argc, char **argv)
{
    if (argc != 2) {
        fprintf(stderr, "usage: vesselbox-console <console-path>\n");
        return 2;
    }

    /* if console path already exists, nothing to fake */
    if (access(argv[1], F_OK) == 0)
        return 0;

    int master_ptfd = posix_openpt(O_RDWR | O_NOCTTY);
    if (master_ptfd == -1) {
        perror("vesselbox-console: posix_openpt");
        return 1;
    }

    if (grantpt(master_ptfd) == -1 || unlockpt(master_ptfd) == -1) {
        perror("vesselbox-console: grantpt/unlockpt");
        return 1;
    }

    char *slave_ptfd_name = ptsname(master_ptfd);
    if (!slave_ptfd_name) {
        perror("vesselbox-console: ptsname");
        return 1;
    }

    int slave_ptfd = open(slave_ptfd_name, O_RDWR | O_NOCTTY);
    if (slave_ptfd == -1) {
        perror("vesselbox-console: open pty");
        return 1;
    }

    struct winsize ws = { .ws_row = CONSOLE_ROWS, .ws_col = CONSOLE_COLS };
    if (ioctl(slave_ptfd, TIOCSWINSZ, &ws) == -1)
        perror("vesselbox-console: TIOCSWINSZ");

    /* a plain file is enough as mount target, the bind mount hides it */
    int fd = open(argv[1], O_CREAT | O_WRONLY, 0600);
    if (fd == -1) {
        perror("vesselbox-console: create console");
        return 1;
    }

    close(fd);

    if (mount(slave_ptfd_name, argv[1], NULL, MS_BIND, NULL) == -1) {
        perror("vesselbox-console: mount");
        return 1;
    }

    pid_t pid = fork();
    if (pid == -1) {
        perror("vesselbox-console: fork");
        return 1;
    }

    if (pid == 0)
        du_hast_do_cat(master_ptfd, STDOUT_FILENO);

    close(master_ptfd);
    close(slave_ptfd);

    return 0;
}

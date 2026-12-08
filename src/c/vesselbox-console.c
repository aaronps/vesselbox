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
 * vesselbox-console: console service for vesselbox containers and a light
 * guardian for unclaimed ones.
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
#include <termios.h>
#include <unistd.h>

#include <sys/ioctl.h>
#include <sys/mount.h>
#include <sys/signalfd.h>

#define CONSOLE_COLS 80
#define CONSOLE_ROWS 24

/* cat master > slave */
static void du_hast_do_cat(int src_fd, int dst_fd)
{
    char buf[4096];
    ssize_t n;

    signal(SIGPIPE, SIG_IGN);

    /* no controlling terminal: a ^C on the container's tty must not reach us */
    if (setsid() == -1)
        _exit(1);

    if (src_fd != STDIN_FILENO)
        close(STDIN_FILENO);

    for (;;) {
        n = read(src_fd, buf, sizeof(buf));

        /* 0 or EIO: the tenant closed its console */
        if (n <= 0)
            break;

        if (write(dst_fd, buf, n) != n)
            break;
    }

    _exit(0);
}

/* manages the real console: if nobody reconfigures the console: eat the inputs
 * and react to ctrl+c, otherwise quits */
static void console_guardian(int console_fd, int notify_fd)
{
    
    struct termios tio, new_tio;

    /* daemonize */
    if (setsid() == -1) {
        perror("vesselbox-console: setsid");
        _exit(1);
    }

    /* set raw input to detect ctrl+c without signals and to detect other app
     * using the console */
    if (tcgetattr(console_fd, &tio) == -1) {
        perror("vesselbox-console: tcgetattr");
        _exit(1);
    }

    tio.c_iflag &= ~(IXON | ICRNL | INLCR | IGNCR | ISTRIP);
    tio.c_lflag &= ~(ICANON | ISIG | ECHO | ECHONL | IEXTEN);
    tio.c_cc[VMIN] = 1;
    tio.c_cc[VTIME] = 0;

    if (tcsetattr(console_fd, TCSADRAIN, &tio) == -1) {
        perror("vesselbox-console: raw console mode");
        _exit(1);
    }

    /* we use signalfd to receive events on a blocking read, we only care about
     * SIGIO, and we also must block it or we die */
    sigset_t wanted_signals;
    sigemptyset(&wanted_signals);
    sigaddset(&wanted_signals, SIGIO);
    if (sigprocmask(SIG_BLOCK, &wanted_signals, NULL) == -1) {
        perror("vesselbox-console: sigprocmask");
        _exit(1);
    }

    int signalfd_fd = signalfd(-1, &wanted_signals, SFD_CLOEXEC);
    if (signalfd_fd == -1) {
        perror("vesselbox-console: signalfd");
        _exit(1);
    }

    if (fcntl(console_fd, F_SETOWN, getpid()) == -1) {
        perror("vesselbox-console: F_SETOWN");
        _exit(1);
    }

    int console_flags = fcntl(console_fd, F_GETFL);
    if (console_flags == -1 || fcntl(console_fd, F_SETFL, console_flags | O_ASYNC) == -1) {
        perror("vesselbox-console: O_ASYNC");
        _exit(1);
    }

    /* we are ready, notify parent */
    close(notify_fd);
    
    for (;;) {
        struct signalfd_siginfo si;

        if (read(signalfd_fd, &si, sizeof(si)) == -1) {
            if (errno == EINTR)
                continue;

            perror("vesselbox-console: read signalfd");
            _exit(1);
        }

        if ( tcgetattr(console_fd, &new_tio) == -1 || tio.c_lflag != new_tio.c_lflag) {
            /* console revoked or reconfigured by another process, bye! */
            _exit(0);
        }

        for (;;) {
            char buf[256];
            ssize_t len = read(console_fd, buf, sizeof(buf));
            if (len == -1) {
                if (errno == EINTR)
                    continue;

                if (errno == EAGAIN || errno == EWOULDBLOCK)
                    break;

                _exit(0);
            }

            if (len == 0)
                _exit(0);

            for (ssize_t i = 0; i < len; i++) {
                if (buf[i] == '\003')   /* ^C */
                    kill(1, SIGINT);
            }
        }
    }
}

static int handle_real_console(int console_fd)
{
    int notify_pipe[2];
    if (pipe2(notify_pipe, O_CLOEXEC) == -1) {
        perror("vesselbox-console: pipe2");
        close(console_fd);
        return 1;
    }

    int pid = fork();
    if (pid == -1) {
        perror("vesselbox-console: fork");
        close(console_fd);
        close(notify_pipe[0]);
        close(notify_pipe[1]);
        return 1;
    }

    if (pid == 0) {
        close(notify_pipe[0]);
        console_guardian(console_fd, notify_pipe[1]);
        _exit(1);
    }

    close(notify_pipe[1]);
    close(console_fd);

    /* wait until the child is ready or dead */
    char ready;
    while (read(notify_pipe[0], &ready, 1) == -1 && errno == EINTR)
        ;

    close(notify_pipe[0]);

    return 0;
}

int main(int argc, char **argv)
{
    if (argc != 2) {
        fprintf(stderr, "usage: vesselbox-console <console-path>\n");
        return 2;
    }

    int console_fd = open(argv[1], O_RDONLY | O_NOCTTY | O_CLOEXEC | O_NONBLOCK);
    if (console_fd == -1) {
        perror("console not found");
        return 1;
    }

    if (isatty(console_fd)) {
        return handle_real_console(console_fd);
    }

    close(console_fd);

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

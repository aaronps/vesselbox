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
 * vesselbox-init: runs the tenant. May require custom seccomp.
 *
 * Usage:
 *   vesselbox-init supervise <new-root> -- <command> [args...]
 *   vesselbox-init enter <new-root> -- <command> [args...]
 *
 * VESSELBOX_SIGNAL overrides the stop signal used to kill the tenant, defaults
 * to autodetecting systemd.
 */
#define _GNU_SOURCE

#include <ctype.h>
#include <errno.h>
#include <fcntl.h>
#include <grp.h>
#include <signal.h>
#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#include <sched.h>
#include <sys/ioctl.h>
#include <sys/mount.h>
#include <sys/prctl.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/types.h>
#include <sys/wait.h>

#include <linux/capability.h>
#include <linux/securebits.h>

#define PATHBUF 512

/* /tmp is the container's tmpfs */
#define TENANT_NS_MNT_FD 100
#define TENANT_NS_PID_FD 101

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

/* signals received by the supervisor that mean "stop the tenant" */
static const int exit_signals[] = {
    SIGTERM, SIGINT
};

/* docker's masked and read-only paths below /proc, re-applied to the tenant's
 * fresh procfs (docker's defaults, see moby oci/defaults.go) 
 * NOTE: this needs review, could it be done by reading the current mounts? */
static const char *proc_masks[] = {
    "/proc/acpi", "/proc/asound", "/proc/interrupts", "/proc/kcore",
    "/proc/keys", "/proc/latency_stats", "/proc/sched_debug", "/proc/scsi",
    "/proc/timer_list", "/proc/timer_stats",
    "/proc/bus", "/proc/fs", "/proc/irq", "/proc/sys", "/proc/sysrq-trigger",
};

/* Resolve the signals using docker's numbering (moby SignalMap) */
#define RT_SIGNAL_MIN 34
#define RT_SIGNAL_MAX 64

struct signal_name {
    const char *name;
    int sig;
};

static const struct signal_name signal_names[] = {
    { "HUP", SIGHUP },      { "INT", SIGINT },      { "QUIT", SIGQUIT },
    { "ILL", SIGILL },      { "TRAP", SIGTRAP },    { "ABRT", SIGABRT },
    { "BUS", SIGBUS },      { "FPE", SIGFPE },      { "USR1", SIGUSR1 },
    { "SEGV", SIGSEGV },    { "USR2", SIGUSR2 },    { "PIPE", SIGPIPE },
    { "ALRM", SIGALRM },    { "TERM", SIGTERM },    { "CHLD", SIGCHLD },
    { "CONT", SIGCONT },    { "STOP", SIGSTOP },    { "TSTP", SIGTSTP },
    { "TTIN", SIGTTIN },    { "TTOU", SIGTTOU },    { "URG", SIGURG },
    { "XCPU", SIGXCPU },    { "XFSZ", SIGXFSZ },    { "VTALRM", SIGVTALRM },
    { "PROF", SIGPROF },    { "WINCH", SIGWINCH },  { "IO", SIGIO },
    { "PWR", SIGPWR },      { "SYS", SIGSYS },
};

static volatile sig_atomic_t tenant_pid;

/* 0 = auto */
static int tenant_signal = 0;

#define ARRAY_SIZE(a) (sizeof(a) / sizeof((a)[0]))

static void die(const char *what)
{
    fprintf(stderr, "vesselbox-init: %s: %s\n", what, strerror(errno));
    _exit(1);
}

static void bad_signal(const char *spec)
{
    fprintf(stderr,
        "vesselbox-init: invalid VESSELBOX_SIGNAL \"%s\"\n"
        "  accepted: SIGTERM, term, SIGHUP, SIGRTMIN+3, RTMAX-1, 37, 0x25\n",
        spec);
    _exit(2);
}

static int check_signal(const char *spec, int sig)
{
    if (sig < 1 || sig > RT_SIGNAL_MAX)
        bad_signal(spec);

    return sig;
}

/* SIGTERM, term, SIGRTMIN+3, RTMAX-1, 37, 0x25 */
static int parse_signal(const char *spec)
{
    char up[32];
    const char *p;
    size_t i;

    if (!spec || !*spec)
        return 0;

    if (strlen(spec) >= sizeof(up))
        bad_signal(spec);

    for (i = 0; spec[i]; i++)
        up[i] = (char)toupper((unsigned char)spec[i]);
    up[i] = '\0';

    p = up;
    if (strncmp(p, "SIG", 3) == 0)
        p += 3;

    if (isdigit((unsigned char)p[0])) {
        char *end;
        long v;

        if (p[0] == '0' && (p[1] == 'x' || p[1] == 'X'))
            v = strtol(p + 2, &end, 16);
        else
            v = strtol(p, &end, 10);

        if (*end != '\0')
            bad_signal(spec);

        return check_signal(spec, (int)v);
    }

    if (strncmp(p, "RTMIN", 5) == 0 || strncmp(p, "RTMAX", 5) == 0) {
        int base = p[3] == 'I' ? RT_SIGNAL_MIN : RT_SIGNAL_MAX;
        const char *off = p + 5;
        long delta = 0;

        if (*off) {
            char *end;
            bool plus = *off == '+';

            if (*off != '+' && *off != '-')
                bad_signal(spec);

            delta = strtol(off + 1, &end, 10);
            if (end == off + 1 || *end != '\0')
                bad_signal(spec);

            if (!plus)
                delta = -delta;
        }

        return check_signal(spec, (int)(base + delta));
    }

    for (i = 0; i < ARRAY_SIZE(signal_names); i++)
        if (strcmp(p, signal_names[i].name) == 0)
            return check_signal(spec, signal_names[i].sig);

    bad_signal(spec);
    return SIGTERM;
}

/* remove VESSELBOX_* from the environment */
static void cleanup_environment(void)
{
    static const char prefix[] = "VESSELBOX_";

    for (char **e = environ; e && *e; ) {
        char name[64];
        size_t len;

        if (strncmp(*e, prefix, sizeof(prefix) - 1) != 0) {
            e++;
            continue;
        }

        const char *eq = strchr(*e, '=');
        len = eq ? (size_t)(eq - *e) : strlen(*e);
        if (len >= sizeof(name))
            len = sizeof(name) - 1;

        memcpy(name, *e, len);
        name[len] = '\0';

        unsetenv(name);
        e = environ; /* unsetenv() may move the array */
    }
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

static void chroot_into(const char *new_root)
{
    if (chroot(new_root) == -1)
        die("chroot");

    if (chdir("/") == -1)
        die("chdir /");
}

static void go_into_it(char **cmd) {
    // this is --securebits=+noroot but it forbids sudo, disabled for now.
    // if (prctl(PR_SET_SECUREBITS, SECBIT_NOROOT) == -1)
    //     die("PR_SET_SECUREBITS");

    setup_capabilities();
    cleanup_environment();

    execvp(cmd[0], cmd);

    fprintf(stderr, "vesselbox-init: execvp %s: %s\n", cmd[0], strerror(errno));
    _exit(127);
}

/* bind docker's already masked/read-only paths over the tenant's fresh procfs. */
static void mask_proc(const char *root)
{
    size_t i;

    for (i = 0; i < ARRAY_SIZE(proc_masks); i++) {
        char dst[PATHBUF];

        snprintf(dst, sizeof(dst), "%s%s", root, proc_masks[i]);

        if (mount(proc_masks[i], dst, NULL, MS_BIND, NULL) == -1) {
            if (errno == ENOENT || errno == ENOTDIR)
                continue;
            die("mask /proc");
        }
    }
}

static void supervise_child(const char *root, char **cmd)
{
    struct sigaction sa;
    sigset_t empty;
    char path[PATHBUF];
    size_t i;

    /* the supervisor blocked the exit signals before clone() */
    memset(&sa, 0, sizeof(sa));
    sa.sa_handler = SIG_DFL;
    sigemptyset(&sa.sa_mask);

    for (i = 0; i < ARRAY_SIZE(exit_signals); i++)
        if (sigaction(exit_signals[i], &sa, NULL) == -1)
            die("sigaction reset");

    sigemptyset(&empty);
    
    if (sigprocmask(SIG_SETMASK, &empty, NULL) == -1)
        die("sigprocmask unblock");

    /* mount a new procfs for the tenant */
    snprintf(path, sizeof(path), "%s/proc", root);
    if (umount2(path, MNT_DETACH) == -1 && errno != EINVAL && errno != ENOENT)
        die("umount2 proc");

    if (mount("proc", path, "proc", MS_NOSUID | MS_NODEV | MS_NOEXEC, NULL) == -1)
        die("mount proc");

    mask_proc(root);

    /* mount a private devpts so admin and tenant are not mixed */
    snprintf(path, sizeof(path), "%s/dev/pts", root);
    if (mount("devpts", path, "devpts", MS_NOSUID | MS_NOEXEC,
              "newinstance,gid=5,mode=620,ptmxmode=666") == -1)
        die("mount devpts");

    snprintf(path, sizeof(path), "%s/dev/ptmx", root);
    {
        char src[PATHBUF];

        snprintf(src, sizeof(src), "%s/dev/pts/ptmx", root);
        if (mount(src, path, NULL, MS_BIND, NULL) == -1)
            die("bind /dev/ptmx");
    }

    /* From this point we become a slave and we can remount things ro only for
     * tenant eyes */
    if (mount(NULL, "/", NULL, MS_REC | MS_SLAVE, NULL) == -1)
        die("mount / slave");

    snprintf(path, sizeof(path), "%s/sys", root);

    /* Two different mount modes requires different arguments, we try one, and
     * if fails, try the other */
    if (mount(NULL, path, NULL, MS_REMOUNT | MS_BIND | MS_RDONLY, NULL) == -1) {
        if (errno != EINVAL)
            die("remount /sys read-only (bind)");

        if (mount(NULL, path, NULL, MS_REMOUNT | MS_RDONLY, NULL) == -1)
            die("remount /sys read-only");
    }

    /* these 3 little lines keep tty/notty/getty/nongetty demons happy */
    setsid();
    if ( isatty(0) )
        ioctl(0, TIOCSCTTY, 0);

    chroot_into(root);

    go_into_it(cmd);
}

/* detects if the provided pid might be systemd */
static bool is_it_systemd(pid_t pid)
{
    char path[PATHBUF];
    
    /* it is said comm is limited to 16 bytes on the kernel */
    char comm[16] = {0};
    
    snprintf(path, sizeof(path) ,"/proc/%ld/comm", (long)pid);
    FILE *f = fopen (path, "r");
    if ( !f )
        return false;

    if (fgets(comm, sizeof(comm), f))
        comm[strcspn(comm, "\n")] = '\0';
    
    fclose(f);

    return (strcmp(comm, "systemd") == 0);
}

/* this is a signal handler, but we don't care what `signo` is */
static void forward_exit_signal(int signo)
{
    int saved_errno = errno;
    pid_t pid = (pid_t)tenant_pid;

    (void)signo;

    if (pid > 0) {
        int sig = tenant_signal;
        if (sig == 0)
            sig = is_it_systemd(pid) ? RT_SIGNAL_MIN + 3 : SIGTERM;
        kill(pid, sig);
    }

    errno = saved_errno;
}

static void cleanup_namespace_handles(void)
{
    close(TENANT_NS_MNT_FD);
    close(TENANT_NS_PID_FD);
}

static bool dup_namespace_handle(const char *path, int target)
{
    int fd = open(path, O_RDONLY | O_CLOEXEC);

    if (fd == -1) {
        fprintf(stderr, "vesselbox-init: open %s: %s\n", path, strerror(errno));
        return false;
    }

    if (fd == target)
        return true;

    if (dup2(fd, target) == -1) {
        fprintf(stderr, "vesselbox-init: dup2 %s: %s\n", path, strerror(errno));
        close(fd);
        return false;
    }

    close(fd);

    return true;
}

static bool save_namespace_handles(pid_t pid)
{
    char src[PATHBUF];

    snprintf(src, sizeof(src), "/proc/%d/ns/mnt", (int)pid);
    if (!dup_namespace_handle(src, TENANT_NS_MNT_FD))
        return false;

    snprintf(src, sizeof(src), "/proc/%d/ns/pid", (int)pid);
    if (!dup_namespace_handle(src, TENANT_NS_PID_FD))
        return false;

    return true;
}

/* detach the console so the tenant can use it */
static void detach_console(void)
{
    int fd = open("/dev/console", O_RDWR | O_NOCTTY);

    if (fd == -1)
        return;

    (void) ioctl(fd, TIOCNOTTY);
    close(fd);
}

static void supervise_tenant(const char *root, char **cmd)
{
    const char *spec = getenv("VESSELBOX_SIGNAL");
    struct sigaction sa;
    sigset_t block, saved;
    pid_t pid, w;
    int status, ready_pipe[2];
    size_t i;
    unsigned long flags;

    tenant_signal = parse_signal(spec);

    if (tenant_signal != 0)
        fprintf(stderr, "vesselbox-init: overrided tenant signal %s -> %d\n", spec, tenant_signal);

    /* keep the inherited bootstrap capabilities: the child needs CAP_SYS_ADMIN
     * to build its mount namespace and drops everything before exec'ing */

    sigemptyset(&block);
    
    for (i = 0; i < ARRAY_SIZE(exit_signals); i++)
        sigaddset(&block, exit_signals[i]);

    if (sigprocmask(SIG_BLOCK, &block, &saved) == -1)
        die("sigprocmask block");

    detach_console();

    if (pipe2(ready_pipe, O_CLOEXEC) == -1)
        die("pipe2");

    flags = CLONE_NEWPID | CLONE_NEWNS | SIGCHLD;

    /* no stack pointer and no CLONE_VM: this is fork() into new namespaces */
#if defined(__s390__) || defined(__s390x__)
    pid = (pid_t)syscall(SYS_clone, 0, flags, 0, 0, 0);
#else
    pid = (pid_t)syscall(SYS_clone, flags, 0, 0, 0, 0);
#endif

    if (pid == -1) {
        if (errno == EPERM)
            fprintf(stderr, "vesselbox-init: clone: EPERM - is the seccomp profile applied?\n");
        close(ready_pipe[0]);
        close(ready_pipe[1]);
        die("clone(CLONE_NEWPID|CLONE_NEWNS)");
    }

    if (pid == 0) {
        char ready = '0';

        close(ready_pipe[1]);

        while (read(ready_pipe[0], &ready, 1) == -1 && errno == EINTR)
            ;

        close(ready_pipe[0]);

        if (ready != '1')
            _exit(1);

        supervise_child(root, cmd);
        _exit(1);
    }

    close(ready_pipe[0]);

    tenant_pid = (sig_atomic_t)pid;

    if (!save_namespace_handles(pid)) {
        close(ready_pipe[1]);
        _exit(1);
    }

    while (write(ready_pipe[1], "1", 1) != 1) {
        if (errno != EINTR) {
            close(ready_pipe[1]);
            die("write ready pipe");
        }
    }

    close(ready_pipe[1]);

    /* setup signal forwarding to the tenant */
    memset(&sa, 0, sizeof(sa));
    sa.sa_handler = forward_exit_signal;
    sa.sa_flags = SA_RESTART;
    sigemptyset(&sa.sa_mask);
    for (i = 0; i < ARRAY_SIZE(exit_signals); i++)
        if (sigaction(exit_signals[i], &sa, NULL) == -1)
            die("sigaction");

    if (sigprocmask(SIG_SETMASK, &saved, NULL) == -1)
        die("sigprocmask restore");

    /* container PID 1 also reaps bootstrap orphans */
    status = 0;
    for (;;) {
        w = waitpid(-1, &status, 0);

        if (w == -1) {
            if (errno == EINTR)
                continue;
            if (errno == ECHILD)
                break;
            die("waitpid");
        }

        if (w == pid)
            break;
    }

    cleanup_namespace_handles();

    if (WIFEXITED(status))
        _exit(WEXITSTATUS(status));

    if (WIFSIGNALED(status))
        _exit(128 + WTERMSIG(status));

    _exit(1);
}

static void enter_tenant(const char *root, char **cmd)
{
    char src[PATHBUF];

    snprintf(src, sizeof(src), "/proc/1/fd/%d", TENANT_NS_MNT_FD);

    int mount_fd = open(src, O_RDONLY | O_CLOEXEC);
    if (mount_fd == -1) {
        fprintf(stderr, "vesselbox-init: open %s: %s (is the tenant running?)\n",
                src, strerror(errno));
        _exit(1);
    }

    snprintf(src, sizeof(src), "/proc/1/fd/%d", TENANT_NS_PID_FD);
    
    int pid_fd = open(src, O_RDONLY | O_CLOEXEC);
    if (pid_fd == -1) {
        fprintf(stderr, "vesselbox-init: open %s: %s\n", src, strerror(errno));
        _exit(1);
    }

    /* setns needs CAP_SYS_ADMIN */
    if (setns(mount_fd, CLONE_NEWNS) == -1)
        die("setns mount namespace");

    close(mount_fd);

    chroot_into(root);

    if (setns(pid_fd, CLONE_NEWPID) == -1)
        die("setns pid namespace");

    close(pid_fd);

    /* setns(CLONE_NEWPID) applies to children only */
    pid_t child = fork();
    if (child == -1)
        die("fork");

    if (child == 0) {
        go_into_it(cmd);
    }

    int status;
    if (waitpid(child, &status, 0) == -1)
        die("waitpid");

    if (WIFEXITED(status))
        _exit(WEXITSTATUS(status));

    if (WIFSIGNALED(status))
        _exit(128 + WTERMSIG(status));

    _exit(1);
}

static void usage(void)
{
    fprintf(stderr,
        "usage: vesselbox-init supervise <new-root> -- <command> [args...]\n"
        "       vesselbox-init enter <new-root> -- <command> [args...]\n");
    _exit(2);
}

int main(int argc, char **argv)
{
    if (argc < 5 || strcmp(argv[3], "--") != 0)
        usage();

    if (strcmp(argv[1], "supervise") == 0 ) {
        supervise_tenant(argv[2], &argv[4]);
    } else if (strcmp(argv[1], "enter") == 0) {
        enter_tenant(argv[2], &argv[4]);
    } else {
        usage();
    }
    
    return 1;
}

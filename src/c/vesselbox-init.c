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
 *   vesselbox-init supervise <new-root> [-- <command> [args...]]
 *   vesselbox-init enter <new-root> [-- <command> [args...]]
 *
 * VESSELBOX_SIGNAL overrides the stop signal used to kill the tenant, defaults
 * to autodetecting or killing them softly.
 */
#define _GNU_SOURCE

#include <ctype.h>
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <grp.h>
#include <poll.h>
#include <signal.h>
#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

#include <sched.h>
#include <sys/ioctl.h>
#include <sys/mount.h>
#include <sys/prctl.h>
#include <sys/signalfd.h>
#include <sys/stat.h>
#include <sys/socket.h>
#include <sys/syscall.h>
#include <sys/types.h>
#include <sys/wait.h>

#include <linux/capability.h>
#include <linux/securebits.h>

#include "lxcfs.h"
#include "suuser.h"

#define PATHBUF 512

/* /tmp is the container's tmpfs */
#define TENANT_NS_MNT_FD 100
#define TENANT_NS_PID_FD 101
#define TENANT_NS_CGROUP_FD 102

#define TENANT_CGROUP_PROCS "/sys/fs/cgroup/tenant/cgroup.procs"

enum run_mode {
    MODE_SUPERVISE,
    MODE_ENTER,
};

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
    CAP_SYS_NICE,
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

/* Resolve the signals using docker's numbering (moby SignalMap) */
#define RT_SIGNAL_MIN 34
#define RT_SIGNAL_MAX 64

#define SIGTERM_MASK (1ULL << (SIGTERM - 1))
#define SIGINT_MASK (1ULL << (SIGINT - 1))

static const struct timespec normal_timeout = { 60, 0 };
static const struct timespec killing_timeout = { 0, 100 * 1000 * 1000 };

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

static void setup_bset_capabilities(const int *keep1, size_t keep1len,
                                    const int *keep2, size_t keep2len)
{
    int last = CAP_LAST_CAP;
    size_t i;

    FILE *f = fopen("/proc/sys/kernel/cap_last_cap", "re");
    if (f) {
        if (fscanf(f, "%d", &last) != 1)
            last = CAP_LAST_CAP;
        fclose(f);
    }

    for (int cap = 0; cap <= last; cap++) {
        bool wanted = false;

        for (i = 0; i < keep1len; i++)
            if (keep1[i] == cap)
                wanted = true;

        for (i = 0; keep2 && i < keep2len; i++)
            if (keep2[i] == cap)
                wanted = true;

        if (!wanted) {
            if (prctl(PR_CAPBSET_DROP, cap, 0, 0, 0) == -1 && errno != EINVAL)
                die("PR_CAPBSET_DROP");
        }
    }
}

static void setup_capabilities(uid_t uid,
                               const int *ambient_caps, size_t ambient_caps_len,
                               const int *bounding_caps, size_t bounding_caps_len)
{
    struct __user_cap_header_struct hdr = {
        .version = _LINUX_CAPABILITY_VERSION_3,
        .pid = 0,
    };
    struct __user_cap_data_struct data[2];
    size_t i;

    memset(data, 0, sizeof(data));

    setup_bset_capabilities(ambient_caps, ambient_caps_len,
                            bounding_caps, bounding_caps_len);

    for (i = 0; i < ambient_caps_len; i++) {
        int cap = ambient_caps[i];

        data[cap >> 5].effective   |= 1u << (cap & 31);
        data[cap >> 5].permitted   |= 1u << (cap & 31);
        /* non root doesn't inherit */
        if (uid == 0)
            data[cap >> 5].inheritable |= 1u << (cap & 31);
    }

    if (syscall(SYS_capset, &hdr, data) == -1)
        die("capset");

    if (prctl(PR_CAP_AMBIENT, PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0) == -1)
        die("PR_CAP_AMBIENT_CLEAR_ALL");

    if (uid == 0)
        for (i = 0; i < ambient_caps_len; i++)
            if (prctl(PR_CAP_AMBIENT, PR_CAP_AMBIENT_RAISE, ambient_caps[i], 0, 0) == -1)
                die("PR_CAP_AMBIENT_RAISE");
}

static void pivot_into(const char *new_root)
{
    struct stat stat_before, stat_after;
    if (stat(new_root, &stat_before) == -1)
        die("stat new root");

    if (chdir(new_root) == -1)
        die("chdir new root");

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

static void go_into_it(enum run_mode mode, char **cmd)
{
    static char *const supervise_defaults[][2] = {
        { "/etc/vesselbox/init", NULL },
        { "/usr/sbin/init", NULL },
    };
    static char *const enter_defaults[][2] = {
        { "bash", NULL },
        { "sh", NULL },
    };

    char *const *candidates[2] = { NULL, NULL };
    size_t count = 1;
    if (cmd) {
        candidates[0] = cmd;
    } else if (mode == MODE_SUPERVISE) {
        candidates[0] = supervise_defaults[0];
        candidates[1] = supervise_defaults[1];
        count = 2;
    } else {
        candidates[0] = enter_defaults[0];
        candidates[1] = enter_defaults[1];
        count = 2;
    }

    // this is --securebits=+noroot but it forbids sudo, disabled for now.
    // if (prctl(PR_SET_SECUREBITS, SECBIT_NOROOT) == -1)
    //     die("PR_SET_SECUREBITS");

    bool have_user = false;
    struct suuser tenant_user = {0};

    if (mode == MODE_SUPERVISE && !cmd) {
        int loaded = suuser_load_from_init(candidates[0][0], &tenant_user);

        if (loaded < 0)
            _exit(1);

        have_user = loaded > 0;
    }

    setup_capabilities(tenant_user.uid,
                       allowed_capabilities, ARRAY_SIZE(allowed_capabilities),
                       extra_bounding_capabilities, ARRAY_SIZE(extra_bounding_capabilities));

    cleanup_environment();

    if (have_user && suuser_apply(&tenant_user) == -1)
        _exit(1);

    int first_errno = 0;
    int last_errno = 0;
    size_t attempts = 0;

    for (size_t i = 0; i < count; i++) {
        execvp(candidates[i][0], candidates[i]);

        last_errno = errno;
        if (attempts == 0)
            first_errno = last_errno;
        attempts++;

        /* we only try the next candidate if the current one didn't exist */
        if (errno != ENOENT)
            break;
    }

    if (attempts > 1) {
        fprintf(stderr, "vesselbox-init: cannot run any default command: %s: %s, %s: %s\n",
                candidates[0][0], strerror(first_errno),
                candidates[1][0], strerror(last_errno));
        _exit(127);
    }

    fprintf(stderr, "vesselbox-init: execvp %s: %s\n",
            candidates[0][0], strerror(last_errno));
    _exit(127);
}

/* Re-apply the supervisor's proc masks but enforcing our requirement. */
static void mask_proc(const char *root)
{
    static const char *rebind_ro[] = {
        "/proc/sys", "/proc/sys/fs/binfmt_misc",
    };
    char line[4096];
    FILE *f;

    f = fopen("/proc/self/mountinfo", "re");
    if (!f)
        die("open /proc/self/mountinfo");

    while (fgets(line, sizeof(line), f)) {
        char mnt[PATHBUF];
        char dst[PATHBUF];
        size_t i;

        if (sscanf(line, "%*d %*d %*s %*s %511s", mnt) != 1)
            continue;

        /* /proc itself is already mounted for the tenant */
        if (strncmp(mnt, "/proc/", 6) != 0)
            continue;

        snprintf(dst, sizeof(dst), "%s%s", root, mnt);

        if (mount(mnt, dst, NULL, MS_BIND, NULL) == -1) {
            if (errno == ENOENT || errno == ENOTDIR)
                continue;
            die("bind proc mask");
        }

        for (i = 0; i < ARRAY_SIZE(rebind_ro); i++) {
            if (strcmp(mnt, rebind_ro[i]) != 0)
                continue;

            if (mount(NULL, dst, NULL,
                      MS_REMOUNT | MS_BIND | MS_RDONLY | MS_NOSUID | MS_NODEV | MS_NOEXEC,
                      NULL) == -1) {
                if (errno != EINVAL)
                    die("remount proc mask read-only (bind)");

                if (mount(NULL, dst, NULL,
                          MS_REMOUNT | MS_RDONLY | MS_NOSUID | MS_NODEV | MS_NOEXEC,
                          NULL) == -1)
                    die("remount proc mask read-only");
            }

            break;
        }
    }

    fclose(f);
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

    setup_lxcfs(root);

    snprintf(path, sizeof(path), "%s/sys/fs/cgroup", root);
    if (mkdir(path, 0755) == -1 && errno != EEXIST)
        die("mkdir /sys/fs/cgroup");

    snprintf(path, sizeof(path), "%s/sys", root);

    /* Two different mount modes requires different arguments, we try one, and
     * if fails, try the other */
    if (mount(NULL, path, NULL, MS_REMOUNT | MS_BIND | MS_RDONLY, NULL) == -1) {
        if (errno != EINVAL)
            die("remount /sys read-only (bind)");

        if (mount(NULL, path, NULL, MS_REMOUNT | MS_RDONLY, NULL) == -1)
            die("remount /sys read-only");
    }

    snprintf(path, sizeof(path), "%s/sys/fs/cgroup", root);
    if (mount("cgroup2", path, "cgroup2", MS_NOSUID | MS_NODEV | MS_NOEXEC, NULL) == -1)
        die("mount cgroup2");

    /* these 3 little lines keep tty/notty/getty/nongetty demons happy */
    setsid();
    if ( isatty(0) )
        ioctl(0, TIOCSCTTY, 0);

    pivot_into(root);

    go_into_it(MODE_SUPERVISE, cmd);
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

/* only State, SigIgn, SigCgt and SigBlk are needed; a missing field stays 0 */
struct proc_status {
    char state;
    unsigned long long sig_ign;
    unsigned long long sig_cgt;
    unsigned long long sig_blk;
};

static bool read_proc_status(pid_t pid, struct proc_status *st)
{
    char path[PATHBUF];
    char line[256];
    FILE *f;

    memset(st, 0, sizeof(*st));

    snprintf(path, sizeof(path), "/proc/%d/status", (int)pid);
    f = fopen(path, "r");
    if (!f)
        return false;

    while (fgets(line, sizeof(line), f)) {
        if (strncmp(line, "State:", 6) == 0) {
            char *p = line + 6;

            while (*p == ' ' || *p == '\t')
                p++;

            st->state = *p;

        } else if (strncmp(line, "SigIgn:", 7) == 0) {
            st->sig_ign = strtoull(line + 7, NULL, 16);

        } else if (strncmp(line, "SigCgt:", 7) == 0) {
            st->sig_cgt = strtoull(line + 7, NULL, 16);

        } else if (strncmp(line, "SigBlk:", 7) == 0) {
            st->sig_blk = strtoull(line + 7, NULL, 16);
        }
    }

    fclose(f);

    return true;
}

/* guess if the tenant handles SIGTERM or other signal we expect will make it stop,
 * or blocks SIGTERM in any task (in which case we assume it uses signalfd or a 
 * similar method)
 * -1 = this pid may not exists or we can't read it
 * 0 = does not handle signals
 * n = the signal to kill it 
 */
static int tenant_handles_killing(pid_t pid)
{
    struct proc_status st;
    
    if (!read_proc_status(pid, &st))
        return false;

    if (st.sig_cgt & SIGTERM_MASK)
        return SIGTERM;

    // busybox openrc set's this value, let's assume nobody else does this on pid 1
    // and in this particular case, it will handle SIGTERM and quit nicely
    // the worse that can happen is that it is not busybox, and we need to wait
    // the shutdown grace.
    if (st.sig_cgt == 0x80000)
        return SIGTERM;

    // we can add other signals, SIGINT is an example
    // if (st.sig_cgt & SIGINT_MASK)
    //     return SIGINT;

    char path[PATHBUF];
    snprintf(path, sizeof(path), "/proc/%d/task", (int)pid);

    DIR *tasks = opendir(path);
    if (!tasks)
        return false;

    bool found_sigterm = false;
    while (!found_sigterm) {
        long tid;

        struct dirent *de = readdir(tasks);
        if (!de)
            break;

        tid = strtol(de->d_name, NULL, 10);
        if (tid <= 0)
            continue;

        found_sigterm = read_proc_status((pid_t)tid, &st) && (st.sig_blk & SIGTERM_MASK);
    }

    closedir(tasks);

    return (found_sigterm) ? SIGTERM : 0;
}

/* runs inside the tenant PID namespace: 0 = can kill, 1 = cannot kill */
static int can_we_kill_tenant(void)
{
    DIR *procs = opendir("/proc");
    struct dirent *de;
    pid_t worker = getpid();

    if (!procs)
        return 1;

    while ((de = readdir(procs))) {
        struct proc_status st;
        pid_t pid = (pid_t)strtol(de->d_name, NULL, 10);

        if (pid <= 1 || pid == worker)
            continue;

        if (!read_proc_status(pid, &st) || st.state == 'Z')
            continue;

        closedir(procs);
        return 1;
    }

    closedir(procs);

    return 0;
}

/* this function runs on the tenant namespace, its intention is to scan all the
 * pids in /proc (except 1 and getpid()) and try killing them using best effort:
 * if SIGTERM is ignored send SIGHUP else SIGTERM
 * then if status is T or t send SIGCONT
 * with this song.
 */
static bool killing_them_softly(void)
{
    DIR *procs = opendir("/proc");
    struct dirent *de;
    pid_t self = getpid();

    if (!procs)
        return false;

    while ((de = readdir(procs))) {
        struct proc_status st;
        pid_t pid = (pid_t)strtol(de->d_name, NULL, 10);
        int sig;

        if (pid <= 1 || pid == self)
            continue;

        if (!read_proc_status(pid, &st) || st.state == 'Z')
            continue;

        sig = (st.sig_ign & SIGTERM_MASK) ? SIGHUP : SIGTERM;

        kill(pid, sig);

        if (st.state == 'T' || st.state == 't')
            kill(pid, SIGCONT);
    }

    closedir(procs);

    return true;
}

/* workers run inside the tenant mount and PID namespaces, so kill(-1) there
 * cannot reach the bootstrap or sibling PID namespaces; exit status 255 means
 * helper failure, otherwise *result carries the worker's 0/1 */
static bool run_tenant_helper(const char *root, bool kill_them, int *result)
{
    static const int helper_capabilities[] = { CAP_KILL };
    unsigned long flags = 0;
    pid_t child;
    int status;

    /* flags 0 and exit signal 0: a helper exit queues no SIGCHLD to wake ppoll */
#if defined(__s390__) || defined(__s390x__)
    child = (pid_t)syscall(SYS_clone, 0, flags, 0, 0, 0);
#else
    child = (pid_t)syscall(SYS_clone, flags, 0, 0, 0, 0);
#endif

    if (child == -1)
        return false;

    if (child == 0) {
        int worker_status;
        pid_t worker;

        if (setns(TENANT_NS_MNT_FD, CLONE_NEWNS) == -1)
            _exit(255);

        if (chroot(root) == -1 || chdir("/") == -1)
            _exit(255);

        if (setns(TENANT_NS_PID_FD, CLONE_NEWPID) == -1)
            _exit(255);

        setup_capabilities(0, helper_capabilities, 1, 0, 0);

        cleanup_environment();

        if (prctl(PR_SET_DUMPABLE, 0, 0, 0, 0) == -1)
            _exit(255);

        /* setns(CLONE_NEWPID) applies to children only */
        worker = fork();
        if (worker == -1)
            _exit(255);

        if (worker == 0) {
            if (kill_them)
                killing_them_softly();

            _exit(can_we_kill_tenant());
        }

        if (waitpid(worker, &worker_status, 0) == -1 || !WIFEXITED(worker_status))
            _exit(255);

        _exit(WEXITSTATUS(worker_status));
    }

    /* an exit-signal-0 clone child is not waitable with flags 0: ECHILD */
    while (waitpid(child, &status, __WALL) == -1) {
        if (errno != EINTR)
            return false;
    }

    if (!WIFEXITED(status) || WEXITSTATUS(status) > 1)
        return false;

    if (result)
        *result = WEXITSTATUS(status);

    return true;
}

/* container PID 1 also reaps bootstrap orphans */
static bool reap_children(pid_t tenant_pid, int *tenant_status)
{
    for (;;) {
        int status;
        pid_t w = waitpid(-1, &status, WNOHANG);

        if (w == -1) {
            if (errno == EINTR)
                continue;
            return false;
        }

        if (w == 0)
            return false;

        if (w == tenant_pid) {
            *tenant_status = status;
            return true;
        }
    }
}

static void cleanup_namespace_handles(void)
{
    close(TENANT_NS_MNT_FD);
    close(TENANT_NS_PID_FD);
    close(TENANT_NS_CGROUP_FD);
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
    
    snprintf(src, sizeof(src), "/proc/%d/ns/cgroup", (int)pid);
    if (!dup_namespace_handle(src, TENANT_NS_CGROUP_FD))
        return false;

    return true;
}

static int move_pid_to_cgroup(pid_t pid, const char *path)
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
static void move_enter_pid_to_cgroup(pid_t pid)
{
    static const char enter_dir[] = "/sys/fs/cgroup/tenant/vesselbox";
    static const char enter_procs[] = "/sys/fs/cgroup/tenant/vesselbox/cgroup.procs";

    if (move_pid_to_cgroup(pid, TENANT_CGROUP_PROCS) == 0)
        return;

    if (errno != EBUSY)
        die("write tenant cgroup.procs");

    if (mkdir(enter_dir, 0755) == -1 && errno != EEXIST)
        die("mkdir tenant enter cgroup");

    if (move_pid_to_cgroup(pid, enter_procs) == -1)
        die("write tenant enter cgroup.procs");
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
    start_lxcfs();

    const char *spec = getenv("VESSELBOX_SIGNAL");
    
    tenant_signal = parse_signal(spec);

    if (tenant_signal != 0)
        fprintf(stderr, "vesselbox-init: overrided tenant signal %s -> %d\n", spec, tenant_signal);

    sigset_t block;
    sigemptyset(&block);
    
    for (size_t i = 0; i < ARRAY_SIZE(exit_signals); i++)
        sigaddset(&block, exit_signals[i]);

    sigaddset(&block, SIGCHLD);

    /* the supervisor never restores this mask: signalfd is the only way to get
     * these signals now, and the child clears the mask before exec */
    if (sigprocmask(SIG_BLOCK, &block, NULL) == -1)
        die("vesselbox-init: sigprocmask block");

    detach_console();

    int sync_sock[2];
    if (socketpair(AF_UNIX, SOCK_STREAM | SOCK_CLOEXEC, 0, sync_sock) == -1)
        die("vesselbox-init: socketpair");

    unsigned long clone_flags = CLONE_NEWPID | CLONE_NEWNS | SIGCHLD;

    /* no stack pointer and no CLONE_VM: this is fork() into new namespaces */
#if defined(__s390__) || defined(__s390x__)
    pid_t pid = (pid_t)syscall(SYS_clone, 0, clone_flags, 0, 0, 0);
#else
    pid_t pid = (pid_t)syscall(SYS_clone, clone_flags, 0, 0, 0, 0);
#endif

    if (pid == -1) {
        if (errno == EPERM)
            fprintf(stderr, "vesselbox-init: clone: EPERM - is the seccomp profile applied?\n");

        die("vesselbox-init: clone");
    }

    if (pid == 0) {
        close(sync_sock[0]);
        
        if (move_pid_to_cgroup(0, TENANT_CGROUP_PROCS) == -1)
            die("vesselbox-init: child self-move to cgroup");
    
        if (unshare(CLONE_NEWCGROUP) == -1)
            die("vesselbox-init: child unshare cgroup namespace");

        while (write(sync_sock[1], "1", 1) != 1) {
            if (errno != EINTR)
                die("vesselbox-init: child write notify");
        }

        char ready = '0';
        while (read(sync_sock[1], &ready, 1) == -1 && errno == EINTR)
            ;

        close(sync_sock[1]);

        if (ready != '2')
            _exit(1);

        supervise_child(root, cmd);
        _exit(1);
    }
    
    tenant_pid = pid;
    close(sync_sock[1]);

    // wait for him to enter his cgroup
    {
        char child_ready = '0';
        while (read(sync_sock[0], &child_ready, 1) == -1 && errno == EINTR) 
            ;

        if (child_ready != '1')
            _exit(1);
    }

    if (!save_namespace_handles(pid)) {
        _exit(1);
    }

    while (write(sync_sock[0], "2", 1) != 1) {
        if (errno != EINTR)
            die("vesselbox-init: write notify");
    }

    close(sync_sock[0]);

    /* created after the clone so the fd cannot leak into the tenant */
    int sfd = signalfd(-1, &block, SFD_CLOEXEC | SFD_NONBLOCK);
    if (sfd == -1)
        die("vesselbox-init: signalfd");

    struct pollfd pfd;
    pfd.fd = sfd;
    pfd.events = POLLIN;
    pfd.revents = 0;

    int status = 0;

    bool killing_them = false;
    struct timespec timeout = normal_timeout;


    for (;;) {
        bool got_chld = false, got_stop = false;
        int n;

        n = ppoll(&pfd, 1, &timeout, NULL);

        /* EINTR still runs the broadcast check below */
        if (n == -1 && errno != EINTR)
            die("vesselbox-init: ppoll");

        if (n > 0) {
            struct signalfd_siginfo si;

            for (;;) {
                ssize_t got = read(sfd, &si, sizeof(si));

                if (got == -1) {
                    if (errno == EINTR)
                        continue;
                    if (errno == EAGAIN)
                        break;
                    die("vesselbox-init: read signalfd");
                }

                if ((size_t)got != sizeof(si)) {
                    errno = EIO;
                    die("vesselbox-init: read signalfd");
                }

                if (si.ssi_signo == SIGCHLD)
                    got_chld = true;
                else if (si.ssi_signo == SIGTERM || si.ssi_signo == SIGINT)
                    got_stop = true;
            }
        }

        /* reap first: no signal may target a tenant pid that is already gone */
        if (got_chld && reap_children(tenant_pid, &status))
            break;

        if (killing_them) {
            int can_kill = 1;

            if (run_tenant_helper(root, false, &can_kill) && can_kill == 0)
                kill(tenant_pid, SIGKILL);
        }

        if (got_stop) {
            if (tenant_signal != 0) {
                kill(tenant_pid, tenant_signal);

            } else if (is_it_systemd(tenant_pid)) {
                kill(tenant_pid, RT_SIGNAL_MIN + 3);

            } else {
                int kill_signal = tenant_handles_killing(tenant_pid);
                if (kill_signal > 0 ) {
                    kill(tenant_pid, kill_signal);
                } else if (kill_signal == -1) {
                    // he was already death, we should reap it soon
                    // nothing to do
                } else {
                    fprintf(stderr, "vesselbox-init: broadcasting stop signal\n");

                    int can_kill = 1;
                    if (run_tenant_helper(root, true, &can_kill) && can_kill == 0)
                        kill(tenant_pid, SIGKILL);

                    killing_them = true;
                    timeout = killing_timeout;
                }
            }
        }
    }

    close(sfd);
    cleanup_namespace_handles();

    if (WIFEXITED(status))
        _exit(WEXITSTATUS(status));

    if (WIFSIGNALED(status))
        _exit(128 + WTERMSIG(status));

    _exit(1);
}

static void enter_tenant(char **cmd)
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

    snprintf(src, sizeof(src), "/proc/1/fd/%d", TENANT_NS_CGROUP_FD);

    int cgroup_fd = open(src, O_RDONLY | O_CLOEXEC);
    if (cgroup_fd == -1) {
        fprintf(stderr, "vesselbox-init: open %s: %s\n", src, strerror(errno));
        _exit(1);
    }

    move_enter_pid_to_cgroup(getpid());

    /* setns needs CAP_SYS_ADMIN */
    if (setns(mount_fd, CLONE_NEWNS) == -1)
        die("setns mount namespace");

    close(mount_fd);

    if (setns(pid_fd, CLONE_NEWPID) == -1)
        die("setns pid namespace");

    close(pid_fd);

    if (setns(cgroup_fd, CLONE_NEWCGROUP) == -1)
        die("setns cgroup namespace");

    close(cgroup_fd);

    chroot_into("/");

    /* setns(CLONE_NEWPID) applies to children only */
    pid_t child = fork();
    if (child == -1)
        die("fork");

    if (child == 0) {
        go_into_it(MODE_ENTER, cmd);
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
        "usage: vesselbox-init supervise <new-root> [-- <command> [args...]]\n"
        "       vesselbox-init enter <new-root> [-- <command> [args...]]\n");
    _exit(2);
}

int main(int argc, char **argv)
{
    /* NULL means "no user command" */
    char **cmd = NULL;

    /* 2026-12-16: "enter" does not need the tenant path, but we will see */
    if (argc < 3 || (argc > 3 && strcmp(argv[3], "--") != 0) )
        usage();

    if (argc > 4)
        cmd = &argv[4];

    if (strcmp(argv[1], "supervise") == 0 ) {
        supervise_tenant(argv[2], cmd);
    } else if (strcmp(argv[1], "enter") == 0) {
        enter_tenant(cmd);
    } else {
        usage();
    }
    
    return 1;
}

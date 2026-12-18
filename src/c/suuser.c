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
#include <grp.h>
#include <pwd.h>
#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/types.h>
#include <unistd.h>

#include "suuser.h"

#define LINE_MAX_LEN 2048

static void report(const char *what)
{
    fprintf(stderr, "vesselbox-init: %s: %s\n", what, strerror(errno));
}

static int copy_home(struct suuser *user, const char *home)
{
    size_t len = strlen(home);

    if (len >= sizeof(user->home)) {
        fprintf(stderr,
            "vesselbox-init: home path too long (%zu bytes, max %zu)\n",
            len, sizeof(user->home) - 1);
        return -1;
    }

    memcpy(user->home, home, len + 1);
    return 0;
}

static void add_group(struct suuser *user, gid_t gid, const char *spec,
                      bool *warned)
{
    for (size_t i = 0; i < user->ngroups; i++)
        if (user->groups[i] == gid)
            return;

    if (user->ngroups >= SUUSER_MAX_GROUPS) {
        if (!*warned) {
            fprintf(stderr,
                "vesselbox-init: USER %s: more than %d groups, extra groups ignored\n",
                spec, SUUSER_MAX_GROUPS);
            *warned = true;
        }
        return;
    }

    user->groups[user->ngroups++] = gid;
}

static void trim_line(char *line)
{
    size_t len = strlen(line);

    while (len > 0 && (line[len - 1] == '\n' || line[len - 1] == '\r'))
        line[--len] = '\0';
}

/* 1 = line read, 0 = EOF, 2 = line too long (rest discarded), -1 = error */
static int read_line(FILE *f, char *buf, size_t size)
{
    if (!fgets(buf, (int)size, f))
        return ferror(f) ? -1 : 0;

    if (strchr(buf, '\n'))
        return 1;

    if (feof(f))
        return 1;

    int c;
    while ((c = fgetc(f)) != EOF && c != '\n')
        ;

    return ferror(f) ? -1 : 2;
}

int suuser_load_from_init(const char *path, struct suuser *user)
{
    char line[LINE_MAX_LEN];
    FILE *f;

    memset(user, 0, sizeof(*user));

    f = fopen(path, "re");
    if (!f) {
        if (errno == ENOENT)
            return 0;
        report("open tenant init");
        return -1;
    }

    /* line 1 is the shebang, line 2 is the generated USER directive */
    int rr = read_line(f, line, sizeof(line));
    if (rr == -1) {
        report("read tenant init");
        fclose(f);
        return -1;
    }
    if (rr == 0) {
        fclose(f);
        return 0;
    }

    rr = read_line(f, line, sizeof(line));
    if (rr == -1) {
        report("read tenant init");
        fclose(f);
        return -1;
    }
    if (rr == 0) {
        fclose(f);
        return 0;
    }

    fclose(f);

    trim_line(line);

    if (strncmp(line, "# USER=", 7) != 0) {
        return 0;
    }
    if (rr == 2) {
        fprintf(stderr, "vesselbox-init: USER directive too long\n");
        return -1;
    }

    char *user_spec = line + 7;
    char digits[32];
    char passwd_buf[8192];
    char group_buf[8192];
    char *group_part = NULL;
    int used = 0;

    struct passwd user_passwd;
    struct passwd *user_passwd_res = NULL;
    int user_passwd_rc;

    if (sscanf(user_spec, "%31[0-9]%n", digits, &used) == 1) {
        if (user_spec[used] != '\0' && user_spec[used] != ':') {
            fprintf(stderr, "vesselbox-init: invalid USER directive\n");
            return -1;
        }

        errno = 0;
        unsigned long number = strtoul(digits, NULL, 10);
        if (errno != 0 || number >= (unsigned long)((gid_t)-1)) {
            fprintf(stderr, "vesselbox-init: invalid USER directive\n");
            return -1;
        }

        user->uid = (uid_t)number;

        user_passwd_rc = getpwuid_r(user->uid, &user_passwd, passwd_buf,
                                    sizeof(passwd_buf), &user_passwd_res);

        if (user_spec[used] == ':') {
            user_spec[used] = '\0';
            group_part = user_spec + used + 1;
        }

    } else {
        char *sep = strchr(user_spec, ':');

        if (sep) {
            *sep = '\0';
            group_part = sep + 1;
        }

        user_passwd_rc = getpwnam_r(user_spec, &user_passwd, passwd_buf,
                                    sizeof(passwd_buf), &user_passwd_res);
        if (user_passwd_rc == 0 && !user_passwd_res) {
            fprintf(stderr, "vesselbox-init: USER %s: user not found\n", user_spec);
            return -1;
        }
    }

    if (user_passwd_rc != 0) {
        if (user_passwd_rc == ERANGE)
            fprintf(stderr, "vesselbox-init: passwd entry too long\n");
        else {
            errno = user_passwd_rc;
            report("lookup user");
        }
        return -1;
    }

    gid_t default_gid = 0;
    const char *resolved_name = NULL;

    if (user_passwd_res) {
        if (copy_home(user, user_passwd.pw_dir) == -1)
            return -1;

        user->uid = user_passwd.pw_uid;
        default_gid = user_passwd.pw_gid;
        resolved_name = user_passwd.pw_name;
    } else {
        copy_home(user, "/");
    }

    if (group_part) {
        int gused = 0;

        if (sscanf(group_part, "%31[0-9]%n", digits, &gused) == 1) {
            if (group_part[gused] != '\0') {
                fprintf(stderr, "vesselbox-init: invalid USER directive\n");
                return -1;
            }

            unsigned long gnum;

            errno = 0;
            gnum = strtoul(digits, NULL, 10);
            if (errno != 0 || gnum >= (unsigned long)((gid_t)-1)) {
                fprintf(stderr, "vesselbox-init: invalid USER directive\n");
                return -1;
            }
            user->gid = (gid_t)gnum;
        } else {
            struct group group_entry;
            struct group *group_res = NULL;
            int group_rc;

            group_rc = getgrnam_r(group_part, &group_entry, group_buf,
                                  sizeof(group_buf), &group_res);
            if (group_rc != 0) {
                if (group_rc == ERANGE)
                    fprintf(stderr, "vesselbox-init: group entry too long\n");
                else {
                    errno = group_rc;
                    report("lookup group");
                }
                return -1;
            }
            if (!group_res) {
                fprintf(stderr, "vesselbox-init: USER %s: group not found\n", user_spec);
                return -1;
            }
            user->gid = group_res->gr_gid;
        }
    } else {
        user->gid = default_gid;
    }

    char uid_token[32];
    snprintf(uid_token, sizeof(uid_token), "%lu", (unsigned long)user->uid);

    bool warned = false;
    add_group(user, user->gid, user_spec, &warned);

    setgrent();
    for (;;) {
        errno = 0;
        struct group *gr = getgrent();

        if (!gr) {
            if (errno != 0) {
                report("read group database");
                endgrent();
                return -1;
            }
            break;
        }

        bool member = false;
        for (char **m = gr->gr_mem; m && *m; m++) {
            if (strcmp(*m, user_spec) == 0 ||
                (resolved_name && strcmp(*m, resolved_name) == 0) ||
                strcmp(*m, uid_token) == 0) {
                member = true;
                break;
            }
        }

        if (member)
            add_group(user, gr->gr_gid, user_spec, &warned);
    }
    endgrent();

    return 1;
}

int suuser_apply(const struct suuser *user)
{
    if (user->home[0] != '\0' && setenv("HOME", user->home, 1) == -1) {
        report("set HOME");
        return -1;
    }

    if (user->ngroups > 0 && setgroups(user->ngroups, user->groups) == -1) {
        report("setgroups");
        return -1;
    }

    if (setresgid(user->gid, user->gid, user->gid) == -1) {
        report("setresgid");
        return -1;
    }

    if (setresuid(user->uid, user->uid, user->uid) == -1) {
        report("setresuid");
        return -1;
    }

    return 0;
}

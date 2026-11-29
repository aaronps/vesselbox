# AGENTS.md

vesselbox runs lightweight, VPS-like environments inside containers. A bootstrap
Alpine container prepares a data volume, `pivot_root`s into it (via the static
`vesselbox-init` helper) and runs `systemd` there; users connect over SSH and
use it like a real server.

## Layout

- `docker/vesselbox/` — the bootstrap image; `vesselbox-init.c` (built static)
  pivots into the volume, drops capabilities, execs PID 1.
- `docker/<env>/` — one Dockerfile per environment to adjust for differences.
- `scripts/entrypoint.sh` — set up the data volume before vesselbox-init.
- `scripts/init-volume.sh` — fills `/data` from any of the supported sources;
  sets the root password.
- `scripts/vesselbox-disk.sh` — mounts `$VESSELBOX_DISK` on `/data` through a
  loop device in the bootstrap.
- `seccomp/vesselbox.json` — required seccomp profile.
- `compose.yaml` — `dev` service (bind-mounts `scripts/` and `dist/`) plus
  per-distro services and a local `registry` (zot) for development.
- `dist/` — environment tarballs (gitignored).

## Build

Bootstrap image:

    docker buildx build . -f docker/vesselbox/Dockerfile -t vesselbox/vesselbox:latest

Rebuild after changing `scripts/entrypoint.sh` or `vesselbox-init.c` (unless
testing with `dev`, which bind-mounts `scripts/`).

Environment tarball (same pattern for every `docker/<env>`):

    docker buildx build \
        --output type=docker,dest=dist/<env>.docker.tar,compression=gzip \
        docker/<env>

## Manual test

1. Set `dev`'s `VESSELBOX_SRC` in `compose.yaml` (e.g. `/images/debian13.docker.tar`).
2. `docker compose run --rm --entrypoint init-volume.sh dev --reinit`
   (`--overwrite` extracts over existing data instead of wiping).
3. start: `docker compose up -d dev`, then `ssh -p 20021 root@localhost` or use
   `docker compose exec dev bash` to enter the environment with sys_admin.
4. stop: `docker compose down dev`.
5. Always name the service: a bare `docker compose up` also starts the
   registry-based services with uninitialized volumes.

Smoke checks: `systemctl is-system-running`, `systemctl --failed`, ssh login,
install a package, restart, verify it persisted.

## Invariants — do not regress

- `vesselbox-init` stays static and outside the volume.
- Capabilities are hardcoded in `vesselbox-init.c`: 12-cap allowlist for
  PID 1, only `setfcap` in the bounding set; never `sys_admin`/`mknod`.
- The seccomp profile is required on every vesselbox container (blocks user
  namespaces despite the bootstrap `SYS_ADMIN`).
- Containers run `read_only: true` with `tmpfs: /tmp` (crane needs it) and
  `stop_signal: SIGRTMIN+3` (systemd's halt signal).
- `SECBIT_NOROOT` stays unlocked — locking breaks every systemd unit
  (213/SECUREBITS).
- `setfcap` and `audit_write` are needed by package post-installs and Debian 13
  dbus; do not remove.

## Vesselbox notes

- Fresh environments have no package lists; run `apt-get update` / `dnf makecache` first.
- docker / docker compose `exec` lands inside the environment, not in the bootstrap, this is the intended way, bootstrap environment dissapears after boot.
- When reinitializing volumes set the VESSELBOX_PASSWORD environment variable, without it the operation will ask interactively for it and fail.
 

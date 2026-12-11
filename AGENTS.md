# AGENTS.md

vesselbox runs lightweight, VPS-like environments inside containers. A bootstrap
Alpine container prepares a data volume, starts the tenant in its own PID and
mount namespace through the static `vesselbox-init` helper and runs `systemd`
there; users connect over SSH and use it like a real server.

## Layout

- `docker/vesselbox/` — the bootstrap image with two variants, default and dind.
- `docker/<env>/` — one Dockerfile per environment to adjust for differences.
- `src/c/` — the bootstrap helpers; `vesselbox-init.c` puts the tenant in its own
  namespaces, chroots into the volume, drops capabilities, execs PID 1, and
  `vesselbox-console.c` guards or fakes the console. Built with `src/c/Makefile`.
- `src/go/` — `vssbox-container-shim`, a single busybox-style binary with two
  applets: `runc`/`vesselbox-runtime` and `vesselbox-dapiproxy`.
- `src/scripts/entrypoint.sh` — set up the tenant volume before vesselbox-init.
  `VESSELBOX_SIGNAL` is the signal the supervisor sends to the tenant's PID 1
  (default `SIGTERM`; e.g. `SIGRTMIN+3` for systemd).
- `src/scripts/vesselbox-setup` — fills `/tenant` from any of the supported
  sources.
- `src/scripts/vesselbox-disk.sh` — mounts `$VESSELBOX_DISK` on `/tenant` through
  a loop device in the bootstrap.
- `src/scripts/vesselbox-tenant` — enter the tenant from the bootstrap with only
  the tenant's own capabilities.
- `scripts/create-vesselbox.sh` — host-side helper to create an environment with
  plain docker.
- `vesselbox.yaml` — base `vesselbox` service template.
- `vesselbox.json` — required seccomp profile; provenance and changes in
  `SECCOMP.md`.
- `dev-cloud-init.yaml` — development cloud-init payload mounted at
  `/config/user-data`.
- `compose.yaml` — `dev` service used for development, bind-mounts scripts for
  fast iterations. Per-distro services; ports are not published by default.
- `compose.registry.yaml` — shared local `registry` (zot) on port 5000.
- `compose.override.yaml.example` — example to publish ports.

## Build

Bootstrap image:

    docker buildx build . -f docker/vesselbox/Dockerfile -t vesselbox/vesselbox:latest

Dind variant:

    docker buildx build . -f docker/vesselbox/Dockerfile --target dind \
        -t vesselbox/vesselbox:dind

Rebuild after changing anything in `src/scripts/` (unless testing with `dev`) or
`src/c/`; the C helpers are baked in). The `dind` target also bakes in `src/go/`.

Environment tarball (same pattern for every `docker/<env>`):

    docker buildx build \
        --output type=docker,dest=dist/<env>.docker.tar,compression=gzip \
        docker/<env>

## Manual test

1. Start the shared registry if is not running: `docker compose -f compose.registry.yaml up -d`.
2. Set `dev`'s `VESSELBOX_SETUP` in `compose.yaml` (e.g. `--image=/images/debian13.docker.tar`).
3. `docker compose run --rm --entrypoint vesselbox-setup dev reinit`.
4. start: `docker compose up -d dev`.
   - Enter bootstrap with `docker compose exec dev bash` (or any command to run directly in bootstrap)
   - Enter the environemtn with `docker compose exec dev vesselbox-tenant` (append command and arguments to run directly on tenant)
   - When using ssh: `ssh -p PORT root@localhost` change PORT for the port configured on compose.override.yaml
5. stop: `docker compose down dev`.
6. Always name the service: a bare `docker compose up` doesn't start any service.

Smoke checks: `systemctl is-system-running`, `systemctl --failed`, ssh login,
install a package, restart, verify it persisted.

## Clone a volume

To move a tenant volume to a different volume or disk image:

1. stop the environment (`docker compose down {name}`), update compose to mount
   the new volume at `/tenant` (or set `VESSELBOX_DISK=/images/new.disk` for a
   disk image).
2. run `docker compose run --rm --entrypoint vesselbox-setup -v {volume-or-disk}:{source} {name} clone --clone-source={source}`.
   when using a compose volume, you have to use the full volume name, which includes the project name.
   use `reclone` instead of `clone` to wipe the existing tenant data.
3. Done, now the service uses the new volume.

## Invariants — do not regress

- `vesselbox-init` stays static and outside the volume.
- Capabilities are hardcoded in `src/c/vesselbox-init.c`: 12-cap allowlist for
  PID 1, only `setfcap` in the bounding set; never `sys_admin`/`mknod`.
- The seccomp profile is required on every vesselbox container (blocks user
  namespaces despite the bootstrap `SYS_ADMIN`).
- Containers run `read_only: true` with `tmpfs: /tmp`.
- `setfcap` and `audit_write` are needed by package post-installs and Debian 13
  dbus; do not remove.

## Vesselbox notes

- Fresh environments have no package lists; run `apt-get update` / `dnf makecache` first.
- docker / docker compose `exec` always lands in the bootstrap, use
  `vesselbox-tenant` to enter the environment and you can enter in one line:
  `docker compose exec dev vesselbox-tenant`.
- The bootstrap stays container PID 1 and the tenant lives in its own PID +
  mount namespace. The supervisor catches docker exit signals and sends
  `VESSELBOX_SIGNAL` to the tenant's PID 1. Systemd tenants set `VESSELBOX_SIGNAL=SIGRTMIN+3`
  environment variable.
- The `dind` image replaces `/usr/bin/runc` with our custom shim and keeps the
  real binary at `/usr/bin/runc.real` used by the shim. The same binary is
  also linked as `/usr/local/sbin/vesselbox-runtime` and 
  `/usr/local/sbin/vesselbox-dapiproxy`.
- In `dind`, dockerd listens on `/run/docker.sock` in the bootstrap and
  `vesselbox-dapiproxy` listens on `/run/vesselbox-docker.sock`, which is what
  gets bind mounted at `/tenant/run/docker.sock`. The proxy handles modifications
  between the tenant view and the docker view.

## Style

- Comments: only non-obvious why or a trap. Never restate what the code does.
  One explanation per fact — if it is in README or AGENTS.md, do not repeat it
  in code.
- Names: verb plus object, specific enough that a comment would be redundant.
  Simple words beat clever ones.
- README and AGENTS.md get a one-line summary, no details. Details live in code.

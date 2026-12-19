# AGENTS.md

vesselbox runs lightweight, VPS-like environments inside containers. A bootstrap image prepares, runs, and supervises an isolated environment for the tenant.

- In the `dind` variant, `dockerd` runs in the bootstrap, so the tenant only needs to install `docker-ce-cli`.
- `docker compose exec` enters the bootstrap container; append `vesselbox-tenant` to run commands inside the tenant.
- local customizations for development/test or exposing ports goes into `compose.override.yaml` (git ignored)

## Invariants

- Before every new request, explain what you have to do first and wait for my go.
- never allow `sys_admin` or `mknod` to the tenant.
- The seccomp profile is always required on every vesselbox container.
- Stop and ask before writing workarounds, loosening constraints, or changing architecture.

## Style

- `README.md` is user documentation, no design or explanations there.
- Comments: only non-obvious why or a trap. Never restate what the code does.
- Names: verb plus object, use simple words.

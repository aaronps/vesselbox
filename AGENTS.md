# AGENTS.md

vesselbox runs lightweight, VPS-like environments inside containers. A bootstrap image prepares, runs, and supervises an isolated environment for the tenant.

- In the `dind` variant, `dockerd` runs in the bootstrap, so the tenant only needs to install `docker-ce-cli`.
- `docker compose exec` enters the bootstrap container; append `vesselbox-tenant` to run commands inside the tenant.
- For development and test use compose in `vesseldev` folder, local customization or exposing ports go into `compose.override.yaml` (git ignored)

## Invariants

- Before acting on a new request, state your understanding of the task and use the question tool for confirmation. Proceed only after receiving explicit confirmation.
- Never allow `sys_admin` or `mknod` to the tenant.
- Never leave a known security bypass open or ask whether to keep one.
- The seccomp profile is always required on every vesselbox container.
- Stop and ask before writing workarounds, loosening constraints, or changing architecture.
- Do not add dependencies proactively. Confirm with the user if in doubt.
- Do not write em-dashes —.

## Style

- `README.md` is user documentation, no design or explanations there.
- Comments: only non-obvious why or a trap. Never restate what the code does.
- Names: verb plus object, use simple words.

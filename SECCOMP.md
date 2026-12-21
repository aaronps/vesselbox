# vesselbox seccomp profile

`vesselbox.json` is the seccomp profile applied to every vesselbox container.
It is derived from Docker's default profile with one block removed and some
extra rules to allow vesselbox bootstrapping and tightening some security.

## Provenance

- Upstream: `https://github.com/moby/profiles/blob/main/seccomp/default.json`
  sha256 `3320527d4568265ac97a077609b1bfd4cfd0d789eeb9239b7e094b1526675406`
- Derived: `vesselbox.json`
  sha256 `7e5cc997a554132ae36e8e5185fe654d03cabcbfd0a687f7b3de74343a6b2eee`

## Changes from the default profile

1. **Removed** a rule allowing 26 unchecked syscalls for containers with 
   CAP_SYS_ADMIN, vesselbox container always has this capability, but we limit
   what these functions can do.
2. **Replaced** `clone` forbids flag `CLONE_NEWUSER`.
3. **Replaced** `clone3` fails with `ENOSYS` so `clone` is used.
4. **Added** `setns` needed to enter tenant environment.
5. **Added** `mount` and friends so we can prepare the tenant environment.
6. **Added** `unshare` also forbids flag `CLONE_NEWUSER`.
7. **Added** hostname related, mostly for dind use.
8. **Added** `keyctl` returning `ENOSYS` instead of `EPERM`.
9. **Disabled** real-time and deadline scheduling.
10. **Disabled** NUMA policy syscalls.
11. **Disabled** kTLS for CVE-2026-145930 (Dirty Wrap).

## Docker / compose

docker run:
```sh
docker run --security-opt seccomp=path/to/vesselbox.json ...
```

compose:
```yaml
security_opt:
  - seccomp=path/to/vesselbox.json
```

## Kubernetes

The file must be preinstalled on every node where it could be used, at
`<kubelet-root>/seccomp/vesselbox.json`, and referenced with:
```yaml
securityContext:
  seccompProfile:
    type: Localhost
    localhostProfile: vesselbox.json
```

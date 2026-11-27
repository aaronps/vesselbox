# vesselbox seccomp profile

`vesselbox.json` is the seccomp profile applied to every vesselbox container.
It is derived from Docker's default profile with one block removed and some
extra rules, to allow vesselbox bootstrapping and tightening some security.

## Provenance

- Source: `https://github.com/moby/profiles/blob/main/seccomp/default.json`
  sha256 `3320527d4568265ac97a077609b1bfd4cfd0d789eeb9239b7e094b1526675406`
- Derived: `seccomp/vesselbox.json`
  sha256 `be143a70797e70a46c0cc3257e6d81f1588af6b835188d4dd74a2fc192ce9e13`

## Changes from the default profile

1. **Removed** the rule with `"includes": {"caps": ["CAP_SYS_ADMIN"]}`.
   It enabled 26 syscalls for any container created with `SYS_ADMIN` that would
   allow a vesselbox to create a user namespace and mount anything inside it.
2. **Added** `clone` allowed when no security-relevant `CLONE_NEW*` namespace flag is requested.
3. **Added** `clone3` returning `ENOSYS` so libc falls back to `clone`.
4. **Added** `mount`, `umount`, `umount2`, `pivot_root` for the vesselbox
   bootstrap. These need `CAP_SYS_ADMIN` which is removed during boot.

## Regenerating

1. Download `https://raw.githubusercontent.com/moby/profiles/main/seccomp/default.json`
2. Apply the changes described before
3. Save in `vesselbox.json`
4. Update the hashes in this file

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

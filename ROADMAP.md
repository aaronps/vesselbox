# Roadmap

Some of these might already work; they just haven't been tested yet.

- Containers
  - [x] Supervisor / Tenant split
  - [x] Exec into Supervisor
  - [x] Exec into Tenant
  - [x] cpu, memory, pids limits
  - [x] Customizable Tenant "boot" command
  - [ ] Device binding for Tenant
  - [ ] Multiple volume or mounts on different folders.

- Container Security
  - [x] protection against Tenant escape using namespaces
  - [x] protection against Tenant escape using mount
  - [x] protection against Tenant escape using devices
  - [x] protection against Tenant escape using chroot
  - [x] No dmesg
  - /sys security (fake /sys)
    - [x] /sys modification
    - [x] Minimize information leak
    - [x] cgroup escape/limit bypass (depends on Docker)
    - [x] /tenant custom cgroup
    - [x] reserve resources for supervisor (pids)
    - [x] create cgroup tree: supervisor, tenant/{main,dind}
  - /proc security
    - [x] (accepted) shared networkns /proc/net shows sockets on both sides
    - [x] /proc/self/mountinfo shows the host path used for bind mounts. use virtual disk if you care.
    - [x] Stricter reapply of /proc masks on the Tenant.
  - [x] entrypoint: guard read/write operations on tenant-controlled files

- Provisioning
  - [x] Provision from OCI registry
    - [x] Image as root filesystem 
    - [x] Import arbitrary container images as Tenant
    - [x] Switch to configured USER on imported images
  - [x] Provision from OCI file
  - [x] Provision from rootfs file
  - cloud-init
    - [x] Basic support
    - [x] Configured modules are good enough.

- Storage / Persistence
  - [x] Docker and bind mount volumes
  - [x] Simple Virtual Disks (loop devices)

- dind support
  - [x] Basic dind support
  - [x] dind storage using Tenant storage
  - [x] Start dind after Tenant
  - [x] Supervise dind on vesselbox-init
  - [ ] dockerd configuration
  - [ ] Compose support
  - [ ] Buildkit support
  - [ ] Verify mounts on boot

- dind Security
  - [x] Dind and docker processes invisible to Tenant
  - [x] Restrict privileged mode
  - [x] any `host` namespace is `tenant` namespace
  - Volume protection
    - [x] Bind mounts on container creation limited to Tenant volume
    - [x] Protection against malicious symlinks on Tenant mounts
    - [ ] TOCTOU race on bind mounts
    - [x] Custom volumes limited to Tenant volume

- Operations
  - [x] Automated GitHub builds
  - [ ] Unified vesselbox CLI
  - [ ] Helm chart
  - [ ] Kubernetes manifests

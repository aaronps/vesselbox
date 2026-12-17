# vesselbox

Persistent Linux servers in containers.

Run a full Linux distro inside a container, connect over SSH, and use it like a
remote VPS: systemd boots and installed packages persist across restarts.

> [!NOTE]
> vesselbox is in pre-release development. You are welcome to test it and share feedback.

## Roadmap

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
    - [ ] create cgroup tree: supervisor, workload/{tenant,dind}
  - /proc security
    - [x] (accepted) shared networkns /proc/net shows sockets on both sides
    - [x] /proc/self/mountinfo shows the host path used for bind mounts. use virtual disk if you care.
    - [x] Stricter reapply of /proc masks on the Tenant.
  - [x] entrypoint: guard read/write operations on tenant-controlled files

- Provisioning
  - [x] Provision from OCI registry
    - [x] Image as root filesystem 
    - [x] Import arbitrary container images as Tenant
    - [ ] Switch to configured USER on imported images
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
  - [ ] Compose support
  - [ ] Buildkit support
  - [ ] Verify mounts on boot
  - [ ] Start dind after Tenant
  - [ ] Supervise dind on vesselbox-init

- dind Security
  - [x] Dind and docker processes invisible to Tenant
  - [x] Restrict privileged mode
  - [x] any `host` namespace is `tenant` namespace
  - [ ] What happens if docker networks overlap with the vesselbox container network?
  - Volume protection
    - [x] Bind mounts on container creation limited to Tenant volume
    - [x] Protection against malicious symlinks on Tenant mounts
    - [ ] TOCTOU race on bind mounts
    - [ ] What about custom volumes `docker volume create -o`

- Operations
  - [ ] Automated GitHub builds
  - [ ] Unified vesselbox CLI
  - [ ] Helm chart
  - [ ] Kubernetes manifests

## Architecture

One container, two layers. The bootstrap stays container PID 1, builds the tenant's
environment, and spawns its entrypoint with dropped capabilities as PID 1 of the
*nested* namespace:


```mermaid
---
config:
  layout: elk
---
flowchart LR
    admin ~~~ container ~~~ out_tenant

    exec_admin --> container
    exec_tenant --> tenant

    ssh --> tenant
    http --> tenant
    other --> tenant

    subgraph admin[Admin user]
      exec_admin(["exec bash/sh"])
      exec_tenant(["exec vesselbox-tenant"])
    end

    subgraph container["Container · Admin (CAP_SYS_ADMIN · seccomp · read-only)"]

        supervisor["vesselbox-init (Supervisor)"]

        subgraph tenant["Tenant · Isolated Namespace · Dropped Caps"]
            systemd["systemd (PID 1)"]
            sshd
            user_services["User Services"]
            ai_agents["AI Agents"]
        end

        storage[("Persistent Volume")]

        supervisor --> tenant

        systemd --> sshd
        systemd --> user_services
        systemd --> ai_agents

        storage --- tenant
        
    end

    subgraph out_tenant[External User]
      ssh([ssh])
      http([http])
      other([other])
    end
```

## Build

### 1. Build the vesselbox image

    docker buildx build . -f docker/vesselbox/Dockerfile -t vesselbox/vesselbox:latest

### 2. Build an environment image

> **NOTE**: Using the docker output might require a custom builder in older docker
> versions, for example creating it with `docker buildx create --name custom --driver=docker-container`
> and using it by adding the argument `--builder=custom` where `custom` is the
> name you decide.

Example for Ubuntu 24.04, saved to `dist/ubuntu24.04.docker.tar`:

    docker buildx build \
        --output type=docker,dest=dist/ubuntu24.04.docker.tar,compression=gzip \
        -t vesselbox/ubuntu:24.04 \
        --progress=plain \
        docker/ubuntu24.04

Other buildx output examples:

- push to a container registry as an image, depends if you use a custom builder or the default:
  - default builder: `--output type=registry,name=localhost:5000/vesselbox/ubuntu:24.04,compression=gzip`
  - custom builder: `--output type=registry,registry.insecure=true,name=host.docker.internal:5000/vesselbox/ubuntu:24.04,compression=gzip`

- to a rootfs file:
  `--output type=tar,dest=dist/ubuntu24.04.rootfs.tar`

Building environment images supports some customizations, check the Dockerfiles.

## Use

### Using docker compose

`compose.yaml` has the examples.

`vesselbox.yaml` defines the `vesselbox` service, inherit from it, and
set the `hostname` to the same name as your service:

Minimal `compose.yaml`:
```yaml
volumes:
  # we will use `mybox` volume name
  mybox:

services:
  # your service name
  mybox:

    # use the same name as the hostname
    hostname: mybox

    extends:
      file: vesselbox.yaml
      service: vesselbox
  
    environment:
      # options for vesselbox-setup
      - VESSELBOX_SETUP=--registry=registry:5000/vesselbox/ubuntu:26.04 --insecure

    # forward at least port 22 for ssh.
    ports:
      - 12345:22

    volumes:
      # mount mybox volume in /tenant
      - type: volume
        source: mybox
        target: /tenant

```

1. When the environment is new, initialize it:
   ```sh
   docker compose run --rm --entrypoint vesselbox-setup mybox init
   ```

   If is not new, ensure it is stopped then reinitialize it:
   ```sh
   docker compose run --rm --entrypoint vesselbox-setup mybox reinit
   ```

2. Start it as a service:
   ```sh
   docker compose up -d mybox
   ```

   Alternatively you could run it directly, for one-of tests, and you can login
   directly without ssh:
   ```sh
   docker compose run --rm -P mybox
   ```

   You can also run an environment without starting systemd:
   ```sh
   docker compose run --rm mybox cat /etc/os-release
   ```

3. You can connect to it using ssh to your forwarded port using localhost or the
   real machine IP if it is remote:
   ```sh
   ssh -p 12345 root@localhost
   ```

   You can enter the environment directly for administration
   ```sh
   docker compose exec mybox vesselbox-tenant
   ```

   Note that you can run any service in it, for example mysql/mariadb, then
   forward the port and connect to it like you would.

   If you add more ports later just run this command and the box will restart:
   ```sh
   docker compose up -d mybox
   ```

4. These services are configured to restart always, you can use `shutdown` or 
   `halt` within them and they will restart after gracefully exiting. To stop
   them for good use:
   ```sh
   # stop and remove the container, data is safe in the volume.
   docker compose down mybox

   # stop and keep the container,
   docker compose stop mybox
   ```

   > **IMPORTANT**: Do not run `docker compose down -v` unless you want to also
   > delete all the data in the vesselboxes.

### Using docker

I always use compose for vesselbox, but it is possible to just use docker.

Use `scripts/create-vesselbox.sh` to create an environment:
```sh
scripts/create-vesselbox.sh mybox dist/ubuntu24.04.docker.tar --port 2222:22 --systemd --restart
```

- `mybox` is the volume, the container and the hostname of the environment.
- `--port HOST:CONTAINER` forwards ports and may be repeated.
- `--restart` creates the container with `--restart always`.
- `--systemd` use this when the environment uses systemd.
- `--signal VALUE` sends a custom signal to stop the environment.

After the environment is created, start it with `docker start mybox`, on this
example, connect to port 2222.

### Docker inside an environment (dind variant)

Build the bootstrap image with `--target dind` (name it vesselbox/vesselbox:dind).
In that variant dockerd runs in the bootstrap and a docker socket is mounted onto
the tenant. The tenant has to install his own docker-cli, and the tenant root may
want to modify the docker socket group/permissions.

## Known limitations (needs review/recheck)

- docker/containerd/podman and such won't run inside vesselbox "tenant" environments.
- Systemd units requiring special operations or capabilities won't work. Disable these
  units or remove the special feature requirement from them.
- If a deployment needs a filesystem mounted (for example an NFS volume), the
  operator/admin has to mount it externally, you cannot mount things in these
  environments.
- `docker exec`/`kubectl exec` are operator actions with higher capabilities.

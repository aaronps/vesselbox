# vesselbox

Persistent, VM-like Linux environments inside standard containers, with built-in privilege isolation.

No extra software or host configuration required beyond a container runtime (currently tested with Docker).

Vesselbox separates host administration from guest usage:
- **The Operator** manages instances on the host like a cloud provider: provisioning them, mapping ports, and controlling lifecycles. Advanced guest configuration via `cloud-init`.
- **The User** connects via SSH (or any configured service) as an isolated, unprivileged Tenant inside what feels like a dedicated Linux machine. This makes it ideal for sandboxed development, testing, or giving an AI agent a safe workspace without exposing your host.

## Available images

Prebuilt OS images are published on `ghcr.io/aaronps/vesselbox`. All of them include `cloud-init` and SSH, and are set up to boot as a complete system.

| Distribution | Image | Notes |
| --- | --- | --- |
| Ubuntu 22.04 | `ghcr.io/aaronps/vesselbox/ubuntu:22.04` | systemd |
| Ubuntu 24.04 | `ghcr.io/aaronps/vesselbox/ubuntu:24.04` | systemd |
| Ubuntu 26.04 | `ghcr.io/aaronps/vesselbox/ubuntu:26.04` | systemd |
| Debian 12 | `ghcr.io/aaronps/vesselbox/debian:12` | systemd |
| Debian 13 | `ghcr.io/aaronps/vesselbox/debian:13` | systemd |
| Alpine 3.24 | `ghcr.io/aaronps/vesselbox/alpine:3.24` | OpenRC |
| Alpine 3.25 | `ghcr.io/aaronps/vesselbox/alpine:3.25` | OpenRC |
| Rocky Linux 9 | `ghcr.io/aaronps/vesselbox/rockylinux:9` | systemd |
| Rocky Linux 10 | `ghcr.io/aaronps/vesselbox/rockylinux:10` | systemd |
| AlmaLinux 10 | `ghcr.io/aaronps/vesselbox/almalinux:10` | systemd |
| Arch Linux | `ghcr.io/aaronps/vesselbox/archlinux:latest` | systemd, `amd64` only |

You are not limited to these images: many container images can be provisioned
with `vesselbox-setup --registry` (see [Examples](#examples)).

## Quick Start

1. Download and extract the package from [Releases](https://github.com/aaronps/vesselbox/releases)
2. Open `compose.yaml`, adjust your options, and set a free host port (default is `12345`).
3. Initialize the instance (you will be prompted to set a password for the `vessel` user):
   ```sh
   docker compose run --rm --entrypoint vesselbox-setup mybox init
   ```
4. Start the container and connect via SSH:
   ```sh
   docker compose up -d
   ssh -p 12345 vessel@localhost
   ```

## Examples

Runnable setups can be found in `examples/`:

- [OpenCode](examples/opencode/): Debian 13 running OpenCode as a user systemd service
- [OpenCode + Blender desktop](examples/opencode-blender/): XFCE4 desktop with OpenCode, VNC and noVNC for driving Blender through MCP
- [Debian desktop](examples/debian-desktop/): minimal XFCE4 desktop with Firefox, VNC and noVNC
- [Storage](examples/storage/): loop device disk images
- [Caching registry mirror](examples/dind/registry-mirror/): Zot caching registry for dind instances using compose and building images.
- Convert arbitrary container images into persistent vesselbox:
  - [code-server](examples/code-server/)
  - [gitea](examples/gitea/)
  - [nginx](examples/nginx/)
  - [openhands](examples/openhands/)
  - [postgres](examples/postgres/)
  - [valkey](examples/valkey/)

## Usage

### Using Docker Compose

Minimal `compose.yaml`:
```yaml
volumes:
  # Match the volume name to the service name for easier administration
  mybox:

services:
  # your service name
  mybox:

    # Match the hostname to the service name for easier administration,
    # inter-box communication, and proper cloud-init operation
    hostname: mybox

    extends:
      # `vesselbox.yaml` defines the `vesselbox` template service
      file: vesselbox.yaml
      service: vesselbox

    environment:
      # define default options for vesselbox-setup, not required but 6 months
      # from now you may want to remember where this instance came from
      - VESSELBOX_SETUP=--registry=ghcr.io/aaronps/vesselbox/ubuntu:24.04

    # forward port 22 for ssh, or any other port for the services you run inside
    ports:
      - 12345:22

    volumes:
      # mount the volume in /tenant
      - mybox:/tenant
```

1. Initialize new instance:
   ```sh
   docker compose run --rm --entrypoint vesselbox-setup mybox init
   ```

2. Start as a service:
   ```sh
   docker compose up -d mybox
   ```

   Alternatively run it with console attached, for one-off tests, you can log in
   directly on the console in the prebuilt images:
   ```sh
   docker compose run --rm -P mybox
   ```

   Another option is to run it with a custom command:
   ```sh
   docker compose run --rm mybox cat /etc/os-release
   ```

3. You can connect to it using ssh to your forwarded port using localhost or the
   real machine IP if it is remote:
   ```sh
   ssh -p 12345 vessel@localhost
   ```

   You can enter the instances directly for administration:
   ```sh
   docker compose exec mybox vesselbox-tenant
   ```

   You can run many services in it (for example, MySQL or MariaDB), forward their
   ports, and connect to them like you normally would.

   If you add more ports later just run this command and the box will restart:
   ```sh
   docker compose up -d mybox
   ```

4. These services are configured to restart always. You can use `shutdown` or
   `halt` within them and they will restart after gracefully exiting. To stop
   them for good use:
   ```sh
   # stop and remove the container, data is safe in the volume.
   docker compose down mybox

   # stop and keep the container,
   docker compose stop mybox
   ```

   > [!IMPORTANT]
   > Do not run `docker compose down -v` unless you want to also delete all the
   > data in the vesselboxes.

#### Running multiple instances

Each instance needs its own volume, service name, hostname and host port.
Duplicate the service block in `compose.yaml` for each instance and update
those values. Containers in the same Compose project can reach each other
directly using their hostnames.

### Using Docker

The `scripts/create-vesselbox.sh` script simplifies creating an instance without
Docker Compose:
```sh
scripts/create-vesselbox.sh mybox ghcr.io/aaronps/vesselbox/ubuntu:24.04 --port 2222:22 --restart
```

- `mybox` is the name used for the volume, container and hostname of the instance.
- `ghcr.io/aaronps/vesselbox/ubuntu:24.04` is the registry image reference to provision from.
- `--port HOST:CONTAINER` forwards ports and may be repeated.
- `--restart` creates the container with `--restart always`.
- `--insecure` allows pulling from insecure registries.
- `--dind` uses the dind variant, for running Docker in the instance.
- `--systemd` forces the systemd stop signal (`SIGRTMIN+3`).
- `--signal SIGNAL` sends a custom signal to stop the instance.
- `--help` shows all options.

You can override the supervisor image by setting the `VESSELBOX_IMAGE` environment
variable (for example `VESSELBOX_IMAGE=ghcr.io/aaronps/vesselbox/vesselbox:dind`).

After the instance is created, control it with standard Docker commands:
```sh
docker start mybox
docker stop mybox
docker restart mybox
docker logs mybox
```

### Preparing instances

Instances are prepared with `vesselbox-setup` inside the supervisor image:
```sh
docker compose run --rm --entrypoint vesselbox-setup mybox init
```

Commands:

| Command | Action |
| --- | --- |
| `init` | Extract into an empty volume |
| `reinit` | Delete existing volume data, then extract |
| `overwrite` | Extract over existing volume data (may cause issues) |
| `clone` | Copy a volume or disk image into an empty volume |
| `reclone` | Delete existing volume data, then copy |

Options:

| Option | Description |
| --- | --- |
| `--registry=URL` | Pull and extract an image from a container registry |
| `--image=PATH` | Extract from a local container image file |
| `--rootfs=PATH` | Extract from a rootfs tarball |
| `--clone-source=PATH` | Set the clone source (directory or disk image) |
| `--insecure` | Allow insecure registry connections |
| `--with-entrypoint` | Generate the tenant init from the registry image config, used when importing arbitrary container images as tenant rootfs |
| `--reseed` | Reseed cloned instance using `/config/user-data`|
| `--help` | Show help |

It is possible to pass options by using `VESSELBOX_SETUP` environment variable. Making
it convenient to store in the compose file. Note that the `command` (init/clone/etc)
cannot be stored here, it has to be written on the command line after the instance
name:
```yaml
services:
  mybox:
    environment:
      # provision from local registry
      - VESSELBOX_SETUP=--registry=172.17.0.1:5000/ghcr.io/aaronps/vesselbox/ubuntu:24.04 --insecure
```

Only one source option can be used per preparation.

`--with-entrypoint` is for application container images: it reads the image
entrypoint, command, user, environment and working directory and generates the
tenant boot script from them. It cannot be used with `--image`.

`--reseed` replaces the cloud-init `user-data` of a cloned instance with
`/config/user-data`. It only has an effect when the clone starts with a different
hostname than its source.

### Environment variables

These variables are read by the supervisor image. All `VESSELBOX_*` variables
are removed before the tenant starts; other environment variables are passed
through to the tenant.

| Variable | Default | Effect |
| --- | --- | --- |
| `VESSELBOX_SETUP` | unset | Default options for `vesselbox-setup`, space-separated. Only options, not the command. |
| `VESSELBOX_DISK` | unset | Path inside the container to a disk image file to mount as the tenant storage using a loop device. Bind mount the file at the same path. |
| `VESSELBOX_USER` | `vessel` | Login user created by the default user-data. |
| `VESSELBOX_PASSWORD` | unset | Plain password for the login user. Prompts interactively when running `vesselbox-setup` from a terminal if no password, hash or SSH key is set. Mutually exclusive with `VESSELBOX_PASSWORD_HASH`. |
| `VESSELBOX_PASSWORD_HASH` | unset | Pre-hashed password for the login user (for example from `openssl passwd -6`). Mutually exclusive with `VESSELBOX_PASSWORD`. |
| `VESSELBOX_ROOT_PASSWORD` | unset | Plain root password. Root is locked when unset. Mutually exclusive with `VESSELBOX_ROOT_PASSWORD_HASH`. |
| `VESSELBOX_ROOT_PASSWORD_HASH` | unset | Pre-hashed root password. Mutually exclusive with `VESSELBOX_ROOT_PASSWORD`. |
| `VESSELBOX_SSH_KEY` | unset | SSH public key authorized for root and the login user. |
| `VESSELBOX_SSH_ROOTLOGIN` | `prohibit-password` | `PermitRootLogin` value for sshd. |
| `VESSELBOX_SUDO_NOPASSWD` | `true` | Set to `false` to require the user password for `sudo`. |
| `VESSELBOX_SIGNAL` | autodetect | Signal used to stop the tenant. By default vesselbox detects systemd and uses `SIGRTMIN+3`, otherwise broadcasts a stop to tenant processes. Accepts names or numbers such as `SIGTERM`, `term`, `SIGRTMIN+3`, `RTMAX-1`, `37`, `0x25`. |
| `VESSELBOX_SYS_MODE` | `default` | How `/sys` is exposed to the tenant: `default`/`fake` (minimal synthetic `/sys`), `rbind` (bind the container `/sys`), `overlay` (overlay filesystem). |
| `VESSELBOX_IMAGE` | `ghcr.io/aaronps/vesselbox/vesselbox:latest` | Supervisor image used by `scripts/create-vesselbox.sh`. |

The user-data variables (`VESSELBOX_USER`, passwords, SSH key, root login and
sudo) are used only when preparing the instance with the default user-data.
They are ignored when `/config/user-data` is provided (see below).

## Advanced usage

### Cloud-init configuration

The prebuilt OS images run `cloud-init` on first boot. You can provide your own
cloud-config instead of using the default user-data:

1. Write a cloud-config file (for example, `user-data.yaml`).
2. Mount it at `/config/user-data` when initializing the instance:
   ```yaml
   volumes:
     - mybox:/tenant
     - ./user-data.yaml:/config/user-data:ro
   ```
3. Run `vesselbox-setup init` or `reinit`:
   ```sh
   docker compose run --rm --entrypoint vesselbox-setup mybox init

   # Or mount it directly during setup if you skipped step 2:
   docker compose run --rm --entrypoint vesselbox-setup -v ./user-data.yaml:/config/user-data:ro mybox init
   ```

When `/config/user-data` is present, it is used verbatim; otherwise, the
default template creates the login user and configures passwords, SSH keys,
root login and sudo from the environment variables described above.

> [!NOTE]
> In your custom `user-data`, add a `power_state` block (any `mode` works) so
> vesselbox provisions the instance during setup; the default template does this.
> ```yaml
> power_state:
>   mode: halt
> ```

The hostname is used as the cloud-init instance ID. Changing the `hostname`
makes cloud-init run again on the next boot. For cloned instances,
`--reseed` replaces the cloud-init user-data; see [Preparing instances](#preparing-instances).

To support cloud-init in custom OS images, configure the NoCloud datasource and
pre-create the seed directory `/var/lib/cloud/seed/nocloud`.

Cloud-config examples are available in:

- [Arch desktop](examples/arch-desktop/): XFCE, Wayland, VNC, NoVNC, xpra
- [Debian desktop](examples/debian-desktop/): XFCE4, Firefox, VNC, NoVNC
- [OpenCode](examples/opencode/): Full runnable example

### Loop devices and disk images

Instead of a Docker volume, the tenant can use a single disk image file mounted
through a loop device. This makes the storage easy to copy, move or back up,
and limits its size.

The `vesselbox` service template already includes the device cgroup rules
needed for loop devices.

Create a disk image:
```sh
truncate -s 4G loopdevice.img
mkfs.ext4 loopdevice.img
```

Use it in `compose.yaml`:
```yaml
services:
  loopdevice:
    hostname: loopdevice
    extends:
      file: vesselbox.yaml
      service: vesselbox

    environment:
      - VESSELBOX_SETUP=--registry=ghcr.io/aaronps/vesselbox/ubuntu:24.04
      - VESSELBOX_DISK=/disk.img

    volumes:
      # the disk image must be mounted at the VESSELBOX_DISK path
      - ./loopdevice.img:/disk.img
```

Then initialize and start as usual:
```sh
docker compose run --rm --entrypoint vesselbox-setup loopdevice init
docker compose up -d loopdevice
```

See [examples/storage](examples/storage/) for a runnable example.

Notes:
- The disk image is the tenant root filesystem. No `/tenant` volume is needed.
- Use one disk image per running instance. Do not attach the same file to
  multiple instances at the same time.

### Resource limits and ports

Forward any service port with `ports`:
```yaml
ports:
  - 12345:22
  - 5432:5432
  - 8080:80
```
After changing ports, run `docker compose up -d mybox` to apply them.

CPU, memory, and process limits use standard Compose options. Limits apply to
the whole container, supervisor included:
```yaml
shm_size: 64m
memswap_limit: 8g

deploy:
  resources:
    limits:
      cpus: 1
      memory: 8G
      pids: 8192

ulimits:
  nofile:
    soft: 1024
    hard: 65536
  core:
    soft: 0
    hard: -1
```

See [compose.yaml](compose.yaml) for the same options in comments.

### Running Docker inside an instance (dind)

> [!NOTE]
> The dind variant is currently experimental and has undergone limited testing.
> Single containers, multi-service compose projects and image builds should work.

To run Docker containers inside a Vesselbox instance, use the `dind` variant. 
`dockerd` runs in the supervisor, so the tenant only needs the Docker client.

Use the dind supervisor by inheriting from `vesselbox-dind` or by setting the image
to the `dind` tag directly:
```yaml
services:
  mybox:
    hostname: mybox

    # option 1: change the extended service to -dind, the tag is automatically 
    # "versioned" (:0.2.0-dind) on each release
    extends:
      file: vesselbox.yaml
      service: vesselbox-dind

    # option 2: change the tag here, but you either use unversioned tag or you
    # need to keep track of versions yourself.
    image: ghcr.io/aaronps/vesselbox/vesselbox:dind
    
```

Install `docker-ce-cli` inside the tenant. `/run/docker.sock` is connected to 
the supervisor's `dockerd`. Docker data is stored in the tenant volume.
Containers running on this Docker instance are limited to the same capabilities
and privileges as the tenant.

#### Docker-in-Docker configuration

The tenant can edit `/etc/docker/daemon.json`. Only these keys are used:

- `"registry-mirrors"`: list of registry mirror URLs.
- `"insecure-registries"`: list of insecure registries.
- `"group"`: group for `/run/docker.sock`. The default is `docker`. The group must exist in `/etc/group`.

Files in `/etc/docker/certs.d` are copied to the supervisor.

Changes take effect when restarting the instance.

See [examples/dind/registry-mirror](examples/dind/registry-mirror/) for a runnable caching registry setup using custom dind configuration.

## Building from source

The `docker/build.sh` script can build all the images.

The supervisor image is easy to build with docker:
```sh
docker build . -f docker/vesselbox/Dockerfile -t ghcr.io/aaronps/vesselbox/vesselbox:latest

# dind variant
docker build . -f docker/vesselbox/Dockerfile -t ghcr.io/aaronps/vesselbox/vesselbox:dind --target dind
```

OS images are built from their `docker/<distro>` directory using standard
`library/<distro>` base images. Example: `./docker/build.sh alpine:3.24 alpine:3.25`

## Known Limitations

- The tenant is restricted and can't run docker/containerd/podman. Use the `dind` variant.
- Systemd units requiring special operations may not start due to low privileges. On the prebuilt OS images, we include extra configuration so most units work out of the box.
- If a deployment needs a filesystem mounted (for example an NFS volume), the operator has to mount it externally.
- Running Vesselbox under QEMU user-mode emulation in Docker does not work.

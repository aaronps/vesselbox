# vesselbox

Persistent Linux servers in containers.

Run a full Linux distro inside a container, connect over SSH, and use it like a
remote VPS: systemd boots and installed packages persist across restarts.

> [!NOTE]
> vesselbox is in pre-release development. You are welcome to test it and share feedback.

## Quick Start

1. Download and extract the package from [Releases](https://github.com/aaronps/vesselbox/releases) (not released yet)
2. Edit the options in `compose.yaml` ensure you expose it on a free port
3. Use these commands:
```sh
docker compose run --rm --entrypoint vesselbox-setup mybox init
docker compose up -d mybox
ssh -p 12345 vessel@localhost
```

To run multiple environments: add a volume for each, duplicate the existing service
and update its values (at least: service name, hostname, exposed port, and volumes).
Inter-service communication works using their hostnames.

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
      - VESSELBOX_SETUP=--registry=ghcr.io/aaronps/vesselbox/ubuntu:26.04
      # - VESSELBOX_USER=vessel

    # forward at least port 22 for ssh.
    ports:
      - 12345:22

    volumes:
      # mount mybox volume in /tenant
      - type: volume
        source: mybox
        target: /tenant

```

1. Initialize new environment:
   ```sh
   docker compose run --rm --entrypoint vesselbox-setup mybox init
   ```

2. Start as a service:
   ```sh
   docker compose up -d mybox
   ```

   Alternatively run it with console attached, for one-of tests, you can login
   directly on the console:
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

I always use compose for vesselbox, but it is possible to just use just docker.

Use `scripts/create-vesselbox.sh` to create an environment:
```sh
scripts/create-vesselbox.sh mybox ghcr.io/aaronps/vesselbox/ubuntu:24.04 --port 2222:22 --restart
```

- `mybox` is the volume, the container and the hostname of the environment.
- `ghcr.io/aaronps/vesselbox/ubuntu:24.04` image reference to provision from.
- `--port HOST:CONTAINER` forwards ports and may be repeated.
- `--restart` creates the container with `--restart always`.
- `--insecure` allows pulling from insecure registries.
- `--signal VALUE` sends a custom signal to stop the environment.

After the environment is created, start it with `docker start mybox`, on this
example, connect to port 2222.

## Building from source

The supervisor image is easy to build with docker:
```sh
docker build . -f docker/vesselbox/Dockerfile -t ghcr.io/aaronps/vesselbox/vesselbox:latest

# dind variant
docker build . -f docker/vesselbox/Dockerfile -t ghcr.io/aaronps/vesselbox/vesselbox:dind --target dind
```

## Known limitations (needs review/recheck)

- The tenant is restricted and can't run docker/containerd/podman, use the `dind` variant for that and install the docker client inside.
- Systemd units requiring special operations may not start due to low privileges. On the prebuilt environment images we add configuration and most of them will work.
- If a deployment needs a filesystem mounted (for example an NFS volume), the
  operator/admin has to mount it externally, you cannot mount things in these
  environments.
- `docker exec`/`kubectl exec` are operator actions with higher capabilities.

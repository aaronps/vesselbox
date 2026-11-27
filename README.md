# vesselbox

Lightweight, containerized VPS-like environments.

Run a distro root filesystem inside a container, connect over SSH and use it
like a remote server: systemd runs and packages installed with `apt` or `dnf`
persist across restarts.

Typical uses: give each user a separate environment on a single Docker host or
on Kubernetes clusters.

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

- push to a container registry as an image:
  `--output type=registry,registry.insecure=true,name=host.docker.internal:5000/vesselbox/ubuntu:24.04,compression=gzip`

- to a rootfs file:
  `--output type=tar,dest=dist/ubuntu24.04.rootfs.tar`

Building environment images supports some customizations, check the Dockerfiles.

## Use

### Using docker compose

`compose.yaml` has the examples.

`vesselbox-service.yaml` defines the common `vesselbox` service, inherit from it
or the other two helpers (vesselbox-from-dist which mounts ./dist on /images,
and vesselbox-from-registry which preconfigures a couple of environment variables)
for smaller service definitions. Set the `hostname` to the same name as your service:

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
      file: vesselbox-service.yaml
      service: vesselbox-from-dist
  
    environment:
      - SRC=/images/ubuntu24.04.docker.tar

    # forward at least port 22 for ssh.
    ports:
      - 12345:22

    volumes:
      # mount mybox volume in /data
      - type: volume
        source: mybox
        target: /data

```

1. When the environment is new or you want to reinitialize it:
   ```sh
   docker compose run --rm --entrypoint init-volume.sh mybox --reinit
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

3. You can connect to it using ssh to your forwarded port using localhost or the
   real machine IP if it is remote:
   ```sh
   ssh -p 12345 root@localhost
   ```

   You can enter the environment directly for administration
   ```sh
   docker compose exec mybox bash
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

Use `scripts/create-vesselbox.sh` to create an environment, the initial root
password will be asked on creation.
```sh
scripts/create-vesselbox.sh mybox dist/ubuntu24.04.docker.tar --port 2222:22
```

- `mybox` is the volume, the container and the hostname of the environment.
- `--port HOST:CONTAINER` forwards ports and may be repeated.
- `--restart` creates the container with `--restart always`.

After the environment is created, start it with `docker start mybox`, on this
example, connect to port 2222.

## Known limitations (needs review/recheck)

- containerd/docker/podman won't run inside vesselbox environments.
- Units using `PrivateUsers=` do not work, because creating a user namespace is blocked.
- If a deployment needs a filesystem mounted (for example an NFS volume), the
  operator/admin has to mount it externally, you cannot mount things in these
  environments.
- `docker exec`/`kubectl exec` are operator actions and have higher capabilities.

## TODO

- [x] Consider /proc/kmsg and `kernel.dmesg_restrict = 0`: we don't want the
      vesselboxes reading the kernel logs, no dmesg for thee!
    - [ ] Should I write a note about wsl and `kernel.dmesg_restrict=1`, which defaults
          to 0 there?
- [ ] Is an alpine environment useful? (it doesn't use systemd, openrc works different)
- [ ] Create the `vesselbox` utility script: a single tool to replace entrypoint,
      init-volume and other subcommands.
- [ ] Decide what to do with systemd stop signal (SIGRTMIN+3)
- [ ] nvidia gpu

- [x] Finish and validate Ubuntu 26.04
- [x] Add an `ALMA_MIRROR` build argument (Alma currently uses the stock repos)
- [ ] Helm chart / raw manifests 

- [ ] Consider this I read somewhere:
```
$ docker run --privileged --name some-docker -d \
	... \
	--ulimit nofile=-1 \
	--ulimit nproc=-1 \
	--ulimit core=-1 \
	--pids-limit -1 \
	--oom-score-adj -500 \
	docker:dind
```

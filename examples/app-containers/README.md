# app containers examples

vesselbox is intended to run system containers, but it does not preclude you
from running standard app containers.

Run the commands from this folder.

> [!NOTE]
> When initializing from the local registry use like this (use host.docker.internal
> or the bridge network ip 172.17.0.1):
> ```sh
> REGISTRY=host.docker.internal:5000 docker compose run --rm --entrypoint vesselbox-setup $service reinit --insecure
> ```

## nginx

```sh
# Initialize the volume (first time):
docker compose run --rm --entrypoint vesselbox-setup nginx init

# Start:
docker compose up -d nginx

# Stop:
docker compose down nginx
```

When is running you can browse http://localhost:20080

## postgresql

```sh
# Initialize:
docker compose run --rm --entrypoint vesselbox-setup postgres init

# Start:
docker compose up -d postgres

# Stop:
docker compose down postgres
```

The first start runs `initdb` and takes a few seconds. Connect to
`localhost:25432`, users `postgres`, password `vesselbox`:

```sh
psql -h localhost -p 25432 -U postgres

# Using the client within the box
docker compose exec postgres vesselbox-tenant psql -U postgres -c '\db'
```

## valkey

```sh
# Initialize:
docker compose run --rm --entrypoint vesselbox-setup valkey init

# Start:
docker compose up -d valkey

# Stop:
docker compose down valkey
```

Connect to `localhost:26379`:
```sh
valkey-cli -h localhost -p 26379

# Using the client within the box:
docker compose exec valkey vesselbox-tenant valkey-cli ping
```

## gitea

```sh
# Initialize the volume:
docker compose run --rm --entrypoint vesselbox-setup gitea init

# Start:
docker compose up -d gitea

# Stop:
docker compose down gitea
```

Open http://localhost:23000. On a fresh volume Gitea shows the installation
page: SQLite and all paths are pre-filled, just write the published ssh port
(23022 in the example) and then create the admin account.

## code-server

```sh
# Initialize the volume:
docker compose run --rm --entrypoint vesselbox-setup code-server init

# Start:
docker compose up -d code-server

# Stop:
docker compose down code-server
```

Open http://localhost:28080 and log in with `vesselbox`. Settings, extensions,
logs, and anything you write/modify remains on the volume.

## openhands

```sh
# Initialize the volume:
docker compose run --rm --entrypoint vesselbox-setup openhands init

# Start:
docker compose up -d openhands

# Stop:
docker compose down openhands
```

The first start may take a little check the logs to see when is ready.

Open http://localhost:28000 and will do the first time configuration. The terminal
and file tools run inside the tenant. State (settings, conversations, automation
database) is also saved on the tenant volume.

## Notes

- To pull the image from another registry, set `REGISTRY`, for example
  `REGISTRY=my.registry.mirror docker compose run --rm --entrypoint vesselbox-setup nginx init`.
- For the local registry used in development, mirror the image first, only
  the platform you need, can use regctl:

  ```sh
  regctl image copy --platform linux/amd64 valkey/valkey:9.2.1 127.0.0.1:5000/valkey/valkey:9.2.1
  regctl image copy --platform linux/amd64 gitea/gitea:28.4.0 127.0.0.1:5000/gitea/gitea:28.4.0
  regctl image copy --platform linux/amd64 codercom/code-server:4.146.0 127.0.0.1:5000/codercom/code-server:4.146.0
  regctl image copy --platform linux/amd64 ghcr.io/openhands/agent-canvas:1.48.0 127.0.0.1:5000/ghcr.io/openhands/agent-canvas:1.48.0
  ```

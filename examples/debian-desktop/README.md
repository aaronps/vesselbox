# Debian desktop

A minimal Debian 13 XFCE4 desktop with Firefox, TigerVNC and noVNC. User and password is `vessel`, both for login and VNC.

## 1. Choose your mirrors

The default `compose.yaml` uses the official registry and Debian repos.

For China mirrors, copy the override before initializing:

```sh
cp compose.override.cn.yaml compose.override.yaml
```

## 2. Initialize and start

```sh
docker compose run --rm --entrypoint vesselbox-setup desktop init
docker compose up -d && docker compose logs -f
```

First boot installs the desktop packages. Wait for the final cloud-init messages where it generates host keys.

## 3. Connect

Open the desktop in a browser at http://127.0.0.1:26080.

A VNC client can connect directly to `127.0.0.1:25900`. For a shell inside the instance:

```sh
docker compose exec desktop vesselbox-tenant su - vessel
```

SSH service is also running but the port is not exposed by default.

## Cleanup & Reset

- Stop (keep data): `docker compose down`
- Reinitialize: `docker compose down desktop && docker compose run --rm --entrypoint vesselbox-setup desktop reinit && docker compose up -d desktop`
- Wipe everything: `docker compose down -v` (re-run init to start fresh)

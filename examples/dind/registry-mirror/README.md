# Caching registry mirror

A Zot caching registry with a browser UI, and two dind instances (`box1`, `box2`) pulling through it.

## 1. Choose your mirrors

The default `compose.yaml` uses the official Docker Hub, GHCR, Debian and Docker apt repos.

For China mirrors, copy the override before initializing:

```sh
cp compose.override.cn.yaml compose.override.yaml
```

## 2. Initialize and start

Start `registry` first. With the China override, the OS images are pulled through it; for dind-only caching you can skip the first command.

```sh
docker compose up -d registry

docker compose run --rm --entrypoint vesselbox-setup box1 init
docker compose run --rm --entrypoint vesselbox-setup box2 init

docker compose up -d && docker compose logs -f box1 box2
```

The boxes reboot once after `docker-ce-cli` is installed and configured. Wait until the Debian console message appears.

## 3. Try the cache

Enter `box1` and run the demo compose project. It pulls and builds images through the mirror:

```sh
docker compose exec box1 vesselbox-tenant su - vessel
```

```sh
# for china may need to use a mirror
git clone --depth 1 --filter=blob:none --sparse https://github.com/docker/awesome-compose
cd awesome-compose
git sparse-checkout set nginx-flask-mysql
cd nginx-flask-mysql
docker compose up -d
```

If a slow mirror causes a pull to fail, run `docker compose pull` again. The demo page is at http://localhost:15080.

From `box2`, check that `box1` is reachable from inside dind too:

```sh
docker compose exec box2 vesselbox-tenant
```

```sh
curl http://box1
docker run --rm -it alpine/curl http://box1
```

The second command also checks name resolution from a dind container.

The Zot UI at http://localhost:15000 shows the cached images:

![Cached images in the Zot UI](mirrored-images-after-run.jpg)

## Cleanup & Reset

- Stop (keep data): `docker compose down`
- Reinitialize a box: `docker compose down box1 && docker compose run --rm --entrypoint vesselbox-setup box1 reinit && docker compose up -d box1`
- Wipe everything: `docker compose down -v` (re-run init to start fresh)

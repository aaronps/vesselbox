# app containers examples

vesselbox is intended to run system containers, but it does not preclude you
from running standard app containers.

Run the commands from this folder.

## nginx

The image source lives in `VESSELBOX_SETUP`; the command (`init`) is always
given on the command line. `--nopass` is there because app containers do not
need sshd or a root password.

Initialize the volume (first time):
```sh
docker compose run --rm --entrypoint vesselbox-setup nginx init
```

Start it:
```sh
docker compose up -d nginx
```

Browse http://localhost:20080.

Stop it:

```sh
docker compose down nginx
```

## Notes

- To pull the image from another registry, set `REGISTRY`, for example
  `REGISTRY=my.registry.mirror docker compose run --rm --entrypoint vesselbox-setup nginx init`.

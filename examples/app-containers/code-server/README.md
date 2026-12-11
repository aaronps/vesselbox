# code-server

```sh
# Initialize the volume:
docker compose run --rm --entrypoint vesselbox-setup code-server init

# Start:
docker compose up -d code-server

# Stop:
docker compose down code-server
```

Ports are not mapped by default. Uncomment the mappings in `compose.yaml` if
you need them, then open http://localhost:8080 and log in with `vesselbox`.
Settings, extensions, logs, and anything you write/modify remains on the volume.

> On Windows (not under WSL) you may need to copy the project root
> `vesselbox.yaml` and `vesselbox.json` into this folder.
>
> If you copy this folder to another location, do so de-referencing the links.

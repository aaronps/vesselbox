# gitea

```sh
# Initialize the volume:
docker compose run --rm --entrypoint vesselbox-setup gitea init

# Start:
docker compose up -d gitea

# Stop:
docker compose down gitea
```

Ports are not mapped by default. Uncomment the mappings in `compose.yaml` if
you need them, then open http://localhost:3000. On a fresh volume Gitea shows
the installation page: SQLite and all paths are pre-filled, just write the
published ssh port (3022 in the example) and then create the admin account.

> On Windows (not under WSL) you may need to copy the project root
> `vesselbox.yaml` and `vesselbox.json` into this folder.
>
> If you copy this folder to another location, do so de-referencing the links.

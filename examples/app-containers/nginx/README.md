# nginx

```sh
# Initialize the volume (first time):
docker compose run --rm --entrypoint vesselbox-setup nginx init

# Start:
docker compose up -d nginx

# Stop:
docker compose down nginx
```

Ports are not mapped by default. Uncomment the mappings in `compose.yaml` if
you need them, then browse http://localhost:80

> On Windows (not under WSL) you may need to copy the project root
> `vesselbox.yaml` and `vesselbox.json` into this folder.
>
> If you copy this folder to another location, do so de-referencing the links.

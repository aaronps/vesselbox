# openhands

```sh
# Initialize the volume:
docker compose run --rm --entrypoint vesselbox-setup openhands init

# Start:
docker compose up -d openhands

# Stop:
docker compose down openhands
```

The first start may take a little check the logs to see when is ready.

Ports are not mapped by default. Uncomment the mappings in `compose.yaml` if
you need them, then open http://localhost:8000 and will do the first time
configuration. The terminal and file tools run inside the tenant. State
(settings, conversations, automation database) is also saved on the tenant
volume.

> On Windows (not under WSL) you may need to copy the project root
> `vesselbox.yaml` and `vesselbox.json` into this folder.
>
> If you copy this folder to another location, do so de-referencing the links.

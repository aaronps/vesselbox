# valkey

```sh
# Initialize:
docker compose run --rm --entrypoint vesselbox-setup valkey init

# Start:
docker compose up -d valkey

# Stop:
docker compose down valkey
```

Ports are not mapped by default. Uncomment the mappings in `compose.yaml` if
you need them, then connect to `localhost:6379`:

```sh
valkey-cli -h localhost -p 6379

# Using the client within the box:
docker compose exec valkey vesselbox-tenant valkey-cli ping
```

> On Windows (not under WSL) you may need to copy the project root
> `vesselbox.yaml` and `vesselbox.json` into this folder.
>
> If you copy this folder to another location, do so de-referencing the links.

# postgresql

```sh
# Initialize:
docker compose run --rm --entrypoint vesselbox-setup postgres init

# Start:
docker compose up -d postgres

# Stop:
docker compose down postgres
```

The first start runs `initdb` and takes a few seconds. Ports are not mapped by
default. Uncomment the mappings in `compose.yaml` if you need them, then
connect to `localhost:5432`, users `postgres`, password `vesselbox`:

```sh
psql -h localhost -p 5432 -U postgres

# Using the client within the box
docker compose exec postgres vesselbox-tenant psql -U postgres -c '\db'
```

> On Windows (not under WSL) you may need to copy the project root
> `vesselbox.yaml` and `vesselbox.json` into this folder.
>
> If you copy this folder to another location, do so de-referencing the links.

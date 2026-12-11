# vesselbox storage

## loop device

- A single file to be used as tenant volume
- Easy to copy and move
- Can limit storage size
- One file for one environment only, do not use the same file on parallel executions.

Create disk:
```sh
truncate -s 4G loopdevice.img
mkfs.ext4 loopdevice.img
```

Use:
```sh
# init it
docker compose run --rm --entrypoint vesselbox-setup loopdevice init

# one-off run, with console login
docker compose run --rm loopdevice

```

> On Windows (not under WSL) you may need to copy the project root
> `vesselbox.yaml` and `vesselbox.json` into this folder.
>
> If you copy this folder to another location, do so de-referencing the links.

# Running OpenCode on Vesselbox

This example uses Debian 13 by default to set up an instance with OpenCode preinstalled as a user systemd service under the opencode user. Debian 13 works across both x86_64 and arm64, avoids snap-related issues in containerized environments, and makes it easy for the agent to install standard dev tools, though other Vesselbox distros (like Debian 12, Rocky, or AlmaLinux) should work the exact same way.

If you'd rather set it up manually in an existing instance, you can run `curl -fsSL https://opencode.ai/v2/install | bash` inside the instance. This example automates that step during cloud-init.

## What's configured

- OS & User: Debian 13 (configurable in `compose.yml`) with SSH, and an opencode user (password: opencode) with passwordless sudo.
- OpenCode: Installed in `~/.opencode/bin` and running `opencode serve --service` via systemd.
- Ports: 10022 (SSH) and 14096 (OpenCode, forwarded to 49374).

## 1. Initialize and Start

From `examples/opencode`, initialize the volume and start the container:

```sh
docker compose run --rm --entrypoint vesselbox-setup opencode init
docker compose up -d && docker compose logs -f
```

Wait for cloud-init to finish generating the SSH host keys. OpenCode is installed and enabled right before that step.

## 2. Connect and Pair

You can access the instance either via SSH (`ssh -p 10022 opencode@localhost`, password `opencode`) or directly through Docker:
```sh
docker compose exec opencode vesselbox-tenant su - opencode
```

> [!TIP]
> Change the default OS password with `passwd` once you're in.

### Pair your local client

OpenCode generates a random service password on startup. Get it from inside the instance as the opencode user or
generate a pair link:
```sh
# get the password
opencode service get password

# or get a pairing link
opencode pair --url http://127.0.0.1:14096
```

Open it using the browser or pair with the OpenCode desktop.

## 3. Managing the Service

OpenCode runs in service mode as a systemd service :) you can configure it using `opencode service set` commands, but you have to restart it using systemctl commands.

Run these as the opencode user inside the instance:
```sh
# Control the service
systemctl --user {start|stop|restart|enable|disable} opencode

# View OpenCode logs
journalctl --user -u opencode

# View all user logs (including sudo commands run by the agent)
journalctl --user
```

## 4. Installing Dev Tools via OpenCode

Once paired, you can ask OpenCode to bootstrap the environment for you. For example, using the default Big Pickle (free) model:
```
This server has passwordless sudo, you should install some basic tools for development, like git.
```

On Debian, it will use `sudo apt-get install` to set up packages like git, build-essential, and pkg-config (OpenCode will findout automatically what the correct command is if you switch distros). Everything installed persists in the opencode Docker volume across container restarts.

## Cleanup & Reset

- Stop (keep data): `docker compose down`
- Reset instance (keep volume, but not the data): `docker compose down opencode && docker compose run --rm --entrypoint vesselbox-setup opencode reinit && docker compose up -d opencode`
- Wipe everything: `docker compose down -v` (re-run init to start fresh)

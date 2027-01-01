# OpenCode + Blender desktop

A Debian 13 XFCE4 desktop with OpenCode running as a user systemd service, ready for an agent to work with GUI applications on the VNC display. User and password is `vessel`, both for login and VNC.

Blender is not preinstalled; the demo below has OpenCode install it and drive it through MCP.

## 1. Choose your mirrors

The default `compose.yaml` uses the official registry and Debian repos.

For China mirrors, copy the override before initializing:

```sh
cp compose.override.cn.yaml compose.override.yaml
```

## 2. Initialize and start

```sh
docker compose run --rm --entrypoint vesselbox-setup blenderbox init
docker compose up -d
```

Initialization installs the desktop, OpenCode, and uv. It might take a few minutes to complete.

## 3. Connect

- VNC on browser: http://127.0.0.1:26080
- VNC client: `127.0.0.1:25900`
- OpenCode: http://127.0.0.1:24096

SSH is enabled inside the instance but the port is not exposed. For a shell inside the instance:

```sh
docker compose exec blenderbox vesselbox-tenant su - vessel
```

### Pair OpenCode

OpenCode generates a random service password on startup. Run these as `vessel` inside the instance:

```sh
# get the password
opencode service get password

# or get a pairing link and open it in your browser
opencode pair --url http://127.0.0.1:24096
```

## 4. Try the Blender demo

Pick a vision-capable model in OpenCode so the agent can inspect the VNC screen and its own renders.

### Option A: Blender installed using `apt`

Apt repositories contain an older version of Blender, but they compile for arm64 too, use this option if you need arm support.

This example used DeepSeek flash free model. Ask OpenCode to set up Blender and the MCP bridge:

```
Install blender using apt then launch it so I can see it on vnc, then install mcp-for-blender and register it in opencode.
```

This took about 14 minutes. The agent installs Blender from apt, launches it on the VNC display, installs the `mcp-for-blender` addon, and registers the `blender` MCP server in OpenCode so it can control the live scene.

![OpenCode reporting Blender installed, running on VNC, and the blender MCP server connected](install-blender.jpg)

Create a folder, open it as a project in OpenCode, and ask for a scene:

```
Draw a container vessel in blender
```

This took about 17 minutes. The agent builds the scene from a script, renders preview images to check its work, and leaves the scene open in Blender. The `.blend` file, final render, and rebuild script are saved in the project folder.

![OpenCode showing its render previews and the finished container vessel summary](draw-vessel.jpg)

View the live Blender window with a VNC client or in the browser through noVNC. Both viewers show the same desktop; the two pictures use different shading modes just to vary the screenshots, not to show a difference in what each viewer supports:

![Blender in the TigerVNC viewer](tigervnc-blender.jpg)

![Blender in the noVNC browser view](browservnc-render.jpg)

### Option B: Install latest official Blender 

This option used Hy4.1 flash free model. Ask OpenCode to set up Blender and its official MCP add-on:

```
Install the latest Blender for Linux from Blender's official mirror (https://mirror.blender.org/release/) extract it in the home directory, and create a symlink at ~/.local/bin/blender. Set OpenGL as Blender's default backend in its saved preferences. Create menu and desktop shortcuts. Install Blender Lab's official MCP add-on and server and register it globally in OpenCode, then launch Blender on the VNC desktop. Passwordless sudo is available if system packages are needed.
```
This took about 7 minutes. The agent installed a bunch of dependencies too, like xz-utils, git, and others.

When ready, create a folder and open it as a project in OpenCode. Model something:
```
Model a container vessel in Blender with the word 'VESSELBOX' written near the front bow on both sides of the hull.
```

This run finished building and rendering the vessel right as it hit the free tier token limit, a nice demonstration of what you can build out of the box using only OpenCode's free models:

![OpenCode render preview b](draw-vessel-b.jpg)

## 5. Managing the OpenCode service

Run these as `vessel` inside the instance:

```sh
systemctl --user {start|stop|restart|enable|disable} opencode
journalctl --user -u opencode
```

## Cleanup & Reset

- Stop (keep data): `docker compose down`
- Reinitialize: `docker compose down blenderbox && docker compose run --rm --entrypoint vesselbox-setup blenderbox reinit && docker compose up -d blenderbox`
- Wipe everything: `docker compose down -v` (re-run init to start fresh)

# issboard

**A small health dashboard and control panel for a home server running ZFS and Docker.**

[Bahasa Indonesia](README.id.md) · [Full details (Indonesian)](docs/rincian.md)

issboard answers one question first: *is my server OK?* You get a single verdict at the top,
either "healthy" or a short list of things that need attention. The same verdict goes to your
phone through Telegram or ntfy.

- **One Go binary on the host**, not a container. It keeps working when Docker is broken.
- **Uses no memory when idle.** systemd starts it when you open the page, and it exits afterwards.
- **Does not wake sleeping disks.** SMART data is read from a cache that is refreshed every 6 hours.
- **ZFS and Docker are optional.** If they are not installed, issboard offers to set them up.

## What it does

| Look | Manage (after login) |
|---|---|
| Pools, scrub age, real redundancy | Scrub, snapshots, datasets, zvols, ARC limit; turn a plain folder into a dataset |
| Datasets with no snapshot policy, or with snapshots that stopped | Run sanoid, create pools, import pools |
| SMART summary for each disk | SMART short/long tests |
| Containers, published ports, and Docker images with their sizes | Start/stop containers, compose stacks, install Docker |
| Backups: Postgres + folders (restic → R2/B2) | Set up backups, restore test |
| Disk and folder usage | Network, SSH keys, firewall, swap, locale, APT updates |
| | Linux users with sudo, optional 2FA (TOTP) |
| | Interface in English or Indonesian |

## Install

On Debian or Ubuntu (amd64, arm64, armhf):

```bash
cd /tmp
curl -fsSLO https://github.com/legendia93/issboard/releases/latest/download/get.sh
less get.sh        # read it first, because it runs as root
sudo sh get.sh
```

The script checks the checksum, installs the `.deb`, and asks for an operator password.
After that, open the page from your own machine through an SSH tunnel:

```bash
ssh -L 9955:127.0.0.1:9955 you@server    # then open http://127.0.0.1:9955
```

Upgrading uses the same command. Your config in `/etc/issboard.yaml` is kept.

## Try it without installing

```bash
go build -o issboard .
./issboard -demo -config /dev/null       # http://127.0.0.1:9955, login demo / demo
```

Demo mode shows fake data and never touches the system. Use it for screenshots, too.

## Security in short

- It listens on loopback only by default. Use an SSH tunnel, Tailscale, or an authenticated proxy.
- Reading is open, while every action needs a login and a CSRF token. System actions also ask for
  your password again.
- 2FA (TOTP) is optional, and you can limit system actions to this machine and Tailscale.
- issboard runs as its own unprivileged user. Root work goes through a small sandboxed helper
  with a fixed list of allowed actions.
- issboard never asks for, stores, or sends the root password.

## Build from source

```bash
go build -o issboard .                     # Go 1.26+
cd web && npm install && npm run build     # only when changing the UI
./packaging/build-deb.sh                   # → dist/issboard_<version>_<arch>.deb
```

## More

- [docs/rincian.md](docs/rincian.md): design reasons, the full API, and notifications
- [docs/distro.md](docs/distro.md): other distros, Podman, SELinux
- [docs/plan/](docs/plan/00-index.md): roadmap

License: MIT

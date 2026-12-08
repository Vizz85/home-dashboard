# Running on a Raspberry Pi

The Pi is a headless server: it runs the Go service and nothing else. Screens
(a tablet with a kiosk browser, phones) open its pages over the home network.

Paths on the Pi:

| What | Where |
| --- | --- |
| Binary | `/usr/local/bin/home-dashboard` |
| Configuration repository (cloned, pulled every 15 min) | `/var/lib/home-dashboard/config` |
| Secrets (calendar addresses) | `/etc/home-dashboard/secrets.toml`, mode 0640, root:home-dashboard |
| Deploy key for the configuration repository | `/var/lib/home-dashboard/.ssh/config_deploy_key` |
| Logs | `journalctl -u home-dashboard`, persistent, at most 100 MB |

The service runs as the system user `home-dashboard` and can only write
`/var/lib/home-dashboard`.

## 1. Prepare the microSD card

1. Check the card's real capacity once (H2testw on Windows, `f3write`/`f3read`
   on Linux or macOS). Fake cards lose data silently.
2. In Raspberry Pi Imager choose Raspberry Pi 4, Raspberry Pi OS Lite (64-bit),
   then *Edit settings*:
   - hostname `home-dashboard`
   - a user name of your choice (it gets passwordless `sudo`)
   - time zone `Europe/Berlin`, keyboard layout
   - no Wi-Fi if the Pi is on a cable
   - *Services*: enable SSH, *Allow public-key authentication only*, paste your
     public key (`cat ~/.ssh/id_ed25519.pub`; create one with
     `ssh-keygen -t ed25519` if it does not exist)
3. Boot the Pi on the network cable. In the router, give it a fixed IPv4
   address. Check that `ssh <user>@home-dashboard` works; add a `Host
   home-dashboard` entry with `User <user>` to `~/.ssh/config` so the scripts
   below can use the plain host name.

## 2. First install

On your computer, from this repository:

```sh
task deploy                         # builds for arm64 and copies everything to the Pi
scp ~/.config/home-dashboard/secrets.toml home-dashboard:   # your local secrets file
```

On the Pi:

```sh
sudo ~/home-dashboard-deploy/install.sh \
  --config-repo git@github.com:<owner>/<config-repo>.git \
  --secrets ~/secrets.toml
```

The first run creates a deploy key and stops, printing the public key. Add it
to the configuration repository on GitHub (*Settings > Deploy keys*, write
access off), then run the same command again. It clones the configuration,
validates it, installs the systemd units and starts the service. Delete
`~/secrets.toml` afterwards.

`install.sh` is safe to run again at any time.

## 3. Updates

```sh
task deploy                         # or: task deploy PI_HOST=192.168.178.50
```

builds, copies, restarts and checks `/healthz`.

Configuration changes reach the Pi on their own within 15 minutes. List
templates are picked up while running; a change to `settings.toml` needs
`sudo systemctl restart home-dashboard`. To pull at once:
`sudo systemctl start home-dashboard-config`.

## Checks

```sh
systemctl status home-dashboard
journalctl -u home-dashboard -f
journalctl -u home-dashboard --since "1 hour ago" -p warning
vcgencmd get_throttled      # 0x0 = no under-voltage or throttling
vcgencmd measure_temp       # should stay below 70 °C
```

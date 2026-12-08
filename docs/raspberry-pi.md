# Running on a Raspberry Pi

The Pi is a headless server: it runs the Go service and nothing else. Screens
(a tablet with a kiosk browser, phones) open its pages over the home network.

Paths on the Pi:

| What | Where |
| --- | --- |
| Binary | `/usr/local/bin/home-dashboard` |
| Configuration repository (cloned, pulled every 15 min) | `/var/lib/home-dashboard/config` |
| Secrets (calendar addresses, PINs) | `/etc/home-dashboard/secrets.toml`, mode 0640, root:home-dashboard |
| Service data (ticks, sessions, backup status) | `/var/lib/home-dashboard/*.json` |
| Backup share credentials | `/etc/home-dashboard/fritz.cred`, mode 0600, root |
| Backups | `<share>/backup/home-dashboard-YYYY-MM-DD.tar.gz`, the newest 14 |
| Deploy key for the configuration repository | `/var/lib/home-dashboard/.ssh/config_deploy_key` |
| Logs | `journalctl -u home-dashboard`, persistent, at most 50 MB |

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
  --secrets ~/secrets.toml \
  --backup-share //192.168.178.1/FRITZ.NAS/<folder on the stick> \
  --log2ram
```

`--backup-share` and `--log2ram` are optional; they can also be added on a
later run.

The first run creates a deploy key and stops, printing the public key. Add it
to the configuration repository on GitHub (*Settings > Deploy keys*, write
access off), then run the same command again. It clones the configuration,
validates it, installs the systemd units and starts the service. Delete
`~/secrets.toml` afterwards.

`install.sh` is safe to run again at any time.

### Backup

With `--backup-share`, the script asks once for the FRITZ!Box user and
password that may write to the share (create a dedicated FRITZ!Box user with
access to that folder only) and stores them in `/etc/home-dashboard/fritz.cred`.
The share is mounted on demand; every night at about 03:30 the data directory
is archived there, without the configuration repository (on GitHub) and
without the secrets (save `/etc/home-dashboard` once by hand, somewhere safe).
The status page shows the last backup and flags it after two missed nights.

```sh
sudo systemctl start home-dashboard-backup     # back up now
journalctl -u home-dashboard-backup            # what happened
```

Restore: stop the service, unpack an archive into `/var/lib/home-dashboard`,
`chown -R home-dashboard:` the files, start the service.

### log2ram

With `--log2ram`, `/var/log` (the journal included) lives in RAM and is written
to the microSD card once a day and at shutdown, which saves the card many small
writes. The journal is capped at 50 MB and the RAM disk is 96 MB. Reboot once
after the first install. Logs since the last write are lost on a power cut.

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

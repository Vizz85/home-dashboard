# Setting up the wall tablet

The screen is an Android tablet (Lenovo Idea Tab 11") running
[Fully Kiosk Browser](https://www.fully-kiosk.com). It only shows
`/display/<screen>` from the Pi; it holds no data and no secrets.

Setting names below are those of Fully Kiosk at the time of writing; they may
move between versions. Features marked PLUS need the paid Fully PLUS license
(a one-off fee per device; the free version shows a watermark on PLUS features).

## 1. Android

1. Set up the tablet with a Google account (needed for the Play Store only).
   Install system updates first.
2. **Battery protection**: Settings > Battery > Battery protection (Lenovo
   calls it *Conservation mode* or *Battery care*, depending on the version):
   keep the charge between 40 and 60 % or the closest option. The tablet is
   always on the charger; without this the battery ages and can swell.
3. Wi-Fi: the home network. In the router, give the tablet a fixed IPv4
   address (needed later for the Fully REST interface).
4. Disable what would interrupt the page: system update pop-ups at night
   (schedule them), Google Assistant on long press, notifications of apps
   that are not needed. Developer options > *Stay awake* is not needed:
   Fully keeps the screen on.
5. Optional: Settings > Display > *Adaptive brightness* on, so it is not too
   bright at night.

## 2. Fully Kiosk Browser

Install it from the Play Store and open *Settings*.

| Section | Setting | Value |
| --- | --- | --- |
| Web Content | Start URL | `http://home-dashboard:8080/display/hallway` (or the Pi's fixed IP) |
| Web Browsing | Enable Pull to Refresh | off (no accidental reloads) |
| Web Browsing | Wait for Network Connection | on |
| Web Auto Reload | Auto Reload after Page Error | on |
| Web Auto Reload | Auto Reload on Screen On | on |
| Web Zoom and Scaling | Enable Zoom | off |
| Device Management | Keep Screen On | on |
| Device Management | Launch on Boot | on |
| Device Management | Unlock Screen | on |
| Power Settings | Scheduled Wakeup / Sleep (PLUS) | e.g. wake 06:15, sleep 22:30 |
| Motion Detection (PLUS) | Enable Visual Motion Detection | on, front camera |
| Motion Detection (PLUS) | Turn Screen On on Motion | on |
| Device Management | Screen Off Timer | e.g. 300 s without motion |
| Kiosk Mode (PLUS) | Enable Kiosk Mode | on once everything works; set an exit PIN |
| Remote Administration (PLUS) | Enable Remote Administration | on, with a password, local network only |
| Other Settings | Restart Fully after Crash / after Update | on |

The page itself:

- reloads when a new version of the server is deployed, and at midnight;
- refreshes the agenda every minute and on every change (Server-Sent Events);
- reports its own JavaScript errors to the server: they appear in
  `journalctl -u home-dashboard` and on `/status` as "display page error".

Motion detection: the Fully docs warn that it is less reliable on Android 14
and later, where the system may stop the camera while the screen is off. If
the screen does not wake up reliably, rely on the wake/sleep schedule; later
the server can switch the screen through Fully's REST interface, or a presence
sensor (ESP32) can do it.

## Screen on and off from the server

Instead of (or in addition to) Fully's own schedule, the server can switch
the screen: on at `screen_on`, off at `screen_off`, and on again whenever a
new list appears in between, so a routine is seen even if the screen went
dark. It also reads battery and screen state every five minutes for
`/status`, which flags a battery outside 20–85 % (battery protection should
keep it at 40–60 %) or a tablet that is not charging.

1. In Fully: *Remote Administration (PLUS)* on, set a password, allow it
   from the local network.
2. In `settings.toml` of the configuration repository:
   ```toml
   [screens.hallway]
   tablet     = "192.168.178.60"   # the tablet's fixed IP
   screen_on  = "06:15"
   screen_off = "22:30"
   ```
3. In the secrets file on the Pi:
   ```toml
   [screens.hallway]
   fully_password = "..."
   ```
4. `sudo systemctl restart home-dashboard`.

Commands are sent only when something changes, so switching the screen off
by hand lasts until the next change.

## 3. On the wall

- Mount: two rails (sciuU or similar), about 167 mm apart horizontally for the
  11" tablet; keep the front camera uncovered.
- Power: a 15–20 W USB-C charger and a short cable with a 90° plug.
- Height: readable from about 2 m, reachable by a child for a glance.

## Debugging the page

Without a cable: look at `/status` on the phone (display errors are listed
there), or `journalctl -u home-dashboard -f` on the Pi.

With a cable: enable *Developer options > USB debugging* on the tablet and,
in Fully, *Advanced Web Settings > Enable Webview Contents Debugging*.
Connect the tablet to a computer, open `chrome://inspect` in Chrome and
choose the page to see its console and network requests.

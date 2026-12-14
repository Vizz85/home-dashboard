# Setting up the wall tablet

The screen is an Android tablet (Lenovo Idea Tab 11") showing
`/display/<screen>` from the Pi in Chrome, full screen. It holds no data and
no secrets. The screen is switched on and off by hand.

Any modern browser works; the steps below are for Chrome on Android.

## 1. Android

1. Set up the tablet and install system updates first.
2. **Battery protection**: Settings > Battery (Lenovo calls it *Conservation
   mode* or *Battery care*, depending on the version): keep the charge
   between 40 and 60 % or the closest option. The tablet is always on the
   charger; without this the battery ages and can swell.
3. **Stay awake**: Settings > About tablet > tap *Build number* seven times to
   enable the developer options, then Developer options > *Stay awake*
   (*Rimani attivo*): the screen does not turn off while charging. Without
   it, set Display > *Screen timeout* to the longest value.
4. Wi-Fi: the home network. In the router, give the tablet a fixed IPv4
   address (handy for finding it later).
5. Reduce interruptions: schedule system updates at night, turn off
   notifications of apps that are not needed, optionally *Adaptive
   brightness* on so it is not too bright in the evening.

## 2. Chrome, full screen

The page asks the browser to open full screen and to keep the screen on.
Browsers allow both only on HTTPS addresses, and the Pi serves plain HTTP
inside the home network. Chrome can be told to trust this one address:

1. In Chrome open `chrome://flags`, search for *Insecure origins treated as
   secure*, enter `http://<pi>:8080` (the Pi's name or fixed IP), set it to
   *Enabled* and restart Chrome.
2. Open `http://<pi>:8080/display/hallway`.
3. Menu ⋮ > *Add to home screen* > *Install*. The icon "Casa · hallway"
   opens the display full screen, without address bar, and keeps the screen
   on while it is visible.

Chrome updates occasionally reset flags. If the address bar comes back,
check step 1 again. Without the flag the page still works: a tap on the
screen switches to full screen until the next reload (new version, midnight),
and *Stay awake* keeps the screen on.

The page itself:

- reloads when a new version of the server is deployed, and at midnight;
- refreshes the agenda every minute and on every change (Server-Sent Events),
  and reconnects by itself after a Wi-Fi or server outage;
- reports its own JavaScript errors to the server: they appear in
  `journalctl -u home-dashboard` and on `/status` as "display page error".

After a restart of the tablet, open the "Casa" icon again (or put it in the
dock so it is one tap away).

## 3. On the wall

- Mount: two rails (sciuU or similar), about 167 mm apart horizontally for the
  11" tablet.
- Power: a 15–20 W USB-C charger and a short cable with a 90° plug.
- Height: readable from about 2 m, reachable by a child for a glance.

## Debugging the page

Without a cable: look at `/status` on the phone (display errors are listed
there), or `journalctl -u home-dashboard -f` on the Pi.

With a cable: enable *Developer options > USB debugging* on the tablet,
connect it to a computer, open `chrome://inspect` in Chrome on the computer
and choose the page to see its console and network requests.

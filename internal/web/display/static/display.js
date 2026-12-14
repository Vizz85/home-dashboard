// Display page: keeps the clock running and reloads fragments when the
// server announces a change over Server-Sent Events (docs/adr/0004).
(() => {
  "use strict";

  const version = document.body.dataset.version;
  const base = document.body.dataset.base || "/display"; // e.g. /display/hallway
  // Use the configured timezone, not the browser's, so the clock always
  // matches the server-rendered agenda.
  const timeZone = document.body.dataset.timezone || undefined;
  const dayOf = (d) => d.toLocaleDateString("it-IT", { timeZone });
  const startDay = dayOf(new Date());

  function tick() {
    const now = new Date();
    if (dayOf(now) !== startDay) {
      location.reload(); // new day: fresh date, agenda and weather
      return;
    }
    const text = now.toLocaleTimeString("it-IT", { hour: "2-digit", minute: "2-digit", timeZone });
    for (const el of document.querySelectorAll(".js-clock")) el.textContent = text;
  }

  async function load(name) {
    const target = document.getElementById("frag-" + name);
    if (!target) return;
    try {
      const res = await fetch(base + "/fragments/" + name, { cache: "no-store" });
      if (res.ok) {
        target.innerHTML = await res.text();
        if (name === "agenda") applyMode();
      }
    } catch (_) {
      // Server unreachable: keep what is on screen, SSE reconnect will retry.
    }
  }

  // --- Slideshow (docs: the server decides the mode, see display.go) ---
  const show = document.getElementById("slideshow");
  const layers = show ? show.querySelectorAll("img.photo") : [];
  const interval = (Number(show && show.dataset.interval) || 45) * 1000;
  let photos = [];
  let next = 0;
  let front = 0;
  let timer = null;
  let peekUntil = 0; // a tap shows the agenda for a while

  async function loadPhotos() {
    try {
      const res = await fetch("/display/photos.json", { cache: "no-store" });
      if (res.ok) photos = await res.json();
    } catch (_) { /* keep the old list */ }
    if (next >= photos.length) next = 0;
  }

  function showNext() {
    if (photos.length === 0) return;
    const p = photos[next];
    next = (next + 1) % photos.length;
    const back = layers[1 - front];
    back.onload = () => {
      back.classList.add("visible");
      layers[front].classList.remove("visible");
      front = 1 - front;
    };
    back.src = p.url;
  }

  function startSlideshow() {
    if (timer || !show) return;
    loadPhotos().then(() => {
      showNext();
      timer = setInterval(showNext, interval);
    });
  }

  function stopSlideshow() {
    clearInterval(timer);
    timer = null;
  }

  function applyMode() {
    const el = document.querySelector("#frag-agenda .agenda");
    let mode = (el && el.dataset.mode) || "dashboard";
    if (Date.now() < peekUntil) mode = "dashboard";
    document.body.classList.toggle("mode-photos", mode === "photos");
    document.body.classList.toggle("mode-dashboard", mode !== "photos");
    if (mode === "photos") startSlideshow(); else stopSlideshow();
  }

  document.addEventListener("click", () => {
    if (!document.body.classList.contains("mode-photos")) return;
    peekUntil = Date.now() + 2 * 60 * 1000;
    applyMode();
    setTimeout(applyMode, 2 * 60 * 1000 + 500);
  });

  let reconnecting = false;
  const events = new EventSource("/events");
  events.addEventListener("hello", (ev) => {
    const server = JSON.parse(ev.data).version;
    if (server !== version) {
      location.reload(); // a new version was deployed
      return;
    }
    if (reconnecting) {
      reconnecting = false;
      load("weather");
      load("agenda");
    }
  });
  events.addEventListener("agenda", () => load("agenda"));
  events.addEventListener("weather", () => { load("weather"); load("agenda"); }); // lists use the forecast
  events.addEventListener("lists", () => load("agenda"));
  events.addEventListener("photos", () => { loadPhotos(); load("agenda"); });
  events.onerror = () => { reconnecting = true; };

  // Report JavaScript errors to the server: they appear in the journal and
  // on the status page, so the tablet does not need a USB cable to debug.
  const reported = new Set();
  function report(message, source, line) {
    const key = message + "|" + source + "|" + line;
    if (reported.has(key) || reported.size > 20) return;
    reported.add(key);
    try {
      fetch("/display/errors", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ page: location.pathname, message: String(message), source: String(source || ""), line: line || 0 }),
        keepalive: true,
      }).catch(() => {});
    } catch (_) { /* nothing more we can do */ }
  }
  window.addEventListener("error", (ev) => report(ev.message, ev.filename, ev.lineno));
  window.addEventListener("unhandledrejection", (ev) => report("unhandled rejection: " + (ev.reason && ev.reason.message || ev.reason), "", 0));

  // Keep the screen on while the page is visible. Browsers allow this only
  // on HTTPS or on addresses marked as secure (see docs/tablet.md); without
  // it Android's "Stay awake while charging" does the same.
  async function keepAwake() {
    if (!("wakeLock" in navigator) || document.hidden) return;
    try { await navigator.wakeLock.request("screen"); } catch (_) { /* not allowed here */ }
  }
  keepAwake();
  document.addEventListener("visibilitychange", keepAwake);

  // In a normal browser tab a tap switches to full screen (the address bar
  // disappears). Installed to the home screen the page is full screen anyway.
  document.addEventListener("click", () => {
    const el = document.documentElement;
    if (!document.fullscreenElement && el.requestFullscreen && !matchMedia("(display-mode: fullscreen)").matches) {
      el.requestFullscreen({ navigationUI: "hide" }).catch(() => {});
    }
  });

  tick();
  setInterval(tick, 1000);
  // "In corso", "tra 25 min" and the lists depend on the time, not only on changes.
  setInterval(() => { load("agenda"); load("photobar"); }, 60 * 1000);
  applyMode();
})();

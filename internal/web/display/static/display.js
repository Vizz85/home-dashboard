// Display page: keeps the clock running and reloads fragments when the
// server announces a change over Server-Sent Events (docs/adr/0004).
(() => {
  "use strict";

  const version = document.body.dataset.version;
  const base = document.body.dataset.base || "/display"; // e.g. /display/hallway
  const clock = document.getElementById("clock");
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
    if (clock) {
      clock.textContent = now.toLocaleTimeString("it-IT", { hour: "2-digit", minute: "2-digit", timeZone });
    }
  }

  async function load(name) {
    const target = document.getElementById("frag-" + name);
    if (!target) return;
    try {
      const res = await fetch(base + "/fragments/" + name, { cache: "no-store" });
      if (res.ok) target.innerHTML = await res.text();
    } catch (_) {
      // Server unreachable: keep what is on screen, SSE reconnect will retry.
    }
  }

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

  tick();
  setInterval(tick, 1000);
  // "In corso", "tra 25 min" and the lists depend on the time, not only on changes.
  setInterval(() => load("agenda"), 60 * 1000);
})();

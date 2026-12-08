// Phone web app: ticks items without reloading the page and keeps the lists
// in sync when someone else ticks (Server-Sent Events, docs/adr/0004).
// Without JavaScript the forms still work with a full page reload.
(() => {
  "use strict";

  const version = document.body.dataset.version;
  const lists = document.getElementById("lists");
  const offline = document.getElementById("offline");
  if (!lists) return;

  async function reload() {
    try {
      const res = await fetch("/app/fragments/lists", { cache: "no-store" });
      if (res.redirected || res.status === 401) { location.reload(); return; } // signed out
      if (res.ok) lists.innerHTML = await res.text();
    } catch (_) {
      // Offline: SSE reconnect will reload.
    }
  }

  lists.addEventListener("submit", async (ev) => {
    const form = ev.target.closest("form.tick");
    if (!form) return;
    ev.preventDefault();
    const button = form.querySelector("button");
    button.setAttribute("aria-busy", "true");
    try {
      const res = await fetch(form.action, {
        method: "POST",
        body: new URLSearchParams(new FormData(form)),
        headers: { "X-Fragment": "lists" },
      });
      if (res.ok) {
        lists.innerHTML = await res.text();
      } else if (res.status === 401) {
        location.reload();
      } else {
        alert(await res.text());
        reload();
      }
    } catch (_) {
      offline.hidden = false;
      button.removeAttribute("aria-busy");
    }
  });

  const events = new EventSource("/events");
  events.addEventListener("hello", (ev) => {
    offline.hidden = true;
    if (JSON.parse(ev.data).version !== version) { location.reload(); return; }
    reload();
  });
  events.addEventListener("lists", reload);
  events.addEventListener("agenda", reload); // events moved or were added
  events.onerror = () => { offline.hidden = false; };

  // Lists of events that just started disappear.
  setInterval(reload, 60 * 1000);
  document.addEventListener("visibilitychange", () => { if (!document.hidden) reload(); });
})();

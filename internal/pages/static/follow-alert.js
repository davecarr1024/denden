// The alerts worker controls no pages. Only it may ask this page to go to a
// reference. Never take an address from a message or submit a form here.
"use strict";

navigator.serviceWorker?.addEventListener("message", ({ source, data, ports }) => {
  if (!(source instanceof ServiceWorker) || source.scriptURL !== location.origin + "/static/alerts/worker.js" ||
      typeof data !== "string" || !/^[A-Z2-7]{26}$/.test(data)) return;
  const way = `/push/decision?ref=${data}`;
  const [reply] = ports;
  function safe() {
    for (const box of document.querySelectorAll("textarea")) {
      if (!box.value) continue;
      // Only the live pages restore drafts on return. Check the actual field,
      // not whether the last input event appeared to save it.
      if (!document.querySelector('script[src="/static/live.js"]')) return false;
      const key = box.matches('#request textarea') ? "request-draft" :
        box.matches('form[action="/decide"] textarea') && `draft:${new URLSearchParams(location.search).get("id")}`;
      try {
        if (!key || sessionStorage.getItem(key) !== box.value) return false;
      } catch { return false; }
    }
    return true;
  }
  function follow() {
    if (safe()) return location.assign(way);
    const line = document.getElementById("alert-link") || document.createElement("p");
    line.id = "alert-link";
    const link = document.createElement("a");
    link.href = way;
    link.target = "_blank";
    link.rel = "noopener";
    link.textContent = "Open the notification in another page";
    line.replaceChildren("Your text is still here. ", link);
    document.querySelector("header").after(line);
  }
  if (!reply) return follow(); // Sent while hidden; focus may already have woken us.
  reply.onmessage = ({ data: accepted }) => { if (accepted === true) follow(); };
  reply.postMessage(safe());
});

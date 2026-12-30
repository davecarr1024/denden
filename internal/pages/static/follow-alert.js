// The alerts worker controls no pages. Only it may ask this page to go to a
// reference. Never take an address from a message or submit a form here.
"use strict";

navigator.serviceWorker?.addEventListener("message", ({ source, data, ports }) => {
  if (!(source instanceof ServiceWorker) || source.scriptURL !== location.origin + "/static/alerts/worker.js" ||
      typeof data !== "string" || !/^[A-Z2-7]{26}$/.test(data)) return;
  const way = `/push/decision?ref=${data}`;
  const [reply] = ports;
  // Only live.js puts a text back, so a page without it can keep none.
  // And no page leaves while live.js sends an answer or passkey.js signs one.
  const busy = () => (typeof sending !== "undefined" && sending) || (typeof signing !== "undefined" && signing);
  // Nor one that says, as live.js does, that an answer is not confirmed.
  const unsure = () => document.getElementById("send-status")?.textContent.startsWith("Could not confirm");
  const safe = () => !busy() && !unsure() && [...document.querySelectorAll("textarea")].every(
    (box) => !box.value || (typeof holds === "function" && holds(box)));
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
  reply.onmessage = ({ data: accepted }) => { if (accepted === true) follow(); };
  reply.postMessage(safe());
});

// Shows the alerts that this server pushes, and leads from one to its decision.
// It controls no page, keeps nothing, and answers nothing.
"use strict";

// What the server makes a reference of. Anything else leads nowhere.
const reference = /^[A-Z2-7]{26}$/;

self.addEventListener("push", (event) => {
  let decision, test, trouble;
  try {
    ({ decision, test, trouble } = event.data.json());
  } catch {
    // A push must show something all the same.
  }
  // Its own tag replaces no decision, and without data a tap leads nowhere.
  if (test === "alert") {
    event.waitUntil(self.registration.showNotification("Den test alert — no action needed.", { tag: "den-test", data: {} }));
    return;
  }
  if (typeof trouble === "string" && reference.test(trouble)) {
    // The way to a decision leads to what is wrong too, by the reference.
    event.waitUntil(self.registration.showNotification("Something is wrong in Den", {
      tag: `den-trouble-${trouble}`, data: { decision: trouble },
    }));
    return;
  }
  const known = typeof decision === "string" && reference.test(decision);
  // The same tag replaces a repeat, and keeps decisions apart. Nothing else of
  // what was sent is shown.
  event.waitUntil(self.registration.showNotification("Den needs a decision", {
    tag: known ? `den-decision-${decision}` : "den-decision",
    data: known ? { decision } : {},
  }));
});

// A visible page only leaves after we accept its reply. A reply arriving after
// the timeout therefore cannot navigate a second window.
function offer(tab, decision) {
  const { port1, port2 } = new MessageChannel();
  return new Promise((resolve) => {
    const timer = setTimeout(() => { port1.close(); resolve(false); }, 1000);
    port1.onmessage = ({ data }) => {
      clearTimeout(timer);
      if (data === true) port1.postMessage(true);
      port1.close();
      resolve(data === true);
    };
    tab.postMessage(decision, [port2]);
  });
}

// matchAll lists windows in most recently focused order.
async function lead(decision) {
  const way = `/push/decision?ref=${decision}`;
  const tabs = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
  if (tabs.length > 0) {
    try {
      // Only the headers, to learn where the way ends. No brief is fetched.
      const answer = await fetch(way, { method: "HEAD", cache: "no-store", signal: AbortSignal.timeout(3000) });
      const tab = answer.ok && answer.redirected && tabs.find((one) => one.url === answer.url);
      if (tab) return await tab.focus();
    } catch {
      // The destination may be unknown, or that tab may just have closed.
    }
    const tab = tabs[0];
    try {
      if (tab.visibilityState === "hidden") {
        tab.postMessage(decision);
        return await tab.focus();
      }
      if (await offer(tab, decision)) return await tab.focus();
    } catch {
      // No window left to receive the tap.
    }
  }
  return self.clients.openWindow(way);
}

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const decision = event.notification.data?.decision;
  if (typeof decision === "string" && reference.test(decision)) event.waitUntil(lead(decision));
});

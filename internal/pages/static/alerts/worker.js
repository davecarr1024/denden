// Shows the alerts that this server pushes, and leads from one to its decision.
// It controls no page, keeps nothing, and answers nothing.
"use strict";

// What the server makes a reference of. Anything else leads nowhere.
const reference = /^[A-Z2-7]{26}$/;

self.addEventListener("push", (event) => {
  let decision;
  try {
    decision = event.data.json().decision;
  } catch {
    // A push must show something all the same.
  }
  const known = typeof decision === "string" && reference.test(decision);
  // The same tag replaces a repeat, and keeps decisions apart. Nothing else of
  // what was sent is shown.
  event.waitUntil(self.registration.showNotification("Den needs a decision", {
    tag: known ? `den-decision-${decision}` : "den-decision",
    data: known ? { decision } : {},
  }));
});

// Focuses the tab that shows the decision of a reference, or opens one.
async function lead(decision) {
  const way = `/push/decision?ref=${decision}`;
  let there;
  try {
    // Only the headers, to learn where the way ends. No brief is fetched.
    const answer = await fetch(way, { method: "HEAD", cache: "no-store", signal: AbortSignal.timeout(3000) });
    if (answer.ok && answer.redirected) there = answer.url;
  } catch {
    // Without an answer the browser opens the way, and says what is wrong.
  }
  if (there) {
    const tabs = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
    const tab = tabs.find((one) => one.url === there);
    if (tab) return tab.focus();
  }
  return self.clients.openWindow(way);
}

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const decision = event.notification.data?.decision;
  if (typeof decision === "string" && reference.test(decision)) event.waitUntil(lead(decision));
});

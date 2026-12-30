// Shows the alerts that this server pushes, and leads from one to its decision.
// It controls no page, keeps nothing, and answers nothing.
"use strict";

// What the server makes a reference of. Anything else leads nowhere.
const reference = /^[A-Z2-7]{26}$/;

self.addEventListener("push", (event) => {
  let decision, test, trouble, title;
  try {
    ({ decision, test, trouble, title } = event.data.json());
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
  // The server sends what to do with the title of the question, if it may.
  const says = typeof title === "string" && title ? title : "Den needs a decision";
  // The same tag replaces a repeat, and keeps decisions apart. Nothing else of
  // what was sent is shown.
  event.waitUntil(self.registration.showNotification(says, {
    tag: known ? `den-decision-${decision}` : "den-decision",
    data: known ? { decision } : {},
  }));
});

// Sends a page the reference. It answers whether it can leave, and goes only once
// it is told to, so that a late answer cannot open the notification twice.
function offer(tab, decision) {
  const { port1, port2 } = new MessageChannel();
  const answer = new Promise((resolve) => { port1.onmessage = ({ data }) => resolve(data === true); });
  tab.postMessage(decision, [port2]);
  return { answer, go: () => port1.postMessage(true) };
}

// The answer, or nothing if none comes in time.
const within = (answer, time) => Promise.race([answer, new Promise((resolve) => setTimeout(resolve, time))]);

// Asks a page whether it can leave, and gives it back if it can be led: one that
// says yes, or a hidden one that is silent, as it may be unable to answer until
// focus wakes it.
async function ask(tab, decision) {
  try {
    const hidden = tab.visibilityState === "hidden";
    const { answer, go } = offer(tab, decision);
    const can = await within(answer, 1000);
    if (can === true || (hidden && can === undefined)) return { tab, can, answer, go };
  } catch {
    // No window left to receive the tap.
  }
}

// matchAll lists windows in most recently focused order. It says whether the tap
// is known to have arrived.
async function lead(decision) {
  const way = `/push/decision?ref=${decision}`;
  const tabs = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
  if (tabs.length > 0) {
    try {
      // Only the headers, to learn where the way ends. No brief is fetched.
      const answer = await fetch(way, { method: "HEAD", cache: "no-store", signal: AbortSignal.timeout(3000) });
      const tab = answer.ok && answer.redirected && tabs.find((one) => one.url === answer.url);
      if (tab) {
        await tab.focus();
        return true;
      }
    } catch {
      // The destination may be unknown, or that tab may just have closed.
    }
    let found = await ask(tabs[0], decision);
    if (!found) {
      // The others are asked all at once, so that the tap still allows a new window.
      const others = (await Promise.all(tabs.slice(1).map((tab) => ask(tab, decision)))).filter(Boolean);
      found = others.find((one) => one.can) ?? others[0];
    }
    if (found) {
      const { tab, can, answer, go } = found;
      try {
        await tab.focus();
        // Only now, so that a page does not leave if a new one opens instead.
        go();
        // A page without the script, such as one loaded before it, never answers.
        return can === true || (await within(answer, 5000)) !== undefined;
      } catch {
        // That window has just closed.
      }
    }
  }
  await self.clients.openWindow(way);
  return true;
}

self.addEventListener("notificationclick", (event) => {
  const { notification } = event;
  const decision = notification.data?.decision;
  if (typeof decision !== "string" || !reference.test(decision)) {
    notification.close();
    return;
  }
  // A notification whose tap may be lost stays, to be tapped again. The page
  // that was focused is visible then, and if it is silent it is not chosen again.
  event.waitUntil(lead(decision).then((arrived) => { if (arrived) notification.close(); }));
});

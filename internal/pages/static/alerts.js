// Turns the alerts of this device on and off, and asks for a test of them.
// Loading the page only looks: a tap is what asks for permission, subscribes, or
// tells the server anything.
"use strict";

(() => {
  const box = document.getElementById("alerts");
  const state = box.querySelector("[data-state]");
  const enable = box.querySelector("[data-enable]");
  const disable = box.querySelector("[data-disable]");
  // A page loaded just before an upgrade may lack the test button.
  const test = box.querySelector("[data-test]");
  const buttons = box.querySelectorAll("button");
  const scope = "/static/alerts/";
  // The endpoint that the server last took. That the browser has a subscription
  // does not say that the server has it.
  const taken = "denden-alerts";
  const blocked = "Notifications are blocked for this site. Allow them in the browser's settings for this site, then tap Enable.";

  // A browser may refuse storage. That must not stop anybody from turning alerts off,
  // and at worst the page offers Enable again.
  function remember(endpoint) {
    try {
      if (endpoint) localStorage.setItem(taken, endpoint);
      else localStorage.removeItem(taken);
    } catch {}
  }

  function remembered() {
    try {
      return localStorage.getItem(taken);
    } catch {
      return null;
    }
  }

  // Only a device whose alerts are on can be tested.
  function show(words, canEnable, canDisable, canTest = false) {
    state.textContent = words;
    enable.hidden = !canEnable;
    disable.hidden = !canDisable;
    if (test) test.hidden = !canTest;
  }

  async function current() {
    const registration = await navigator.serviceWorker.getRegistration(scope);
    return registration ? registration.pushManager.getSubscription() : null;
  }

  async function look() {
    const subscription = await current();
    if (Notification.permission === "denied") {
      show(blocked, true, !!subscription);
    } else if (!subscription) {
      show("Alerts are off for this device.", true, false);
    } else if (Notification.permission === "granted" && remembered() === subscription.endpoint) {
      show("Alerts are on for this device.", false, true, true);
    } else {
      show("Alerts are not fully set up. Tap Enable to try again.", true, true);
    }
  }

  function post(path, body, patience = 10000) {
    return fetch(path, {
      method: "POST",
      body: body && JSON.stringify(body),
      signal: AbortSignal.timeout(patience),
    });
  }

  // A failure whose words are for the reader.
  class Told extends Error {}

  function expect(answer) {
    if (answer.ok) return;
    if (answer.status === 404 || answer.status === 405) throw new Told("This server does not send alerts.");
    if (answer.status === 400) throw new Told("Denden cannot use this browser's push service. Use Chrome on Android.");
    if (answer.status === 507) throw new Told("Denden already alerts as many devices as it can.");
    throw new Error("refused");
  }

  async function activated(registration) {
    if (!registration.active) await settled(registration.installing ?? registration.waiting);
  }

  async function settled(worker) {
    await new Promise((done, fail) => {
      const check = () => {
        if (worker.state === "activated") done();
        if (worker.state === "redundant") fail(new Error("the worker was not installed"));
      };
      worker.addEventListener("statechange", check);
      check();
    });
  }

  // The key of a subscription, written as the server writes its own.
  function written(key) {
    return btoa(String.fromCharCode(...new Uint8Array(key))).replaceAll("+", "-").replaceAll("/", "_").replaceAll("=", "");
  }

  async function turnOn() {
    // First, while the browser still counts this as the reader's tap.
    const permission = await Notification.requestPermission();
    if (permission !== "granted") {
      const words = permission === "denied" ? blocked : "Alerts are off, because notifications were not allowed. Tap Enable to be asked again.";
      show(words, true, !!(await current()));
      return;
    }
    remember(null);
    const answer = await post("/push/key");
    expect(answer);
    const { publicKey } = await answer.json();
    const registration = await navigator.serviceWorker.register(`${scope}worker.js`, { scope });
    await activated(registration);
    let subscription = await registration.pushManager.getSubscription();
    // The server may have a new key since this device subscribed.
    if (subscription && written(subscription.options.applicationServerKey) !== publicKey) {
      await subscription.unsubscribe();
      subscription = null;
    }
    subscription ??= await registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: publicKey });
    expect(await post("/push/subscribe", { ...subscription.toJSON(), publicKey }));
    remember(subscription.endpoint);
    show("Alerts are on for this device.", false, true, true);
  }

  // A device may still run an older worker, which would show a test as a
  // decision. This brings it up to date, or fails after a while.
  async function renewed() {
    const renew = async () => {
      const registration = await navigator.serviceWorker.getRegistration(scope);
      await registration.update();
      const next = registration.installing ?? registration.waiting;
      if (next) await settled(next);
    };
    const late = new Promise((_, fail) => setTimeout(() => fail(new Error("too slow")), 10000));
    await Promise.race([renew(), late]);
  }

  async function sendTest() {
    try {
      const subscription = await current();
      if (!subscription) {
        show("This device is no longer subscribed. Tap Enable alerts to set it up again.", true, false);
        return;
      }
      if (Notification.permission !== "granted") {
        await look();
        return;
      }
      await renewed();
      // Longer than the server takes to try.
      const answer = await post("/push/test", subscription.toJSON(), 15000);
      if (answer.status === 410) {
        remember(null);
        show("Denden can no longer alert this device. Tap Turn off alerts, then Enable alerts.", false, true);
        return;
      }
      if (!answer.ok) throw new Error("not accepted");
      show("The test alert was accepted for sending. Check your phone.", false, true, true);
    } catch {
      show("The test alert could not be confirmed as sent. Try again.", false, true, true);
    }
  }

  async function turnOff() {
    remember(null);
    const subscription = await current();
    let told = true;
    if (subscription) {
      try {
        told = (await post("/push/unsubscribe", subscription.toJSON())).ok;
      } catch {
        told = false;
      }
      if (!(await subscription.unsubscribe())) throw new Error("still subscribed");
    }
    show(told ? "Alerts are off for this device." : "Alerts are off for this device. Denden could not be told, and drops it when it next tries to alert it.", true, false);
  }

  function on(button, action, words, failure) {
    button.addEventListener("click", async () => {
      for (const control of buttons) control.disabled = true;
      state.textContent = words;
      try {
        await action();
      } catch (error) {
        show(error instanceof Told ? error.message : failure, true, true);
      }
      for (const control of buttons) control.disabled = false;
    });
  }

  if (!window.isSecureContext || !("serviceWorker" in navigator) || !("PushManager" in window) || !("Notification" in window)) {
    show("This browser cannot receive alerts. Chrome on Android can, over https.", false, false);
    return;
  }
  on(enable, turnOn, "Turning alerts on…", "Alerts are not on, because setting them up failed. Tap Enable to try again.");
  on(disable, turnOff, "Turning alerts off…", "Alerts could not be turned off. Try again, or block notifications for this site in the browser.");
  if (test) on(test, sendTest, "Sending a test alert…");
  look().catch(() => show("Denden cannot tell whether alerts are on. Tap Enable to set them up.", true, true));
})();

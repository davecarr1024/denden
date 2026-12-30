// Keeps a page current. While it is visible, it asks for itself again every two
// seconds. When its facts are old, it says so, and the style sheet puts out every
// light. Ages are taken from the time of day, which goes on while a computer
// sleeps.
"use strict";

const interval = 2000;
const patience = 5000;
const main = document.querySelector("main");
// Two things differ between readings although no fact has changed: the age of
// what fades, and the mark on what the address names, which a script may have
// set since the page was loaded. Pages are compared without them, so that
// neither draws anything anew.
function comparable(content) {
  const marks = "[data-age], [data-selected]";
  if (!content.querySelector(marks)) return content.innerHTML; // Only the map has them.
  const copy = content.cloneNode(true);
  for (const node of copy.querySelectorAll(marks)) {
    node.removeAttribute("data-age");
    node.removeAttribute("data-selected");
  }
  return copy.innerHTML;
}
let shown = comparable(main);
// When the facts on the page were asked for. performance.timeOrigin would be wrong
// after the computer slept.
let current = Date.now() - performance.now();
let dark; // Whether the facts are shown as old. The page arrives dark.
let hidings = 0; // How often the page was hidden. Clocks can be set back.
let asking = false;
let timer;

function old(is) {
  if (dark === is) return;
  dark = is;
  document.body.classList.toggle("old", is);
  if (is) document.dispatchEvent(new Event("stale"));
  document.getElementById("old").textContent = is ? "These facts are old." : "";
}

function checkAge() {
  if (Date.now() - current > interval + patience) old(true);
}

function localize() {
  for (const time of document.querySelectorAll("time")) {
    const local = new Date(time.dateTime).toLocaleString();
    // Writing the same again would disturb what the reader has selected.
    if (time.textContent !== local) time.textContent = local;
  }
}

// Shows new content, and keeps the keyboard on the link where it was. The second
// argument is the content as it is compared with later readings.
function replace(html, compared) {
  const href = main.contains(document.activeElement) && document.activeElement.getAttribute("href");
  const same = () => [...main.querySelectorAll("a")].filter((a) => a.getAttribute("href") === href);
  const index = same().indexOf(document.activeElement);
  // The map and its inspector stay scrolled to where the reader had them.
  const panes = () => [...main.querySelectorAll(".viewport, aside")];
  const scrolled = panes().map((pane) => [pane.scrollLeft, pane.scrollTop]);
  document.dispatchEvent(new Event("pagereplace"));
  // What the reader opened of the goal stays open. It is found by its words, so
  // that no other entry opens in its place when the roadmap changes.
  const opened = new Set([...main.querySelectorAll("#goal details[open]")].map((part) => part.textContent));
  main.innerHTML = html;
  shown = compared;
  main.querySelectorAll("#goal details").forEach((part) => opened.has(part.textContent) && (part.open = true));
  document.dispatchEvent(new Event("pagechange"));
  panes().forEach((pane, i) => scrolled[i] && pane.scrollTo(...scrolled[i]));
  if (index < 0) return;
  // An answered question leaves one of the two places where it was.
  (same()[index] ?? same()[0])?.focus({ preventScroll: true });
}

// What a person types on the page of a decision is also kept in the session
// storage of the tab, so that loading the page again does not lose it. A browser
// may refuse storage, and then the page does without.
const draftKey = () => {
  const id = location.pathname === "/decision" && new URLSearchParams(location.search).get("id");
  return id && `draft:${id}`;
};

// Keeps a text under a key, or forgets it if there is none.
function keep(key, text) {
  try {
    // Removed first, so that text which does not fit leaves no older one behind.
    sessionStorage.removeItem(key);
    if (text) sessionStorage.setItem(key, text);
  } catch {
    // Refused or full.
  }
}

function kept(key) {
  try {
    return sessionStorage.getItem(key) ?? "";
  } catch {
    return ""; // Refused.
  }
}

// Keeps the text of the decision that is shown, or forgets it if there is none.
function store(text) {
  const key = draftKey();
  if (key) keep(key, text);
}

// Puts the kept text back, unless something is typed already. It sends nothing.
function restore() {
  const key = draftKey();
  const box = main.querySelector('form[action="/decide"] textarea');
  if (!key || !box || box.value) return;
  box.value = kept(key);
}

// The box of a request is on every page, and its text is kept in the same way. It
// is forgotten once a page says that the form in which it was sent was taken.
// Until then a text that was sent keeps its key: it may have arrived, and under
// the same key, sending it again starts no second proposal.
function restoreRequest() {
  const box = document.querySelector("#request textarea");
  if (!box || box.value) return;
  box.value = kept("request-draft");
  const sent = kept("request-sent");
  if (!box.value || !sent) return;
  const key = box.form.elements.namedItem("key");
  key.dataset.drawn ??= key.value;
  key.value = sent;
}

// Gives a form the key that its page drew, if it holds that of a sent text.
function drawnKey(form) {
  const key = form.elements.namedItem("key");
  if (key.dataset.drawn) key.value = key.dataset.drawn;
}

function forgetTaken() {
  const taken = document.getElementById("taken");
  if (!taken || taken.dataset.key !== kept("request-sent")) return;
  keep("request-draft", "");
  keep("request-sent", "");
  // Nothing was typed since it was sent, so the box holds what was taken.
  const box = document.querySelector("#request textarea");
  if (!box) return;
  box.value = "";
  drawnKey(box.form);
}

document.addEventListener("input", (event) => {
  if (!event.target.matches("#request textarea")) return;
  drawnKey(event.target.form);
  keep("request-draft", event.target.value);
  keep("request-sent", ""); // What is written now was not sent.
});

// The browser sends the form itself. Only its key is noted, to know it again.
document.addEventListener("submit", (event) => {
  if (event.target.matches("#request")) keep("request-sent", event.target.elements.namedItem("key").value);
});

// A decision that is shown without its form no longer waits. A page that only
// reports a problem shows no decision, and says nothing about that.
let decided = false;
function forgetDecided(page) {
  if (!page.querySelector("main .brief")) return;
  decided = !page.querySelector('main form[action="/decide"]');
  if (decided) store("");
}

main.addEventListener("input", (event) => {
  // A form that stays in view after the decision ended is no longer kept.
  if (!decided && event.target.matches('form[action="/decide"] textarea')) store(event.target.value);
});

// The answer may have reached Den even if the redirect failed. Leave the
// form in the page until success is confirmed. Only a person retries a POST.
let sending = false;

function keepDraft() {
  const form = main.querySelector('form[action="/decide"]');
  if (!form) return false;
  const text = form.elements.namedItem("text");
  const check = form.querySelector("#check-answer");
  if (!sending && !text.value && !form.contains(document.activeElement) && (!check || check.hidden)) return false;
  if (check && check.hidden && !sending) {
    form.querySelector("#send-status").textContent = "This page changed. Check the decision before sending.";
    check.hidden = false;
  }
  return true;
}

main.addEventListener("submit", async (event) => {
  const form = event.target;
  const status = form.querySelector("#send-status");
  if (!form.matches('form[action="/decide"]') || !status || !event.submitter) return;
  event.preventDefault();
  if (sending) return;
  const body = new URLSearchParams(new FormData(form, event.submitter));
  const check = form.querySelector("#check-answer");
  const controls = form.querySelectorAll("button, textarea");
  const asked = Date.now();
  const before = hidings;
  sending = true;
  controls.forEach((control) => control.disabled = true);
  check.hidden = true;
  status.textContent = "Sending…";
  let problem = "";
  try {
    const answer = await fetch(form.action, {
      method: "POST", mode: "same-origin", body, signal: AbortSignal.timeout(15000),
    });
    if (answer.ok && answer.redirected && new URL(answer.url).pathname === "/for-you") {
      // Use the confirmed page. A second navigation could itself fail.
      const next = new DOMParser().parseFromString(await answer.text(), "text/html");
      if (!next.querySelector("nav") || !next.querySelector("main #open") || !next.getElementById("read")) throw new Error();
      store(""); // Before the address stops naming the decision.
      history.replaceState(null, "", "/for-you");
      const stale = hidings !== before || document.hidden || Date.now() - asked > patience;
      hidings++; // Ignore an outstanding read of the decision.
      sending = false;
      document.querySelector("nav").replaceWith(next.querySelector("nav"));
      display(next, asked, true, stale);
      window.scrollTo(0, 0);
      return;
    }
    if (!answer.ok) problem = " (HTTP " + answer.status + ")";
    // It was refused, and not lost. If the passkey was the wrong one, ask for another.
    if (answer.status === 409 && form.elements.signature) form.elements.signature.value = "";
  } catch {
    // A timeout and a lost reply are both uncertain.
  }
  sending = false;
  controls.forEach((control) => control.disabled = false);
  status.textContent = "Could not confirm your answer" + problem + ". Check the decision before trying again.";
  check.hidden = false;
});

// Gives what is on the page the ages that the same things have in a new reading.
function renew(content) {
  const read = content.querySelectorAll("[data-age]");
  main.querySelectorAll("[data-age]").forEach((node, i) => node.dataset.age = read[i].dataset.age);
  document.dispatchEvent(new Event("aged"));
}

function display(next, asked, confirmed = false, stale = false) {
  const content = next.querySelector("main");
  const html = comparable(content);
  const read = next.getElementById("read").innerHTML;
  forgetDecided(next); // Also when the draft keeps the old page in view.
  // The box of a request is outside main. A page without it, such as one from a
  // server that could not take a request, is given it. One that is there keeps
  // its key and what is typed.
  const box = next.getElementById("request");
  if (box && !document.getElementById("request")) {
    document.querySelector("header").append(box);
    restoreRequest();
  }
  if (!confirmed && html !== shown && keepDraft()) {
    old(true);
  } else {
    if (html !== shown) {
      replace(content.innerHTML, html);
      restore();
      forgetTaken(); // For you may only now be able to say it.
    } else {
      renew(content);
    }
    document.title = next.title;
    document.getElementById("read").innerHTML = read;
    localize();
    current = asked;
    old(stale);
  }
}

async function refresh() {
  clearTimeout(timer);
  checkAge();
  if (document.hidden || asking) return;
  asking = true;
  const asked = Date.now();
  const before = hidings;
  let pause = interval;
  try {
    const answer = await fetch(location.href, { signal: AbortSignal.timeout(patience) });
    if (!answer.ok) throw new Error(answer.statusText);
    const next = new DOMParser().parseFromString(await answer.text(), "text/html");
    if (Date.now() - asked > patience || hidings !== before) {
      // The computer slept, or the page was hidden, since this was asked.
      old(true);
      pause = 0;
    } else {
      display(next, asked);
    }
  } catch {
    old(true);
  }
  asking = false;
  timer = setTimeout(refresh, pause);
}

// A hidden page does not ask, so its facts are old until it has asked again.
document.addEventListener("visibilitychange", () => {
  old(true);
  if (document.hidden) hidings++;
  refresh();
});
localize();
forgetDecided(document);
restore();
forgetTaken(); // Before the text is put back.
restoreRequest();
// Where the tabs are one line, it starts at the current one.
const tabs = document.querySelector("header nav");
const here = tabs?.querySelector("[aria-current]");
if (here) tabs.scrollLeft = here.offsetLeft - tabs.offsetLeft;
old(document.hidden);
checkAge(); // The page itself may have been slow to arrive.
setInterval(checkAge, 500);
timer = setTimeout(refresh, interval);

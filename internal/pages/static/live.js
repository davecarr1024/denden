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

// Says that the facts are old and since when, with the date if that was not today,
// or takes that away. Only what differs is written, so that a screen reader is not
// told the same again. It is asked twice a second, and mostly has nothing to do.
let told; // What the lines below were written for.
function sayOld() {
  const at = new Date(current), today = new Date(Date.now()).toDateString();
  const now = `${dark} ${current} ${today}`;
  if (now === told) return;
  told = now;
  const date = at.toDateString() === today ? {} :
    { year: "numeric", month: "numeric", day: "numeric" };
  const time = at.toLocaleString([], { ...date, hour: "numeric", minute: "2-digit" });
  const say = (node, text) => {
    if (node.textContent !== text) node.textContent = text;
  };
  say(document.getElementById("old"), dark ? `These facts are old: they are from ${time}.` : "");
  // The sentences of the world, and its line in the bar.
  for (const node of document.querySelectorAll("[data-since]")) say(node, dark ? `, from ${time}` : "");
}

function old(is) {
  if (dark !== is) {
    dark = is;
    document.body.classList.toggle("old", is);
    if (is) document.dispatchEvent(new Event("stale"));
  }
  // Also when nothing turned: the day may have ended, and new content names no time yet.
  sayOld();
}

function checkAge() {
  if (Date.now() - current > interval + patience) old(true);
}

// Closed, the older rows of the list of changes are hidden so that a link or a
// search in the page still finds them. The browser then shows them itself, and
// their line has to say that they are open.
const older = () => main.querySelector("#older");
const olderFold = () => main.querySelector("#more-rows details");
// It may have happened before this script listened.
function noteFound() {
  if (older() && !older().hidden) olderFold().open = true;
}
main.addEventListener("beforematch", (event) => {
  if (event.target === older()) olderFold().open = true;
});
// Closed by hand, they are hidden again.
main.addEventListener("toggle", (event) => {
  if (event.target === olderFold() && !event.target.open) older().setAttribute("hidden", "until-found");
}, true);

// What the address names after its "#". The scripts of a page share their names,
// and the map has a "fragment" of its own.
function addressed() {
  const raw = location.hash.slice(1);
  try {
    return decodeURIComponent(raw);
  } catch {
    return raw; // Not encoded, so taken as it is.
  }
}

// The row of the list of changes that the address names, if any.
function named() {
  const id = addressed();
  return [...main.querySelectorAll("tr[id]")].find((row) => row.id === id);
}

// An address of the page Project names a part of it, which is then opened, by a
// later reading if the first lacks it. Once opened, it is not opened again, so
// that who closes it is not overruled.
let unopened = true;
function openNamed() {
  const target = main.querySelector("#project") && document.getElementById(addressed());
  if (!target) return;
  unopened = false;
  const fold = target.matches("section") ? target.querySelector("details") : target.closest("details");
  for (let at = fold; at; at = at.parentElement.closest("details")) at.open = true;
  // The header that stays is as tall as what is in it, such as a request being
  // written. Also the browser's own jump, to the target, ends below it.
  const below = document.querySelector("header").offsetHeight + 8 + "px";
  for (const part of [target, fold]) if (part) part.style.scrollMarginTop = below;
  fold?.scrollIntoView();
}
addEventListener("hashchange", () => {
  unopened = true;
  openNamed();
});
// The addresses for which the fold was opened. A person who closes it again is
// not overruled.
const broughtBack = new Set();

// Shows new content, and keeps the keyboard on the link or the summary where it
// was. The second argument is the content as it is compared with later readings.
function replace(html, compared) {
  const href = main.contains(document.activeElement) && document.activeElement.getAttribute("href");
  const same = () => [...main.querySelectorAll("a")].filter((a) => a.getAttribute("href") === href);
  const index = same().indexOf(document.activeElement);
  // The map and its inspector stay scrolled to where the reader had them.
  const panes = () => [...main.querySelectorAll(".viewport, aside")];
  const scrolled = panes().map((pane) => [pane.scrollLeft, pane.scrollTop]);
  document.dispatchEvent(new Event("pagereplace"));
  // What the reader opened of a project document stays open. It is found by its
  // words, so that no other entry opens in its place when the document changes.
  // So does the fold of a case of trouble, which is known by its key.
  const read = () => [...main.querySelectorAll('#project details, #goal details, #outside details, details[data-fold^="trouble "]')];
  // A principle and a folded part are known by name, as what they say changes.
  const known = (part) => part.dataset.principle || part.dataset.fold || part.textContent;
  const opened = new Set(read().filter((part) => part.open).map(known));
  // The plan is open at first, so what is kept of it is that the reader closed it.
  const plan = () => main.querySelector('details[data-fold="plan"]');
  const shut = plan()?.open === false;
  // So do the folds of a task's page: its history, which grows while it runs,
  // its result and its input. And those of the page of changes.
  noteFound();
  const fold = (id) => main.querySelector(`#${id} details`);
  const ids = ["timeline", "value", "input", "improved", "weekly", "lessons", "more-rows"];
  const unfolded = ids.filter((id) => fold(id)?.open);
  // A summary with the keyboard is found again as its fold is.
  const focused = document.activeElement;
  const held = main.contains(focused) && focused.matches("summary") && focused.parentElement;
  const words = read().includes(held) && known(held);
  const around = held && ids.find((id) => fold(id) === held);
  const latest = named() && !named().closest("#older");
  main.innerHTML = html;
  unfolded.forEach((id) => fold(id) && (fold(id).open = true));
  shown = compared;
  read().forEach((part) => opened.has(known(part)) && (part.open = true));
  if (shut && plan()) plan().open = false;
  // Newer rows may have pushed the row that the address names out of the latest.
  if (latest && named()?.closest("#older") && !broughtBack.has(location.hash)) {
    olderFold().open = true;
    broughtBack.add(location.hash);
  }
  document.dispatchEvent(new Event("pagechange"));
  panes().forEach((pane, i) => scrolled[i] && pane.scrollTo(...scrolled[i]));
  if (unopened) openNamed();
  // Null where no summary had the keyboard: ?. lets null pass, but not false.
  const again = words ? read().find((part) => known(part) === words) : around ? fold(around) : null;
  again?.querySelector("summary").focus({ preventScroll: true });
  if (index < 0) return;
  // An answered question leaves one of the two places where it was.
  (same()[index] ?? same()[0])?.focus({ preventScroll: true });
}

// What a person types on the page of a decision is also kept in the session
// storage of the tab, so that loading the page again does not lose it. A browser
// may refuse storage, and then the page does without.
const draftKey = () => {
  const id = ["/decision", "/for-you"].includes(location.pathname) && new URLSearchParams(location.search).get("id");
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

// Whether the tab holds what is in a box now, so that it can be put back.
// follow-alert.js asks before it leaves a page.
function holds(box) {
  const key = box.matches("#request textarea") ? "request-draft" :
    box.matches('form[action="/decide"] textarea') && draftKey();
  return Boolean(key) && kept(key) === box.value;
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

// The box of a request is on every page, and its text is kept in the same way, with
// the key under which it was sent. Both are forgotten once a page says that the
// form with that key was taken.
const requestForm = () => document.getElementById("request");

// The tab keeps the text, so the browser must not put an older one back over it
// when a person goes back. If the tab cannot keep it, that is left to the browser.
function guardBack(form) {
  form.autocomplete = kept("request-draft") === form.elements.namedItem("wish").value ? "off" : "on";
}

// Gives a form whose key was sent a new one, of the form that the server takes.
function renewKey(form) {
  if (!form.dataset.sent) return;
  const letters = "abcdefghijklmnopqrstuvwxyz234567";
  const random = crypto.getRandomValues(new Uint8Array(26));
  form.elements.namedItem("key").value = "wish-" + Array.from(random, (byte) => letters[byte % 32]).join("");
  delete form.dataset.sent;
}

function restoreRequest() {
  const form = requestForm();
  if (!form) return;
  const box = form.elements.namedItem("wish");
  if (!box.value) box.value = kept("request-draft");
  // What was sent and not confirmed is sent again under the same key, so that it
  // starts no second proposal.
  const sent = kept("request-sent");
  if (sent && box.value === kept("request-draft")) {
    form.elements.namedItem("key").value = sent;
    form.dataset.sent = "yes";
  }
  guardBack(form);
}

// A browser may keep a page whole, and show it again on going back without running
// this script anew. The tab may hold a newer text or sent key by then. A box that the
// tab did not hold is left as it is.
addEventListener("pageshow", (event) => {
  const form = requestForm();
  if (!event.persisted || !form || form.autocomplete !== "off") return;
  renewKey(form);
  form.elements.namedItem("wish").value = "";
  restoreRequest();
});

function forgetTaken() {
  const taken = document.getElementById("taken");
  if (!taken || taken.dataset.key !== kept("request-sent")) return;
  const form = requestForm();
  const box = form?.elements.namedItem("wish");
  if (box && box.value === kept("request-draft")) {
    box.value = "";
    renewKey(form);
  }
  keep("request-draft", "");
  keep("request-sent", "");
  if (form) guardBack(form);
}

document.addEventListener("input", (event) => {
  if (!event.target.matches("#request textarea")) return;
  keep("request-draft", event.target.value);
  keep("request-sent", ""); // What is written now was not sent.
  renewKey(event.target.form);
  guardBack(event.target.form);
});

// The browser sends the form itself. Its text and key are noted, to know them again.
document.addEventListener("submit", (event) => {
  const form = event.target;
  if (!form.matches("#request")) return;
  keep("request-draft", form.elements.namedItem("wish").value);
  keep("request-sent", form.elements.namedItem("key").value);
  form.dataset.sent = "yes";
  guardBack(form);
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
      history.replaceState(history.state, "", "/for-you"); // The entry may be that of an open panel.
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
  // So is what goes along with a request, which changes with the address, such as
  // after a decision that was answered in place.
  const along = box?.querySelector(".along");
  const shownAlong = document.querySelector("#request .along");
  if (along && shownAlong && along.innerHTML !== shownAlong.innerHTML) shownAlong.innerHTML = along.innerHTML;
  // What needs the owner is outside main too, and says so when it changes.
  const needs = next.getElementById("needs");
  const needed = document.getElementById("needs");
  if (needs && needed && needs.innerHTML !== needed.innerHTML) {
    needed.innerHTML = needs.innerHTML;
    document.dispatchEvent(new Event("needs"));
  }
  // So is whether Den is updating, which begins and ends while a page is open.
  const updating = next.getElementById("updating");
  const notice = document.getElementById("updating");
  if (updating && notice && updating.innerHTML !== notice.innerHTML) notice.innerHTML = updating.innerHTML;
  if (!confirmed && html !== shown && keepDraft()) {
    old(true);
  } else {
    if (html !== shown) {
      replace(content.innerHTML, html);
      restore();
    } else {
      renew(content);
    }
    document.title = next.title;
    // What the bar of a narrow window calls the page is outside main too.
    const here = next.querySelector(".here");
    if (here) document.querySelector(".here").textContent = here.textContent;
    document.getElementById("read").innerHTML = read;
    localize();
    current = asked;
    old(stale);
  }
  forgetTaken(); // A page that could not be read before may now say so.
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
noteFound();
forgetDecided(document);
restore();
forgetTaken(); // Before the text is put back.
restoreRequest();
openNamed(); // After the text is put back, which may make the header taller.
old(document.hidden);
checkAge(); // The page itself may have been slow to arrive.
setInterval(checkAge, 500);
timer = setTimeout(refresh, interval);

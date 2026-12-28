// Keeps a page current. While it is visible, it asks for itself again every two
// seconds. When its facts are old, it says so, and the style sheet puts out every
// light. Ages are taken from the time of day, which goes on while a computer
// sleeps.
"use strict";

const interval = 2000;
const patience = 5000;
const main = document.querySelector("main");
let shown = main.innerHTML;
let title = document.title;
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
  document.title = is ? `old: ${title}` : title;
  document.getElementById("old").textContent = is ? "These facts are old. Denden has not answered since." : "";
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

// Shows new content, and keeps the keyboard on the link where it was.
function replace(html) {
  const href = main.contains(document.activeElement) && document.activeElement.getAttribute("href");
  const same = () => [...main.querySelectorAll("a")].filter((a) => a.getAttribute("href") === href);
  const index = same().indexOf(document.activeElement);
  // The map and its inspector stay scrolled to where the reader had them.
  const panes = () => [...main.querySelectorAll(".viewport, aside")];
  const scrolled = panes().map((pane) => [pane.scrollLeft, pane.scrollTop]);
  main.innerHTML = shown = html;
  document.dispatchEvent(new Event("pagechange"));
  panes().forEach((pane, i) => scrolled[i] && pane.scrollTo(...scrolled[i]));
  if (index < 0) return;
  // An answered question leaves one of the two places where it was.
  (same()[index] ?? same()[0])?.focus({ preventScroll: true });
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
    if (answer.status >= 500) throw new Error(answer.statusText);
    const next = new DOMParser().parseFromString(await answer.text(), "text/html");
    if (Date.now() - asked > patience || hidings !== before) {
      // The computer slept, or the page was hidden, since this was asked.
      old(true);
      pause = 0;
    } else {
      const html = next.querySelector("main").innerHTML;
      if (html !== shown) replace(html);
      document.title = title = next.title;
      document.getElementById("read").innerHTML = next.getElementById("read").innerHTML;
      localize();
      current = asked;
      old(false);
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
old(document.hidden);
checkAge(); // The page itself may have been slow to arrive.
setInterval(checkAge, 500);
timer = setTimeout(refresh, interval);

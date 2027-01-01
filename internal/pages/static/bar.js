// What the style sheet and the browser's panels cannot do for the bar of a narrow
// or low window: going back closes a panel, the box is ready to write in, and the
// bar leaves while the page scrolls down. Also the control in the corner, which
// says whether Denden works. A block, so that its names are its own.
"use strict";
{
  const narrow = matchMedia("(max-width: 49.99rem), (max-height: 30rem)");
  const bar = document.querySelector("header");
  const den = document.getElementById("den");
  const stopPanel = document.getElementById("den-stop"); // Only where the page may ask.
  const open = () => document.querySelector("header [popover]:popover-open, #den-stop:popover-open");
  const close = () => open()?.hidePopover();
  // The map has panels of its own, and the bar at every size. So has the map of
  // the plan.
  const sheet = () => document.querySelector(".mapped body > aside:not(.closed), .mapped .key[open], .planned .plan-cells > li > details[open]");
  const mapped = () => document.documentElement.classList.contains("mapped");
  const away = (is) => bar.classList.toggle("away", is);

  // An open panel has an entry of the history, which going back leaves.
  const marked = () => history.state?.panel;
  let leaving = false; // Whether that entry is being left.
  let going = false; // Whether another page is on its way.
  function settle() {
    if (leaving || going) return;
    const shown = open() || sheet();
    if (shown && !marked()) {
      // Going back over the entry must leave the page scrolled where it is then.
      history.scrollRestoration = "manual";
      history.pushState({ panel: true }, "");
    } else if (!shown && marked()) {
      leaving = true;
      history.back();
    }
  }
  addEventListener("popstate", () => {
    // Later, because the browser may not have dealt with the scrolling yet.
    setTimeout(() => marked() || (history.scrollRestoration = "auto"));
    if (leaving) {
      leaving = false;
      settle(); // A panel may have been opened meanwhile.
    } else if (!marked()) {
      close();
      document.dispatchEvent(new Event("shut"));
    }
  });
  document.addEventListener("panel", settle);
  // The map shows the box of a request only as a panel, and a wide window without
  // the map only in the header. A box that is written in when the map comes opens
  // as that panel, and an open one goes back when the map goes. It keeps its text,
  // the focus and what is selected in it.
  document.addEventListener("map", () => {
    const box = document.getElementById("request");
    if (!box) return;
    const held = box.contains(document.activeElement) ? document.activeElement : null;
    const text = box.querySelector("textarea");
    const { selectionStart, selectionEnd, selectionDirection } = text;
    const shown = box.matches(":popover-open");
    if (mapped() && held && !shown) box.showPopover();
    else if (!mapped() && shown && !narrow.matches) box.hidePopover();
    else return;
    held?.focus({ preventScroll: true });
    text.setSelectionRange(selectionStart, selectionEnd, selectionDirection);
  });
  addEventListener("hashchange", () => going = false);
  // A page that was kept whole is shown again.
  addEventListener("pageshow", (event) => {
    if (!event.persisted) return;
    going = false;
    close();
    settle();
  });
  // The entry of a panel, come to again from another page, has nothing to show.
  if (marked()) history.back();

  // These two events do not bubble.
  document.addEventListener("beforetoggle", (event) => {
    away(false);
    // Set only now, so that no page starts in the box.
    if (event.target.id === "request") event.target.querySelector("textarea").autofocus = true;
  }, true);
  document.addEventListener("toggle", (event) => {
    if (event.target.matches("[popover]")) settle();
  }, true);

  // A tap on the page beside a panel closes it, and does nothing else there. The
  // browser may close the panel before the click of a tap, so the first touch notes
  // that one was open.
  let beside = false;
  const outside = (target) => !!open() && !bar.contains(target) && !open().contains(target);
  document.addEventListener("pointerdown", (event) => beside = outside(event.target), true);
  document.addEventListener("pointercancel", () => beside = false, true); // It scrolled.
  document.addEventListener("click", (event) => {
    const dismissing = beside || outside(event.target);
    beside = false;
    if (!dismissing) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    close();
  }, true);
  document.addEventListener("click", (event) => {
    const panel = open();
    // Only of the header, the inspector and the panel of the corner: the links of the
    // page are left to the browser.
    const link = (bar.contains(event.target) || event.target.closest("body > aside, #den-stop")) && event.target.closest("a[href]");
    // A link takes the place of the entry of a panel, so that going back from where
    // it leads comes to this page once.
    if (link && marked() && !event.defaultPrevented && event.button === 0 &&
      !event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey) {
      event.preventDefault();
      going = true;
      location.replace(link.getAttribute("href"));
    }
    // The browser closes a panel on a tap beside it, but not on every click.
    // This is for one on the bar itself, and the page's are dealt with above.
    if (panel && !panel.contains(event.target) && !event.target.closest("[popovertarget]")) close();
  });
  document.addEventListener("submit", (event) => {
    if (event.target.id !== "request" && !stopPanel?.contains(event.target)) return;
    going = true;
    close();
  });
  // A wide window has no panels of the header.
  narrow.addEventListener("change", () => narrow.matches || mapped() || bar.querySelector("[popover]:popover-open")?.hidePopover());

  let last = scrollY;
  addEventListener("scroll", () => {
    const y = Math.max(scrollY, 0);
    if (y < last || y === 0) away(false);
    else if (y > last && y > bar.offsetHeight && narrow.matches && !open()) away(true);
    last = y;
  }, { passive: true });
  bar.addEventListener("focusin", () => away(false));
  document.addEventListener("needs", () => away(false));

  // The control in the corner. Only an answer of "true" or "false" says how Denden
  // is, and none does while the facts of the page are old. The panel is left as it is.
  if (den?.hasAttribute("data-live")) {
    const link = den.querySelector("a.den-control");
    const button = den.querySelector("button.den-control"); // None for who may only read.
    let stopped; // What the server last said, if that is known.
    let request, timer;
    const show = () => {
      const state = document.body.classList.contains("old") || stopped === undefined ? "unknown" : stopped ? "stopped" : "working";
      if (den.dataset.state === state) return;
      const held = document.activeElement === link || (button && document.activeElement === button);
      den.dataset.state = state;
      link.firstElementChild.textContent = { stopped: "■", working: "▶", unknown: "?" }[state];
      link.querySelector(".den-word").textContent = { stopped: "Stopped", working: "Working", unknown: "Not known" }[state];
      link.hidden = !!button && state === "working";
      if (button) button.hidden = state !== "working";
      if (held) (link.hidden ? button : link).focus({ preventScroll: true });
    };
    // The browser gives the keyboard back to the button that opened the panel,
    // which it cannot if the state has hidden that meanwhile.
    stopPanel?.addEventListener("toggle", (event) => {
      const at = document.activeElement;
      if (event.newState === "closed" && button.hidden && (at === document.body || at === button || stopPanel.contains(at))) {
        link.focus({ preventScroll: true });
      }
    });
    // Not with fetch, which on these pages stands for reading the page itself.
    const read = () => {
      clearTimeout(timer);
      if (request) {
        request.onloadend = null;
        request.abort();
      }
      if (document.hidden) return;
      request = new XMLHttpRequest();
      request.open("GET", "/stop/state");
      request.timeout = 5000;
      request.onloadend = (event) => {
        const said = event.target.status === 200 ? event.target.responseText : "";
        stopped = said === "true" ? true : said === "false" ? false : undefined;
        show();
        timer = setTimeout(read, 10000);
      };
      request.send();
    };
    new MutationObserver(show).observe(document.body, { attributeFilter: ["class"] });
    // What was said before the page was hidden says nothing now.
    document.addEventListener("visibilitychange", () => {
      stopped = undefined;
      show();
      read();
    });
    read();
  }
}

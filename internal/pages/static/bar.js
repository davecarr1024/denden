// What the style sheet and the browser's panels cannot do for the bar of a narrow
// or low window: going back closes a panel, the box is ready to write in, and the
// bar leaves while the page scrolls down. A block, so that its names are its own.
"use strict";
{
  const narrow = matchMedia("(max-width: 49.99rem), (max-height: 30rem)");
  const bar = document.querySelector("header");
  const open = () => bar.querySelector("[popover]:popover-open");
  const close = () => open()?.hidePopover();
  // The map has panels of its own, and the bar at every size.
  const sheet = () => document.querySelector(".mapped body > aside:not(.closed), .mapped .key[open]");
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
  const outside = (target) => !!open() && !bar.contains(target);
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
    // Only of the header and the inspector: the links of the page are left to the browser.
    const link = (bar.contains(event.target) || event.target.closest("body > aside")) && event.target.closest("a[href]");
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
    if (event.target.id !== "request") return;
    going = true;
    close();
  });
  narrow.addEventListener("change", () => narrow.matches || mapped() || close()); // A wide window has no panels.

  let last = scrollY;
  addEventListener("scroll", () => {
    const y = Math.max(scrollY, 0);
    if (y < last || y === 0) away(false);
    else if (y > last && y > bar.offsetHeight && narrow.matches && !open()) away(true);
    last = y;
  }, { passive: true });
  bar.addEventListener("focusin", () => away(false));
  document.addEventListener("needs", () => away(false));
}

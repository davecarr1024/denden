// The map of the plan: its cells fill the window, and one opens in a panel beside
// them. Without this script the page is a list whose rows open in place.
// A block, so that its names are its own.
"use strict";
{
  const main = document.querySelector("main");
  const dress = event => {
    document.documentElement.classList.toggle("planned", !!main.querySelector(".plan-map"));
    // A new reading may drop the open row, and no "toggle" comes then. At the
    // start there is none, and bar.js has already left the entry of one.
    if (event) document.dispatchEvent(new Event("panel"));
  };

  const close = () => {
    const cell = main.querySelector(".plan-cells > li > details[open]");
    if (!cell) return;
    cell.open = false;
    cell.querySelector("summary").focus({preventScroll: true});
  };
  main.addEventListener("click", event => {
    if (event.target.closest(".plan-row .close a")) {
      event.preventDefault();
      close();
      return;
    }
    const summary = event.target.closest(".plan-cells > li > details > summary");
    if (!summary) return;
    // Only what a person opens slides in, and not what a new reading opens again.
    summary.parentElement.classList.add("slid");
    // Once it is open, the cells have made room, and this one is kept in sight.
    requestAnimationFrame(() => summary.scrollIntoView({block: "nearest"}));
  });
  // An open panel of the browser, of the header or the corner, takes Escape for itself.
  document.addEventListener("keydown", event => {
    if (event.key === "Escape" && !document.querySelector("[popover]:popover-open")) close();
  });
  // bar.js gives an open row an entry of the history, and going back closes it.
  main.addEventListener("toggle", event => {
    if (event.target.matches(".plan-cells > li > details")) document.dispatchEvent(new Event("panel"));
  }, true);
  document.addEventListener("shut", close);
  document.addEventListener("pagechange", dress);
  dress();
}

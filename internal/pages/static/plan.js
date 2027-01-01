// The map of the plan: its cells fill the window, and one opens in a panel beside
// them. Without this script the page is a list whose rows open in place. A
// movement inwards leads back to the world, as one outwards leads here, with
// what world.js has for that. A block, so that its names are its own.
"use strict";
{
  const main = document.querySelector("main");
  const dress = event => {
    document.documentElement.classList.toggle("planned", !!main.querySelector(".plan-map"));
    // A new reading may drop the open row, and no "toggle" comes then. At the
    // start there is none, and bar.js has already left the entry of one.
    if (event) document.dispatchEvent(new Event("panel"));
  };

  const cells = () => main.querySelector(".plan-cells");
  // What a movement moves, which is on the plan only.
  const map = () => cells() ?? main.querySelector(".plan-map");
  let turning; // The movement of the wheel that goes on.
  let pinch; // That of two fingers.
  // Only a movement that begins at the top of the cells leads back, so that
  // scrolling back up never does.
  const begin = () => ({inwards: !cells()?.scrollTop, pulled: 1});
  const pull = (gesture, pulled) => {
    if (gone) return;
    gesture.pulled = gesture.inwards ? Math.max(1, pulled) : 1;
    const far = gesture.far ?? enough; // Two fingers set none.
    // The panel of an open row lies within the cells, and stays as it is.
    if (!main.querySelector(".plan-cells > li > details[open]")) {
      if (gesture.pulled > 1) lean(map(), gesture.pulled, .08, far);
      else spring(map());
    }
    const link = main.querySelector(".to-plan a");
    if (link && gesture.pulled >= far) follow(link);
  };
  // Whether something is on the map of the plan and not in an open row.
  const onMap = target => !!target.closest?.(".plan-map") && !target.closest(".plan-row");
  const endRoll = () => {
    turning = undefined;
    release(map());
  };
  main.addEventListener("wheel", event => {
    if (!onMap(event.target)) return;
    // A trackpad's pinch, which would else magnify the page.
    if (event.ctrlKey) event.preventDefault();
    if (!event.deltaY) return;
    const turn = Math.max(-25, Math.min(25, event.deltaY * (event.deltaMode ? 16 : 1)));
    clearTimeout(turning?.timer);
    turning ??= begin();
    turning.far = event.ctrlKey ? enough : wheeled;
    turning.timer = setTimeout(endRoll, linger);
    pull(turning, turn < 0 ? turning.pulled * Math.exp(-turn / 100) : 1);
  }, {passive: false});
  const apart = ({touches: [a, b]}) => Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY);
  main.addEventListener("touchstart", event => {
    pinch = event.touches.length === 2 && [...event.touches].every(touch => onMap(touch.target))
      ? {...begin(), from: apart(event)} : undefined;
  }, {passive: true});
  main.addEventListener("touchmove", event => {
    if (!pinch || event.touches.length !== 2) return;
    if (event.cancelable) event.preventDefault();
    pull(pinch, pinch.from ? apart(event) / pinch.from : 1);
  }, {passive: false});
  for (const type of ["touchend", "touchcancel"]) {
    main.addEventListener(type, () => {
      // A third finger ends a pinch, which may have led away by then.
      if (!pinch && !gone) return;
      pinch = undefined;
      release(map());
    });
  }
  // Cells that scroll during a movement end its way back.
  main.addEventListener("scroll", event => {
    if (!event.target.matches(".plan-cells")) return;
    for (const gesture of [turning, pinch]) {
      if (gesture) gesture.inwards = false;
    }
  }, true);
  // A page that was kept whole is shown again. world.js forgets that it left.
  addEventListener("pageshow", event => {
    if (!event.persisted) return;
    turning = pinch = undefined;
    spring(map(), true);
  });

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

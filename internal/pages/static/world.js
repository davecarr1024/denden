// The server supplies the same signs as the overview. Only geometry, selection,
// zoom and the difference between two adjacent readings belong to the browser.
"use strict";

const svgNS = "http://www.w3.org/2000/svg";
const symbols = {asks: "?", lit: "▶", passed: "↗", succeeded: "✓", failed: "×", cancelled: "−", dim: "…"};
const relations = {
  child: "submitted", input: "supplies an input to", handoff: "handed off to", reuse: "was reused by",
};
// The tasks of a region stand in this many rows. A region only grows to the
// right, so that no other region has to make room for it.
const lanes = 3;
const reduced = matchMedia("(prefers-reduced-motion: reduce)");

// Where each region and task stands, for as long as the page is open: nothing
// moves because something else arrived or left.
const slots = new Map();
const cells = new Map();
// The tasks at the last drawing, to tell what has changed since then.
let previous = new Map();
let selected;
let zoom = 1;
let opened = false; // Whether the map has been shown.

function element(tag, text, className) {
  const made = document.createElement(tag);
  if (text !== undefined) made.textContent = text;
  if (className) made.className = className;
  return made;
}

function svg(tag, attributes) {
  const made = document.createElementNS(svgNS, tag);
  for (const [name, value] of Object.entries(attributes)) made.setAttribute(name, value);
  return made;
}

// A pulse is drawn once. One left in the page would start again if it were ever
// hidden and shown, so it goes as soon as it has arrived or must not be seen.
function still() {
  for (const pulse of document.querySelectorAll(".pulse")) pulse.remove();
}

function read(node) {
  const {task, order, parent, handoff, complete, reused, submitted, look} = node.dataset;
  const inputs = new Map();
  for (const {dataset: {source, field}} of node.querySelectorAll("[data-source]")) {
    if (!inputs.has(source)) inputs.set(source, []);
    inputs.get(source).push(field);
  }
  const words = node.querySelector(".sign").textContent;
  return {task, order: Number(order), parent, handoff, complete, reused, submitted, look, inputs, words, node};
}

// Each task stands to the right of its owner and of what it takes values from,
// in the first free place there, taken in the order of submission.
function place(points) {
  const taken = new Set();
  const key = (column, row) => column + " " + row;
  for (const point of points) {
    const cell = cells.get(point.task);
    if (cell) taken.add(key(cell.column, cell.row));
  }
  for (const point of points) {
    if (cells.has(point.task)) continue;
    const before = [point.parent, ...point.inputs.keys()].filter(Boolean);
    let column = Math.max(0, ...before.map(task => cells.get(task).column + 1));
    let row = 0;
    while (taken.has(key(column, row))) {
      if (++row === lanes) [row, column] = [0, column + 1];
    }
    taken.add(key(column, row));
    cells.set(point.task, {column, row});
  }
}

function arrange(canvas) {
  const small = canvas.parentElement.clientWidth < 545;
  const size = small
    ? {step: 92, gap: 94, margin: 48, radius: 20, top: 74, height: 364}
    : {step: 170, gap: 112, margin: 90, radius: 27, top: 84, height: 430};
  canvas.classList.toggle("compact", small);
  const regions = [...canvas.querySelectorAll(".region")];
  const roots = regions.map(region => region.dataset.root);
  for (const root of slots.keys()) if (!roots.includes(root)) slots.delete(root);
  const points = new Map();
  let width = 0;
  for (const region of regions) {
    const {root} = region.dataset;
    if (!slots.has(root)) {
      const used = new Set(slots.values());
      let slot = 0;
      while (used.has(slot)) slot++;
      slots.set(root, slot);
    }
    const own = [...region.querySelectorAll(".point")].map(read).sort((a, b) => a.order - b.order);
    place(own);
    let columns = 1;
    for (const point of own) {
      const {column, row} = cells.get(point.task);
      columns = Math.max(columns, column + 1);
      Object.assign(point, {column, region, root, radius: size.radius,
        x: size.margin + column * size.step, y: size.top + row * size.gap});
      point.node.style.left = point.x + "px";
      point.node.style.top = point.y + "px";
      point.node.querySelector(".shape b").textContent = symbols[point.look];
      point.node.classList.add("placed");
      points.set(point.task, point);
    }
    const wide = Math.max(size.margin * 2 + (columns - 1) * size.step, small ? 320 : 460);
    region.style.width = wide + "px";
    region.style.height = size.height - 14 + "px";
    region.style.top = slots.get(root) * size.height + "px";
    region.classList.add("placed");
    region.querySelectorAll(".wires > *, .hex").forEach(old => old.remove());
    width = Math.max(width, wide);
  }
  canvas.style.width = width + "px";
  canvas.style.height = (Math.max(-1, ...slots.values()) + 1) * size.height + "px";
  canvas.style.zoom = zoom;
  return points;
}

// Short wires run between neighbouring columns. Longer ones pass above the
// tasks, or below them for inputs, turning in the gaps between columns.
function pathBetween(from, to, kind, height) {
  if (kind === "reuse") return `M${from.x} ${from.y} L${to.x + to.radius * .7} ${to.y - to.radius * .7}`;
  const start = from.x + from.radius;
  const end = to.x - to.radius;
  const bend = (end - start) / 2;
  if (to.column === from.column + 1) {
    return `M${start} ${from.y} C${start + bend} ${from.y} ${end - bend} ${to.y} ${end} ${to.y}`;
  }
  const track = {child: 44, handoff: 36, input: height - 8}[kind];
  const a = start + from.radius * .8;
  const b = end - to.radius * .8;
  return `M${start} ${from.y} Q${a} ${from.y} ${a} ${track} H${b} Q${b} ${to.y} ${end} ${to.y}`;
}

// The recorded tasks that cannot go on until a question is answered: those that
// take its value, or theirs, and those that handed their work to one of these.
function heldUp(points, asked) {
  const held = new Set();
  const queue = [asked];
  for (const id of queue) {
    const next = [...points.values()].filter(other =>
      (other.inputs.has(id) && !other.complete) || (other.handoff === id && other.look === "passed"));
    for (const {task} of next) {
      if (held.has(task)) continue;
      held.add(task);
      queue.push(task);
    }
  }
  return held;
}

function draw(live) {
  const canvas = document.querySelector(".canvas");
  if (!canvas) {
    previous.clear();
    cells.clear();
    slots.clear();
    return;
  }
  const points = arrange(canvas);
  const inspect = document.getElementById("inspect");
  const viewport = canvas.parentElement;
  const links = new Map();
  const pinned = new URL(location).searchParams.get("id") ??
    canvas.querySelector("[data-selected]")?.dataset.task;

  // The address names what is selected, so that the server goes on sending its
  // request even after that one has left the overview.
  function remember(id) {
    const edge = links.get(id);
    const url = new URL(location);
    url.searchParams.set("id", edge ? edge.to.task : id);
    url.hash = edge ? id : "";
    history.replaceState(null, "", url);
  }
  const anchor = id => points.has(id) ? points.get(id).node.querySelector("a") : links.get(id).element;
  function choose(id) {
    if (!points.has(id) && !links.has(id)) return;
    selected = id;
    remember(id);
    render();
  }
  function show(node) {
    const box = node.getBoundingClientRect();
    const view = viewport.getBoundingClientRect();
    viewport.scrollLeft += box.left + box.width / 2 - view.left - view.width / 2;
    viewport.scrollTop += box.top + box.height / 2 - view.top - view.height / 2;
  }
  // A link that acts as a button and selects something on the map.
  function pressable(node, id) {
    node.setAttribute("role", "button");
    node.onclick = event => {
      event.preventDefault();
      choose(id);
    };
    return node;
  }
  // The same in the inspector, which also goes there with the keyboard.
  function pointer(id, text) {
    const a = element("a", text);
    a.href = "#" + id;
    pressable(a, id).onclick = event => {
      event.preventDefault();
      choose(id);
      const target = anchor(id);
      target.focus({preventScroll: true});
      show(target);
    };
    return a;
  }
  function paragraph(...parts) {
    const p = element("p");
    p.append(...parts);
    return p;
  }
  function details(id) {
    const a = element("a", "Task page of " + id + " →", "details");
    a.href = "/task?id=" + encodeURIComponent(id);
    return paragraph(a);
  }
  // What is recorded about a line.
  function evidence({from, to, kind, fields, view}) {
    if (kind === "reuse") {
      const others = [...points.values()].filter(other => other.reused === view);
      return [paragraph(to.task + " records that it reused stored view " + view + " instead of doing the work."),
        paragraph("Tasks on this map that reused it: " + others.map(other => other.task).join(", ") + "."),
        details(to.task)];
    }
    const facts = [];
    if (kind === "child") {
      const time = element("time", to.submitted);
      time.dateTime = to.submitted;
      facts.push(paragraph(from.task + " submitted " + to.task + " at ", time, "."));
    } else if (kind === "handoff") {
      facts.push(paragraph(from.task + " records that it handed off to " + to.task + "."));
    } else {
      facts.push(paragraph(to.task + " takes " + fields.join(", ") + " from the value of " + from.task + "."));
      facts.push(paragraph(to.complete ? "Its input is complete." : "Its input is not complete yet."));
    }
    facts.push(paragraph(from.task + ": " + from.words), paragraph(to.task + ": " + to.words));
    return [...facts, details(from.task), details(to.task)];
  }

  function render() {
    inspect.replaceChildren();
    const chosen = points.get(selected);
    const held = chosen?.look === "asks" ? heldUp(points, selected) : new Set();
    for (const point of points.values()) {
      const current = point.task === selected;
      point.node.querySelector("a").setAttribute("aria-pressed", current);
      point.node.classList.toggle("chosen", current);
      point.node.classList.toggle("held", held.has(point.task));
      if (current) inspect.append(point.node.querySelector("template").content.cloneNode(true));
    }
    for (const [id, link] of links) {
      link.element.setAttribute("aria-pressed", id === selected);
      link.element.classList.toggle("chosen",
        id === selected || link.from.task === selected || link.to.task === selected);
      // Only what is waited for is marked: a submission holds nothing up.
      link.element.classList.toggle("held", link.kind !== "child" &&
        held.has(link.to.task) && (held.has(link.from.task) || link.from.task === selected));
    }
    const edge = links.get(selected);
    if (edge) {
      const ends = edge.kind === "reuse"
        ? [element("h3", "Stored view " + edge.view)]
        : [element("h3", "Connection"), paragraph(pointer(edge.from.task, edge.from.task),
          " " + edge.description + " ", pointer(edge.to.task, edge.to.task))];
      inspect.append(...ends, ...evidence(edge));
      localize();
      return;
    }
    if (chosen.look === "asks") {
      inspect.append(element("h4", "Holds up"));
      if (!held.size) inspect.append(paragraph("No other recorded task waits for this answer."));
      for (const id of held) inspect.append(pointer(id, id));
    }
    const related = [...links].filter(([, link]) => link.from.task === selected || link.to.task === selected);
    if (related.length) inspect.append(element("h4", "Connections"));
    for (const [id, link] of related) {
      const outgoing = link.from.task === selected;
      const other = outgoing ? link.to.task : link.from.task;
      const forth = {child: "Child", input: "Feeds", handoff: "Handed off to"};
      const back = {child: "Parent", input: "Input from", handoff: "Took over from", reuse: "Reused"};
      const name = link.kind === "reuse" ? "view " + link.view : other.split("/").pop();
      const a = pointer(id, (outgoing ? forth : back)[link.kind] + " · " + name);
      a.title = link.label;
      inspect.append(a);
    }
    localize();
  }

  function wire(id, from, to, kind, changed, more) {
    const wires = to.region.querySelector(".wires");
    const label = from.task + " " + relations[kind] + " " + to.task;
    const group = svg("a", {href: "#" + id, "aria-label": label});
    group.classList.add(kind);
    // A line into work that waits is dim.
    if (to.look === "dim" || to.look === "asks") group.classList.add("waiting");
    const path = svg("path", {d: pathBetween(from, to, kind, parseFloat(to.region.style.height))});
    const hit = path.cloneNode();
    hit.classList.add("hit");
    group.append(hit, path);
    if (kind !== "reuse") {
      group.append(svg("path", {class: "head", d: `M${to.x - to.radius - 9} ${to.y - 5}l10 5-10 5 3-5z`}));
    }
    const title = svg("title", {});
    title.textContent = label;
    group.append(title);
    links.set(id, {from, to, kind, element: group, label, description: relations[kind], ...more});
    pressable(group, id);
    wires.append(group);
    if (live && changed && !reduced.matches) {
      const light = svg("circle", {r: 6, class: "pulse"});
      light.style.offsetPath = 'path("' + path.getAttribute("d") + '")';
      light.onanimationend = () => light.remove();
      group.append(light);
    }
  }

  for (const point of points.values()) {
    // A change is news only in a request that was already shown: since then a
    // task may also have been submitted and given its values at once.
    const known = previous.has(point.root);
    const before = previous.get(point.task);
    const parent = points.get(point.parent);
    if (parent && parent.handoff === point.task) {
      const earlier = previous.get(parent.task);
      wire("handoff:" + point.task, parent, point, "handoff", known && !earlier?.handoff);
    } else if (parent) {
      wire("child:" + point.task, parent, point, "child", known && !before);
    }
    for (const [source, fields] of point.inputs) {
      const filled = before ? !before.complete : known;
      wire("input:" + source + ":" + point.task, points.get(source), point, "input",
        filled && point.complete, {fields, description: relations.input + " (" + fields.join(", ") + ")"});
    }
    if (point.reused) {
      const small = point.radius < 25;
      const at = {task: "view " + point.reused, x: point.x + (small ? 32 : 52), y: point.y - (small ? 24 : 32)};
      const id = "reuse:" + point.task;
      wire(id, at, point, "reuse", before ? !before.reused : known, {view: point.reused});
      const hex = element("a", "v" + point.reused, "hex");
      hex.href = "#" + id;
      hex.setAttribute("aria-label", "Stored view " + point.reused + ", reused by " + point.task);
      hex.style.left = at.x + "px";
      hex.style.top = at.y + "px";
      point.region.append(pressable(hex, id));
    }
    pressable(point.node.querySelector("a"), point.task);
  }
  previous = points;

  const hash = location.hash.slice(1);
  selected = links.has(hash) ? hash
    : points.has(pinned) ? pinned
    : (canvas.querySelector('[data-look="asks"].point') ?? canvas.querySelector(".point")).dataset.task;
  // Another fragment, such as the list of questions, is left alone.
  if (!location.hash || links.has(hash)) remember(selected);
  render();
  // What is selected may be far down the map. Later, the reader decides where to look.
  if (!opened) show(anchor(selected));
  opened = true;
}

function magnify(change) {
  const canvas = document.querySelector(".canvas");
  // However small the whole map needs to be, it fits.
  const least = Math.min(.2, zoom);
  if (change === "fit") {
    const view = canvas.parentElement;
    zoom = Math.min(1, view.clientWidth / parseFloat(canvas.style.width),
      view.clientHeight / parseFloat(canvas.style.height));
  } else {
    zoom = Math.min(2, Math.max(least, zoom * (change === "in" ? 1.25 : .8)));
  }
  canvas.style.zoom = zoom;
}

draw(false);
document.addEventListener("pagechange", () => draw(!document.body.classList.contains("old")));
document.addEventListener("stale", still);
reduced.addEventListener("change", still);
document.addEventListener("click", event => {
  const control = event.target.closest?.("[data-zoom]");
  if (!control) return;
  event.preventDefault();
  magnify(control.dataset.zoom);
});
// The map is laid out for the width of the window.
let width = innerWidth;
addEventListener("resize", () => {
  if (width === innerWidth) return;
  width = innerWidth;
  draw(false);
});
// A link that acts as a button also answers the space bar.
document.addEventListener("keydown", event => {
  const button = event.target.closest?.('[role="button"]');
  if (event.key !== " " || !button) return;
  event.preventDefault();
  button.dispatchEvent(new MouseEvent("click", {bubbles: true, cancelable: true}));
});

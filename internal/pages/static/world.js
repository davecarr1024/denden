// The server supplies the same signs as the overview. Only geometry, selection,
// zoom and the difference between two adjacent readings belong to the browser.
"use strict";

const svgNS = "http://www.w3.org/2000/svg";
const symbols = {asks: "?", lit: "▶", passed: "↗", succeeded: "✓", failed: "×", cancelled: "−", dim: "…", known: "≡"};
const relations = {
  child: "submitted", input: "supplies an input to", handoff: "handed off to", reuse: "was reused by",
  stored: "stored", given: "was given to",
};
const reduced = matchMedia("(prefers-reduced-motion: reduce)");

// An ID is written into a fragment encoded, so that it reads back as it was,
// whatever it holds. A fragment that cannot be decoded names nothing.
const fragment = id => "#" + encodeURI(id);
function unfragment(hash) {
  try {
    return decodeURIComponent(hash.slice(1));
  } catch {
    return "";
  }
}

// The map is a grid of cells that grows without end to the right and downwards.
// Where each shown task and piece of knowledge stands, and which request each cell
// belongs to, are kept while its request is shown: a reading that shows the same
// shapes moves nothing. Fit and reloading arrange the map anew.
const cells = new Map();
const owners = new Map();
let columns = 0; // How many columns new requests are placed within.
// The tasks at the last drawing, shown or not, to tell what has changed since then.
let previous = new Map();
let selected;
let expired = false; // Whether what was selected left the map.
let focused; // What on the map had the keyboard before the page was replaced.
let zoom = 1;
let opened = false; // Whether the map has been shown.
let closed = false; // Whether the reader closed the inspector.
let legend = false; // Whether the reader opened the legend.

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
  for (const light of document.querySelectorAll(".pulse, .trail")) light.remove();
  for (const marked of document.querySelectorAll(".received, .changed")) marked.classList.remove("received", "changed");
}

function read(node) {
  const {task, order, parent, handoff, complete, reused, submitted, look, item, version, age} = node.dataset;
  const inputs = new Map();
  for (const {dataset: {source, field}} of node.querySelectorAll("[data-source]")) {
    if (!inputs.has(source)) inputs.set(source, []);
    inputs.get(source).push(field);
  }
  const given = new Set([...node.querySelectorAll("[data-given]")].map(({dataset}) => dataset.given));
  const stored = new Set([...node.querySelectorAll("[data-stored]")].map(({dataset}) => dataset.stored));
  // What it was given or stored that the map does not draw. It has no line, but a
  // later reading may draw it, and then knows that it is not new.
  const undrawn = new Set([...node.querySelectorAll("[data-undrawn]")].map(({dataset}) => dataset.undrawn));
  const words = node.querySelector(".sign")?.textContent; // A hidden task has none.
  // Knowledge stands on the map like a task. Its name is not its identifier.
  const name = item ? item + " v" + version : task;
  return {task, name, item, order: Number(order), parent, handoff, complete, reused, submitted, look, inputs, given,
    stored, undrawn, words, age, node};
}

const at = (column, row) => column + " " + row;

// The columns that a task must stand to the right of.
const after = (point, placed) => Math.max(0,
  ...[point.parent, ...point.inputs.keys(), ...point.given].filter(task => placed.has(task))
    .map(task => placed.get(task).column + 1));

// A request by itself: each task stands to the right of its owner and of what it
// takes values from or was given, in the first free place there, taken in the order of
// submission. There are about as many rows as columns.
function shape(points) {
  const rows = Math.ceil(Math.sqrt(points.length * .9));
  const placed = new Map();
  const taken = new Set();
  let width = 1;
  let height = 1;
  for (const point of points) {
    let column = after(point, placed);
    let row = 0;
    while (taken.has(at(column, row))) {
      if (++row === rows) [row, column] = [0, column + 1];
    }
    taken.add(at(column, row));
    placed.set(point.task, {column, row});
    width = Math.max(width, column + 1);
    height = Math.max(height, row + 1);
  }
  return {points, placed, width, height};
}

function claim(root, column, row) {
  owners.set(at(column, row), {root, column, row});
}

// A new request takes the first free room for all of it, from a row on.
function settle(root, block, from) {
  const free = (left, top) => {
    for (let column = 0; column < block.width; column++) {
      for (let row = 0; row < block.height; row++) {
        if (owners.has(at(left + column, top + row))) return false;
      }
    }
    return true;
  };
  for (let top = from; ; top++) {
    for (let left = 0; left === 0 || left + block.width <= columns; left++) {
      if (!free(left, top)) continue;
      for (let column = 0; column < block.width; column++) {
        for (let row = 0; row < block.height; row++) claim(root, left + column, top + row);
      }
      for (const [task, cell] of block.placed) cells.set(task, {column: left + cell.column, row: top + cell.row, root});
      return top;
    }
  }
}

// A request that was already placed grows into free room, as near to the owner
// of the new task as there is any. Nothing that stands there moves.
function extend(root, point) {
  const least = after(point, cells);
  const near = cells.get(point.parent) ?? {column: 0, row: 0};
  const used = new Set([...cells.values()].map(cell => at(cell.column, cell.row)));
  const own = [...owners.values()].filter(cell => cell.root === root);
  const beside = own.flatMap(({column, row}) => [[column + 1, row], [column, row + 1], [column - 1, row],
    [column, row - 1], [column + 1, row + 1]]).map(([column, row]) => ({column, row}));
  const fits = ({column, row}) => column >= least && row >= 0 && !used.has(at(column, row)) &&
    (owners.get(at(column, row))?.root ?? root) === root;
  const distance = cell => Math.abs(cell.row - near.row) * 1.5 + Math.abs(cell.column - near.column - 1);
  let found = [...own, ...beside].filter(fits).sort((a, b) => distance(a) - distance(b))[0];
  for (let column = least; !found; column++) {
    for (let step = 0; !found && step <= near.row + 2; step++) {
      found = [{column, row: near.row + step}, {column, row: near.row - step}].find(fits);
    }
  }
  claim(root, found.column, found.row);
  cells.set(point.task, {column: found.column, row: found.row, root});
}

// The outline runs around the cells of a request, a little inside them, and
// wavers in a way that depends only on where it is, so that it stays as it is.
function outline(own, width, height) {
  const has = new Set(own.map(cell => at(cell.column, cell.row)));
  const edges = new Map();
  for (const {column: c, row: r} of own) {
    for (const [dx, dy, from, to] of [[0, -1, [c, r], [c + 1, r]], [1, 0, [c + 1, r], [c + 1, r + 1]],
      [0, 1, [c + 1, r + 1], [c, r + 1]], [-1, 0, [c, r + 1], [c, r]]]) {
      if (has.has(at(c + dx, r + dy))) continue;
      const key = at(...from);
      if (!edges.has(key)) edges.set(key, []);
      edges.get(key).push({from, to, inward: [-dx, -dy]});
    }
  }
  let path = "";
  while (edges.size) {
    const loop = [];
    let key = edges.keys().next().value;
    while (edges.has(key)) {
      const edge = edges.get(key).pop();
      if (!edges.get(key).length) edges.delete(key);
      loop.push(edge);
      key = at(...edge.to);
    }
    const points = loop.flatMap((edge, i) => {
      const before = loop.at(i - 1).inward;
      const corner = before[0] === edge.inward[0] && before[1] === edge.inward[1] ?
        edge.inward : [before[0] + edge.inward[0], before[1] + edge.inward[1]];
      const middle = [(edge.from[0] + edge.to[0]) / 2, (edge.from[1] + edge.to[1]) / 2];
      return [[edge.from, corner], [middle, edge.inward]].map(([[x, y], [nx, ny]]) => {
        const waver = Math.sin(x * 12.9898 + y * 78.233) * 4;
        return [x * width + nx * (7 + waver), y * height + ny * (7 + waver)];
      });
    });
    const half = (a, b) => (a[0] + b[0]) / 2 + " " + (a[1] + b[1]) / 2;
    path += "M" + half(points.at(-1), points[0]) +
      points.map((point, i) => "Q" + point.join(" ") + " " + half(point, points[(i + 1) % points.length])).join("") + "Z";
  }
  return path;
}

// The space of the map that the inspector does not cover.
function room(viewport) {
  const aside = document.querySelector(".map-layout aside");
  const covered = getComputedStyle(aside).position === "absolute" && !closed ? aside.offsetWidth + 16 : 0;
  // The edges of the map hold the floating controls. In a window too small for
  // them, the map is fitted to about one cell, so that there is always room.
  const least = 120;
  return {width: Math.max(least, viewport.clientWidth - covered - 24),
    height: Math.max(least, viewport.clientHeight - 96)};
}

// A request that has ended fades, all of it together, as it nears the end of its
// minute. Its outline and lines are drawn apart from it.
function fade(node) {
  const left = 1 - .7 * node.dataset.age / 60;
  node.style.setProperty("--fade", left);
  if (!node.classList.contains("region")) return;
  for (const drawn of node.parentElement.querySelectorAll("[data-of]")) {
    if (drawn.dataset.of !== node.dataset.root) continue;
    drawn.classList.add("fading");
    drawn.style.setProperty("--fade", left);
  }
}

// Places new requests. Those that have ended come after those that have not.
function place(fresh) {
  let last = 0;
  for (const {root, ended, block} of fresh) {
    const top = settle(root, block, ended ? last : 0);
    if (!ended) last = Math.max(last, top);
  }
}

// How many columns let the whole map be shown largest. Whole requests do not
// fill every width equally well, so each width around the ideal one is tried.
function widest(fresh, view, size) {
  const least = Math.max(...fresh.map(({block}) => block.width));
  const area = fresh.reduce((sum, {block}) => sum + block.width * block.height, 0);
  const ideal = Math.sqrt(area * view.width / view.height * size.height / size.width);
  let best = {scale: 0};
  for (columns = least; columns <= Math.max(least, ideal * 1.5); columns++) {
    place(fresh);
    const used = [...owners.values()];
    const scale = Math.min(view.width / size.width / Math.max(...used.map(cell => cell.column + 1)),
      view.height / size.height / Math.max(...used.map(cell => cell.row + 1)));
    if (scale > best.scale) best = {scale, columns};
    cells.clear();
    owners.clear();
  }
  return best.columns ?? least;
}

function arrange(canvas) {
  const small = innerWidth < 800;
  const size = small
    ? {width: 92, height: 106, radius: 19, center: 42}
    : {width: 124, height: 112, radius: 23, center: 46};
  canvas.classList.toggle("compact", small);
  const regions = [...canvas.querySelectorAll(".region")];
  const roots = new Set(regions.map(region => region.dataset.root));
  for (const [task, cell] of cells) if (!roots.has(cell.root)) cells.delete(task);
  for (const [key, cell] of owners) if (!roots.has(cell.root)) owners.delete(key);

  const all = regions.map(region => ({region, root: region.dataset.root, ended: !!region.dataset.ended,
    own: [...region.querySelectorAll(".point")].map(read).sort((a, b) => a.order - b.order)}));
  // A request is new if it holds no room yet. Its root may be hidden, so whether
  // the root stands on the map says nothing about that.
  const settled = new Set([...owners.values()].map(cell => cell.root));
  const fresh = all.filter(({root}) => !settled.has(root));
  for (const made of fresh) made.block = shape(made.own);
  if (!owners.size && fresh.length) columns = widest(fresh, room(canvas.parentElement), size);
  place(fresh);
  for (const {root, own} of all) {
    // A version of knowledge that is no longer drawn leaves its place to one
    // that now is, so that the request does not grow for it.
    const drawn = new Set(own.map(point => point.task));
    const left = [];
    for (const [task, cell] of cells) {
      if (cell.root !== root || drawn.has(task)) continue;
      left.push(cell);
      cells.delete(task);
    }
    const added = own.filter(point => !cells.has(point.task));
    for (const point of added) if (point.item && left.length) cells.set(point.task, left.shift());
    for (const point of added) if (!cells.has(point.task)) extend(root, point);
  }

  const points = new Map();
  const outlines = canvas.querySelector(".outlines");
  outlines.replaceChildren();
  canvas.querySelectorAll(".wires > *, .hex").forEach(old => old.remove());
  for (const {region, root, ended, own} of all) {
    for (const point of own) {
      const {column, row} = cells.get(point.task);
      Object.assign(point, {column, row, region, root, size, radius: size.radius,
        x: column * size.width + size.width / 2, y: row * size.height + size.center});
      point.node.style.left = point.x + "px";
      point.node.style.top = point.y + "px";
      point.node.querySelector(".shape b").textContent = point.node.dataset.blocked ? "‖" : symbols[point.look];
      if (point.age !== undefined) fade(point.node);
      point.node.classList.add("placed");
      points.set(point.task, point);
    }
    const held = [...owners.values()].filter(cell => cell.root === root);
    const path = svg("path", {d: outline(held, size.width, size.height)});
    if (ended) path.classList.add("ended");
    path.dataset.of = root;
    outlines.append(path);
    // The name stands at the top left of the request. One that says what is left
    // out goes down to the first row with room for that, if there is one, so that
    // it does not run into what is beside the request.
    const span = ({column, row}) => {
      let wide = 1;
      while (owners.get(at(column + wide, row))?.root === root) wide++;
      return wide;
    };
    const down = [...held].sort((a, b) => a.row - b.row || a.column - b.column);
    const name = region.querySelector("h2");
    const first = (name.querySelector(".left-out, .more") && down.find(cell => span(cell) >= 3)) || down[0];
    const wide = span(first);
    name.style.left = first.column * size.width + 12 + "px";
    name.style.top = first.row * size.height + 4 + "px";
    name.style.maxWidth = wide * size.width - 24 + "px";
    // One ended task says its name already.
    region.classList.toggle("alone", ended && own.length === 1);
    region.classList.add("placed");
  }
  const used = [...owners.values()];
  canvas.style.width = Math.max(0, ...used.map(cell => cell.column + 1)) * size.width + "px";
  canvas.style.height = Math.max(0, ...used.map(cell => cell.row + 1)) * size.height + "px";
  canvas.style.zoom = zoom;
  canvas.classList.toggle("far", zoom < .75);
  return points;
}

// Lines run in the gaps between cells: from a shape to the gap on its right,
// along it, and, over more than one column, along the top or the bottom of the
// row of their end. No line crosses a shape or the words below one.
function pathBetween(from, to, kind) {
  if (kind === "reuse") return `M${from.x} ${from.y} L${to.x + to.radius * .7} ${to.y - to.radius * .7}`;
  const {width, height} = to.size;
  const corners = [[from.x + from.radius, from.y]];
  const out = (from.column + 1) * width;
  const into = to.column * width;
  if (to.column === from.column + 1) {
    corners.push([out, from.y], [out, to.y]);
  } else {
    const channel = to.row * height + {child: 19, stored: 19, handoff: 21, input: height - 4, given: height - 1}[kind];
    corners.push([out, from.y], [out, channel], [into, channel], [into, to.y]);
  }
  corners.push([to.x - to.radius, to.y]);
  // Each corner is rounded as far as its two sides allow.
  let path = "M" + corners[0].join(" ");
  for (let i = 1; i < corners.length - 1; i++) {
    const [before, corner, next] = [corners[i - 1], corners[i], corners[i + 1]];
    const near = other => {
      const length = Math.hypot(other[0] - corner[0], other[1] - corner[1]);
      const part = length && Math.min(14, length / 2) / length;
      return corner.map((v, axis) => v + (other[axis] - v) * part).join(" ");
    };
    path += ` L${near(before)} Q${corner.join(" ")} ${near(next)}`;
  }
  return path + " L" + corners.at(-1).join(" ");
}

// A point of light runs along a line, with a short trail that fades behind it,
// and what it reaches glows.
function pulse(group, path, to) {
  const route = 'path("' + path.getAttribute("d") + '")';
  const size = 6 / Math.sqrt(Math.min(1, zoom));
  for (let i = 5; i >= 0; i--) {
    const light = svg("circle", {r: size * (1 - i * .12), class: i ? "trail" : "pulse"});
    light.style.offsetPath = route;
    light.style.animationDelay = i * 45 + "ms";
    if (i) light.style.fillOpacity = .6 - i * .1;
    light.onanimationend = () => {
      light.remove();
      if (!i) to.node.classList.add("received");
    };
    group.append(light);
  }
  to.node.addEventListener("animationend", event => {
    if (event.animationName === "received") to.node.classList.remove("received");
  });
}

// The recorded tasks that cannot go on until a question is answered: those that
// take its value, or theirs, and those that handed their work to one of these.
// A task that has ended waits for nothing.
function heldUp(points, asked) {
  const ended = ["succeeded", "failed", "cancelled"];
  const held = new Set();
  const queue = [asked];
  for (const id of queue) {
    const next = [...points.values()].filter(other =>
      (other.inputs.has(id) && !other.complete && !ended.includes(other.look)) ||
      (other.handoff === id && other.look === "passed"));
    for (const {task} of next) {
      if (held.has(task)) continue;
      held.add(task);
      queue.push(task);
    }
  }
  return held;
}

// The keyboard stays on a link that is still there, which the live script sees
// to. Otherwise it goes to the map, or to the words that stand in its place.
function refocus(place) {
  const href = focused?.getAttribute("href");
  const there = href && [...document.querySelectorAll("main a")].some(a => a.getAttribute("href") === href);
  if (focused && !there) place?.focus({preventScroll: true});
  focused = null;
}

function draw(live) {
  const world = document.querySelector(".world");
  if (!world) return;
  world.classList.add("read");
  const facts = new Map([...world.querySelectorAll(".point:not(.known), .unseen")]
    .map(read).map(fact => [fact.task, fact]));
  const canvas = world.querySelector(".canvas");
  if (!canvas) {
    expired ||= selected !== undefined;
    selected = undefined;
    previous = facts;
    cells.clear();
    owners.clear();
    refocus(world.querySelector(".nothing"));
    return;
  }
  const layout = canvas.closest(".map-layout");
  layout.classList.toggle("closed", closed);
  const key = layout.querySelector(".key");
  key.open = legend;
  key.ontoggle = () => { legend = key.open; };
  const points = arrange(canvas);
  const inspect = document.getElementById("inspect");
  const viewport = canvas.parentElement;
  const links = new Map();
  const pinned = new URL(location).searchParams.get("id") ??
    canvas.querySelector("[data-selected]")?.dataset.task;

  // The address names what is selected, and a task that it belongs to, so that the server goes on sending its
  // request even after that one has left the overview.
  function remember(id) {
    const edge = links.get(id);
    const url = new URL(location);
    const near = [edge?.to, edge?.from, points.get(id)].find(point => point && !point.item) ??
      [...points.values()].find(point => point.given.has(id) || point.stored.has(id));
    url.searchParams.set("id", near.task);
    url.hash = near.task === id ? "" : fragment(id);
    history.replaceState(null, "", url);
  }
  const anchor = id => points.has(id) ? points.get(id).node.querySelector("a") : links.get(id).element;
  function choose(id) {
    if (!points.has(id) && !links.has(id)) return;
    selected = id;
    expired = false;
    closed = false;
    layout.classList.remove("closed");
    remember(id);
    render();
  }
  function show(node) {
    const box = node.getBoundingClientRect();
    const view = viewport.getBoundingClientRect();
    viewport.scrollLeft += box.left + box.width / 2 - view.left - room(viewport).width / 2;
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
    a.href = fragment(id);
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
  function details({task: id, item, node}) {
    if (item) return node.querySelector("template").content.querySelector(".details").cloneNode(true);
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
        details(to)];
    }
    const facts = [];
    if (kind === "child") {
      const time = element("time", to.submitted);
      time.dateTime = to.submitted;
      facts.push(paragraph(from.task + " submitted " + to.task + " at ", time, "."));
    } else if (kind === "handoff") {
      facts.push(paragraph(from.task + " records that it handed off to " + to.task + "."));
    } else if (kind === "stored") {
      facts.push(paragraph(from.task + " returned " + to.name + ", which it stored or found stored already."));
    } else if (kind === "given") {
      facts.push(paragraph("The input of " + to.task + " names " + from.name + ". Whether it read it is not recorded."));
    } else {
      facts.push(paragraph(to.task + " takes " + fields.join(", ") + " from the value of " + from.task + "."));
      facts.push(paragraph(to.complete ? "Its input is complete." : "Its input is not complete yet."));
    }
    for (const end of [from, to]) if (!end.item) facts.push(paragraph(end.task + ": " + end.words));
    return [...facts, details(from), details(to)];
  }

  function render() {
    inspect.replaceChildren();
    const chosen = points.get(selected);
    // What a question holds up mostly waits, and so is not on the map.
    const held = chosen?.look === "asks" ? heldUp(facts, selected) : new Set();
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
    if (selected === undefined) {
      inspect.textContent = "Open a task for its attempts and history, or knowledge for its contents.";
      return;
    }
    const edge = links.get(selected);
    if (edge) {
      // A reused view has a page of its own.
      const stored = () => {
        const heading = element("h3");
        const a = element("a", "Stored view " + edge.view);
        a.href = "/view?id=" + encodeURIComponent(edge.view);
        heading.append(a);
        return heading;
      };
      const ends = edge.kind === "reuse"
        ? [stored()]
        : [element("h3", "Connection"), paragraph(pointer(edge.from.task, edge.from.name),
          " " + edge.description + " ", pointer(edge.to.task, edge.to.name))];
      inspect.append(...ends, ...evidence(edge));
      localize();
      return;
    }
    if (chosen.look === "asks") {
      inspect.append(element("h4", "Holds up"));
      if (!held.size) inspect.append(paragraph("No other recorded task waits for this answer."));
      for (const id of held) {
        if (points.has(id)) {
          inspect.append(pointer(id, id));
          continue;
        }
        const a = element("a", id, "details");
        a.href = "/task?id=" + encodeURIComponent(id);
        inspect.append(paragraph(a));
      }
    }
    const related = [...links].filter(([, link]) => link.from.task === selected || link.to.task === selected);
    if (related.length) inspect.append(element("h4", "Connections"));
    for (const [id, link] of related) {
      const outgoing = link.from.task === selected;
      const other = outgoing ? link.to : link.from;
      const forth = {child: "Child", input: "Supplies an input to", handoff: "Handed off to", stored: "Stored", given: "Given to"};
      const back = {child: "Parent", input: "Input from", handoff: "Took over from", reuse: "Reused",
        stored: "Stored by", given: "Was given"};
      const name = link.kind === "reuse" ? "view " + link.view : other.item ? other.name : other.task.split("/").pop();
      const a = pointer(id, (outgoing ? forth : back)[link.kind] + " · " + name);
      a.title = link.label;
      inspect.append(a);
    }
    const same = [...points.values()].filter(other => other.item && other.item === chosen.item && other !== chosen);
    if (same.length) inspect.append(element("h4", "Also on this map"));
    for (const other of same) inspect.append(pointer(other.task, other.words + " in " + other.root));
    localize();
  }

  const wires = canvas.querySelector(".wires");
  function wire(id, from, to, kind, changed, more) {
    const label = from.name + " " + relations[kind] + " " + to.name;
    const group = svg("a", {href: fragment(id), "aria-label": label});
    group.classList.add(kind);
    group.dataset.of = to.root;
    // A line into work that waits is dim.
    if (to.look === "dim" || to.look === "asks") group.classList.add("waiting");
    // A task that takes a value from a sibling is joined to its family by that
    // line, so the line from its owner steps back.
    if (kind === "child" && to.inputs.size) group.classList.add("implied");
    const path = svg("path", {d: pathBetween(from, to, kind)});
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
    if (live && changed) {
      if (reduced.matches) {
        group.classList.add("changed");
        to.node.classList.add("changed");
      } else {
        pulse(group, path, to);
      }
    }
  }

  for (const point of points.values()) {
    // A change is news only in a request that was already shown: since then a
    // task may also have been submitted and given its values at once.
    const known = previous.has(point.root);
    const before = previous.get(point.task);
    const parent = point.item ? undefined : points.get(point.parent);
    if (parent && parent.handoff === point.task) {
      const earlier = previous.get(parent.task);
      wire("handoff:" + point.task, parent, point, "handoff", known && !earlier?.handoff);
    } else if (parent) {
      wire("child:" + point.task, parent, point, "child", known && !before);
    }
    for (const [source, fields] of point.inputs) {
      const filled = before ? !before.complete : known;
      if (!points.has(source)) continue;
      wire("input:" + source + ":" + point.task, points.get(source), point, "input",
        filled && point.complete, {fields, description: relations.input + " (" + fields.join(", ") + ")"});
    }
    const unrecorded = (kind, item) => known && !before?.[kind].has(item) && !before?.undrawn.has(item);
    for (const item of point.stored) {
      wire("stored:" + point.task + ":" + item, point, points.get(item), "stored", unrecorded("stored", item));
    }
    for (const item of point.given) {
      wire("given:" + item + ":" + point.task, points.get(item), point, "given", unrecorded("given", item));
    }
    if (point.reused) {
      const small = point.radius < 25;
      const from = {name: "view " + point.reused, x: point.x + (small ? 28 : 40), y: point.y - (small ? 19 : 22)};
      const id = "reuse:" + point.task;
      wire(id, from, point, "reuse", before ? !before.reused : known, {view: point.reused});
      const hex = element("a", "v" + point.reused, "hex");
      hex.href = fragment(id);
      hex.setAttribute("aria-label", "Stored view " + point.reused + ", reused by " + point.task);
      hex.style.left = from.x + "px";
      hex.style.top = from.y + "px";
      point.region.append(pressable(hex, id));
    }
    pressable(point.node.querySelector("a"), point.task);
  }
  previous = facts;
  canvas.querySelectorAll(".region[data-age]").forEach(fade);

  const hash = unfragment(location.hash);
  const named = links.has(hash) || !!points.get(hash)?.item;
  // Nothing takes the place of a selection that left the map, or of a task that
  // the address names and the map does not show.
  expired ||= selected !== undefined && !points.has(selected) && !links.has(selected);
  selected = expired ? undefined
    : named ? hash
    : points.has(pinned) ? pinned
    : pinned ? undefined
    : (canvas.querySelector('[data-look="asks"].point') ?? canvas.querySelector(".point")).dataset.task;
  // Another fragment, such as the list of questions, is left alone.
  if (selected !== undefined && (!location.hash || named)) remember(selected);
  render();
  refocus(viewport);
  // What is selected may be far down the map. Later, the reader decides where to look.
  if (!opened && selected !== undefined) show(anchor(selected));
  opened = true;
}

function magnify(change) {
  const canvas = document.querySelector(".canvas");
  // However small the whole map needs to be, it fits.
  const least = Math.min(.2, zoom);
  if (change === "fit") {
    // Arranged anew, for the screen as it is now.
    cells.clear();
    owners.clear();
    draw(false);
    const view = room(canvas.parentElement);
    zoom = Math.min(1.25, view.width / parseFloat(canvas.style.width), view.height / parseFloat(canvas.style.height));
    canvas.parentElement.scrollTo(0, 0);
  } else {
    zoom = Math.min(2, Math.max(least, zoom * (change === "in" ? 1.25 : .8)));
  }
  canvas.style.zoom = zoom;
  canvas.classList.toggle("far", zoom < .75);
}

draw(false);
document.addEventListener("pagereplace", () => {
  focused = document.activeElement?.closest(".map-layout, .nothing") ? document.activeElement : null;
});
document.addEventListener("pagechange", () => draw(!document.body.classList.contains("old")));
document.addEventListener("stale", still);
// A reading in which only ages changed leaves the map as it is laid out.
document.addEventListener("aged", () => document.querySelectorAll("[data-age]").forEach(fade));
reduced.addEventListener("change", still);
document.addEventListener("click", event => {
  const control = event.target.closest?.("[data-zoom], [data-panel]");
  if (!control) return;
  event.preventDefault();
  if (control.dataset.zoom) return magnify(control.dataset.zoom);
  closed = control.dataset.panel === "close";
  control.closest(".map-layout").classList.toggle("closed", closed);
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

// The server supplies the same signs as the overview. Only geometry, selection,
// how closely somebody looks and the difference between two adjacent readings
// belong to the browser.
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
// The end of a row is named by the number that the row is printed with, so that
// its address opens no other row once the order has changed.
const rowID = link => "row-" + link.dataset.number;
const ofPlan = id => id === "plan:0" || /^row-\d+$/.test(id);
// Whether the page is still loading, and what of the plan its address named then.
// That is opened once a reading has words for it.
let loading = true;
addEventListener("DOMContentLoaded", () => loading = false, {once: true});
let awaited = unfragment(location.hash);
function unfragment(hash) {
  try {
    return decodeURIComponent(hash.slice(1));
  } catch {
    return "";
  }
}

// The sizes in which the map can be drawn, in pixels: a shape, and the room that
// it takes with its words. The largest that has room for everything is taken. In
// the last, only what runs or waits for a person is named, and if that has no
// room either, the map is arranged in a larger room and drawn smaller.
const sizes = [
  {shape: 60, width: 132, height: 100},
  {shape: 46, width: 112, height: 86},
  {shape: 34, width: 86, height: 68},
  {shape: 24, width: 76, height: 40},
];
const last = sizes.length - 1;
const gap = 4; // Between two shapes, and between two requests.
const band = 18; // The room for the name of a request, above its tasks.
const rounding = 24; // The radius of the corners of an outline with straight sides.

let arranged; // How the map was last arranged.
let stood = new Map(); // Where each shape was last put, to move it from there.
let scene; // What is drawn, to place it anew in another room.
// The tasks at the last drawing, shown or not, to tell what has changed since then.
let previous = new Map();
let selected;
// What the inspector does with a request: the task at which a second tap to stop
// it is asked for, what was last said of a send and at which task, whether a send
// is on its way, and how the inspector is written anew.
let confirming;
let said;
let acting = false;
let rewrite = () => {};
let expired = false; // Whether what was selected left the map.
let focused; // What on the map had the keyboard before the page was replaced.
let opened = false; // Whether the map has been shown.
let waited = false; // Whether a question waited above the map before the page was replaced.
let legend = false; // Whether the reader opened the legend.
let legendAt = 0; // How far the legend was scrolled before the page was replaced.

// How closely the map is looked at: one scale and one position for all of it.
// While somebody looks closer, it also says which request is looked at, whether
// that had ended then, and how wide the window was. A request that fills the map
// already is looked at closer without being made larger. The whole map has the
// scale at which all of it is in the window, which is less than 1 if it was
// arranged in a larger room than there is.
const whole = {scale: 1, x: 0, y: 0};
let view = whole;
let unplaced = false; // Whether there was no room to place what is drawn.
const closer = () => view !== whole;
// Farther than whole is a distance of its own: how large the whole map is drawn,
// of its size there. The view stays that of the whole map, and so does all that
// is laid out by its scale.
let away = 1;
const farthest = .42;
const sunk = 24; // How much lower the farthest map stands, below the project's name.
const farther = () => away < 1;
const distant = () => transformed({scale: whole.scale * away, x: arranged.width / 2 * (1 - away),
  y: arranged.height / 2 * (1 - away) + sunk * (1 - away) / (1 - farthest)});
const screenSize = () => innerWidth + " " + innerHeight;
const magnified = () => view.scale > whole.scale;
const transformed = ({scale, x, y}) => `translate(${x}px, ${y}px) scale(${scale})`;
let asked = false; // Whether the reader selected what the inspector shows.
let scrolled = 0; // How far the map was scrolled before the page was replaced.
let idle; // The wait for the way back to the whole map.
const patient = 120000; // How long the map is left closer without a touch, a key, a pointer or a wheel.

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
// What is on its way to a new place is put there.
function still() {
  for (const light of document.querySelectorAll(".pulse, .trail")) light.remove();
  for (const marked of document.querySelectorAll(".received, .changed")) marked.classList.remove("received", "changed");
  for (const moving of document.getAnimations()) if (moving.id === "move") moving.finish();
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
  // What the map calls a task. A line shows that, and says it to a screen
  // reader with the identifier only where two have the name.
  const strong = node.querySelector("strong");
  const title = strong?.dataset.name ?? strong?.textContent; // What is shown may be cut.
  const twin = node.querySelector(".sr")?.textContent;
  const plain = item ? name : title;
  const said = !item && twin ? title + " (" + twin + ")" : plain;
  return {task, name, title, plain, said, item, order: Number(order), parent, handoff, complete, reused, submitted, look, inputs, given,
    stored, undrawn, words, age, node, marked: !!node.querySelector(".tried, .mark"),
    counted: !!node.querySelector(".mark")}; // It has things outside Denden.
}

const hexWidth = size => Math.max(18, Math.round(size.shape * .6));

const readings = new Map(); // What was read of words, by what they are.

// Lays out a copy of words beside the map, unseen, and reads it. Each is laid
// out once, however many places are tried with it.
function measure(key, copy, read) {
  let made = readings.get(key);
  if (made === undefined) {
    const probe = copy();
    probe.classList.add("probe");
    scene.viewport.parentElement.append(probe);
    readings.set(key, made = read(probe));
    probe.remove();
  }
  return made;
}

// How high the name of a task and the word for its state are below its shape,
// at one size. They are measured as they are when the task is selected, which
// leaves them the least width.
function wordsHeight(point, level) {
  const asks = point.look === "asks";
  return measure(JSON.stringify([level, asks, !!point.item, point.title, point.words]), () => {
    const probe = element("div");
    probe.dataset.size = level;
    probe.style.setProperty("--width", sizes[level].width + "px");
    const shown = element("div", undefined, "point placed chosen" + (asks ? " asks" : point.item ? " known" : ""));
    const link = element("a", undefined, "select");
    link.append(element("strong", point.title), element("span", point.words, "sign"));
    shown.append(link);
    probe.append(shown);
    return probe;
  }, probe => probe.firstChild.offsetHeight);
}

const pen = document.createElement("canvas").getContext("2d");

// What wrap() needs to know of the name of a request, as it is laid out.
function lettering(name) {
  const link = name.querySelector("a");
  const style = getComputedStyle(link);
  const font = `${style.fontStyle} ${style.fontWeight} ${style.fontSize} ${style.fontFamily}`;
  const size = parseFloat(style.fontSize);
  const column = getComputedStyle(name).flexDirection === "column";
  const others = [...name.querySelectorAll(".held, .stands, .counts, .left-out, .more")]
    .filter(other => other.offsetWidth > 1)
    .map(other => ({width: other.offsetWidth, height: other.offsetHeight}));
  // Beside a short name stand the counts, on its line.
  const beside = column ? 0 : others.reduce((sum, other) => sum + other.width + .4 * size, 0);
  const height = Math.max(1.2 * size, ...column ? [] : others.map(other => other.height));
  const width = text => {
    pen.font = font;
    return pen.measureText(text).width + beside + 2;
  };
  return {width, height, below: column ? others : []};
}

// The words of the name of a request, and what wrap() needs to know of them.
// With far, it is laid out as on a map that is drawn smaller, at its own size.
function heading({region, long}, far = false) {
  const name = region.querySelector("h2");
  const full = fullName(name.querySelector("a")).trim();
  const others = [...name.querySelectorAll(".held, .stands, .counts, .left-out, .more")].map(other => other.textContent);
  return measure(JSON.stringify([long, far, full, others]), () => {
    const probe = element("div", undefined, long ? "region long" : "region");
    const copy = name.cloneNode(true);
    copy.removeAttribute("style");
    copy.classList.remove("unnamed", "nameless");
    copy.querySelector("a").firstChild.textContent = full;
    probe.append(copy);
    if (!far) return probe;
    const map = element("div", undefined, "canvas far");
    map.style.setProperty("--scale", 1);
    map.append(probe);
    return map;
  }, probe => ({long, words: full.split(/\s+/), block: lettering(probe.querySelector("h2"))}));
}

// The same on a map that is drawn so much smaller, where a name keeps its size
// on the screen and so takes more of the map.
function farHeading(region, fit) {
  const {long, words, block: {width, height, below}} = heading(region, true);
  return {long, words, fit, block: {width: text => width(text) / fit, height: height / fit,
    below: below.map(other => ({width: other.width / fit, height: other.height / fit}))}};
}

// The height that so many lines of a name take, with what stands below them and
// the room for a mark under them.
const headingHeight = (lines, {below, height}) =>
  3 + lines.length * height + below.reduce((sum, other) => sum + other.height, 0) + 8;

// Whether the whole name of a request has a place within its round outline,
// above its shapes and their marks. A request that is looked at closely has its
// name there, and may have no room to raise it, with another request above.
// On a smaller map, the shapes may stand as low as the outline allows.
function headingFits(spots, {long, words, block, fit = 1}, made,
  low = fit < 1 ? lowering(spots, fit, {...made, tall: Infinity}) : long ? lowering(spots, 1, made) : 0) {
  const {rx, ry} = made;
  // The count beside a shape without a name reaches as high as a mark does. On
  // a smaller map, a mark and a question are drawn larger than their room.
  const reach = spot => {
    const mark = Math.max(spot.mark, spot.beside ? 5 : 0);
    return Math.max(mark && mark + 8 * (1 / fit - 1), spot.ring ? 22 / fit - spot.ring - spot.shape / 2 : 0);
  };
  const highest = Math.min(...spots.map(spot => spot.y + low - spot.height / 2 - reach(spot)));
  // A little less than the outline, which wavers inwards.
  const clear = (wide, y, high) => wide <= 2 * rx - 8 && y + high <= highest &&
    Math.hypot(wide / 2, Math.max(Math.abs(y), Math.abs(y + high))) <= .95 * rx;
  for (let y = 3 - ry; y < highest; y += 3) if (wrap(words, y, block, clear)) return true;
  return false;
}

// The room that a shape takes. One that showed reuse has its mark beside it.
function footprint(point, level) {
  const size = sizes[level];
  const asks = point.look === "asks";
  const named = level < last || point.look === "lit" || asks;
  // A question is larger than any other shape, and has room for its ring.
  const shape = asks ? Math.round(size.shape * 1.35) : size.shape;
  const ring = asks ? 6 : 0;
  let width = named ? Math.max(size.width, shape + 2 * ring) : shape + 4;
  if (point.reused) width = Math.max(width, size.shape * 1.5 + hexWidth(size));
  // Words that are higher than the room below a shape of this size take more.
  const height = (named ? shape + Math.max(size.height - size.shape, wordsHeight(point, level)) : shape + 4) + 2 * ring;
  // How far a mark reaches above the shape.
  const mark = point.reused ? 8 : named && point.marked ? 5 : 0;
  // A shape without a name still shows how many things it has, beside it.
  const beside = !named && point.counted;
  return {named, shape, ring, width, height, mark, beside, item: !!point.item};
}

// The tasks of a request, around its middle. Each takes the free place that is
// near its owner and reaches the least from the middle, so that a family stays
// together and the request stays small. One that had a place keeps it while it is free. No shape
// stands further to a side than half the width of the map.
function cluster(own, level, half, old, long, notes, head, fixed) {
  // A long name of a request takes at least two lines, its counts a third, and
  // each note of what is not drawn one more. A small cluster is made wide enough
  // to read them.
  const above = long ? 46 + 14 * notes : band;
  const least = long ? Math.min(84, half) : 0;
  const spots = new Map();
  // It is asked at very many places, and so makes no list of the spots each time.
  const free = (x, y, box) => {
    for (const other of spots.values()) {
      // The mark of the lower one must not reach the words of the higher one.
      if (Math.abs(x - other.x) < (box.width + other.width) / 2 + gap &&
        Math.abs(y - other.y) < (box.height + other.height) / 2 + Math.max(gap, (y < other.y ? other : box).mark)) return false;
    }
    return true;
  };
  // A version of knowledge that is no longer drawn leaves its place to one that
  // now is.
  const here = new Set(own.map(point => point.task));
  const left = [...old].filter(([task, spot]) => spot.item && !here.has(task)).map(([, spot]) => spot);
  const rest = [];
  for (const point of own) {
    const box = footprint(point, level);
    const before = old.get(point.task) ?? (point.item ? left.shift() : undefined);
    // The middle of the shape stays, also where its words take other room.
    const lift = spot => spot.height / 2 - spot.ring - spot.shape / 2;
    // What has not changed keeps exactly its place, without a rounding error.
    const at = before && {x: before.x, y: before.y + (lift(box) - lift(before))};
    if (at && (fixed || (free(at.x, at.y, box) && Math.abs(at.x) + box.width / 2 <= half))) {
      spots.set(point.task, {...box, ...at});
    } else {
      rest.push([point, box]);
    }
  }
  for (const [point, box] of rest) {
    const owner = spots.get(point.parent) ?? {x: 0, y: 0};
    const side = Math.max(0, half - box.width / 2);
    let best;
    // Nothing on a ring can cost less than its radius. Only a place that the
    // side of the map holds back can, and going without it does no harm.
    for (let radius = 0; !best || radius < best.cost; radius += 8) {
      const steps = Math.max(1, Math.round(radius * Math.PI / 5));
      for (let step = 0; step < steps; step++) {
        const angle = radius + 2 * Math.PI * step / steps;
        const x = Math.max(-side, Math.min(side, radius * Math.cos(angle)));
        const y = radius * Math.sin(angle);
        const reach = Math.hypot(Math.abs(x) + box.width / 2, Math.abs(y) + box.height / 2);
        const cost = reach + Math.hypot(x - owner.x, y - owner.y);
        if ((!best || cost < best.cost) && free(x, y, box)) best = {x, y, cost};
      }
    }
    spots.set(point.task, {...box, x: best.x, y: best.y});
  }
  const all = [...spots.values()];
  // The outline holds every corner, also where it wavers inwards, and has room
  // for the name above the highest task.
  let radius = Math.max(least, ...all.map(spot => Math.max(
    Math.hypot(Math.abs(spot.x) + spot.width / 2, Math.abs(spot.y) + spot.height / 2) / .96,
    spot.height / 2 - spot.y + above)));
  // The name takes the lines that it has in the widest outline there can be,
  // inside its round corners. A word wider than that has room at no size.
  const lines = wrap(head.words, 0, head.block, width => width <= 2 * (half + gap) - 48);
  const tall = lines ? headingHeight(lines, head.block) : 0;
  // A round outline grows until the whole name is clear of what it holds.
  while (lines && radius <= half && !headingFits(all, head, {round: true, rx: radius, ry: radius, tall})) radius += 4;
  if (radius <= half) return {spots, round: true, rx: radius, ry: radius, tall};
  // One too wide for the map to be round takes its whole width.
  return {spots, round: false, rx: half + gap, tall,
    ry: Math.max(...all.map(spot => Math.abs(spot.y) + spot.height / 2)) + Math.max(above, tall)};
}

// Where the requests stand, none over another, each as near as it can to where
// it is wanted. Those that are standing already stay there. It returns nothing
// if there is no room for all. It tries places that are a step apart.
function pack(clusters, width, height, wanted, hold, standing = [], step = 8) {
  const centres = new Map(standing.map(([made, at]) => [made.root, at]));
  const done = standing.map(([made, {x, y}]) => ({made, x, y}));
  // Without a limit, there is room for all of them one below another.
  const limited = Number.isFinite(height);
  const under = Math.max(0, ...standing.map(([made, at]) => at.y + made.ry + gap));
  const bottom = limited ? height : clusters.reduce((sum, made) => sum + 2 * made.ry + gap + 8, under);
  const down = limited ? height : width; // What a distance downwards is measured against.
  const meets = (a, x, y, {made: b, x: atX, y: atY}) => {
    const [dx, dy, across] = [x - atX, y - atY, a.rx + b.rx + gap - .001];
    if (a.round && b.round) return dx * dx + dy * dy < across * across;
    return Math.abs(dx) < across && Math.abs(dy) < a.ry + b.ry + gap - .001;
  };
  // What was last in the way is mostly in the way at the next place too, and so
  // is asked first.
  let blocker;
  const apart = (a, x, y) => {
    if (blocker && meets(a, x, y, blocker)) return false;
    blocker = done.find(other => meets(a, x, y, other));
    return !blocker;
  };
  // A request spread to an edge may stand past it by what rounding leaves.
  const within = (at, reach, length) => at >= reach - .001 && at <= length - reach + .001;
  const fits = (made, x, y) => within(x, made.rx, width) && within(y, made.ry, bottom) && apart(made, x, y);
  const between = (low, high, aim) => {
    if (low > high) return [];
    const all = [Math.max(low, Math.min(high, aim)), high];
    for (let at = low; at < high; at += step) all.push(at);
    return all;
  };
  // A request that only has an aim, at its branch, has no place to hold.
  const held = made => hold && wanted.has(made.root) && !wanted.get(made.root).aim ? 1 : 0;
  for (const made of [...clusters].sort((a, b) => held(b) - held(a) || b.ry - a.ry)) {
    const want = wanted.get(made.root);
    let best = held(made) && fits(made, want.x, want.y) ? want : undefined;
    if (!best) {
      const aim = want ?? {x: width / 2, y: limited ? height / 2 : 0};
      let least = Infinity;
      for (const y of between(made.ry, bottom - made.ry, aim.y)) {
        for (const x of between(made.rx, width - made.rx, aim.x)) {
          // Squared, which puts the places in the same order.
          const distance = ((x - aim.x) / width) ** 2 + ((y - aim.y) / down) ** 2;
          if (distance < least && fits(made, x, y)) [best, least] = [{x, y}, distance];
        }
      }
    }
    if (!best) return undefined;
    centres.set(made.root, {x: best.x, y: best.y});
    done.push({made, x: best.x, y: best.y});
  }
  return centres;
}

// Moves the requests apart from the middle until they use the whole of one side
// of the map. None comes nearer to another.
function spread(clusters, centres, axis, reach, length) {
  const middle = length / 2;
  let factor = Infinity;
  for (const made of clusters) {
    const from = centres.get(made.root)[axis] - middle;
    if (Math.abs(from) > 1) factor = Math.min(factor, (middle - made[reach]) / Math.abs(from));
  }
  if (!Number.isFinite(factor) || factor <= 1) return;
  for (const centre of centres.values()) centre[axis] = middle + (centre[axis] - middle) * factor;
}

// While somebody looks closer, what is drawn keeps its place and its size, so
// that nothing moves under their eyes. A request that arrives takes room that is
// free, also what an ended one has left, or else stands below the others. The map
// is arranged again once it is looked at as a whole.
function keepPlaces(regions, key) {
  const {across: width, down, height, level} = arranged;
  const centres = new Map();
  const radii = new Map();
  const standing = [];
  const arrived = [];
  const core = coreIn(width, down, arranged.core?.scale);
  if (core) standing.push(...standingCore(core));
  for (const region of regions) {
    const {root, own, long, notes} = region;
    const was = arranged.radii.get(root);
    const at = was?.level ?? level;
    const make = head => ({root, level: at, ...cluster(own, at, width / 2 - gap, was?.spots ?? new Map(), long, notes, head, true)});
    const made = arranged.titles ? {...make(farHeading(region, arranged.titles)), plain: make(heading(region))}
      : make(heading(region));
    radii.set(root, made);
    const centre = arranged.centres.get(root);
    if (!centre) {
      arrived.push(made);
      continue;
    }
    centres.set(root, centre);
    standing.push([made, centre]);
  }
  for (const [root, centre] of pack(arrived, width, Infinity, aims(regions, width, down), false, standing)) {
    centres.set(root, centre);
  }
  // A request that grows may reach past any side of the map, which can then be
  // moved that far, and no farther than what is drawn now. A map that is
  // scrolled stays long enough to stay so.
  const all = [...radii].filter(([root]) => !arranged.rest?.has(root))
    .map(([root, {rx, ry}]) => ({...centres.get(root), rx, ry}));
  const left = Math.floor(Math.min(0, ...all.map(({x, rx}) => x - rx)));
  const wide = Math.ceil(Math.max(width, ...all.map(({x, rx}) => x + rx)));
  const top = Math.floor(Math.min(0, ...all.map(({y, ry}) => y - ry)));
  const seen = Math.max(scrolled, scene.viewport.scrollTop) + height;
  const tall = Math.ceil(Math.max(down, seen, ...all.map(({y, ry}) => y + ry)));
  return {...arranged, key: key(level), left, wide, top, tall, floor: tall, centres, radii, core,
    clusters: new Map([...radii].map(([root, {spots}]) => [root, spots]))};
}

// The body of the project, in the middle of a room of this size, if the plan is
// known: its center, and a bubble at the end of each branch. Nothing lies on
// them. Their places and sizes follow from the room alone. The words are made to
// be read where the room is drawn at this scale.
function coreIn(across, down, scale = 1) {
  if (!scene.goal) return undefined;
  const core = {x: across / 2, y: down / 2, r: .18 * Math.min(across, down), scale};
  core.bubbles = bubblesIn(core, across, down, scale);
  return core;
}
const goalRadius = r => .26 * r;
// The center takes at least the room of a finger.
const standingCore = ({x, y, r, bubbles}) => {
  const middle = Math.max(goalRadius(r), 22);
  return [[{root: "", round: true, rx: middle, ry: middle}, {x, y}],
    ...bubbles.map((bubble, i) => [{root: " " + i, rx: bubble.width / 2, ry: bubble.height / 2}, {x: bubble.x, y: bubble.y}])];
};

// The size of a title on the screen, the least at which it is read on a map that
// is drawn smaller, and the most that words of 12 pixels are wide in a bubble.
const titleSize = () => matchMedia("(min-width: 50rem)").matches ? 14 : 12;
const readable = 10.5;
const widestTitle = 100;
// The room that the bubbles try to leave at the top, for why nothing runs.
const aloft = 40;

// The words of the row of a branch, as the server wrote them.
const titleOf = link => link.querySelector("span").dataset.full ??= link.querySelector("span").textContent;

// A title laid out in at most so many lines of this width, cut after a whole
// word if it is longer.
function titleBox(words, size, wide, most) {
  return measure(JSON.stringify(["title", words, size, wide, most]), () => element("span", "", "title"), probe => {
    probe.style.fontSize = size + "px";
    probe.style.maxWidth = wide + "px";
    probe.style.width = "max-content";
    const line = 1.2 * size;
    const range = document.createRange();
    for (let count = words.length; count; count--) {
      const text = (count < words.length ? cutAfter(words, count) : words).join(" ");
      probe.textContent = text;
      if (probe.offsetHeight > most * line + 1) continue;
      // Balanced lines leave room at their sides, which the title does not take.
      range.selectNodeContents(probe);
      const width = Math.ceil(Math.max(...[...range.getClientRects()].map(rect => rect.width))) + 1;
      return {text, cut: count < words.length, width, height: probe.offsetHeight};
    }
    return null;
  });
}

// The words of one bubble. Where not even the first word has room, it is cut
// within itself.
function wordsIn(words, size, wide, most) {
  const box = titleBox(words, size, wide, most);
  if (box) return box;
  pen.font = `600 ${size}px system-ui`;
  const start = startOf(words[0], {width: text => pen.measureText(text).width + 2}, wide);
  const cut = titleBox([start], size, wide, most);
  return cut && {...cut, cut: true};
}

const grownBubbles = new Map(); // The bubbles, by room, size and words.

// The bubbles of a room, worked out once for a room and a size of words, however
// often an arrangement is tried in it.
function bubblesIn(core, across, down, scale) {
  const size = Math.max(titleSize(), Math.ceil((readable + .1) / scale));
  const titles = scene.body.map(titleOf);
  const key = JSON.stringify([across, down, size, titles]);
  let made = grownBubbles.get(key);
  if (!made) grownBubbles.set(key, made = fitBubbles(core, titles, across, down, size));
  return made;
}

// The lines and the share of the width of words that bubbles try, in this order:
// full width first, and then narrower or no words.
const bubbleTries = [[[3, 1], [2, 1], [1, 1]], [[1, .6], [1, .35], [0, 0]]];

// Bubbles of three lines if all have room, else of fewer lines, then narrower,
// and at last without words. Fewer lines come before giving up the room at the
// top, as the words that nothing runs would be hidden without it.
function fitBubbles(core, titles, across, down, size) {
  let found;
  for (const group of bubbleTries) {
    for (const top of [aloft, 0]) {
      for (const [most, share] of group) {
        const wide = Math.max(1, Math.floor(Math.min(widestTitle * share * size / 12, across - 1.7 * size)));
        const made = titles.map(title => {
          const words = most ? wordsIn(title.trim().split(/\s+/), size, wide, most) : null;
          return {size, words, width: (words?.width ?? 0) + 1.7 * size, height: (words?.height ?? 0) + 1.2 * size};
        });
        found = growBubbles(core, made, across, down, top);
        if (found.clear) return found.bubbles;
      }
    }
  }
  return found.bubbles;
}

// How far apart two boxes around their middles are.
const apart = (a, b) => Math.hypot(Math.max(0, Math.abs(a.x - b.x) - (a.width + b.width) / 2),
  Math.max(0, Math.abs(a.y - b.y) - (a.height + b.height) / 2));

// All bubbles go out together on their bearings, inside the room, until each is
// clear of the others and of the center. Then each comes back as far as it can.
// Both end: no bubble moves beyond the sides, and none comes back past the middle.
function growBubbles({x, y, r}, made, across, down, top) {
  const within = (at, low, high) => Math.max(low, Math.min(high, at));
  const at = (one, i, far) => {
    const way = bearing(i + 1);
    return {...one, far, x: within(x + far * way.x, one.width / 2, across - one.width / 2),
      y: within(y + far * way.y, top + one.height / 2, down - one.height / 2)};
  };
  const center = {x, y, width: 0, height: 0};
  const clear = (one, i, all) => apart(one, center) >= goalRadius(r) + 14 &&
    all.every((other, j) => i === j || apart(one, other) >= 7);
  let bubbles;
  let free = false;
  const limit = Math.hypot(across, down) + 3;
  for (let far = .62 * r; !free && far < limit; far += 3) {
    bubbles = made.map((one, i) => at(one, i, far));
    free = bubbles.every(clear);
  }
  for (let moved = free; moved;) {
    moved = false;
    for (const [i, one] of made.entries()) {
      if (bubbles[i].far < 3) continue;
      const nearer = at(one, i, bubbles[i].far - 3);
      if (!clear(nearer, i, bubbles)) continue;
      bubbles[i] = nearer;
      moved = true;
    }
  }
  return {bubbles, clear: free};
}

// Where the end of a branch lies from the middle of the body: it follows from
// the order of the rows alone, clockwise from the top.
function bearing(branch) {
  const angle = 2 * Math.PI * (branch - .5) / scene.body.length;
  return {x: Math.sin(angle), y: -Math.cos(angle)};
}

// Places what has ended in the room that is left of a room of this size, each
// where it was if it can. What has no room there stands below all else, and is
// returned: it leaves the map unless it is selected.
function placeEnded(ended, placed, centres, wanted, across, down, hold, core, step) {
  const standing = [...standingCore(core), ...placed.map(made => [made, centres.get(made.root)])];
  const old = made => hold && wanted.has(made.root) && !wanted.get(made.root).aim;
  const rest = [];
  for (const made of [...ended].sort((a, b) => old(b) - old(a))) {
    const at = pack([made], across, down, wanted, hold, standing, step)?.get(made.root);
    if (at) {
      centres.set(made.root, at);
      standing.push([made, at]);
    } else {
      rest.push(made);
    }
  }
  const below = Math.max(down, ...standing.map(([made, {y}]) => y + made.ry)) + gap;
  for (const [root, {x, y}] of pack(rest, across, Infinity, new Map(), false, [], step)) {
    centres.set(root, {x, y: y + below});
  }
  return new Set(rest.map(made => made.root));
}

// Where the requests are wanted that were chosen from a branch and have no place
// yet: on its side.
const aims = (regions, across, down) => new Map(regions
  .filter(({root, branch}) => scene.body.length && branch && !arranged?.centres.has(root))
  .map(({root, branch}) => {
    const {x, y} = bearing(branch);
    return [root, {x: across / 2 * (1 + .55 * x), y: down / 2 * (1 + .55 * y), aim: true}];
  }));

// Where everything stands in a room of this size. The same shapes in the same
// room stay where they are. Else each stays as near as it can to where it was.
// Seen closer, or farther out in the same window, what is there keeps its place.
function arrange(regions, width, height) {
  // Which shapes are named matters only where not all of them are. The order of
  // the requests does not: one that ends is read after those that have not.
  const held = closer() || (farther() && arranged?.screen === screenSize());
  const body = scene.body.length;
  const key = level => JSON.stringify([held, width, height, body, !!scene.goal, scene.body.map(titleOf), titleSize(), regions.map(region => {
    const {root, ended, long, notes, own, branch} = region;
    const {words, block} = heading(region);
    return [root, ended, long, notes, words, block.below.map(other => other.height),
      own.map(point => [point.task, point.look === "asks", footprint(point, ended ? last : level)]), branch];
  }).sort(([a], [b]) => a < b ? -1 : 1)]);
  // What goes on alone decides how closely its shapes are drawn. What has ended
  // has the smallest size, which it keeps when nothing goes on. With the body of
  // the project it takes the room that is left around it, and else it stands
  // below what goes on.
  const going = regions.filter(region => !region.ended);
  const first = going.length ? going : regions;
  const later = regions.filter(region => !first.includes(region));
  if (arranged && key(arranged.level) === arranged.key) return arranged;
  if (held) return arranged = keepPlaces(regions, key);
  const same = arranged?.width === width && arranged.height === height;
  const wantedIn = (across, down) => new Map([...aims(regions, across, down),
    ...[...arranged?.centres ?? []].map(([root, {x, y}]) =>
      [root, {x: x * across / arranged.across, y: y * down / arranged.down}])]);
  for (let level = going.length ? 0 : last; ; level++) {
    const area = first.flatMap(({own}) => own).reduce((sum, point) => {
      const box = footprint(point, level);
      return sum + box.width * box.height;
    }, 0);
    if (level < last && area > width * height) continue;
    // Places made for a width or height that differs by more than a quarter, such
    // as before a phone was turned, are not kept: a new arrangement fits better.
    // Small changes are measured from the room in which the places were made.
    const near = (now, then) => Math.abs(now - then) <= then / 4;
    const kept = arranged?.level === level && near(width, arranged.basis.width) && near(height, arranged.basis.height);
    const basis = kept ? arranged.basis : {width, height};
    const make = (region, at, half, far) => {
      const {root, own, long, notes} = region;
      const old = kept ? arranged.clusters.get(root) ?? new Map() : new Map();
      const head = far ? farHeading(region, far) : heading(region);
      return {root, level: at, ...cluster(own, at, half, old, long, notes, head)};
    };
    // Everything in a room of this size. Only an endless one grows downwards,
    // and any other gives nothing if what goes on has no room in it. Titles are
    // made for the scale at which such a room is drawn.
    const layOut = (across, down, made, step, endless, scale = Math.min(1, width / across, height / down)) => {
      const clusters = first.map(region => made(region, level));
      if (level < last && clusters.some(one => !one.round)) return undefined;
      const core = coreIn(across, down, scale);
      const wanted = wantedIn(across, down);
      const packed = (room, want, hold) =>
        pack(clusters, across, room, want, hold, core ? standingCore(core) : [], step);
      // What fits without scrolling comes before the places of a map that had grown.
      let centres = same && kept ? packed(down, wanted, true) : undefined;
      if (!centres) {
        // A request that takes the middle, or an old place, may leave no room for
        // the others. From a corner there is the most left.
        const corner = new Map(clusters.map(({root}) => [root, {x: 0, y: 0}]));
        centres = packed(down, wanted, false) ?? packed(down, corner, false);
        if (centres) {
          // Spreading would move requests from their branches, and onto the body.
          if (!core) {
            spread(clusters, centres, "x", "rx", across);
            if (!later.length) spread(clusters, centres, "y", "ry", down);
          }
        } else if (endless) {
          // A map that has grown keeps its places where it can.
          centres = same && kept ? packed(arranged.tall, wanted, true) : undefined;
          if (!centres) {
            // With no old places to aim at, each finds room below those before it.
            centres = packed(Infinity, wanted, false) ?? packed(Infinity, new Map(), false);
            if (!core) spread(clusters, centres, "x", "rx", across);
          }
        } else {
          return undefined;
        }
      }
      if (!core && later.length) {
        const top = Math.min(...clusters.map(one => centres.get(one.root).y - one.ry));
        for (const centre of centres.values()) centre.y -= top;
        const below = Math.max(...clusters.map(one => centres.get(one.root).y + one.ry)) + gap;
        const ended = later.map(region => made(region, last));
        for (const [root, {x, y}] of pack(ended, across, Infinity, new Map(), false, [], step)) {
          centres.set(root, {x, y: y + below});
        }
        clusters.push(...ended);
      }
      const tall = Math.ceil(Math.max(down, ...clusters.map(one => centres.get(one.root).y + one.ry)));
      return {clusters, centres, across, down, tall, core};
    };
    // Rounding may leave a pixel too many.
    const fits = laid => laid !== undefined && laid.tall <= laid.down + 1;
    let laid = layOut(width, height, (region, at) => make(region, at, width / 2 - gap), 8);
    let grown = 1; // How much longer the sides of the room are than the window's.
    if (!fits(laid)) {
      if (level < last) continue;
      // A round cluster is the same in every room that is wide enough for it, so
      // it is made only once. Nothing in it depends on how small it is drawn.
      const free = new Map(regions.map(region => [region.root, make(region, last, Infinity)]));
      const roomy = k => region => free.get(region.root).rx <= width * k / 2 - gap
        ? free.get(region.root) : make(region, last, width * k / 2 - gap);
      // Around the body, what has ended asks for no larger room.
      const area = (body ? first : regions).map(region => free.get(region.root)).reduce((sum, {rx, ry}) => sum + (2 * rx + gap) * (2 * ry + gap), 0);
      const least = Math.max(1.1, Math.sqrt(area / (width * height)));
      const tries = Array.from({length: 30}, (_, i) => least * 1.1 ** i);
      // The room of the last reading is tried first, so that places are kept.
      if (same && kept && arranged.grown > 1 && arranged.grown <= 1.5 * least) tries.unshift(arranged.grown);
      // Places are tried as far apart as is hardly seen on the smaller map.
      const inRoom = (k, endless, scale) =>
        layOut(Math.round(width * k), Math.round(height * k), roomy(k), Math.min(32, 16 * k), endless, scale);
      for (grown of tries) {
        laid = inRoom(grown, false);
        if (fits(laid)) break;
      }
      // Should no room be large enough, the last grows downwards.
      if (!fits(laid)) {
        laid = inRoom(grown, true);
        // One that grew is drawn smaller than its titles were made for, which
        // are made once more.
        if (body) laid = inRoom(grown, true, Math.min(1, width / laid.across, height / laid.tall));
      }
    }
    const scaled = ({across, tall}) => grown === 1 ? 1 : Math.min(width / across, height / tall);
    // The names on a smaller map take more of it than the requests were made
    // for. Where one has no room in its cell, even with its shapes as low as they
    // can stand, and all of them can have it with the map drawn no smaller, they
    // get it. `titles` is the scale for which they did. Else every request keeps
    // its place, also for a look at it closely.
    let titles;
    const small = scaled(laid);
    const cramped = made => !headingFits([...made.spots.values()],
      farHeading(regions.find(region => region.root === made.root), small), made);
    if (small < 1 && laid.clusters.some(cramped)) {
      const again = layOut(laid.across, laid.down,
        (region, at) => make(region, at, laid.across / 2 - gap, small), Math.min(32, 16 * grown), false,
        laid.core?.scale);
      if (again && again.tall <= laid.tall) {
        // A request that is looked at closely keeps the outline for full size.
        const plain = new Map(laid.clusters.map(made => [made.root, made]));
        for (const made of again.clusters) made.plain = plain.get(made.root);
        [laid, titles] = [again, small];
      }
    }
    let {clusters, centres, across, down, tall, core} = laid;
    const fit = scaled(laid);
    // Around the body, what has ended is placed only now, when the size of all
    // else is settled.
    let rest;
    let floor = tall; // How far down all that surely stays on the map reaches.
    if (core && later.length) {
      const ended = later.map(region => {
        const one = make(region, last, across / 2 - gap, titles);
        return titles ? {...one, plain: make(region, last, across / 2 - gap)} : one;
      });
      rest = placeEnded(ended, clusters, centres, wantedIn(across, down), across, down, same && kept, core,
        Math.min(32, 16 * grown));
      clusters = [...clusters, ...ended];
      floor = Math.ceil(Math.max(tall, ...ended.filter(one => !rest.has(one.root))
        .map(one => centres.get(one.root).y + one.ry)));
      tall = floor;
    }
    arranged = {key: key(level), width, height, basis, across, down, grown, fit, titles, core, left: 0, wide: across, top: 0, tall, floor, rest,
      screen: screenSize(), level, centres, clusters: new Map(clusters.map(made => [made.root, made.spots])),
      radii: new Map(clusters.map(made => [made.root, made]))};
    return arranged;
  }
}

// The outline is round, and wavers a little in a way that depends only on the
// request, so that it stays as it is. That of a request too wide to be round has
// straight sides, to hold what stands near them, and round corners.
function outline({x, y}, {round, rx, ry}, root) {
  if (!round) {
    const [left, right, top, bottom] = [x - rx, x + rx, y - ry, y + ry].map(Math.round);
    // Small enough to leave the highest and lowest shapes at the sides within.
    const corner = (toX, toY) => `A${rounding} ${rounding} 0 0 1 ${toX} ${toY}`;
    return `M${left + rounding} ${top}H${right - rounding}${corner(right, top + rounding)}` +
      `V${bottom - rounding}${corner(right - rounding, bottom)}H${left + rounding}${corner(left, bottom - rounding)}` +
      `V${top + rounding}${corner(left + rounding, top)}Z`;
  }
  const seed = [...root].reduce((sum, letter) => sum + letter.codePointAt(0), 0);
  const points = Array.from({length: 24}, (_, i) => {
    const angle = 2 * Math.PI * i / 24;
    const waver = .98 + .02 * Math.sin(5 * angle + seed);
    return [x + rx * waver * Math.cos(angle), y + ry * waver * Math.sin(angle)].map(Math.round);
  });
  const half = (a, b) => (a[0] + b[0]) / 2 + " " + (a[1] + b[1]) / 2;
  return "M" + half(points.at(-1), points[0]) +
    points.map((point, i) => "Q" + point.join(" ") + " " + half(point, points[(i + 1) % points.length])).join("") + "Z";
}

// The inspector stands outside what a new reading replaces, so that it, its text
// and how far it is scrolled are left alone.
const inspector = () => document.querySelector("body > aside");
const inspected = () => inspector()?.classList.contains("closed") === false;
let dismiss = () => {}; // Closes the inspector, and leaves nothing selected.
let openedFor; // What the inspector was opened for.

// Closes the panels that lie over the map, and says whether one was open.
function shut() {
  const key = document.querySelector(".map-layout .key[open]");
  if (key) {
    key.open = legend = false;
    if (key.contains(document.activeElement)) key.querySelector("summary").focus();
  }
  const open = inspected();
  if (open) dismiss();
  return !!key || open;
}

// What the bar and its menu say while the map is shown.
function dress(world) {
  const mapped = !!world.querySelector(".canvas");
  document.documentElement.classList.toggle("mapped", mapped);
  // bar.js keeps a box of a request that is written in where it is seen.
  document.dispatchEvent(new Event("map"));
  const bar = document.querySelector("header");
  if (!mapped) {
    bar.querySelectorAll(".now, .bar-tabs, .elsewhere").forEach(node => node.remove());
    inspector()?.remove();
    return;
  }
  let now = bar.querySelector(".now");
  if (!now) {
    // The tabs stand in the bar too, as far as a large window has room for them.
    const tabs = element("div", undefined, "bar-tabs");
    tabs.append(...[...bar.querySelectorAll("#menu nav a")].map(a => a.cloneNode(true)));
    now = element("a", undefined, "now");
    bar.querySelector(".here").after(now, tabs);
  }
  // A reading of an older server has no such line.
  const short = world.querySelector(".short");
  const href = short?.getAttribute("href") ?? "/overview";
  if (now.getAttribute("href") !== href) now.setAttribute("href", href);
  if (now.innerHTML !== (short?.innerHTML ?? "")) now.innerHTML = short?.innerHTML ?? "";
  const menu = bar.querySelector("#menu");
  const elsewhere = element("div", undefined, "elsewhere");
  elsewhere.append(...[...world.querySelectorAll(".awaits")].map(node => node.cloneNode(true)));
  const shown = menu.querySelector(".elsewhere");
  if (!shown) menu.append(elsewhere);
  else if (shown.innerHTML !== elsewhere.innerHTML) shown.replaceWith(elsewhere);
}

// The room of the map, all of which its panels lie over.
function room(viewport) {
  const style = getComputedStyle(viewport);
  const inside = (length, ...sides) => Math.floor(sides.reduce((rest, side) => rest - parseFloat(style[side]), length));
  const width = inside(viewport.clientWidth, "paddingLeft", "paddingRight");
  const height = inside(viewport.clientHeight, "paddingTop", "paddingBottom");
  // A map that is hidden, or not laid out yet, has no room at all.
  if (width <= 0 || height <= 0) return {width: 0, height: 0};
  // In a window too small for the floating controls, there is still some room.
  const least = 120;
  return {width: Math.max(least, width), height: Math.max(least, height)};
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

// Puts a shape in its place. One that stood elsewhere moves there, and then
// rests. Moving is not activity, and is no pulse.
function put(before, node, id, x, y) {
  node.style.left = x + "px";
  node.style.top = y + "px";
  const was = before.get(id);
  if (was && !reduced.matches && (was.x !== x || was.y !== y)) {
    node.animate({translate: [`${was.x - x}px ${was.y - y}px`, "0px 0px"]},
      {duration: 600, easing: "ease-in-out", id: "move"});
  }
  stood.set(id, {x, y});
}

// A line bends a little from one shape to the other, and its head points along it.
function route({from, to, kind, paths, head}) {
  const bend = {x: (from.x + to.x) / 2 - (to.y - from.y) * .12, y: (from.y + to.y) / 2 + (to.x - from.x) * .12};
  const trim = (end, by) => {
    const length = Math.hypot(bend.x - end.x, bend.y - end.y) || 1;
    const part = Math.min(by, length * .6) / length;
    return {x: end.x + (bend.x - end.x) * part, y: end.y + (bend.y - end.y) * part};
  };
  const start = trim(from, from.radius ?? 0);
  const end = trim(to, to.radius + (kind === "reuse" ? 0 : 2));
  const d = `M${start.x} ${start.y} Q${bend.x} ${bend.y} ${end.x} ${end.y}`;
  for (const path of paths) path.setAttribute("d", d);
  // A light that is on its way follows the line to its new place.
  for (const light of paths[0].parentNode.querySelectorAll(".pulse, .trail")) light.style.offsetPath = `path("${d}")`;
  const angle = Math.atan2(end.y - bend.y, end.x - bend.x) * 180 / Math.PI;
  head?.setAttribute("transform", `translate(${end.x} ${end.y}) rotate(${angle})`);
}

// How much lower the tasks of a request with a long name stand than where they
// were put, to leave room for three lines of it and what is below them. They
// stay within the outline, which does not change, and so does every other place.
function lowering(spots, fit, {round, rx, ry, tall}) {
  const above = ry + Math.min(...spots.map(spot => spot.y - spot.height / 2));
  // A map that is drawn smaller is also looked at closely, at full size, and so
  // never has less room than that needs.
  const wanted = Math.max(68, tall, fit < 1 ? 46 / fit : 0);
  // The most by which the lowest corners can go down.
  const most = Math.min(...spots.map(spot => {
    const side = Math.abs(spot.x) + spot.width / 2;
    const edge = round ? Math.sqrt(Math.max(0, (.96 * rx) ** 2 - side ** 2)) : ry - 8;
    return edge - spot.y - spot.height / 2;
  }));
  return Math.max(0, Math.min(most, wanted - above));
}

// The same on a map that is drawn smaller: lower still, as far as the whole name
// needs and the outline allows. Under a short name they go down no farther than
// that.
function farLowering(spots, head, made) {
  const most = lowering(spots, head.fit, {...made, tall: Infinity});
  let low = head.long ? lowering(spots, head.fit, made) : 0;
  while (low < most && !headingFits(spots, head, made, low)) low = Math.min(most, low + 3);
  return low;
}

// The room for larger titles, in the outline and above the shapes, is only that
// of a map that is drawn smaller. Closer, a request is as it is at full size, so
// that what is gone to there fits the window.
const cell = root => {
  const made = arranged.radii.get(root);
  return view.scale < 1 ? made : made.plain ?? made;
};
const drop = point => view.scale < 1 ? point.extra : 0;

// The steps that were moved apart from their places to have room for their
// names, by task, and how far.
const shifted = new Map();

// A reused view stands by the upper right of its task.
function perch({to, from, hex}) {
  Object.assign(from, {x: Math.round(to.x + to.radius * 1.5), y: Math.round(to.y - to.radius * .7)});
  hex.style.left = from.x + "px";
  hex.style.top = from.y + "px";
}

// Puts the reused views by their tasks, and draws each line between its ends.
function join(before) {
  for (const link of scene.links.values()) {
    if (link.hex) {
      perch(link);
      link.hex.style.setProperty("--hex", hexWidth({shape: 2 * link.to.radius}) + "px");
      put(before, link.hex, "reuse:" + link.to.task, link.from.x, link.from.y);
    }
    route(link);
  }
}

// Takes the steps of a request so many times as far from its middle as their
// places are.
function stand(own, middle, across, down) {
  for (const point of own) {
    point.x = Math.round(middle.x + (point.home.x - middle.x) * across);
    point.y = Math.round(middle.y + (point.home.y - middle.y) * down) + drop(point);
  }
  for (const link of scene.links.values()) if (link.hex) perch(link);
}

// Where a name may be broken: between words, and after a hyphen that stands
// between a word and a letter. The browser breaks there too, and never within a
// word of a name.
const breaks = /\s+|(?<=[^\s-]-)(?=\p{L})/gu;

// How wide the name of a step, or of a document, is in one line and in two, and
// how high a line is, in the pixels of the window.
function stepWords(text) {
  return measure(JSON.stringify(["step", text]), () => element("strong", "", "step-name"), probe => {
    // With room for its padding, and a little more for what rounding takes.
    const width = some => {
      probe.textContent = some;
      return probe.offsetWidth + 8;
    };
    const one = width(text);
    const line = probe.offsetHeight;
    // Without a place to break, there is no second line.
    const two = Math.min(Infinity, ...[...text.matchAll(breaks)].map(({index, 0: space}) =>
      Math.max(width(text.slice(0, index)), width(text.slice(index + space.length)))));
    return {one, two, line};
  });
}

// Finds room for names beside their shapes: below, right, left or above. With
// cut, a name that has no room for all of it is cut after a whole word, and a
// part that is longer than the window is cut with "…". The steps get the room in
// their order. On a map that is looked at so closely, a name that keeps its
// size on the screen takes so much less of the map. With cut, a name without
// any such room may also stay where stay() says.
function nameSteps(steps, taken, clear, wide, cut, closeness, stay) {
  const found = new Map();
  const find = (point, text, broken) => {
    const {one, two, line} = stepWords(text);
    const whole = two === Infinity; // It cannot be broken.
    const boxes = [];
    if (one <= wide && (whole || one <= 96)) boxes.push({w: one, h: line});
    if (two <= wide) boxes.push({w: two, h: 2 * line});
    // A part that no line of the window holds is cut, in less room the less
    // there is. The style sheet ends it with "…".
    for (const room of whole && broken && one > wide ? [wide, 96, 48] : []) {
      boxes.push({w: room, h: line, clipped: true});
    }
    const {x, y, radius: r} = point;
    // A name that is shown only from nearby keeps its size on the screen. So
    // does another that has no place in its own size.
    const nameless = point.node.classList.contains("nameless");
    for (const per of nameless ? [1 / closeness] : [1, 1 / closeness]) {
      for (const size of boxes) {
        const [w, h] = [size.w * per, size.h * per];
        // From the middle of the shape, and by so much of its own size.
        for (const [px, py, kx, ky] of [[0, r + 1, -.5, 0], [r + 2, 0, 0, -.5], [-r - 2, 0, -1, -.5], [0, -r - 6, -.5, -1]]) {
          const [left, top] = [x + px + kx * w, y + py + ky * h];
          const box = {left, top, right: left + w, bottom: top + h};
          if (!clear(box) || taken.some(other =>
            box.left < other.right && other.left < box.right && box.top < other.bottom && other.top < box.bottom)) continue;
          taken.push(box);
          found.set(point, {...size, px, py, kx, ky, text, box, kept: nameless || per < 1});
          return true;
        }
      }
    }
    return false;
  };
  const rest = steps.filter(point => {
    if (find(point, point.full, false)) return false;
    if (cut && !find(point, point.full, true)) {
      const words = point.full.split(/\s+/);
      for (let count = words.length - 1; count > 0; count--) {
        if (find(point, cutAfter(words, count).join(" "), true)) break;
      }
    }
    const below = cut && !found.has(point) && stay(point, taken);
    if (below) {
      taken.push(...below);
      found.set(point, {below});
    }
    return true;
  });
  return {found, missing: rest.length};
}

// Which names get room first: that of what is selected, then of what runs, waits
// for a person or failed, then of the other steps, then of documents, and of
// each the newest first.
function ranked(steps) {
  const rank = ({task, look, item}) => task === selected ? 0 : ["lit", "asks", "failed"].includes(look) ? 1 : item ? 3 : 2;
  return [...steps].sort((a, b) => rank(a) - rank(b) || b.order - a.order);
}

// Puts every step back in its place, with its name as it was.
function goHome() {
  for (const one of scene.regions) {
    const {root, own} = one;
    one.stepped = []; // What was moved apart, and its things stay off.
    for (const {node, item} of own) {
      if (!node.matches(".stepped, .unroomed, .below")) continue;
      node.classList.remove("stepped", "unroomed", "below");
      const link = node.querySelector(".select");
      const strong = link.querySelector("strong");
      strong.textContent = fullName(strong);
      strong.removeAttribute("style");
      // A document has a title of its own, which says all of its name.
      if (!item) link.removeAttribute("title");
      link.removeAttribute("aria-label");
    }
    stand(own, arranged.centres.get(root), 1, 1);
  }
}

// Gives the steps and documents of the request that is looked at closely room
// for their whole names, and moves them apart where the name of a step has none,
// as far as the window is wide. Other requests are not in the way: surround()
// has those that are covered step back. A name that still has no place stays cut
// below its shape, if it was so and lies on nothing there, and else is not seen.
// Then all are put where they now stand.
function makeRoom() {
  for (const one of scene.regions) {
    const {region, root, own} = one;
    if (!region.classList.contains("near")) continue;
    const centre = arranged.centres.get(root);
    // A running or asking step of a crowded map may have too little room too.
    const crowded = arranged.radii.get(root).level === last;
    // The steps for whose names shapes move apart. A document, or a name that
    // is only cut below its shape, takes what room there is then.
    const movers = [];
    const others = [];
    for (const point of own) {
      const strong = point.node.querySelector("strong");
      const nameless = point.node.classList.contains("nameless");
      if (!point.item && (nameless || (crowded && strong.scrollHeight > strong.clientHeight + 1))) {
        movers.push(point);
      } else if (nameless || strong.scrollWidth > strong.clientWidth + 1) {
        others.push(point);
      }
    }
    const names = [...movers, ...others];
    // Where those that are seen now, cut below their shapes, stand from them.
    for (const point of names) {
      const {node} = point;
      const ring = point.look === "asks" ? 6 : 0;
      point.below = node.classList.contains("nameless") ? undefined : [...node.querySelectorAll("strong, .sign")]
        .filter(words => words.offsetWidth > 1).map(words => ({x: words.offsetLeft - node.offsetWidth / 2,
          y: words.offsetTop - point.radius - ring, width: words.offsetWidth, height: words.offsetHeight}));
    }
    for (const point of names) {
      point.full = fullName(point.node.querySelector("strong")).trim();
      point.node.classList.add("stepped");
    }
    if (!names.length) continue;
    const wide = arranged.width - 16;
    const low = Math.max(arranged.left + 8, Math.min(arranged.wide - 8 - wide, centre.x - wide / 2));
    const meets = (box, some) => some.some(other =>
      box.left < other.right && other.left < box.right && box.top < other.bottom && other.top < box.bottom);
    const square = ({x, y, radius}) => ({left: x - radius, top: y - radius, right: x + radius, bottom: y + radius});
    const clear = box => box.left >= low && box.right <= low + wide;
    const across = Math.max(1, Math.min(4, ...own.map(({home, radius}) => {
      const from = home.x - centre.x;
      return from ? (low + (from > 0 ? wide - radius : radius) - centre.x) / from : 4;
    })));
    const lay = ([sideways, down], cut, order = movers, closeness = 1) => {
      stand(own, centre, sideways, down);
      return nameSteps(order, [...covered(one, true), ...own.map(square)], clear, wide, cut, closeness, stay);
    };
    // Where a name that was only cut below its shape would stand if it stayed
    // so, with the sign that goes down with it, if nothing is there.
    const stay = (point, taken) => {
      const boxes = point.below?.map(({x, y, width, height}) =>
        ({left: point.x + x, top: point.y + y, right: point.x + x + width, bottom: point.y + y + height}));
      const others = taken.filter(other => other.of !== point);
      return boxes?.every(box => !meets(box, others)) ? boxes : undefined;
    };
    // Both ways apart, and only downwards and upwards, the least first.
    let best;
    for (let factor = 1; factor <= 4 && best?.missing !== 0; factor += .25) {
      for (const apart of [[Math.min(factor, across), factor], [1, factor]]) {
        const {missing} = lay(apart, false);
        if (!best || missing < best.missing) best = {apart, missing};
        if (!missing) break;
      }
    }
    // How far the steps move apart does not depend on how closely the map is
    // looked at, and the places of their names do. The steps, and before them a
    // document that is selected, have room before any other document. Where they
    // all have it for their whole names, they keep those places. Else the more
    // important come first.
    const closeness = Math.max(1, view.scale);
    const chosen = point => point.item && point.task === selected;
    const leading = [...names.filter(chosen), ...names.filter(point => !point.item)];
    const documents = names.filter(point => point.item && !chosen(point));
    let named = lay(best.apart, false, [...leading, ...documents], closeness);
    if (named.missing) {
      const led = leading.every(point => named.found.has(point));
      named = lay(best.apart, true, led ? [...leading, ...ranked(documents)] : ranked(names), closeness);
    }
    for (const point of names) {
      const {node} = point;
      const spot = named.found.get(point);
      const link = node.querySelector(".select");
      if (!spot || spot.below) {
        node.classList.replace("stepped", spot ? "below" : "unroomed");
        if (!point.item) link.title = point.full;
        continue;
      }
      const {w, h, px, py, kx, ky, text, clipped, box, kept} = spot;
      const strong = link.querySelector("strong");
      const per = kept ? " / var(--scale)" : "";
      point.box = box;
      const ring = point.look === "asks" ? 6 : 0;
      Object.assign(strong.style, {
        left: `calc(${node.offsetWidth / 2 + px}px + ${kx * w}px${per})`,
        top: `calc(${point.radius + ring + py}px + ${ky * h}px${per})`,
        width: `calc(${w}px${per})`,
        fontSize: `calc(11px${per})`,
        padding: `0 calc(3px${per})`,
      });
      one.stepped.push(box);
      if (text === point.full && !clipped) continue;
      // A mouse that rests on it and a screen reader still get all of it.
      strong.textContent = text;
      if (!point.item) link.title = point.full;
      link.setAttribute("aria-label", [point.full, ...[...link.children]
        .filter(part => part !== strong && !part.matches(".halo")).map(part => part.textContent)].join(" "));
    }
    if (best.apart.some(factor => factor > 1)) {
      one.stepped.push(...own.map(square), ...names.flatMap(point => named.found.get(point)?.below ?? []));
    }
  }
  for (const {own} of scene.regions) {
    for (const point of own) {
      put(stood, point.node, point.task, point.x, point.y);
      const [x, y] = [point.x - point.home.x, point.y - drop(point) - point.home.y];
      if (x || y) shifted.set(point.task, {x, y});
      else shifted.delete(point.task);
    }
  }
  join(stood);
}

// Places all that is drawn in the room that there is.
function place() {
  const {canvas, viewport, regions} = scene;
  const {width, height} = closer() ? arranged : room(viewport);
  unplaced = !width || !height;
  if (unplaced) return;
  const plan = arrange(regions, width, height);
  whole.scale = plan.fit;
  // What found no room around the body has left the map, unless the reader
  // selected something of it.
  const holds = ({root, own, things}) => asked && (scene.links.get(selected)?.to.root === root ||
    [...own, ...things].some(one => one.task === selected));
  plan.gone = new Set(regions.filter(one => plan.rest?.has(one.root) && !holds(one)).map(one => one.root));
  if (plan.rest) {
    plan.tall = Math.ceil(Math.max(plan.floor, ...regions
      .filter(({root}) => plan.rest.has(root) && !plan.gone.has(root))
      .map(({root}) => plan.centres.get(root).y + plan.radii.get(root).ry)));
    surrounded.delete(plan);
  }
  const size = sizes[plan.level];
  canvas.dataset.size = plan.level;
  canvas.style.setProperty("--shape", size.shape + "px");
  canvas.style.setProperty("--width", size.width + "px");
  canvas.style.setProperty("--hex", hexWidth(size) + "px");
  canvas.style.width = plan.width + "px";
  canvas.style.height = plan.tall + "px";
  const outlines = canvas.querySelector(".outlines");
  outlines.replaceChildren();
  // The new outlines breathe on by the clock of the page, for the 3.6s of a breath.
  outlines.style.setProperty("--breath", -(performance.now() % 3600) + "ms");
  // Only the places of what is drawn now are kept.
  const before = stood;
  stood = new Map();
  for (const one of regions) {
    const {region, root, ended, own} = one;
    const centre = plan.centres.get(root);
    const made = plan.radii.get(root);
    const spots = [...plan.clusters.get(root).values()];
    const low = region.classList.contains("long") ? lowering(spots, plan.fit, made.plain ?? made) : 0;
    // How much lower, or higher, they stand while the map is drawn smaller.
    // It is searched once for an arrangement, and kept with the request in it.
    const extra = plan.fit < 1 ? Math.round((made.lowered ??= farLowering(spots, farHeading(one, plan.fit), made)) - low) : 0;
    // Its things are no larger than its tasks, which may be smaller than others.
    region.style.setProperty("--shape", sizes[made.level].shape + "px");
    region.dataset.things = made.level;
    for (const point of own) {
      const spot = plan.clusters.get(root).get(point.task);
      Object.assign(point, {radius: spot.shape / 2, x: Math.round(centre.x + spot.x),
        y: Math.round(centre.y + spot.y + low - spot.height / 2 + spot.ring + spot.shape / 2)});
      // On a smaller map a question keeps its size, and so must not reach past a side.
      if (plan.fit < 1 && point.look === "asks") {
        const half = Math.ceil(22 / plan.fit);
        point.x = Math.max(half, Math.min(plan.wide - half, point.x));
      }
      point.home = {x: point.x, y: point.y};
      point.extra = extra;
      point.y += drop(point);
      // Steps that were moved apart stay so, and do not move there and back.
      const moved = closer() ? shifted.get(point.task) : undefined;
      if (moved) Object.assign(point, {x: point.x + moved.x, y: point.y + moved.y});
      point.node.style.setProperty("--shape", spot.shape + "px");
      point.node.classList.toggle("nameless", !spot.named);
      put(before, point.node, point.task, point.x, point.y);
    }
    const path = svg("path", {d: outline(centre, cell(root), root)});
    if (ended) path.classList.add("ended");
    if (region.dataset.stands) path.classList.add(region.dataset.stands);
    // The outline of a request at work breathes, and a quiet request is a bit
    // dimmer. A reading of an older server says neither.
    if (region.dataset.runs === "yes") path.classList.add("runs");
    const resting = region.dataset.runs === "no" && !ended && !region.dataset.stands && !region.querySelector("h2 .held");
    for (const drawn of [region, path]) drawn.classList.toggle("resting", resting);
    path.dataset.of = root;
    for (const drawn of [region, path]) drawn.classList.toggle("gone", plan.gone.has(root));
    outlines.append(path);
    // One ended task may say the name already, where it is named.
    const called = fullName(region.querySelector("h2 a"));
    region.classList.toggle("alone", ended && own.length === 1 && own[0].title === called &&
      !own[0].node.classList.contains("nameless") && !region.dataset.stands);
    region.classList.add("placed");
  }
  join(before);
  for (const line of canvas.querySelectorAll(".wires a")) line.classList.toggle("gone", plan.gone.has(line.dataset.of));
  drawCore(plan);
  canvas.querySelectorAll(".region[data-age]").forEach(fade);
  placeProject(plan);
  apply();
}

// Shows the words of a link in the middle of its bubble. One that is cut is said
// whole to a screen reader, and to a mouse that rests on it.
function showTitle(link, {words, size}) {
  const span = link.querySelector("span");
  const full = titleOf(link);
  link.dataset.name ??= link.textContent;
  span.classList.toggle("title", !!words);
  span.textContent = words?.text ?? full;
  span.style.cssText = words ? `left: calc(50% - ${words.width / 2}px); top: calc(50% - ${words.height / 2}px); ` +
    `width: ${words.width}px; font-size: ${size}px` : "";
  for (const name of ["aria-label", "title"]) {
    if (words?.cut) link.setAttribute(name, link.dataset.name);
    else link.removeAttribute(name);
  }
}

// Draws the body of the project: a goal, and from it a branch to a bubble for
// each row, with its link over it and its title in it. A request that was chosen
// from a row has a stem from that bubble. All lines lie below all bubbles.
// Nothing of it says how much is done.
function drawCore(plan) {
  const {canvas, regions, body} = scene;
  const drawing = canvas.querySelector(".core");
  drawing?.replaceChildren();
  if (!plan.core) return;
  const {x, y, r, bubbles} = plan.core;
  // A field to tap is at least as large on the screen as a finger needs, as far
  // as its neighbours leave room for.
  const least = 44 / plan.fit;
  // The room between two boxes, on the side on which they are farther apart.
  const room = (a, b) => Math.max(Math.abs(a.x - b.x) - (a.width + b.width) / 2,
    Math.abs(a.y - b.y) - (a.height + b.height) / 2);
  const center = {x, y, width: 0, height: 0};
  center.width = center.height = Math.max(0, Math.min(least, ...bubbles.map(bubble => 2 * room(bubble, center))));
  const put = (link, {x, y, width, height}) => Object.assign(link.style,
    {left: x + "px", top: y + "px", width: width + "px", height: height + "px"});
  put(canvas.querySelector(".branches .goal"), center);
  for (const bubble of bubbles) drawing.append(svg("path", {class: "branch", d: `M${x} ${y}L${bubble.x} ${bubble.y}`}));
  body.forEach((link, i) => {
    const bubble = bubbles[i];
    const {width, height, size} = bubble;
    const state = link.dataset.unknown ? " unknown" : link.dataset.under ? " under" : "";
    const end = svg("rect", {class: "end" + state, x: bubble.x - width / 2, y: bubble.y - height / 2, width, height,
      rx: Math.min(height / 2, 1.5 * size)});
    end.dataset.plan = rowID(link);
    drawing.append(end);
    const spare = Math.max(0, Math.min(...[center, ...bubbles.filter(other => other !== bubble)]
      .map(other => room(bubble, other))));
    put(link, {x: bubble.x, y: bubble.y, width: Math.max(width, Math.min(least, width + spare)),
      height: Math.max(height, Math.min(least, height + spare))});
    showTitle(link, bubble);
  });
  // The words that nothing runs end above the highest bubble.
  const top = Math.min(...bubbles.map(bubble => bubble.y - bubble.height / 2));
  canvas.closest(".map").style.setProperty("--titles-reach", Math.max(0, y - r - top) + "px");
  const goal = svg("circle", {class: "goal", cx: x, cy: y, r: goalRadius(r)});
  goal.dataset.plan = "plan:0";
  drawing.append(goal);
  for (const {root, branch} of regions) {
    if (!branch || plan.gone.has(root)) continue;
    const path = svg("path", {class: "stem"});
    path.dataset.of = root;
    drawing.prepend(path); // Below all bubbles, branches and the center.
    stem(root, branch);
  }
  markPlan();
}

// Marks the bubble, or the center, that the panel shows.
function markPlan() {
  for (const shape of scene.canvas.querySelectorAll(".core [data-plan]")) {
    shape.classList.toggle("chosen", shape.dataset.plan === selected);
  }
}

// A stem runs in a slight curve from the middle of the bubble of its branch,
// below it, to the outline of the request.
function stem(root, branch) {
  const path = scene.canvas.querySelector(`.core .stem[data-of="${CSS.escape(root)}"]`);
  if (!path) return;
  const from = arranged.core.bubbles[branch - 1];
  const centre = arranged.centres.get(root);
  const {rx, ry, round} = cell(root);
  const [dx, dy] = [from.x - centre.x, from.y - centre.y];
  const edge = Math.min(1, round ? 1 / Math.hypot(dx / rx, dy / ry) : Math.min(rx / Math.abs(dx), ry / Math.abs(dy)));
  const to = {x: centre.x + dx * edge, y: centre.y + dy * edge};
  const bend = {x: (from.x + to.x) / 2 - (to.y - from.y) * .15, y: (from.y + to.y) / 2 + (to.x - from.x) * .15};
  path.setAttribute("d", `M${from.x} ${from.y}Q${bend.x} ${bend.y} ${to.x} ${to.y}`);
}

// The place of the project in the world is its own: the middle of the room,
// whatever its requests do. Its outline is that of a cell, round that middle,
// and holds them all. Its name stands above it and its line below.
function placeProject(plan) {
  const project = scene.canvas.querySelector(".project");
  if (!project) { // A page of an older server, which is only seen whole.
    away = 1;
    return;
  }
  const middle = {x: plan.width / 2 / plan.fit, y: plan.height / 2 / plan.fit};
  const cells = [...plan.radii].filter(([root]) => !plan.gone.has(root)).map(([root, {rx, ry, round}]) => {
    const {x, y} = plan.centres.get(root);
    return {x: x - middle.x, y: y - middle.y, rx, ry, round};
  });
  if (plan.core) {
    const {x, y, r} = plan.core;
    cells.push({x: x - middle.x, y: y - middle.y, rx: r, ry: r, round: true},
      ...plan.core.bubbles.map(bubble => ({x: bubble.x - middle.x, y: bubble.y - middle.y,
        rx: bubble.width / 2, ry: bubble.height / 2, round: false})));
  }
  const wide = Math.max(1, ...cells.map(({x, rx}) => Math.abs(x) + rx));
  const high = Math.max(1, ...cells.map(({y, ry}) => Math.abs(y) + ry));
  // How much larger than those sides an oval has to be to hold every cell.
  const grown = Math.max(0, ...cells.flatMap(({x, y, rx, ry, round}) => round
    ? Array.from({length: 16}, (_, i) =>
      Math.hypot((x + rx * Math.cos(i * Math.PI / 8)) / wide, (y + ry * Math.sin(i * Math.PI / 8)) / high))
    : [Math.hypot((Math.abs(x) + rx) / wide, (Math.abs(y) + ry) / high)]));
  const least = .3 * Math.min(plan.width, plan.height) / plan.fit;
  const size = {round: true, rx: Math.max(least, wide * grown / .96), ry: Math.max(least, high * grown / .96)};
  project.querySelector("path").setAttribute("d", outline(middle, size, "project"));
  for (const [words, y] of [[".project-name", middle.y - size.ry], [".project-line", middle.y + size.ry]]) {
    Object.assign(project.querySelector(words).style, {left: middle.x + "px", top: y + "px"});
  }
}

// Whether a request that arrived while the places were kept stands outside the
// room of the whole map.
const overflowing = () => !unplaced && (arranged.left < 0 || arranged.top < 0 || arranged.wide > arranged.across ||
  arranged.tall > arranged.down + 1);

// Shows what is seen at this distance. It follows the size of the map in the
// window, whatever scale the whole map has there, and lays nothing out.
function showDistance() {
  const {canvas} = scene;
  canvas.classList.toggle("farther", farther());
  if (!farther()) return;
  const share = (from, to) => Math.max(0, Math.min(1, (away - from) / (to - from)));
  for (const [name, value] of Object.entries({away, back: 1 / (whole.scale * away), cell: share(1, farthest),
    titles: share(.9, .98), words: share(.7, .9), last: share(.55, .75), name: share(.62, farthest)})) {
    canvas.style.setProperty("--" + name, value);
  }
}

// Draws the whole map at this distance.
function reach(to) {
  if (to < 1) scene.viewport.scrollTop = 0;
  away = scene.canvas.querySelector(".project") ? to : 1;
  apply(true);
  wake();
}

// Comes back to the whole map from farther out, or goes to the farthest view, in
// one glide.
function travel(to) {
  if (unplaced) return;
  clearTimeout(idle);
  settle();
  const from = scene.canvas.style.transform || "none";
  reach(to);
  if (!farther() && overflowing()) place();
  glide(from);
}

// The name of a request as the server wrote it. What is shown of it is broken
// into lines, and may be cut.
const fullName = link => link.dataset.name ??= link.firstChild.textContent;

// What the name of a request must not lie over: its shapes and the names of its
// tasks, on the map. It comes from the layout, so that what is still moving
// counts where it goes.
function covered({region, own, things = []}, bare) {
  const boxes = [];
  const add = (left, top, width, height) => boxes.push({left, top, right: left + width, bottom: top + height});
  for (const {box} of things) if (box) boxes.push(box);
  for (const point of own) {
    const asks = point.look === "asks";
    // A question has a ring, and keeps its size on a smaller map.
    const ring = asks ? 6 : 0;
    // Any other shape leaves the edges of its square free.
    const half = asks ? Math.max(point.radius + ring, view.scale < 1 ? 22 / view.scale : 0) : point.radius - 2;
    add(point.x - half, point.y - half, 2 * half, 2 * half);
    const {node} = point;
    // The mark of its tries reaches past its shape, at the upper left.
    const tried = node.querySelector(".tried");
    if (tried?.offsetWidth) {
      add(point.x - point.radius + 7 - tried.offsetWidth, point.y - point.radius - 5, tried.offsetWidth, tried.offsetHeight);
    }
    // The mark of its things reaches past it at the upper right. On a map that
    // is drawn smaller, the mark is drawn larger around its own middle.
    const mark = node.querySelector(".mark");
    if (mark?.offsetWidth) {
      const grow = view.scale < 1 ? 1 / view.scale : 1;
      const {offsetWidth: wide, offsetHeight: high} = mark;
      add(point.x + point.radius + 9 - wide * (1 + grow) / 2, point.y - point.radius - 5 + high * (1 - grow) / 2,
        wide * grow, high * grow);
    }
    for (const words of node.querySelectorAll("strong, .sign")) {
      if (words.offsetWidth <= 1) continue; // Not seen.
      // A name for which room is looked for is in nobody's way yet. One that
      // has its place counts as large as it is when the zoom rests.
      if (words.matches("strong") && node.classList.contains("stepped")) {
        if (!bare) boxes.push(point.box);
        continue;
      }
      add(point.x - node.offsetWidth / 2 + words.offsetLeft, point.y - point.radius - ring + words.offsetTop,
        words.offsetWidth, words.offsetHeight);
      // A sign goes down with a name that stays below its shape.
      if (words.matches(".sign")) boxes.at(-1).of = point;
    }
  }
  for (const hex of region.querySelectorAll(".hex")) {
    add(parseFloat(hex.style.left) - hex.offsetWidth / 2, parseFloat(hex.style.top) - hex.offsetHeight / 2,
      hex.offsetWidth, hex.offsetHeight);
  }
  return boxes;
}

// Breaks words into at most three lines, the first of which starts at top. Each
// takes the words for which there is room at its height, and below them stand
// the other lines, such as the counts. It returns nothing if not all of it has
// room there.
function wrap(words, top, {width, height, below}, room) {
  const lines = [];
  let at = 0;
  while (at < words.length) {
    if (lines.length === 3) return undefined;
    const y = top + lines.length * height;
    let line = "";
    while (at < words.length) {
      const next = line ? line + " " + words[at] : words[at];
      if (!room(width(next), y, height)) break;
      line = next;
      at++;
    }
    if (!line) return undefined;
    lines.push(line);
  }
  let y = top + lines.length * height;
  for (const other of below) {
    if (!room(other.width, y, other.height)) return undefined;
    y += other.height;
  }
  return lines;
}

// The words of a name that is cut after so many of them.
const cutAfter = (words, count) => [...words.slice(0, count - 1), words[count - 1].replace(/[,;:.!?…–—-]+$/, "") + "…"];
const phraseEnds = (words, count) => /[,;:.!?]$/.test(words[count - 1]) || /^[–—(-]/.test(words[count] ?? "");
// As much of the start of one word as a line holds.
function startOf(word, {width}, widest) {
  const letters = [...word];
  while (letters.length > 1 && width(letters.join("") + "…") > widest) letters.pop();
  return letters.join("") + "…";
}

// Where the name of a request stands, as high as it fits, and in which lines.
// What is clear of shapes and names comes first, also if it has to be cut; only
// a cell without such a place has its name over one. A name is cut after a whole
// word, best where a phrase ends.
function fit(words, block, top, bottom, clear, within) {
  const highest = (some, room) => {
    for (let y = top; y + block.height <= bottom; y += 3) {
      const lines = wrap(some, y, block, room);
      if (lines) return {y, lines};
    }
    return undefined;
  };
  const cut = room => {
    let longest;
    for (let count = words.length - 1; count > 0; count--) {
      const found = highest(cutAfter(words, count), room);
      if (!found) continue;
      longest ??= {...found, count, cut: true};
      // A phrase is preferred only while it says at least half as much.
      if (count < longest.count / 2) break;
      if (phraseEnds(words, count)) return {...found, cut: true};
    }
    return longest;
  };
  return highest(words, clear) ?? cut(clear) ?? highest(words, within) ?? cut(within);
}

let labelled; // What the names were last placed for.

// Puts the name of each request within its outline, as high as it fits. On a map
// that is drawn smaller, one is left out if it has no room for a word.
function label() {
  // A map that is only moved keeps its names, and the search for their lines is
  // not made anew.
  const now = [scene, arranged, view.scale, closer(), view.near ?? view.root, closer() ? selected : undefined];
  if (labelled?.every((was, i) => was === now[i])) return;
  labelled = now;
  // What surround() added before goes, so that the names are placed as if there
  // were none of it.
  scene.canvas.querySelectorAll(".tie").forEach(old => old.remove());
  scene.canvas.querySelectorAll(".aside").forEach(old => old.classList.remove("aside"));
  for (const {root, things, branch} of scene.regions) {
    for (const thing of things) delete thing.box;
    scene.canvas.querySelector(`.outlines path[data-of="${CSS.escape(root)}"]`)
      .setAttribute("d", outline(arranged.centres.get(root), cell(root), root));
    if (branch && arranged.core) stem(root, branch); // Its outline may have another size.
  }
  // Names are largest on a map that is not made larger. What is placed by them
  // has to be free of them however closely the map is looked at later.
  scene.canvas.style.setProperty("--scale", Math.min(1, view.scale));
  // All names are reset before any is measured, and so the page is laid out
  // once for each step, not once for each name.
  const names = scene.regions.map(one => {
    const {region, root} = one;
    const name = region.querySelector("h2");
    const link = name.querySelector("a");
    const {rx, ry} = cell(root);
    name.classList.remove("unnamed", "nameless");
    // The name of the request that is looked at is no wider than the window,
    // also where its outline is, so that going there shows all of it.
    const widest = Math.min(2 * rx - 8, region.classList.contains("near") ? arranged.width - 8 : Infinity);
    name.style.maxWidth = widest + "px";
    link.firstChild.textContent = fullName(link);
    link.removeAttribute("title");
    link.removeAttribute("aria-label");
    return {one, name, link, widest, ry, rx, centre: arranged.centres.get(root),
      path: scene.canvas.querySelector(`.outlines path[data-of="${CSS.escape(root)}"]`)};
  });
  goHome();
  const measured = names.map(made => ({...made, block: lettering(made.name), boxes: covered(made.one)}));
  const raised = new Set(); // Names that stand higher than their outline has room for.
  const entitle = ({one, name, link, widest, ry, centre, path, block, boxes}) => {
    const top = centre.y - ry + 3;
    name.style.left = centre.x + "px";
    name.style.top = top + "px";
    // A name that only repeats that of the one task is not seen.
    if (name.parentElement.classList.contains("alone") && view.scale >= 1) return;
    const within = (wide, y, high) => wide <= widest && [-wide / 2, wide / 2].every(side =>
      [y, y + high].every(edge => path.isPointInFill(new DOMPoint(centre.x + side, edge))));
    const clear = (wide, y, high) => within(wide, y, high) && boxes.every(box =>
      centre.x + wide / 2 <= box.left || centre.x - wide / 2 >= box.right || y + high <= box.top || y >= box.bottom);
    const full = fullName(link).trim();
    const words = full.split(/\s+/);
    let found = fit(words, block, top, centre.y + ry, clear, within);
    // The name of the request that is looked at stays above all of its tasks and
    // the lines between them. Without room there, it goes higher, and surround()
    // has the outline follow.
    if (one.region.classList.contains("near")) {
      const tall = ({lines}) => block.below.reduce((sum, other) => sum + other.height, lines.length * block.height);
      // A line bends, and may reach higher than the shapes at its ends.
      const lines = [...scene.links.values()]
        .filter(({from, to}) => to.root === one.root && (from.root ?? one.root) === one.root)
        .map(link => link.paths[1].getBBox().y - 3);
      const highest = Math.min(...boxes.map(box => box.top), ...lines);
      if (!found || found.y + tall(found) > highest) {
        const wide = width => width <= widest;
        // Where not even the first word has room, it is cut within itself.
        const above = fit(words, block, 0, 1000, wide, wide) ??
          {lines: [startOf(words[0], block, widest)], cut: true};
        found = {...above, y: Math.min(top, highest - tall(above) - 4)};
        raised.add(name);
      }
    }
    if (!found) {
      // A held or marked request keeps its word where its name has no room.
      const worded = !!name.querySelector(".held, .stands");
      name.classList.toggle("unnamed", view.scale < 1 && !worded);
      name.classList.toggle("nameless", view.scale < 1 && worded);
      return;
    }
    name.style.top = found.y + "px";
    const shown = found.lines.join("\n");
    if (shown !== full) link.firstChild.textContent = shown;
    if (found.cut) {
      // A mouse that rests on it and a screen reader still get all of it.
      const twin = link.querySelector(".sr")?.textContent;
      link.title = full;
      link.setAttribute("aria-label", twin ? full + " " + twin : full);
    }
  };
  const titled = ({one, name, centre}) => {
    const [left, top] = [centre.x - name.offsetWidth / 2, parseFloat(name.style.top)];
    return [one.root, {left, top, right: left + name.offsetWidth, bottom: top + name.offsetHeight, raised: raised.has(name)}];
  };
  // The name of the request that is looked at closely is placed last, after its
  // steps, which keep clear of the names of the others.
  const closely = ({one}) => one.region.classList.contains("near");
  const rest = measured.filter(made => !closely(made));
  rest.forEach(entitle);
  makeRoom();
  for (const made of measured.filter(closely)) {
    made.boxes = covered(made.one);
    entitle(made);
  }
  surround(new Map(names.map(titled)));
  scene.canvas.style.setProperty("--scale", view.scale);
  if (view.scale >= 1) {
    clearSigns();
    return;
  }
  const boxes = names.map(({name, rx}) =>
    ({name, rx, said: [...name.querySelectorAll(".held, .stands")], box: name.getBoundingClientRect()}));
  const taken = [];
  // Held and marked requests come first, so that other names give way to their words.
  boxes.sort((a, b) => !!b.said.length - !!a.said.length).forEach(({name, rx, said, box}) => {
    const out = name.classList.contains("unnamed") || (2 * rx - 8) * view.scale < 30 || taken.some(other =>
      box.left < other.right && other.left < box.right && box.top < other.bottom && other.top < box.bottom);
    if (!out) {
      taken.push(box);
      return;
    }
    // The words of a request stay, also where its name has to go.
    name.classList.toggle("unnamed", !said.length);
    name.classList.toggle("nameless", said.length > 0);
    taken.push(...said.map(word => word.getBoundingClientRect()));
  });
  clearSigns();
}

// Farther out, a question keeps its size on the screen, and so do the words of
// a request that waits, which would come to lie on it. How far they have to go up
// depends on the distance, and the style sheet works it out from what is
// measured here, so that a movement lays nothing out.
function clearSigns() {
  if (closer()) return;
  const scale = Math.min(1, view.scale);
  for (const {region, own} of scene.regions) {
    const word = region.querySelector("h2 a.stands");
    const asks = own.filter(point => point.look === "asks");
    if (!word || !asks.length) continue;
    const sign = asks.reduce((high, point) => point.y < high.y ? point : high);
    const middle = parseFloat(word.parentElement.style.top) + word.offsetTop + word.offsetHeight / 2;
    word.style.setProperty("--clear", (sign.radius + 6 + word.offsetHeight * scale / 2 + 2) / scale + "px");
    word.style.setProperty("--gap", sign.y - middle + "px");
  }
}

// By arrangement: where the things of each request that was looked at closely
// were put, and how far what is drawn then reaches, with their outlines.
const surrounded = new WeakMap();
function reached() {
  let made = surrounded.get(arranged);
  if (!made) {
    const {left, wide: right, top, tall: bottom} = arranged;
    surrounded.set(arranged, made = {spots: new Map(), left, right, top, bottom});
  }
  return made;
}

// Where each thing was last put, from its task, to put it there again in another
// arrangement.
const offsets = new Map();
// How far each request that was looked at reaches, with what surrounds it.
const extents = new Map();

// Puts the things of the request that is looked at closely by their tasks, on no
// shape or name and below its own name, and has its outline hold all of them.
// They have no place in the arrangement, so that no task moves for them and the
// whole map has no room for them. A place is searched once for an arrangement,
// and kept while the map is zoomed. A line joins each to the tasks that recorded
// it.
function surround(titles) {
  const {canvas, regions} = scene;
  const points = new Map(regions.flatMap(({own}) => own).map(point => [point.task, point]));
  const made = reached();
  const key = thing => thing.task + " " + thing.beside;
  const edge = 8; // Between a thing and the outline that holds it.
  for (const one of regions) {
    const {region, root, things, stepped} = one;
    if (!region.classList.contains("near")) continue;
    const centre = arranged.centres.get(root);
    const {rx, ry} = cell(root);
    const title = titles.get(root);
    // Things stand in a strip as wide as the window, so that all can be seen.
    const wide = arranged.width - 2 * edge;
    const low = Math.max(arranged.left + edge, Math.min(arranged.wide - edge - wide, centre.x - wide / 2));
    // A title grows where its counts appear, in the same arrangement. A thing
    // that it would then lie on is put anew.
    for (const thing of things) {
      const box = made.spots.get(key(thing))?.box;
      if (box && [title, ...stepped].some(words =>
        box.left < words.right && words.left < box.right && box.top < words.bottom && words.top < box.bottom)) {
        made.spots.delete(key(thing));
      }
    }
    // What a thing must not lie on. It also stays off the edges of a shape's
    // square, which a name may use.
    const squares = [...points.values()].map(({x, y, radius}) =>
      ({left: x - radius, top: y - radius, right: x + radius, bottom: y + radius}));
    const taken = [...regions.flatMap(region => covered(region)), ...squares, ...titles.values(),
      ...things.flatMap(thing => made.spots.get(key(thing))?.box ?? [])];
    const at = ({node}, x, y) => {
      const [width, height] = [node.offsetWidth, node.offsetHeight];
      x = Math.round(Math.max(low + width / 2, Math.min(low + wide - width / 2, x)));
      y = Math.round(y);
      const box = {left: x - width / 2, top: y - height / 2, right: x + width / 2, bottom: y + height / 2};
      const free = box.top >= title.bottom && !taken.some(other =>
        box.left < other.right && other.left < box.right && box.top < other.bottom && other.top < box.bottom);
      return free ? {x, y, box} : undefined;
    };
    const keep = (thing, spot) => {
      const by = points.get(thing.beside);
      taken.push(spot.box);
      made.spots.set(key(thing), spot);
      offsets.set(key(thing), {x: spot.x - by.x, y: spot.y - by.y});
    };
    // Those that were put before come first, so that no other takes their place.
    for (const thing of things) {
      const was = offsets.get(key(thing));
      if (made.spots.has(key(thing)) || !was) continue;
      const by = points.get(thing.beside);
      const spot = at(thing, by.x + was.x, by.y + was.y);
      if (spot) keep(thing, spot);
    }
    for (const thing of things) {
      if (made.spots.has(key(thing))) continue;
      const by = points.get(thing.beside);
      // The nearest free place on a ring around its task, below it first.
      let spot;
      for (let radius = by.radius + 40; !spot; radius += 10) {
        for (let step = 0; step < 24 && !spot; step++) {
          const angle = Math.PI / 2 + (step % 2 ? 1 : -1) * Math.ceil(step / 2) * Math.PI / 12;
          spot = at(thing, by.x + radius * Math.cos(angle), by.y + radius * Math.sin(angle));
        }
      }
      keep(thing, spot);
    }
    for (const thing of things) {
      const {node} = thing;
      const {x, y, box} = made.spots.get(key(thing));
      thing.box = box;
      node.style.left = x + "px";
      node.style.top = y + "px";
      const middle = box.top + node.querySelector(".shape").offsetHeight / 2;
      for (const [kind, tasks] of [["made", [thing.made]], ["given", thing.used]]) {
        for (const task of tasks) {
          const end = points.get(task);
          if (!end) continue; // None made it, or one that the map does not show.
          const path = svg("path", {class: "tie " + kind, d: `M${end.x} ${end.y} L${x} ${middle}`});
          path.dataset.of = root;
          canvas.querySelector(".wires").prepend(path);
        }
      }
    }
    // The outline stays if it holds everything. Else it takes straight sides,
    // and grows only to where something stands outside it.
    const path = canvas.querySelector(`.outlines path[data-of="${CSS.escape(root)}"]`);
    // All that is drawn for it counts, where it now is: also names, marks, reused
    // views and things.
    const added = [...title.raised ? [title] : [], ...covered(one)];
    const held = added.every(box => [box.left, box.right].every(x =>
      [box.top, box.bottom].every(y => path.isPointInFill(new DOMPoint(x, y)))));
    let [left, right, top, bottom] = [centre.x - rx, centre.x + rx, centre.y - ry, centre.y + ry];
    if (!held) {
      left = Math.min(left, ...added.map(box => box.left - edge));
      right = Math.max(right, ...added.map(box => box.right + edge));
      top = Math.min(top, ...added.map(box => box.top - edge));
      bottom = Math.max(bottom, ...added.map(box => box.bottom + edge));
      path.setAttribute("d", outline({x: (left + right) / 2, y: (top + bottom) / 2},
        {round: false, rx: (right - left) / 2, ry: (bottom - top) / 2}, root));
    }
    extents.set(root, {left, right, top, bottom});
    // Also an outline that did not grow may meet another cell: on a map that
    // keeps its places, a request grows where it stands.
    stepBack(root, {left, right, top, bottom}, held && cell(root).round);
    Object.assign(made, {left: Math.min(made.left, left), right: Math.max(made.right, right),
      top: Math.min(made.top, top), bottom: Math.max(made.bottom, bottom)});
  }
}

// Has each request whose cell meets what the one that is looked at now covers
// step back. Nothing of it moves. With round, what is covered is the round
// outline within these sides. Else it has straight sides. Neither has the square
// corners that outline() does not draw.
function stepBack(looked, {left, right, top, bottom}, round) {
  const middle = {x: (left + right) / 2, y: (top + bottom) / 2};
  // Each is a box of these half sides, grown by r all around: a circle is all r.
  const shape = (wide, high, circle) => circle ? {x: 0, y: 0, r: wide}
    : {x: wide - rounding, y: high - rounding, r: rounding};
  const mine = shape((right - left) / 2, (bottom - top) / 2, round);
  for (const {region, root} of scene.regions) {
    if (root === looked) continue;
    const at = arranged.centres.get(root);
    const other = cell(root);
    const its = shape(other.rx, other.ry, other.round);
    const x = Math.max(Math.abs(at.x - middle.x) - mine.x - its.x, 0);
    const y = Math.max(Math.abs(at.y - middle.y) - mine.y - its.y, 0);
    if (Math.hypot(x, y) > mine.r + its.r) continue;
    const of = CSS.escape(root);
    for (const drawn of [region, ...scene.canvas.querySelectorAll(
      `.outlines path[data-of="${of}"], .wires a[data-of="${of}"], .core [data-of="${of}"]`)]) {
      drawn.classList.add("aside");
    }
  }
}

// Shows the map as closely as it is looked at. Of the request that is looked at,
// every task is named, once the map is no longer drawn smaller than it is. While
// the map is zoomed, only its scale and place change: what is arranged on it
// stays so and is drawn with it, and nothing is measured for names.
function apply(zoomed) {
  const {canvas, viewport, regions} = scene;
  const far = view.scale < 1;
  canvas.style.transform = farther() ? distant() : closer() || far ? transformed(view) : "";
  viewport.classList.toggle("closer", closer());
  viewport.classList.toggle("shrunk", whole.scale < 1);
  // A page of an older server has no such link.
  document.querySelector(".everything")?.toggleAttribute("hidden", !closer());
  showDistance();
  if (zoomed) return;
  canvas.style.setProperty("--scale", view.scale);
  canvas.classList.toggle("far", far);
  const named = view.near ?? view.root;
  for (const {region, root} of regions) region.classList.toggle("near", closer() && !far && root === named);
  label();
}

// The request whose middle is nearest to the middle of the window of a map that
// is looked at so. Its tasks are named, also where nobody has gone to it.
function nearest(scale, x, y, seen) {
  const {viewport, regions} = scene;
  const atX = (viewport.scrollLeft + seen.width / 2 - x) / scale;
  const atY = (viewport.scrollTop + seen.height / 2 - y) / scale;
  const away = ({root}) => {
    const centre = arranged.centres.get(root);
    return Math.hypot(centre.x - atX, centre.y - atY);
  };
  // With the body of the project alone there is none.
  return regions.length ? regions.reduce((best, region) => away(region) < away(best) ? region : best).root : undefined;
}

// The closest look: one task then fills much of the map.
const most = () => Math.max(1, .6 * Math.min(arranged.width, arranged.height) / sizes[arranged.level].shape);

// Ends a glide of the whole map, so that it can be measured where it goes.
const settle = () => scene.canvas.getAnimations().forEach(moving => moving.finish());

function glide(from) {
  if (reduced.matches) return;
  scene.canvas.animate({transform: [from, scene.canvas.style.transform || "none"]},
    {duration: 600, easing: "ease-in-out", id: "move"});
}

// Looks closer, as next says.
function closeIn(next, zoomed) {
  const first = !closer();
  view = {...next, ended: scene.regions.find(region => region.root === next.root)?.ended, window: innerWidth};
  away = 1;
  if (first) wake();
  apply(zoomed);
}

// Looks at the map this closely, at this position, and at the request that was
// gone to, if any. The map cannot be moved past what is drawn.
function look(scale, x, y, root, zoomed) {
  scale = Math.min(most(), scale);
  // Nearly whole on the way out is whole. A slow pinch on the way in is not.
  if (scale < whole.scale || (scale < whole.scale * 1.01 && scale < view.scale)) return back();
  // The whole map is not moved here.
  if (scale === whole.scale && !closer()) return;
  const {viewport} = scene;
  const seen = room(viewport);
  // A map that is not made larger could scroll less far once it is moved, so how
  // far it is scrolled becomes part of its position.
  if (scale === 1) {
    y -= viewport.scrollTop;
    viewport.scrollTop = 0;
  }
  const within = (wanted, from, size, low, high) =>
    Math.min(from - low * scale, Math.max(from + size - high * scale, wanted));
  // The things around a request, and its outline, may reach past the arrangement.
  const {left, right, top, bottom} = reached();
  x = within(x, viewport.scrollLeft, seen.width, left, right);
  // What was moved down to clear the link back may stay so.
  const {lower = 0} = view;
  y = within(y, viewport.scrollTop + lower, seen.height - lower, top, bottom);
  // Only a request that was gone to is followed. Names need no more than to be near.
  closeIn({scale, x, y, root, near: root ?? nearest(scale, x, y, seen), lower}, zoomed);
}

// Back to the whole map, which then follows the live work again.
function back() {
  if (farther()) return travel(1);
  if (!closer()) return;
  clearTimeout(idle);
  settle();
  const from = transformed(view);
  view = whole;
  scene.viewport.scrollLeft = 0;
  place();
  glide(from);
}

let zooming; // The wait for a zoom to rest, while the map is zoomed.
const pause = 200; // So long without a movement, and a zoom rests.

// A reading that comes while the map is zoomed waits for the rest, and only the
// newest is kept. It is taken from live.js before it changes anything.
const takeReading = display;
let waiting;
display = (...reading) => {
  if (zooming === undefined) takeReading(...reading);
  else waiting = reading;
};

// The zoom rests: what is on the map is arranged once for how close it now is.
function endZoom() {
  if (zooming === undefined) return;
  // Two fingers that hold the map farther out have not come to rest. A reading,
  // which would draw the map anew under them, goes on waiting.
  if (fingers.size > 1 && farther()) return moving();
  clearTimeout(zooming);
  zooming = undefined;
  // Nearly whole is whole. Only at the rest, so that small steps add up.
  if (farther() && away > .97) reach(1);
  if (!closer() && !farther() && overflowing()) place();
  else apply();
  const reading = waiting;
  waiting = undefined;
  if (reading) takeReading(...reading);
}

// Starts the wait for the rest anew.
function moving() {
  clearTimeout(zooming);
  zooming = setTimeout(endZoom, pause);
}

// Closer or farther around a point of the window, which may itself have moved.
function zoom(factor, atX, atY, byX = 0, byY = 0) {
  settle();
  const box = scene.canvas.getBoundingClientRect();
  const scale = Math.min(most(), view.scale * factor);
  const part = 1 - scale / view.scale;
  moving();
  look(scale, view.x + (atX - box.left) * part + byX, view.y + (atY - box.top) * part + byY, undefined, true);
}

// Takes a movement that goes outwards from the whole map, or that is made farther
// out, and says whether it did. One that only brings a closer map back ends at
// the whole.
function recede(gesture, factor) {
  // A finger that trembles may bring the map a hair closer.
  gesture.out &&= view.scale <= whole.scale * 1.05;
  if (unplaced || (!farther() && !(gesture.out && factor < 1))) return false;
  if (closer()) back();
  settle();
  moving(); // A reading waits, as it does for a zoom.
  // Not rounded here: a trackpad's steps are tiny, and would never leave whole.
  reach(Math.max(farthest, Math.min(1, away * factor)));
  return true;
}

const linger = 400; // So long without a turn of the wheel, and that movement is over.
let turning; // The movement of the wheel that goes on.
let pinch; // That of two fingers.
function endTurn() {
  turning = undefined;
}

// Where the name of a request lies under the link back, which lies over a corner
// of the map: how far down it has to go, and where it starts now.
function underLink(region) {
  const link = document.querySelector(".everything a")?.getBoundingClientRect();
  const name = region.querySelector("h2 > a").getBoundingClientRect();
  if (!link || name.left >= link.right || link.left >= name.right || name.top >= link.bottom || link.top >= name.bottom) {
    return undefined;
  }
  return {by: link.bottom + 4 - name.top, top: name.top};
}

// Goes to a request, so that it fills the map. What was tapped there, if
// anything, is then seen beside the inspector.
function visit(root, tapped) {
  if (!arranged) return;
  settle();
  const {canvas, viewport, regions} = scene;
  const from = getComputedStyle(canvas).transform;
  const before = viewport.scrollTop;
  // Its names and things are put out first, to count what they add.
  closeIn({scale: 1, x: 0, y: 0, root});
  const {left, right, top, bottom} = extents.get(root);
  const seen = room(viewport);
  const all = Math.min(most(), seen.width / (right - left), seen.height / (bottom - top));
  // At least to the size at which everything has its name.
  let scale = Math.max(1, all);
  let [x, y] = [(left + right) / 2, (top + bottom) / 2];
  const {region, own} = regions.find(one => one.root === root);
  // Where not all of it can be seen at that size, the tasks are in the middle
  // from side to side, as far as that leaves all of the title in the window.
  if (all < 1) {
    const places = own.map(point => point.x);
    const title = arranged.centres.get(root).x;
    const slack = Math.max(0, (seen.width - region.querySelector("h2").offsetWidth) / 2 - 4);
    x = Math.max(title - slack, Math.min(title + slack, (Math.min(...places) + Math.max(...places)) / 2));
  }
  let under;
  for (let tries = 4; ; tries--) {
    look(scale, viewport.scrollLeft + seen.width / 2 - x * scale, viewport.scrollTop + seen.height / 2 - y * scale, root);
    // A name that the link back would lie on stands below it.
    under = underLink(region);
    if (!under || !tries || scale === 1) break;
    // Where that puts the lowest step past the window, the request is looked at
    // less closely, as far as that goes.
    const lowest = canvas.getBoundingClientRect().top +
      Math.max(...covered({region, own}).map(box => box.bottom)) * view.scale;
    const over = lowest + under.by + 4 - Math.min(viewport.getBoundingClientRect().bottom, innerHeight);
    if (over <= 0) break;
    scale = Math.max(1, .99 * scale * (1 - over / (lowest - under.top)));
    // From full size, so that coming less close is not taken for the way back.
    closeIn({scale: 1, x: 0, y: 0, root});
  }
  // Where not all of it fits, the title stands at the top of the window, below
  // the link back, and the rest follows below it. A name that the link back
  // would lie on stands below it too.
  const link = document.querySelector(".everything a")?.getBoundingClientRect();
  const frame = viewport.getBoundingClientRect();
  const head = region.querySelector("h2").getBoundingClientRect().top;
  const by = all < 1 ? (link ? link.bottom + 4 : frame.top) - head : under?.by;
  if (by !== undefined) {
    // The map may then be moved so far down that the title is clear of the link,
    // and no farther: the padding of the window, and what is drawn above the
    // title, already take some of that room.
    const drawn = canvas.getBoundingClientRect().top;
    const inside = drawn - view.y + viewport.scrollTop; // Below that padding.
    const above = head - drawn - reached().top * view.scale;
    view = {...view, lower: Math.max(0, (link ? link.bottom + 4 - inside : 0) - above)};
    look(view.scale, view.x, view.y + by, root);
  }
  if (tapped) reveal(tapped);
  // A map that is not made larger is no longer scrolled.
  glide(scale === 1 ? `translate(0px, ${-before}px) ${from === "none" ? "" : from}` : from);
}

// Moves the map, smoothly, as far as it takes for a shape, and the name below
// it, to be seen beside the inspector.
function reveal(shape) {
  // Farther out, all of the map is beside the inspector or under it as it stands.
  if (!inspected() || farther()) return;
  settle();
  const aside = inspector();
  const parts = [shape.querySelector(".shape") ?? shape, shape.querySelector("strong")]
    .map(part => part?.getBoundingClientRect()).filter(part => part && part.width > 1);
  if (!parts.length) return;
  const least = side => Math.min(...parts.map(part => part[side]));
  const most = side => Math.max(...parts.map(part => part[side]));
  const box = new DOMRect(least("left"), least("top"), most("right") - least("left"), most("bottom") - least("top"));
  // A shape that is still on its way is measured where it goes, not where it is.
  const moving = shape.closest(".point, .hex");
  const [offX = 0, offY = 0] = moving ? getComputedStyle(moving).translate.split(" ").map(part => parseFloat(part) || 0) : [];
  box.x -= offX * view.scale;
  box.y -= offY * view.scale;
  const frame = scene.viewport.getBoundingClientRect();
  const beside = aside.offsetWidth < innerWidth;
  const right = beside ? Math.min(frame.right, innerWidth - aside.offsetWidth) : frame.right;
  const bottom = beside ? frame.bottom : Math.min(frame.bottom, innerHeight - aside.offsetHeight);
  const by = (from, to, low, high) => to > high - 8 ? high - 8 - to : from < low + 8 ? low + 8 - from : 0;
  const across = by(box.left, box.right, frame.left, right);
  const down = by(box.top, box.bottom, frame.top, bottom);
  if (!across && !down) return;
  const from = transformed(view);
  closeIn({...view, x: view.x + across, y: view.y + down});
  glide(from);
}

// The room has changed: the window.
function resize() {
  if (!scene?.canvas.isConnected) return;
  const {width, height} = room(scene.viewport);
  if (!width || !height) return;
  // Looking closer keeps the places and the scale, until the window is turned or
  // gets another width. Where there is more room than the map covers, as when a
  // phone's bars slide away, that room stays empty.
  if (closer()) {
    if (innerWidth !== view.window) {
      back();
      revealChosen();
    }
    // Beside the inspector it stays where what is selected is seen.
    else if (inspected()) return;
    // A map that was moved, also without being made larger, stays on what is drawn.
    else if (magnified() || view.x || view.y) look(view.scale, view.x, view.y, view.root);
    return;
  }
  if (unplaced || width !== arranged.width || height !== arranged.height) {
    place();
    revealChosen();
  }
}
// In another room, what is selected may have come under the inspector.
function revealChosen() {
  const chosen = scene.canvas.querySelector(".point.chosen, .hex.chosen, .region.near .thing.chosen");
  if (chosen) reveal(chosen);
}
const watching = new ResizeObserver(resize);

// A point of light runs along a line, with a short trail that fades behind it,
// and what it reaches glows.
function pulse(group, path, to) {
  const route = 'path("' + path.getAttribute("d") + '")';
  for (let i = 5; i >= 0; i--) {
    const light = svg("circle", {r: 6 * (1 - i * .12), class: i ? "trail" : "pulse"});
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
  // A new reading brings an inspector of its own, which the one that stands replaces.
  if (inspector()) world.querySelector(".map-layout aside")?.remove();
  const within = !!inspector()?.contains(document.activeElement);
  dress(world);
  const facts = new Map([...world.querySelectorAll(".point:not(.known), .unseen")]
    .map(read).map(fact => [fact.task, fact]));
  const canvas = world.querySelector(".canvas");
  if (!canvas) {
    expired ||= selected !== undefined;
    selected = confirming = said = undefined;
    previous = facts;
    arranged = scene = undefined;
    view = whole;
    away = 1;
    stood.clear();
    watching.disconnect();
    // The next map comes with its legend closed.
    legend = false;
    legendAt = 0;
    document.dispatchEvent(new Event("panel")); // No panel is left.
    refocus(world.querySelector(".nothing"));
    // The inspector is gone, and with it what had the keyboard there.
    if (within) world.querySelector(".nothing")?.focus({preventScroll: true});
    return;
  }
  const layout = canvas.closest(".map-layout");
  if (!inspector()) {
    const aside = layout.querySelector("aside");
    aside.classList.add("closed"); // Only a click or a tap opens it.
    document.body.append(aside);
  }
  const key = layout.querySelector(".key");
  key.open = legend;
  key.querySelector(".legend").scrollTop = legendAt;
  key.ontoggle = () => {
    legend = key.open;
    if (!key.open) {
      document.dispatchEvent(new Event("panel"));
      return;
    }
    // Only one panel is open at a time.
    document.querySelector("header :popover-open")?.hidePopover();
    if (inspected()) dismiss();
    document.dispatchEvent(new Event("panel"));
  };
  const inspect = document.getElementById("inspect");
  const viewport = canvas.parentElement;
  const links = new Map();
  const regions = [...canvas.querySelectorAll(".region")].map(region => ({region, root: region.dataset.root,
    ended: !!region.dataset.ended, branch: Number(region.dataset.branch ?? 0),
    // The word of a held or marked request stands below its name, as part of a
    // long one.
    long: region.classList.toggle("long", region.querySelector("h2 a").firstChild.textContent.length > 10 ||
      !!region.querySelector("h2 :is(.held, .stands)")),
    notes: region.querySelectorAll("h2 :is(.held, .stands, .left-out, .more)").length,
    own: [...region.querySelectorAll(".point")].map(read).sort((a, b) => a.order - b.order),
    things: [...region.querySelectorAll(".thing")].map(node => ({node, task: node.dataset.thing,
      beside: node.dataset.beside, made: node.dataset.made,
      used: [...node.querySelectorAll("[data-used]")].map(({dataset}) => dataset.used)}))}));
  const things = new Map(regions.flatMap(region => region.things).map(thing => [thing.task, thing]));
  const points = new Map();
  for (const {region, root, own} of regions) {
    for (const point of own) {
      Object.assign(point, {region, root});
      point.node.querySelector(".shape b").textContent = point.node.dataset.blocked ? "‖" : symbols[point.look];
      if (point.age !== undefined) fade(point.node);
      point.node.classList.add("placed");
      points.set(point.task, point);
    }
  }
  canvas.querySelectorAll(".wires > *, .hex").forEach(old => old.remove());
  // The links to the ends of the branches, in the order of the rows.
  const body = [...canvas.querySelectorAll(".branches a[data-number]")];
  const goal = canvas.querySelector(".branches .goal");
  scene = {canvas, viewport, regions, links, body, goal};
  // What the panel can show of the plan: the center, and then each end.
  const parts = new Map([...(goal ? [["plan:0", goal]] : []), ...body.map(link => [rowID(link), link])]);
  // A reading of an older server has no words for it, and its links stay links.
  const panels = new Map([...parts].filter(([, link]) => link.parentElement.querySelector("template")));
  // Whether this reading cannot say what a part of the plan holds: it could not
  // read the plan, or comes from an older server. What the inspector shows of it
  // stays as it is, and the next good reading goes on with it. A row that a read
  // order no longer has is gone.
  const unsaid = id => ofPlan(id) && !points.has(id) &&
    (panels.has(id) ? !!panels.get(id).dataset.unread : !body.length || parts.has(id));
  const pinned = new URL(location).searchParams.get("id") ??
    canvas.querySelector("[data-selected]")?.dataset.task;

  // The address names what is selected, and a task that it belongs to, so that the server goes on sending its
  // request even after that one has left the overview.
  function remember(id) {
    const edge = links.get(id);
    const url = new URL(location);
    // The plan belongs to no task.
    if (panels.has(id)) {
      url.searchParams.delete("id");
      url.hash = fragment(id);
      history.replaceState(history.state, "", url);
      return;
    }
    const near = [edge?.to, edge?.from, points.get(id), points.get(things.get(id)?.beside)]
      .find(point => point && !point.item) ??
      [...points.values()].find(point => point.given.has(id) || point.stored.has(id));
    url.searchParams.set("id", near.task);
    url.hash = near.task === id ? "" : fragment(id);
    history.replaceState(history.state, "", url); // The entry may be that of an open panel.
  }
  const anchor = id => panels.get(id) ?? points.get(id)?.node.querySelector("a") ??
    things.get(id)?.node.querySelector("a") ?? links.get(id).element;
  const drawn = id => panels.has(id) || points.has(id) || links.has(id) || things.has(id);
  function choose(id) {
    if (!drawn(id)) return;
    selected = id;
    awaited = undefined;
    asked = true;
    expired = false;
    const first = !inspected();
    if (first) {
      if (key.open) key.open = legend = false;
      document.querySelector("header :popover-open")?.hidePopover();
    }
    inspector().classList.remove("closed");
    // What had left the map is back while it is selected.
    if (arranged?.rest?.size) place();
    if (!panels.has(id)) remember(id);
    render();
    if (first) {
      openedFor = id;
      inspector().querySelector('[data-panel="close"]').focus({preventScroll: true});
    }
    reveal(anchor(id));
    document.dispatchEvent(new Event("panel"));
    // The plan is named only in the entry of the open panel, so that the one
    // below it does not open it again once it was closed.
    if (panels.has(id)) remember(id);
  }
  dismiss = () => {
    const within = inspector().contains(document.activeElement);
    inspector().classList.add("closed");
    const was = selected ?? openedFor;
    selected = undefined;
    expired = true;
    asked = false;
    const url = new URL(location);
    url.searchParams.delete("id");
    url.hash = "";
    history.replaceState(history.state, "", url);
    render();
    if (within && drawn(was)) anchor(was).focus({preventScroll: true});
    // The whole map that made room goes back where it was.
    if (!magnified() && !farther()) back();
    document.dispatchEvent(new Event("panel"));
  };
  function show(node) {
    const box = node.getBoundingClientRect();
    const frame = viewport.getBoundingClientRect();
    const down = box.top + box.height / 2 - frame.top - frame.height / 2;
    if (closer()) {
      look(view.scale, view.x + frame.left + frame.width / 2 - box.left - box.width / 2, view.y - down, view.root);
    } else {
      viewport.scrollTop += down;
    }
  }
  // A link that acts as a button and selects something on the map.
  function pressable(node, id) {
    node.setAttribute("role", "button");
    node.onclick = event => {
      event.preventDefault();
      // From farther out, the map comes back first, so that what is selected can
      // be brought beside the panel. A tap or click on a shape goes to its
      // request, which brings the map back by itself.
      if (farther() && !(event.detail && node.closest(".region .point, .region .hex"))) travel(1);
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
      if (!drawn(id)) return; // Its words stayed from an earlier reading.
      // What is gone to from the inspector is seen on the whole map.
      if (farther()) travel(1);
      choose(id);
      const target = anchor(id);
      target.focus({preventScroll: true});
      show(target);
      reveal(target);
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

  // What the inspector says is written anew only when it says something else, so
  // that text which is selected in it stays selected.
  function render() {
    const into = element("div");
    write(into);
    // What is selected gets the room for its name first.
    if (scene && !unplaced) label();
    if (inspect.shows === selected && unsaid(selected)) {
      // Its links lead on through what this reading draws.
      for (const a of inspect.querySelectorAll('a[href^="#"]')) {
        a.onclick = pointer(unfragment(a.getAttribute("href")), "").onclick;
      }
      return;
    }
    inspect.shows = selected;
    const made = [...into.querySelectorAll("a")];
    const shown = [...inspect.querySelectorAll("a")];
    if (inspect.written === into.innerHTML) {
      shown.forEach((a, i) => a.onclick = made[i].onclick);
      return;
    }
    const had = shown.find(a => a === document.activeElement);
    const button = inspect.contains(document.activeElement) && document.activeElement.matches(".steer button")
      ? document.activeElement.value : undefined;
    inspect.written = into.innerHTML;
    // What the reader opened in the panel stays open.
    const unfolded = new Set([...inspect.querySelectorAll("details[open] > summary")].map(s => s.textContent));
    inspect.replaceChildren(...into.childNodes);
    for (const summary of inspect.querySelectorAll("summary")) {
      if (unfolded.has(summary.textContent)) summary.parentElement.open = true;
    }
    if (had) {
      // Something new may stand before the link that had the keyboard, so it is
      // found by what it is, not by where it was. Its words may change.
      const leads = a => a.getAttribute("href") === had.getAttribute("href");
      const says = a => leads(a) && a.textContent === had.textContent;
      const again = is => made.filter(is)[shown.filter(is).indexOf(had)];
      // A link that is gone leaves the keyboard on the one that closes the inspector.
      (again(says) ?? again(leads) ?? inspector().querySelector('[data-panel="close"]')).focus({preventScroll: true});
    }
    if (button) inspect.querySelector(`.steer button[value="${button}"]`)?.focus({preventScroll: true});
    localize();
  }
  function write(into) {
    const chosen = points.get(selected);
    // What a question holds up mostly waits, and so is not on the map.
    const held = chosen?.look === "asks" ? heldUp(facts, selected) : new Set();
    for (const point of points.values()) {
      const current = point.task === selected;
      // A question is a link to For you, not a button.
      if (point.look !== "asks") point.node.querySelector("a").setAttribute("aria-pressed", current);
      point.node.classList.toggle("chosen", current);
      // Chosen by the reader, not by the map: seen also where its request stepped back.
      point.node.classList.toggle("picked", current && asked);
      point.node.classList.toggle("held", held.has(point.task));
      if (current) {
        into.append(point.node.querySelector("template").content.cloneNode(true));
        const line = point.item ? undefined : placeInPlan(point.region);
        if (line) into.prepend(line); // Seen without scrolling the panel.
      }
    }
    markPlan();
    for (const [id, link] of panels) {
      if (id === selected) {
        link.setAttribute("aria-current", "true");
        into.append(link.parentElement.querySelector("template").content.cloneNode(true));
      } else {
        link.removeAttribute("aria-current");
      }
    }
    // Selecting something else drops what was asked for and said.
    if (confirming !== selected) confirming = undefined;
    if (said?.task !== selected) said = undefined;
    const form = into.querySelector("form.steer");
    if (form && confirming !== undefined) form.querySelector('[value="cancel"]').hidden = false;
    if (said) {
      const words = paragraph(said.text);
      words.className = "said";
      // A request that ended meanwhile has no form left.
      if (form) form.after(words);
      else into.prepend(words);
    }
    // A line of the story whose task is on the map selects it there.
    for (const a of into.querySelectorAll("a[data-go]")) {
      if (points.has(a.dataset.go)) a.replaceWith(pointer(a.dataset.go, a.textContent));
    }
    for (const {task, node} of things.values()) {
      node.querySelector("a").setAttribute("aria-pressed", task === selected);
      node.classList.toggle("chosen", task === selected);
      if (task === selected) into.append(node.querySelector("template").content.cloneNode(true));
    }
    for (const [id, link] of links) {
      link.element.setAttribute("aria-pressed", id === selected);
      const touched = id === selected || link.from.task === selected || link.to.task === selected;
      link.element.classList.toggle("chosen", touched);
      link.element.classList.toggle("picked", touched && asked);
      link.hex?.classList.toggle("picked", id === selected && asked);
      // Only what is waited for is marked: a submission holds nothing up.
      link.element.classList.toggle("held", link.kind !== "child" &&
        held.has(link.to.task) && (held.has(link.from.task) || link.from.task === selected));
    }
    if (selected === undefined) {
      into.textContent = "Open a task for its attempts and history, or knowledge for its contents.";
      return;
    }
    // All that these say is written above.
    if (things.has(selected) || panels.has(selected) || unsaid(selected)) return;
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
      into.append(...ends, ...evidence(edge));
      return;
    }
    if (chosen.look === "asks") {
      into.append(element("h4", "Holds up"));
      if (!held.size) into.append(paragraph("No other recorded task waits for this answer."));
      for (const id of held) {
        if (points.has(id)) {
          into.append(pointer(id, id));
          continue;
        }
        const a = element("a", id, "details");
        a.href = "/task?id=" + encodeURIComponent(id);
        into.append(paragraph(a));
      }
    }
    const related = [...links].filter(([, link]) => link.from.task === selected || link.to.task === selected);
    if (related.length) into.append(element("h4", "Connections"));
    for (const [id, link] of related) {
      const outgoing = link.from.task === selected;
      const other = outgoing ? link.to : link.from;
      const forth = {child: "Child", input: "Supplies an input to", handoff: "Handed off to", stored: "Stored", given: "Given to"};
      const back = {child: "Parent", input: "Input from", handoff: "Took over from", reuse: "Reused",
        stored: "Stored by", given: "Was given"};
      const name = link.kind === "reuse" ? "view " + link.view : other.item ? other.name : other.task.split("/").pop();
      const a = pointer(id, (outgoing ? forth : back)[link.kind] + " · " + name);
      a.title = link.label;
      into.append(a);
    }
    const same = [...points.values()].filter(other => other.item && other.item === chosen.item && other !== chosen);
    if (same.length) into.append(element("h4", "Also on this map"));
    for (const other of same) into.append(pointer(other.task, other.words + " in " + other.root));
  }

  // The row of the plan that a request was chosen for, which leads to that row.
  // Where that is not known, nothing is said of it.
  function placeInPlan(region) {
    const end = body[region.dataset.branch - 1];
    const id = end && rowID(end);
    const link = panels.get(id);
    if (link) {
      const row = link.parentElement.querySelector("template").content.querySelector("h3").textContent;
      return paragraph("Row of the plan: ", pointer(id, row));
    }
    return region.dataset.unplaced ? paragraph("No recorded place in the plan") : undefined;
  }

  // A tap, a click or Enter on the center or an end opens it here. From farther
  // out a tap on the body opens the center, and the map stays there.
  for (const [id, link] of panels) {
    link.onclick = event => {
      if (event.ctrlKey || event.metaKey || event.shiftKey) return;
      event.preventDefault();
      choose(farther() && event.detail ? "plan:0" : id);
    };
  }
  if (panels.has("plan:0")) scene.openGoal = () => choose("plan:0");
  scene.rename = () => {
    if (panels.has(selected)) remember(selected);
  };

  const wires = canvas.querySelector(".wires");
  const news = []; // The lines that changed since the last reading.
  function wire(id, from, to, kind, changed, more) {
    const label = from.said + " " + relations[kind] + " " + to.said;
    const group = svg("a", {href: fragment(id), "aria-label": label});
    group.classList.add(kind);
    group.dataset.of = to.root;
    // A line into work that waits is dim.
    if (to.look === "dim" || to.look === "asks") group.classList.add("waiting");
    // A task that takes a value from a sibling is joined to its family by that
    // line, so the line from its owner steps back.
    if (kind === "child" && to.inputs.size) group.classList.add("implied");
    const path = svg("path", {});
    const hit = svg("path", {class: "hit"});
    group.append(hit, path);
    const head = kind === "reuse" ? undefined : svg("path", {class: "head", d: "M-9 -5l10 5-10 5 3-5z"});
    if (head) group.append(head);
    const title = svg("title", {});
    // What the pointer shows is on the map, and so has no identifier.
    title.textContent = from.plain + " " + relations[kind] + " " + to.plain;
    group.append(title);
    const link = {from, to, kind, element: group, paths: [hit, path], head, label, description: relations[kind], ...more};
    links.set(id, link);
    pressable(group, id);
    wires.append(group);
    if (live && changed) news.push({group, path, to});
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
      const id = "reuse:" + point.task;
      const hex = element("a", "v" + point.reused, "hex");
      hex.href = fragment(id);
      hex.setAttribute("aria-label", "Stored view " + point.reused + ", reused by " + point.task);
      point.region.append(pressable(hex, id));
      const view = "view " + point.reused;
      wire(id, {plain: view, said: view}, point, "reuse", before ? !before.reused : known,
        {view: point.reused, hex});
    }
    // Selecting a question leads to its decision.
    if (point.look !== "asks") pressable(point.node.querySelector("a"), point.task);
  }
  for (const {task, node} of things.values()) pressable(node.querySelector("a"), task);
  previous = facts;
  rewrite = render;
  // The request that was gone to has ended, or is gone.
  const seen = regions.find(region => region.root === view.root);
  const from = view.root !== undefined && (!seen || (seen.ended && !view.ended)) ? transformed(view) : undefined;
  if (from) view = whole;
  place();
  if (from) glide(from);
  watching.disconnect();
  watching.observe(viewport);
  for (const {group, path, to} of news) {
    if (reduced.matches) {
      group.classList.add("changed");
      to.node.classList.add("changed");
    } else {
      pulse(group, path, to);
    }
  }

  const hash = unfragment(location.hash);
  const named = panels.has(hash) || links.has(hash) || things.has(hash) || !!points.get(hash)?.item;
  // Nothing takes the place of a selection that left the map, or of a task that
  // the address names and the map does not show.
  expired ||= selected !== undefined && !drawn(selected) && !unsaid(selected);
  selected = expired ? undefined
    : unsaid(selected) ? selected
    : named ? hash
    : points.has(pinned) ? pinned
    : pinned ? undefined
    : (canvas.querySelector('[data-look="asks"].point') ?? canvas.querySelector(".point"))?.dataset.task;
  // An inspector that shows nothing does not hold the map closer.
  if (selected === undefined) asked = false;
  // A fragment that names nothing on the map is left alone.
  if (selected !== undefined && drawn(selected) && (!location.hash || named)) remember(selected);
  render();
  refocus(viewport);
  // What is selected may be far down the map. Later, the reader decides where to look.
  // The plan that the address names opens again. That waits for the other
  // scripts, of which one gives an open panel its entry of the history.
  if (hash === awaited && panels.has(hash)) {
    awaited = undefined;
    const open = () => {
      if (!history.state?.panel) history.replaceState(history.state, "", location.pathname + location.search);
      choose(hash);
    };
    if (loading) addEventListener("DOMContentLoaded", open, {once: true});
    else open();
  } else if (!opened && drawn(selected)) show(anchor(selected));
  opened = true;
  // A question that arrives moves the link back down, which may then lie on the
  // name of the request that was gone to. It is then gone to anew.
  const followed = regions.find(region => region.root === view.root);
  if (!waited && world.querySelector("#waits") && closer() && followed && underLink(followed.region)) {
    visit(view.root);
    revealChosen();
  }
}

// The first tap on "Stop this request" only shows the button that does it. That
// one stands elsewhere, so that a double tap does not reach it.
document.addEventListener("click", event => {
  if (!event.target.closest?.("#inspect [data-stop]")) return;
  confirming = selected;
  rewrite();
  document.querySelector('#inspect .steer [value="cancel"]')?.scrollIntoView({block: "nearest"});
});
// What is done with a request is sent from here, so that a lost answer is said in
// the panel. Only a person sends it again. What is recorded is then read anew.
document.addEventListener("submit", async event => {
  const form = event.target;
  if (!form.matches("#inspect form.steer")) return;
  event.preventDefault();
  if (acting) return;
  const body = new URLSearchParams(new FormData(form, event.submitter));
  const task = selected;
  const say = text => {
    if (selected !== task) return;
    said = text ? {task, text} : undefined;
    rewrite();
  };
  acting = true;
  confirming = undefined;
  say("Sending…");
  let text = "Den did not confirm this, so the act may not have been taken. Trying again is safe. " +
    "This panel shows what is recorded once Den is read again.";
  try {
    const answer = await fetch(form.getAttribute("action"), {
      method: "POST", mode: "same-origin", body, signal: AbortSignal.timeout(15000),
    });
    if (answer.ok) text = "";
    else if (answer.status < 500) text = "Den did not take this. " + await answer.text();
  } catch {
    // A timeout and a lost reply are both uncertain.
  }
  acting = false;
  say(text);
  refresh();
});

draw(false);
// A panel that was opened while the entry of the last one was being left gets
// its own entry only now, from bar.js, and is named there.
addEventListener("popstate", () => setTimeout(() => history.state?.panel && scene?.rename?.()));
document.addEventListener("pagereplace", () => {
  waited = !!document.querySelector(".world #waits");
  focused = document.activeElement?.closest(".map-layout, .nothing") ? document.activeElement : null;
  scrolled = scene?.viewport.scrollTop ?? 0;
  legendAt = document.querySelector(".map-layout .legend")?.scrollTop ?? 0;
});
document.addEventListener("pagechange", () => draw(!document.body.classList.contains("old")));
document.addEventListener("stale", still);
// A reading in which only ages changed leaves the map as it is laid out.
document.addEventListener("aged", () => document.querySelectorAll("[data-age]").forEach(fade));
reduced.addEventListener("change", still);
document.addEventListener("click", event => {
  const control = event.target.closest?.("[data-panel]");
  if (!control) return;
  event.preventDefault();
  dismiss();
});
// Going back closes a panel, which bar.js says.
document.addEventListener("shut", () => shut());
// Opening the menu or the box of a request closes what lies over the map.
document.addEventListener("toggle", event => {
  if (event.newState === "open" && event.target.matches("header [popover]")) shut();
}, true);
// A pull downwards on the head of the inspector closes it, where it is at the bottom.
let pulled;
document.addEventListener("pointerdown", event => {
  const head = event.pointerType === "touch" && event.target.closest?.("body > aside h2");
  pulled = head && head.parentElement.offsetWidth >= innerWidth ? event.clientY : undefined;
});
document.addEventListener("pointerup", event => {
  if (pulled !== undefined && event.clientY - pulled > 40) dismiss();
  pulled = undefined;
});
document.addEventListener("click", event => {
  if (!scene || !event.target.closest?.("[data-everything]")) return;
  event.preventDefault();
  back();
  // The link is gone, and the keyboard goes to the map.
  scene.viewport.focus({preventScroll: true});
});
// Without a pointer, - on the map goes to the farthest view, and + comes back.
// With Ctrl or Command the keys stay the browser's own, and in a field they are text.
document.addEventListener("keydown", event => {
  if (!scene || event.ctrlKey || event.metaKey || event.altKey) return;
  if (event.target !== document.body && !event.target.closest?.(".viewport")) return;
  if (event.key === "-" && away > farthest) {
    if (closer()) back();
    travel(farthest);
  } else if ((event.key === "+" || event.key === "=") && farther()) travel(1);
});
// A tap on a request, or its name, goes to it, and one on empty space goes back.
// A task and a line are links of their own.
document.addEventListener("click", event => {
  if (!scene || !event.target.closest?.(".viewport")) return;
  // The word beside a name leads to its own page.
  const name = event.target.closest(".region h2 > a:first-child");
  if (name) {
    // Held with a key, it opens its task as any link does.
    if (event.ctrlKey || event.metaKey || event.shiftKey) return;
    event.preventDefault();
    visit(name.closest(".region").dataset.root);
    return;
  }
  if (event.target.closest("a")) return;
  settle();
  const box = scene.canvas.getBoundingClientRect();
  const drawnAt = view.scale * away;
  const point = new DOMPoint((event.clientX - box.left) / drawnAt, (event.clientY - box.top) / drawnAt);
  // From farther out, a tap on the body of the project opens its center.
  const core = farther() && scene.openGoal && arranged.core;
  if (core && Math.hypot(point.x - core.x, point.y - core.y) <= core.r) {
    scene.openGoal();
    return;
  }
  // With a panel open, a click on empty space only closes it.
  if (shut()) return;
  // A request is where its outline is drawn. One that stepped back gives way.
  const drawn = [...scene.canvas.querySelectorAll(".outlines path:not(.gone)")]
    .sort((a, b) => a.classList.contains("aside") - b.classList.contains("aside"))
    .find(path => path.isPointInFill(point));
  if (drawn) visit(drawn.dataset.of);
  else back();
});

// The fingers, or the pointer, that are down on the map.
const fingers = new Map();
// A wheel, or a finger, that begins on the words that nothing runs is on the map.
const mapAndWords = ".viewport, .idle";
let dragged = false; // Whether they moved the map, so that lifting one is no tap.
// The point between the first two, and how far they are apart.
function between() {
  const [a, b = a] = fingers.values();
  return {x: (a.x + b.x) / 2, y: (a.y + b.y) / 2, apart: Math.hypot(a.x - b.x, a.y - b.y)};
}
document.addEventListener("pointerdown", event => {
  // The first finger down: any other that was not seen to lift is gone.
  if (event.isPrimary) {
    fingers.clear();
    dragged = false;
  }
  // A mouse that is dragged over those words selects them.
  const on = event.pointerType === "touch" ? mapAndWords : ".viewport";
  if (!scene || event.button !== 0 || !event.target.closest?.(on)) return;
  const [x, y] = [event.clientX, event.clientY];
  fingers.set(event.pointerId, {x, y, fromX: x, fromY: y});
  if (fingers.size > 1) {
    dragged = true;
    pinch = {out: fingers.size === 2 && !closer()};
  }
});
document.addEventListener("pointermove", event => {
  const finger = fingers.get(event.pointerId);
  if (!finger || !scene) return;
  if (!event.buttons) {
    fingers.delete(event.pointerId);
    return;
  }
  const before = between();
  Object.assign(finger, {x: event.clientX, y: event.clientY});
  const now = between();
  if (fingers.size > 1) {
    const by = before.apart ? now.apart / before.apart : 1;
    if (recede(pinch, by)) return;
    zoom(by, before.x, before.y, now.x - before.x, now.y - before.y);
  } else if (dragged || Math.hypot(finger.x - finger.fromX, finger.y - finger.fromY) > 8) {
    // A drag is no click, also where it moves nothing.
    dragged = true;
    if (!closer()) {
      // The whole map gives a little, so that one feels that all of it is there.
      const give = by => Math.max(-24, Math.min(24, by / 4));
      scene.canvas.style.translate = `${give(finger.x - finger.fromX)}px ${give(finger.y - finger.fromY)}px`;
      return;
    }
    settle();
    look(view.scale, view.x + now.x - before.x, view.y + now.y - before.y);
  }
});
for (const type of ["pointerup", "pointercancel"]) {
  document.addEventListener(type, event => {
    // Lifting one of two fingers ends their zoom.
    if (fingers.delete(event.pointerId)) {
      if (fingers.size === 1) endZoom();
      if (pinch) pinch.out = false;
    }
    const from = scene?.canvas.style.translate;
    if (!from) return;
    scene.canvas.style.translate = "";
    if (!reduced.matches) scene.canvas.animate({translate: [from, "none"]}, {duration: 300, easing: "ease-out", id: "move"});
  });
}
// A page that the browser shows again, as it was kept, has no finger on it, and
// a reading that waited for them comes in.
addEventListener("pageshow", event => {
  if (!event.persisted) return;
  fingers.clear();
  dragged = false;
  if (scene) scene.canvas.style.translate = "";
  endZoom();
});
// A click from the keyboard has no count, and is never the end of a drag.
document.addEventListener("click", event => {
  if (!dragged || !event.detail) return;
  dragged = false;
  event.preventDefault();
  event.stopPropagation();
}, true);
// On a map that is drawn smaller, a tap or click on a shape goes to its request
// and opens the inspector for it. A question still leads to For you, and the
// keyboard only selects.
document.addEventListener("click", event => {
  if (!scene || (view.scale >= 1 && !farther()) || !event.detail || event.defaultPrevented) return;
  const shape = event.target.closest?.(".region .point:not(.asks), .region .hex");
  if (!shape) return;
  event.preventDefault();
  event.stopPropagation();
  // The link of the shape selects it, as it does on any other map.
  const link = shape.matches(".hex") ? shape : shape.querySelector("a");
  link.onclick(event);
  visit(shape.closest(".region").dataset.root, link);
}, true);
// The browser neither scrolls, loads anew nor magnifies under a finger on the map.
document.addEventListener("touchmove", event => {
  if (event.cancelable && event.target.closest?.(".viewport")) event.preventDefault();
}, {passive: false});
// The wheel zooms, as does a trackpad's pinch, which arrives as a wheel with
// Ctrl. The page never scrolls under the map.
document.addEventListener("wheel", event => {
  if (!scene || !event.target.closest?.(mapAndWords)) return;
  event.preventDefault();
  if (!event.deltaY) return;
  // One notch of a mouse wheel is a step, and not the whole way.
  const turn = Math.max(-25, Math.min(25, event.deltaY * (event.deltaMode ? 16 : 1)));
  const factor = Math.exp(-turn / 100);
  clearTimeout(turning?.timer);
  turning ??= {out: !closer()};
  turning.timer = setTimeout(endTurn, linger);
  if (!recede(turning, factor)) zoom(factor, event.clientX, event.clientY);
}, {passive: false});

// Each of these starts the wait anew.
function wake() {
  clearTimeout(idle);
  if (closer() || farther()) idle = setTimeout(rest, patient);
}
for (const type of ["pointerdown", "pointermove", "keydown", "wheel", "touchmove"]) {
  document.addEventListener(type, wake, {capture: true, passive: true});
}
// Something is selected in the inspector once the reader selected it, until it
// leaves the map, or the inspector is closed. What the map selects by itself does
// not count.
const inspecting = () => asked;
// The wait is over. While something is selected, it starts again, since a new
// reading may clear the selection.
function rest() {
  if ((!closer() && !farther()) || !scene) return;
  // Nor does it end under two fingers, which may lie still.
  if (inspecting() || fingers.size > 1) wake();
  else back();
}
document.addEventListener("keydown", event => {
  // An open panel of the browser, of the header or the corner, takes Escape for itself.
  if (event.key === "Escape" && scene && !document.querySelector("[popover]:popover-open") && !shut()) back();
});

// A link that acts as a button also answers the space bar.
document.addEventListener("keydown", event => {
  const button = event.target.closest?.('[role="button"]');
  if (event.key !== " " || !button) return;
  event.preventDefault();
  button.dispatchEvent(new MouseEvent("click", {bubbles: true, cancelable: true}));
});

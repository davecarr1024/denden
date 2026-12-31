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

// The task that the address named when the page was opened.
const sought = new URL(location).searchParams.get("id");
let arranged; // How the map was last arranged.
let stood = new Map(); // Where each shape was last put, to move it from there.
let scene; // What is drawn, to place it anew in another room.
// The tasks at the last drawing, shown or not, to tell what has changed since then.
let previous = new Map();
let selected;
let expired = false; // Whether what was selected left the map.
let focused; // What on the map had the keyboard before the page was replaced.
let opened = false; // Whether the map has been shown.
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
  const strong = node.querySelector("strong")?.firstChild;
  const title = strong ? full(strong) : undefined;
  const twin = node.querySelector(".sr")?.textContent;
  const plain = item ? name : title;
  const said = !item && twin ? title + " (" + twin + ")" : plain;
  return {task, name, title, plain, said, item, order: Number(order), parent, handoff, complete, reused, submitted, look, inputs, given,
    stored, undrawn, words, age, node};
}

const hexWidth = size => Math.max(18, Math.round(size.shape * .6));

const lettered = 12.8; // The size of the letters of the name of a request.
const small = 10.9; // That of its counts and notes.
const readable = 9; // Smaller letters are not drawn on a map that is drawn smaller.
const ink = document.createElement("canvas").getContext("2d");
const measure = (text, size) => {
  ink.font = `700 ${size}px system-ui, sans-serif`;
  return ink.measureText(text).width;
};

// A text in at most as many lines of this width. What does not fit is cut after
// a whole word, and best where a phrase ends. It returns nothing if not even the
// first word fits.
function wrap(text, width, most, size) {
  const words = text.split(/\s+/).filter(Boolean);
  const lines = parts => {
    let count = 1, line = "", wide = 0;
    for (const word of parts) {
      const next = line ? line + " " + word : word;
      if (measure(next, size) <= width) {
        line = next;
      } else {
        if (!line || measure(word, size) > width) return undefined;
        count++;
        line = word;
      }
      wide = Math.max(wide, measure(line, size));
    }
    return count <= most ? {count, wide} : undefined;
  };
  const all = lines(words);
  if (all) return {...all, text, whole: true};
  for (let kept = words.length - 1; kept > 0; kept--) {
    if (!lines([...words.slice(0, kept - 1), words[kept - 1] + "…"])) continue;
    let end = kept;
    while (end > kept / 2 && !/[.,;:!?)–—]$/.test(words[end - 1])) end--;
    if (end <= kept / 2) end = kept;
    const cut = words.slice(0, end).join(" ").replace(/[ .,;:!?–—]+$/, "") + "…";
    return {...lines(cut.split(" ")), text: cut, whole: false};
  }
}

// The words of a text node as the server sent them, also after they were cut.
const written = new WeakMap();
function full(node) {
  const was = written.get(node);
  if (was && was.shown === node.data) return was.full;
  written.set(node, {full: node.data, shown: node.data});
  return node.data;
}
function rewrite(node, text) {
  written.set(node, {full: full(node), shown: text});
  node.data = text;
}

// What stands beside or below the name of a request: its counts and its notes.
function beside(region, long) {
  const counts = region.querySelector(".counts").textContent.trim();
  const notes = [...region.querySelectorAll("h2 :is(.left-out, .more)")].map(note => note.textContent);
  const all = [counts, ...notes].filter(Boolean);
  return {wide: Math.max(0, ...all.map(text => measure(text, small))), tall: long ? 13 * all.length : 0};
}

// The blocks in which the name of a request can stand, from narrow to wide. It
// does not depend on the room of the map. A bare one holds no counts and notes.
// A short one has a single line, and only the narrowest is given.
function headings(region, long, bare, short) {
  const text = full(region.querySelector("h2 a").firstChild);
  const side = bare ? {wide: 0, tall: 0} : beside(region, long);
  const block = (wide, fit) => {
    const own = fit.count > 1 ? wide : fit.wide;
    return {wide, whole: fit.whole, w: (long ? Math.max(own, side.wide) : own + 6 + side.wide) + 8,
      h: fit.count * lettered * 1.2 + side.tall + 2};
  };
  const all = [116, 140, 170, 210].flatMap(wide => {
    const fit = wrap(text, wide, long && !short ? 3 : 1, lettered);
    return fit ? [block(wide, fit)] : [];
  });
  if (short && all.length) return [all[0]];
  const whole = all.filter(head => head.whole);
  if (whole.length) return whole;
  return all.length ? [all.at(-1)] : [block(116, {count: 1, wide: 108, whole: false})];
}

// The room that a shape takes. One that showed reuse has its mark beside it.
function footprint(point, level) {
  const size = sizes[level];
  const asks = point.look === "asks";
  const named = level < last || point.look === "lit" || point.look === "failed" || asks;
  // A question is larger than any other shape, and has room for its ring.
  const shape = asks ? Math.round(size.shape * 1.35) : size.shape;
  const ring = asks ? 6 : 0;
  let width = named ? Math.max(size.width, shape + 2 * ring) : shape + 4;
  if (point.reused) width = Math.max(width, size.shape * 1.5 + hexWidth(size));
  // A name that does not fit on one line takes a second.
  const second = named && !point.item && point.title.length * 7 > size.width ? 14 : 0;
  const height = (named ? size.height + shape - size.shape + second : shape + 4) + 2 * ring;
  return {named, shape, ring, width, height, item: !!point.item};
}

// The tasks of a request, around its middle. Each takes the free place that is
// near its owner and reaches the least from the middle, so that a family stays
// together and the request stays small. One that had a place keeps it while it is free. No shape
// stands further to a side than half the width of the map. A flat one, of more
// than 1, has its tasks side by side rather than one below another, which leaves
// more of the height to its name. One that had its tasks so far below the middle
// keeps them there, unless that costs more than a few pixels.
function cluster(own, level, half, old, heads, fixed, held, flat = 1, was) {
  const spots = new Map();
  // It is asked at very many places, and so makes no list of the spots each time.
  const free = (x, y, box) => {
    for (const other of spots.values()) {
      if (Math.abs(x - other.x) < (box.width + other.width) / 2 + gap &&
        Math.abs(y - other.y) < (box.height + other.height) / 2 + gap) return false;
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
    if (before && fixed) {
      // The middle of the shape stays, also where its words take other room.
      const lift = spot => spot.height / 2 - spot.ring - spot.shape / 2;
      spots.set(point.task, {...box, x: before.x, y: before.y - lift(before) + lift(box)});
    } else if (before && free(before.x, before.y, box) && Math.abs(before.x) + box.width / 2 <= half) {
      spots.set(point.task, {...box, x: before.x, y: before.y});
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
        const reach = Math.hypot(Math.abs(x) + box.width / 2, (Math.abs(y) + box.height / 2) * flat);
        const cost = reach + Math.hypot(x - owner.x, (y - owner.y) * flat);
        if ((!best || cost < best.cost) && free(x, y, box)) best = {x, y, cost};
      }
    }
    spots.set(point.task, {...box, x: best.x, y: best.y});
  }
  const all = [...spots.values()];
  // The outline holds every corner, also where it wavers inwards, and the whole
  // block of the name above the highest task. The tasks stand as far below the
  // middle as makes it smallest.
  const up = Math.max(...all.map(spot => spot.height / 2 - spot.y));
  const reach = drop => Math.max(...all.map(spot =>
    Math.hypot(Math.abs(spot.x) + spot.width / 2, Math.abs(spot.y + drop) + spot.height / 2) / .96));
  let best;
  for (const head of heads) {
    for (let drop = held ?? 0; drop <= (held ?? (up + head.h) / 2); drop += 4) {
      const radius = Math.max(reach(drop), Math.hypot(head.w / 2, up - drop + head.h + 3) / .95);
      // A count that changes a name's width by a little moves no task.
      const cost = radius - (drop === was ? 4 : 0);
      if (!best || cost < best.cost) best = {radius, drop, head, cost};
    }
  }
  if (best.radius <= half) {
    return {spots, round: true, rx: best.radius, ry: best.radius, drop: best.drop, head: best.head};
  }
  // One too wide for the map to be round takes its whole width.
  const head = heads.filter(one => one.w <= 2 * half - 16).at(-1) ?? heads[0];
  return {spots, round: false, rx: half + gap, drop: 0, head,
    ry: Math.max(...all.map(spot => Math.abs(spot.y) + spot.height / 2)) + head.h + 8};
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
  const held = made => hold && wanted.has(made.root) ? 1 : 0;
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
  for (const region of regions) {
    const {root, own} = region;
    // What had no room on the whole map waits for it.
    if (arranged.omitted.has(root)) continue;
    const was = arranged.radii.get(root);
    const at = was?.level ?? level;
    const less = was?.less ?? "heads";
    const made = {root, level: at, less,
      ...cluster(own, at, width / 2 - gap, was?.spots ?? new Map(), region[less], true, was?.drop)};
    radii.set(root, made);
    const centre = arranged.centres.get(root);
    if (!centre) {
      arrived.push(made);
      continue;
    }
    centres.set(root, centre);
    standing.push([made, centre]);
  }
  for (const [root, centre] of pack(arrived, width, Infinity, new Map(), false, standing)) centres.set(root, centre);
  // A request that grows may reach past any side of the map, which can then be
  // moved that far, and no farther than what is drawn now. A map that is
  // scrolled stays long enough to stay so.
  const all = [...radii].map(([root, {rx, ry}]) => ({...centres.get(root), rx, ry}));
  const left = Math.floor(Math.min(0, ...all.map(({x, rx}) => x - rx)));
  const wide = Math.ceil(Math.max(width, ...all.map(({x, rx}) => x + rx)));
  const top = Math.floor(Math.min(0, ...all.map(({y, ry}) => y - ry)));
  const seen = Math.max(scrolled, scene.viewport.scrollTop) + height;
  const tall = Math.ceil(Math.max(down, seen, ...all.map(({y, ry}) => y + ry)));
  return {...arranged, key: key(level), left, wide, top, tall, centres, radii,
    clusters: new Map([...radii].map(([root, {spots}]) => [root, spots]))};
}

// Where everything stands in a room of this size. The same shapes in the same
// room stay where they are. Else each stays as near as it can to where it was.
function arrange(regions, width, height) {
  // Which shapes are named matters only where not all of them are. The order of
  // the requests does not: one that ends is read after those that have not.
  const key = level => JSON.stringify([closer(), width, height, regions.map(({root, ended, heads, own}) => [root, ended,
    heads.map(head => [Math.round(head.w), head.h]), own.map(point => [point.task, point.look === "asks", point.title?.length,
      level === last && footprint(point, level)])]).sort(([a], [b]) => a < b ? -1 : 1)]);
  // What goes on has the top of the map, and alone decides how large it is drawn.
  // What has ended stands below it, at the smallest size, which it keeps when
  // nothing goes on.
  const going = regions.filter(region => !region.ended);
  const first = going.length ? going : regions;
  // The one that the reader came for by its address has that room before others.
  const came = ({own}) => own.some(point => point.task === sought);
  const later = regions.filter(region => !first.includes(region)).sort((a, b) => came(b) - came(a));
  if (arranged && key(arranged.level) === arranged.key) return arranged;
  if (closer()) return arranged = keepPlaces(regions, key);
  const same = arranged?.width === width && arranged.height === height;
  const wantedIn = (across, down) => new Map([...arranged?.centres ?? []].map(([root, {x, y}]) =>
    [root, {x: x * across / arranged.across, y: y * down / arranged.down}]));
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
    // Less than all of the name's block is named by "slim" or "short".
    const make = (region, at, half, flat, less = "heads") => ({root: region.root, level: at, less,
      ...cluster(region.own, at, half, kept ? arranged.clusters.get(region.root) ?? new Map() : new Map(), region[less],
        false, undefined, flat, kept ? arranged.radii.get(region.root)?.drop : undefined)});
    // Everything in a room of this size. Only an endless one grows downwards,
    // and any other gives nothing if what goes on has no room in it.
    const layOut = (across, down, made, step, endless) => {
      const clusters = first.map(region => made(region, level));
      if (level < last && clusters.some(one => !one.round)) return undefined;
      const wanted = wantedIn(across, down);
      const packed = (room, aims, hold) => pack(clusters, across, room, aims, hold, [], step);
      // What fits without scrolling comes before the places of a map that had grown.
      let centres = same && kept ? packed(down, wanted, true) : undefined;
      if (!centres) {
        // A request that takes the middle, or an old place, may leave no room for
        // the others. From a corner there is the most left.
        const corner = new Map(clusters.map(({root}) => [root, {x: 0, y: 0}]));
        centres = packed(down, wanted, false) ?? packed(down, corner, false);
        if (centres) {
          spread(clusters, centres, "x", "rx", across);
          if (!later.length) spread(clusters, centres, "y", "ry", down);
        } else if (endless) {
          // A map that has grown keeps its places where it can.
          centres = same && kept ? packed(arranged.tall, wanted, true) : undefined;
          if (!centres) {
            // With no old places to aim at, each finds room below those before it.
            centres = packed(Infinity, wanted, false) ?? packed(Infinity, new Map(), false);
            spread(clusters, centres, "x", "rx", across);
          }
        } else {
          return undefined;
        }
      }
      if (later.length) {
        const top = Math.min(...clusters.map(one => centres.get(one.root).y - one.ry));
        for (const centre of centres.values()) centre.y -= top;
        const below = Math.max(...clusters.map(one => centres.get(one.root).y + one.ry)) + gap;
        // What has ended takes the room that is left, and never makes the map
        // smaller. What has none there is only counted.
        const standing = [];
        for (const one of later.map(region => made(region, last))) {
          const found = pack([one], across, Math.max(0, down - below), new Map(), false, standing, step);
          if (!found) continue;
          const {x, y} = found.get(one.root);
          standing.push([one, {x, y}]);
          centres.set(one.root, {x, y: y + below});
          clusters.push(one);
        }
      }
      const tall = Math.ceil(Math.max(down, ...clusters.map(one => centres.get(one.root).y + one.ry)));
      return {clusters, centres, across, down, tall};
    };
    // Rounding may leave a pixel too many.
    const fits = laid => laid !== undefined && laid.tall <= laid.down + 1;
    let laid = layOut(width, height, (region, at) => make(region, at, width / 2 - gap), 8);
    let grown = 1; // How much longer the sides of the room are than the window's.
    // Before the shapes are made smaller, or the last are drawn smaller, flatter
    // requests are tried, where the height is what is missing.
    if (!fits(laid) && level < last) laid = layOut(width, height, (region, at) => make(region, at, width / 2 - gap, 1.5), 8);
    if (!fits(laid)) {
      if (level < last) continue;
      // A round cluster is the same in every room that is wide enough for it, so
      // it is made only once. Nothing in it depends on how small it is drawn.
      const free = new Map(regions.map(region => [region.root, make(region, last, Infinity)]));
      const roomy = (k, flat, less) => region => !less && free.get(region.root).rx <= width * k / 2 - gap
        ? free.get(region.root) : make(region, last, width * k / 2 - gap, flat, less);
      // What has ended makes the room no larger.
      const area = first.map(region => free.get(region.root))
        .reduce((sum, {rx, ry}) => sum + (2 * rx + gap) * (2 * ry + gap), 0);
      const least = Math.max(1.1, Math.sqrt(area / (width * height)));
      const tries = Array.from({length: 30}, (_, i) => least * 1.1 ** i);
      // The largest room in which the names of tasks can still be read is not
      // stepped over.
      const legible = 1.21; // Their 11px are then drawn at 9px, also with a pixel too many.
      if (least < legible) tries.splice(tries.findIndex(k => k > legible), 0, legible);
      // The room of the last reading is tried first, so that places are kept.
      if (same && kept && arranged.grown > 1 && arranged.grown <= 1.5 * least) tries.unshift(arranged.grown);
      // Places are tried as far apart as is hardly seen on the smaller map.
      const inRoom = (k, endless, flat, less) =>
        layOut(Math.round(width * k), Math.round(height * k), roomy(k, flat, less), Math.min(32, 16 * k), endless);
      // A low window is not drawn smaller only to keep room for counts: where it
      // is not far too crowded, cells without it are tried in the room that there
      // is. A higher one has room for a large request only on a smaller map, on
      // which a tap goes to the request and names everything.
      const low = height < 3 * sizes[0].height;
      for (const flat of [1, 1.5]) {
        if (!fits(laid) && low && least <= legible) {
          laid = layOut(width, height, region => make(region, last, width / 2 - gap, flat, "slim"), 8);
        }
      }
      if (!fits(laid)) {
        // Counts go before the names of tasks: before a room is taken in which
        // those cannot be read, cells without room for counts are tried, also
        // flat, and then cells with room for one line of a name.
        const lesser = [["slim", 1], ["slim", 1.5], ["short", 1], ["short", 1.5]];
        for (grown of tries) {
          laid = inRoom(grown, false);
          for (const [less, flat] of lesser) {
            if (!fits(laid) && grown <= legible) laid = inRoom(grown, false, flat, less);
          }
          if (fits(laid)) break;
        }
        // Should no room be large enough, the last grows downwards.
        if (!fits(laid)) laid = inRoom(grown, true);
      }
    }
    const {clusters, centres, across, down, tall} = laid;
    const fit = grown === 1 ? 1 : Math.min(width / across, height / tall);
    arranged = {key: key(level), width, height, basis, across, down, grown, fit, left: 0, wide: across, top: 0, tall,
      level, centres, clusters: new Map(clusters.map(made => [made.root, made.spots])),
      omitted: new Set(regions.map(region => region.root).filter(root => !centres.has(root))),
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
    const bend = 24;
    const corner = (toX, toY) => `A${bend} ${bend} 0 0 1 ${toX} ${toY}`;
    return `M${left + bend} ${top}H${right - bend}${corner(right, top + bend)}` +
      `V${bottom - bend}${corner(right - bend, bottom)}H${left + bend}${corner(left, bottom - bend)}` +
      `V${top + bend}${corner(left + bend, top)}Z`;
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

// Places all that is drawn in the room that there is.
function place() {
  const {canvas, viewport, regions, links} = scene;
  const {width, height} = closer() ? arranged : room(viewport);
  unplaced = !width || !height;
  if (unplaced) return;
  const plan = arrange(regions, width, height);
  whole.scale = plan.fit;
  const size = sizes[plan.level];
  canvas.dataset.size = plan.level;
  canvas.style.setProperty("--shape", size.shape + "px");
  canvas.style.setProperty("--width", size.width + "px");
  canvas.style.setProperty("--hex", hexWidth(size) + "px");
  canvas.style.width = plan.width + "px";
  canvas.style.height = plan.tall + "px";
  const outlines = canvas.querySelector(".outlines");
  outlines.replaceChildren();
  // Only the places of what is drawn now are kept.
  const before = stood;
  stood = new Map();
  for (const {region, root, ended, own} of regions) {
    const centre = plan.centres.get(root);
    const made = plan.radii.get(root);
    region.classList.toggle("beyond", !made);
    if (!made) continue;
    for (const point of own) {
      const spot = plan.clusters.get(root).get(point.task);
      Object.assign(point, {radius: spot.shape / 2, x: Math.round(centre.x + spot.x),
        y: Math.round(centre.y + made.drop + spot.y - spot.height / 2 + spot.ring + spot.shape / 2)});
      // On a smaller map a question keeps its size, and so must not reach past a side.
      if (plan.fit < 1 && point.look === "asks") {
        const half = Math.ceil(22 / plan.fit);
        point.x = Math.max(half, Math.min(plan.wide - half, point.x));
      }
      point.node.style.setProperty("--shape", spot.shape + "px");
      point.node.classList.toggle("nameless", !spot.named);
      put(before, point.node, point.task, point.x, point.y);
      // The label of a question is cut as the name of a request is.
      if (point.look === "asks") {
        const node = point.node.querySelector("strong").firstChild;
        rewrite(node, wrap(full(node), size.width - 4, 2, plan.level ? 11 : 15)?.text ?? full(node));
      }
    }
    // On a smaller map a question is drawn larger, but not over another one.
    const asks = own.filter(point => point.look === "asks");
    for (const point of asks) {
      const near = Math.min(...asks.filter(other => other !== point).map(other => Math.hypot(other.x - point.x, other.y - point.y)));
      point.grow = Math.max(1, Math.min(99, near / (2 * point.radius + 12)));
      point.node.style.setProperty("--grow", point.grow);
    }
    const path = svg("path", {d: outline(centre, made, root)});
    if (ended) path.classList.add("ended");
    path.dataset.of = root;
    outlines.append(path);
    // One ended task may say the name already, where it is named.
    const called = full(region.querySelector("h2 a").firstChild);
    region.classList.toggle("alone", ended && own.length === 1 && own[0].title === called &&
      !own[0].node.classList.contains("nameless"));
    region.classList.add("placed");
  }
  let unshown = viewport.parentElement.querySelector(".unshown");
  if (!unshown) viewport.after(unshown = element("p", "", "unshown"));
  const omitted = plan.omitted.size;
  unshown.textContent = omitted ? `${omitted} ended ${omitted === 1 ? "request" : "requests"} not drawn` : "";
  for (const link of links.values()) {
    const gone = [link.from, link.to].some(point => plan.omitted.has(point.root));
    link.paths[0].parentNode.style.display = gone ? "none" : "";
    if (link.hex) link.hex.style.display = gone ? "none" : "";
    if (gone) continue;
    if (link.hex) {
      const {to, from, hex} = link;
      Object.assign(from, {x: Math.round(to.x + to.radius * 1.5), y: Math.round(to.y - to.radius * .7)});
      hex.style.setProperty("--hex", hexWidth({shape: 2 * to.radius}) + "px");
      put(before, hex, "reuse:" + to.task, from.x, from.y);
    }
    route(link);
  }
  canvas.querySelectorAll(".region[data-age]").forEach(fade);
  apply();
}

// Puts the name of each request within its outline, as high as it fits there and
// above its tasks. Its counts give way to it. Only where there is no room above
// the tasks does it lie over them, and one without room for a few letters is
// left out.
function label() {
  const far = view.scale < 1;
  const size = far ? Math.max(lettered, 10 / view.scale) : lettered;
  for (const {region, root, long, own} of scene.regions) {
    const made = arranged.radii.get(root);
    if (!made) continue;
    const name = region.querySelector("h2");
    const link = name.querySelector("a");
    const {rx, ry, round, head} = made;
    const centre = arranged.centres.get(root);
    const floor = Math.min(...own.map(point => point.y - point.radius - (point.look === "asks" ? 6 : 0))) - centre.y + ry;
    const side = beside(region, long);
    // The width within the outline of a block between these depths.
    const chord = (top, bottom) => {
      if (!round) return top >= 6 ? 2 * rx - 24 : 0;
      const off = Math.max(Math.abs(top - ry), Math.abs(bottom - ry)) / (.95 * ry);
      return off < 1 ? 1.9 * rx * Math.sqrt(1 - off * off) - 8 : 0;
    };
    const text = full(link.firstChild);
    const find = (bare, limit) => {
      let best;
      for (const least of [head.wide, 0]) {
        for (let top = 3; top < limit; top += 3) {
          for (let count = 1; count <= (long ? 3 : 1); count++) {
            const bottom = top + count * size * 1.2 + (bare ? 0 : side.tall);
            const room = chord(top, bottom);
            if (bottom > limit || room < least || (!bare && room < side.wide)) continue;
            const wide = size > lettered || !long ? room : Math.min(room, head.wide);
            const fit = wrap(text, wide - (long || bare ? 0 : side.wide + 6), count, size);
            if (!fit) continue;
            if (!best || fit.whole || fit.text.length > best.text.length) best = {...fit, top, room, width: wide, bare};
            if (fit.whole) return best;
          }
        }
      }
      return best;
    };
    let found = !far || small * view.scale >= readable ? find(false, floor) : undefined;
    if (!found?.whole) {
      const bare = find(true, floor);
      if (bare && (!found || bare.text.length > found.text.length)) found = bare;
    }
    found ??= find(true, 2 * ry);
    // Not even one word fits: the style cuts it, across the middle.
    const middle = ry - size * .6;
    found ??= {text, whole: false, bare: true, count: 1, top: middle, room: chord(middle, middle + size * 1.2)};
    const out = found.room <= 0 || (far && (2 * rx - 8) * view.scale < 30);
    name.classList.toggle("unnamed", out);
    if (out) continue;
    rewrite(link.firstChild, found.text);
    if (found.whole) link.removeAttribute("aria-label");
    else link.setAttribute("aria-label", text);
    link.style.width = found.count > 1 ? found.width + "px" : "";
    link.style.whiteSpace = found.count > 1 ? "normal" : "nowrap";
    name.classList.toggle("bare", found.bare);
    name.style.maxWidth = found.room + "px";
    name.style.left = centre.x + "px";
    name.style.top = centre.y - ry + found.top + "px";
  }
  wordTasks(far);
}

// On a map that is drawn smaller, a task keeps its name while its letters can
// still be read and it lies over nothing else. What waits for a person comes
// first, then what runs and what failed.
function wordTasks(far) {
  const points = scene.regions.filter(({root}) => arranged.radii.has(root)).flatMap(({own}) => own);
  for (const point of points) {
    point.node.classList.remove("unworded");
    const name = point.node.querySelector("strong");
    const extra = far && point.look === "asks" ? Math.min(point.grow, 1 / view.scale) - 1 : 0;
    name.style.translate = extra ? `0 ${extra * (point.radius + 6)}px` : "";
  }
  if (!far) return;
  const meet = (a, b) => a.left < b.right - .5 && b.left < a.right - .5 && a.top < b.bottom - .5 && b.top < a.bottom - .5;
  const taken = [...scene.canvas.querySelectorAll(".region h2:not(.unnamed)")].map(of => ({of, box: of.getBoundingClientRect()}))
    .concat(points.map(({node}) => ({of: node, box: node.querySelector(".shape").getBoundingClientRect()})));
  const rank = point => ["asks", "lit", "failed"].indexOf(point.look) + 1 || 4;
  for (const point of [...points].sort((a, b) => rank(a) - rank(b))) {
    if (point.node.classList.contains("nameless")) continue;
    const name = point.node.querySelector("strong");
    const box = name.getBoundingClientRect();
    const out = parseFloat(getComputedStyle(name).fontSize) * view.scale < readable ||
      taken.some(other => other.of !== point.node && meet(box, other.box));
    point.node.classList.toggle("unworded", out);
    if (!out) taken.push({of: point.node, box});
  }
}

// Shows the map as closely as it is looked at. Of the request that is looked at,
// every task is named, once the map is no longer drawn smaller than it is.
function apply() {
  const {canvas, viewport, regions} = scene;
  const far = view.scale < 1;
  canvas.style.transform = closer() || far ? transformed(view) : "";
  canvas.style.setProperty("--scale", view.scale);
  canvas.classList.toggle("far", far);
  viewport.classList.toggle("closer", closer());
  viewport.classList.toggle("shrunk", whole.scale < 1);
  // A page of an older server has no such link.
  document.querySelector(".everything")?.toggleAttribute("hidden", !closer());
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
    return centre ? Math.hypot(centre.x - atX, centre.y - atY) : Infinity;
  };
  return regions.reduce((best, region) => away(region) < away(best) ? region : best).root;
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
function closeIn(next) {
  const first = !closer();
  view = {...next, ended: scene.regions.find(region => region.root === next.root)?.ended, window: innerWidth};
  if (first) wake();
  apply();
}

// Looks at the map this closely, at this position, and at the request that was
// gone to, if any. The map cannot be moved past what is drawn.
function look(scale, x, y, root) {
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
  x = within(x, viewport.scrollLeft, seen.width, arranged.left, arranged.wide);
  y = within(y, viewport.scrollTop, seen.height, arranged.top, arranged.tall);
  // Only a request that was gone to is followed. Names need no more than to be near.
  closeIn({scale, x, y, root, near: root ?? nearest(scale, x, y, seen)});
}

// Back to the whole map, which then follows the live work again.
function back() {
  if (!closer()) return;
  clearTimeout(idle);
  settle();
  const from = transformed(view);
  view = whole;
  scene.viewport.scrollLeft = 0;
  place();
  glide(from);
}

// Closer or farther around a point of the window, which may itself have moved.
function zoom(factor, atX, atY, byX = 0, byY = 0) {
  settle();
  const box = scene.canvas.getBoundingClientRect();
  const scale = Math.min(most(), view.scale * factor);
  const part = 1 - scale / view.scale;
  look(scale, view.x + (atX - box.left) * part + byX, view.y + (atY - box.top) * part + byY);
}

// Goes to a request, so that it fills the map.
function visit(root) {
  if (!arranged?.radii.has(root)) return;
  settle();
  const {canvas, viewport} = scene;
  const from = getComputedStyle(canvas).transform;
  const {rx, ry} = arranged.radii.get(root);
  const centre = arranged.centres.get(root);
  const seen = room(viewport);
  let scale = Math.min(most(), seen.width / 2 / rx, seen.height / 2 / ry);
  // From a smaller map, at least to the size at which everything has its name.
  if (whole.scale < 1) scale = Math.max(1, scale);
  if (whole.scale < 1 || scale >= 1.01) {
    look(scale, viewport.scrollLeft + seen.width / 2 - centre.x * scale,
      viewport.scrollTop + seen.height / 2 - centre.y * scale, root);
    glide(from);
    return;
  }
  // One that fills the map already is brought to its middle by scrolling, and its
  // tasks are named.
  const before = viewport.scrollTop;
  viewport.scrollLeft = 0;
  closeIn({scale: 1, x: 0, y: 0, root});
  viewport.scrollTop += canvas.getBoundingClientRect().top + centre.y -
    viewport.getBoundingClientRect().top - viewport.clientHeight / 2;
  glide(`translate(0px, ${viewport.scrollTop - before}px) ${from === "none" ? "" : from}`);
}

// Moves the map, smoothly, as far as it takes for a shape to be seen beside the
// inspector.
function reveal(shape) {
  if (!inspected()) return;
  settle();
  const aside = inspector();
  const box = (shape.querySelector(".shape") ?? shape).getBoundingClientRect();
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
  // Looking closer keeps the places, until the window is turned or resized, or
  // there is more room than the map covers as closely as it is looked at.
  if (closer()) {
    const seen = room(scene.viewport);
    const short = (length, space) => length * view.scale < space - 1;
    if (innerWidth !== view.window) {
      back();
      revealChosen();
    }
    // Beside the inspector it stays where what is selected is seen.
    else if (inspected()) return;
    else if (short(arranged.wide, seen.width) || short(arranged.tall, seen.height)) back();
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
  const chosen = scene.canvas.querySelector(".point.chosen, .hex.chosen");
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
    selected = undefined;
    previous = facts;
    arranged = scene = undefined;
    view = whole;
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
    ended: !!region.dataset.ended,
    long: region.classList.toggle("long", full(region.querySelector("h2 a").firstChild).length > 10),
    own: [...region.querySelectorAll(".point")].map(read).sort((a, b) => a.order - b.order)}));
  for (const made of regions) {
    made.heads = headings(made.region, made.long);
    made.slim = headings(made.region, made.long, true);
    made.short = headings(made.region, made.long, true, true);
  }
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
  scene = {canvas, viewport, regions, links};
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
    history.replaceState(history.state, "", url); // The entry may be that of an open panel.
  }
  const anchor = id => points.has(id) ? points.get(id).node.querySelector("a") : links.get(id).element;
  function choose(id) {
    if (!points.has(id) && !links.has(id)) return;
    selected = id;
    asked = true;
    expired = false;
    const first = !inspected();
    if (first) {
      if (key.open) key.open = legend = false;
      document.querySelector("header :popover-open")?.hidePopover();
    }
    inspector().classList.remove("closed");
    remember(id);
    render();
    if (first) {
      openedFor = id;
      inspector().querySelector('[data-panel="close"]').focus({preventScroll: true});
    }
    reveal(anchor(id));
    document.dispatchEvent(new Event("panel"));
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
    if (within && (points.has(was) || links.has(was))) anchor(was).focus({preventScroll: true});
    // The whole map that made room goes back where it was.
    if (!magnified()) back();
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
    const made = [...into.querySelectorAll("a")];
    const shown = [...inspect.querySelectorAll("a")];
    if (inspect.written === into.innerHTML) {
      shown.forEach((a, i) => a.onclick = made[i].onclick);
      return;
    }
    const focus = shown.indexOf(document.activeElement);
    inspect.written = into.innerHTML;
    inspect.replaceChildren(...into.childNodes);
    made[focus]?.focus({preventScroll: true});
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
      point.node.classList.toggle("held", held.has(point.task));
      if (current) into.append(point.node.querySelector("template").content.cloneNode(true));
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
      into.textContent = "Open a task for its attempts and history, or knowledge for its contents.";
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
  previous = facts;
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
  const named = links.has(hash) || !!points.get(hash)?.item;
  // Nothing takes the place of a selection that left the map, or of a task that
  // the address names and the map does not show.
  expired ||= selected !== undefined && !points.has(selected) && !links.has(selected);
  selected = expired ? undefined
    : named ? hash
    : points.has(pinned) ? pinned
    : pinned ? undefined
    : (canvas.querySelector('[data-look="asks"].point') ?? canvas.querySelector(".point")).dataset.task;
  // An inspector that shows nothing does not hold the map closer.
  if (selected === undefined) asked = false;
  // A fragment that names nothing on the map is left alone.
  if (selected !== undefined && (!location.hash || named)) remember(selected);
  render();
  refocus(viewport);
  // What is selected may be far down the map. Later, the reader decides where to look.
  if (!opened && selected !== undefined) show(anchor(selected));
  opened = true;
}

draw(false);
document.addEventListener("pagereplace", () => {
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
// A tap on a request, or its name, goes to it, and one on empty space goes back.
// A task and a line are links of their own.
document.addEventListener("click", event => {
  if (!scene || !event.target.closest?.(".viewport")) return;
  const name = event.target.closest(".region h2 a");
  if (name) {
    // Held with a key, it opens its task as any link does.
    if (event.ctrlKey || event.metaKey || event.shiftKey) return;
    event.preventDefault();
    visit(name.closest(".region").dataset.root);
    return;
  }
  if (event.target.closest("a")) return;
  // With a panel open, a click on empty space only closes it.
  if (shut()) return;
  settle();
  const box = scene.canvas.getBoundingClientRect();
  const point = new DOMPoint((event.clientX - box.left) / view.scale, (event.clientY - box.top) / view.scale);
  // A request is where its outline is drawn.
  const drawn = [...scene.canvas.querySelectorAll(".outlines path")].find(path => path.isPointInFill(point));
  if (drawn) visit(drawn.dataset.of);
  else back();
});

// The fingers, or the pointer, that are down on the map.
const fingers = new Map();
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
  if (!scene || event.button !== 0 || !event.target.closest?.(".viewport")) return;
  const [x, y] = [event.clientX, event.clientY];
  fingers.set(event.pointerId, {x, y, fromX: x, fromY: y});
  if (fingers.size > 1) dragged = true;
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
    zoom(before.apart ? now.apart / before.apart : 1, before.x, before.y, now.x - before.x, now.y - before.y);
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
    fingers.delete(event.pointerId);
    const from = scene?.canvas.style.translate;
    if (!from) return;
    scene.canvas.style.translate = "";
    if (!reduced.matches) scene.canvas.animate({translate: [from, "none"]}, {duration: 300, easing: "ease-out", id: "move"});
  });
}
// A click from the keyboard has no count, and is never the end of a drag.
document.addEventListener("click", event => {
  if (!dragged || !event.detail) return;
  dragged = false;
  event.preventDefault();
  event.stopPropagation();
}, true);
// On a map that is drawn smaller, a tap or click on a shape goes to its request
// first. A question still leads to For you, and the keyboard still selects.
document.addEventListener("click", event => {
  if (!scene || view.scale >= 1 || !event.detail || event.defaultPrevented) return;
  const shape = event.target.closest?.(".region .point:not(.asks), .region .hex");
  if (!shape) return;
  event.preventDefault();
  event.stopPropagation();
  visit(shape.closest(".region").dataset.root);
}, true);
// The browser neither scrolls, loads anew nor magnifies under a finger on the map.
document.addEventListener("touchmove", event => {
  if (event.cancelable && event.target.closest?.(".viewport")) event.preventDefault();
}, {passive: false});
// The wheel zooms, as does a trackpad's pinch, which arrives as a wheel with
// Ctrl. The page never scrolls under the map.
document.addEventListener("wheel", event => {
  if (!scene || !event.target.closest?.(".viewport")) return;
  event.preventDefault();
  if (!event.deltaY) return;
  // One notch of a mouse wheel is a step, and not the whole way.
  const turn = Math.max(-25, Math.min(25, event.deltaY * (event.deltaMode ? 16 : 1)));
  zoom(Math.exp(-turn / 100), event.clientX, event.clientY);
}, {passive: false});

// Each of these starts the wait anew.
function wake() {
  clearTimeout(idle);
  if (closer()) idle = setTimeout(rest, patient);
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
  if (!closer() || !scene) return;
  if (inspecting()) wake();
  else back();
}
document.addEventListener("keydown", event => {
  // An open panel of the header takes Escape for itself.
  if (event.key === "Escape" && scene && !document.querySelector("header :popover-open") && !shut()) back();
});

// A link that acts as a button also answers the space bar.
document.addEventListener("keydown", event => {
  const button = event.target.closest?.('[role="button"]');
  if (event.key !== " " || !button) return;
  event.preventDefault();
  button.dispatchEvent(new MouseEvent("click", {bubbles: true, cancelable: true}));
});

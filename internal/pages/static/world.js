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
// the last, only what runs or waits for a person is named. If even that has not,
// no task is named, then no request is counted, and then the map is arranged in
// a larger room of the window's proportions and drawn smaller.
const sizes = [
  {shape: 60, width: 132, height: 100},
  {shape: 46, width: 112, height: 86},
  {shape: 34, width: 86, height: 68},
  {shape: 24, width: 76, height: 40},
];
const last = sizes.length - 1;
const gap = 4; // Between two shapes, and between two requests.
const band = 18; // The room for the name of a request, above its tasks.

let arranged; // How the map was last arranged.
let stood = new Map(); // Where each shape was last put, to move it from there.
let scene; // What is drawn, to place it anew in another room.
// The tasks at the last drawing, shown or not, to tell what has changed since then.
let previous = new Map();
let selected;
let expired = false; // Whether what was selected left the map.
let focused; // What on the map had the keyboard before the page was replaced.
let opened = false; // Whether the map has been shown.
let closed = false; // Whether the reader closed the inspector.
let legend = false; // Whether the reader opened the legend.

// How closely the map is looked at: one scale and one position for all of it.
// While somebody looks closer, it also says which request is looked at, whether
// that had ended then, and how wide the window was. A request that fills the map
// already is looked at closer without being made larger.
// The scale of the whole map is below 1 where it is drawn smaller to fit.
const whole = {scale: 1, x: 0, y: 0};
let view = whole;
let shown; // The scale of the whole map as it was last placed.
const closer = () => view !== whole;
const magnified = () => view.scale > arranged.fit;
const shownAs = () => closer() || view.scale < 1 ? transformed(view) : "";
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
  const title = node.querySelector("strong")?.textContent;
  const twin = node.querySelector(".sr")?.textContent;
  const plain = item ? name : title;
  const said = !item && twin ? title + " (" + twin + ")" : plain;
  return {task, name, title, plain, said, item, order: Number(order), parent, handoff, complete, reused, submitted, look, inputs, given,
    stored, undrawn, words, age, node};
}

const hexWidth = size => Math.max(18, Math.round(size.shape * .6));

// The room that a shape takes. One that showed reuse has its mark beside it.
// A tight map names no task, and one drawn smaller by k keeps a question as
// large on the screen.
function footprint(point, level, tight = 0, k = 1) {
  const size = sizes[level];
  const asks = point.look === "asks";
  const named = !tight && (level < last || point.look === "lit" || asks);
  // A question is larger than any other shape, and has room for its ring.
  const shape = asks ? Math.round(size.shape * 1.35 * k) : size.shape;
  const ring = asks ? 6 * k : 0;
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
// stands further to a side than half the width of the map.
// One that is stretched is that many times as wide as high, and has straight
// sides.
function cluster(own, level, half, old, long, notes, fixed, tight, k, stretch = 1) {
  // A long name of a request takes two lines, its counts a third, and each note
  // of what is not drawn one more. A small cluster is made wide enough to read
  // them. Without counts the name has one line, of the same size on the screen.
  const bare = tight > 1;
  const above = bare ? band * k : long ? 46 + 14 * notes : band;
  const least = bare ? Math.min(28 * k, half) : long ? Math.min(84, half) : 0;
  const spots = new Map();
  const free = (x, y, box) => [...spots.values()].every(other =>
    Math.abs(x - other.x) >= (box.width + other.width) / 2 + gap ||
    Math.abs(y - other.y) >= (box.height + other.height) / 2 + gap);
  // A version of knowledge that is no longer drawn leaves its place to one that
  // now is.
  const here = new Set(own.map(point => point.task));
  const left = [...old].filter(([task, spot]) => spot.item && !here.has(task)).map(([, spot]) => spot);
  const rest = [];
  for (const point of own) {
    const box = footprint(point, level, tight, k);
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
        const x = Math.max(-side, Math.min(side, stretch * radius * Math.cos(angle)));
        const y = radius * Math.sin(angle);
        const reach = Math.hypot((Math.abs(x) + box.width / 2) / stretch, Math.abs(y) + box.height / 2);
        const cost = reach + Math.hypot((x - owner.x) / stretch, y - owner.y);
        if ((!best || cost < best.cost) && free(x, y, box)) best = {x, y, cost};
      }
    }
    spots.set(point.task, {...box, x: best.x, y: best.y});
  }
  const all = [...spots.values()];
  // The outline holds every corner, also where it wavers inwards, and has room
  // for the name above the highest task.
  const radius = Math.max(least, ...all.map(spot => Math.max(
    Math.hypot(Math.abs(spot.x) + spot.width / 2, Math.abs(spot.y) + spot.height / 2) / .96,
    spot.height / 2 - spot.y + above)));
  if (radius <= half && stretch === 1) return {spots, round: true, rx: radius, ry: radius};
  // One too wide for the map to be round takes its whole width.
  return {spots, round: false, stretch, rx: half + gap,
    ry: Math.max(...all.map(spot => Math.abs(spot.y) + spot.height / 2)) + above};
}

// Where the requests stand, none over another, each as near as it can to where
// it is wanted. Those that are standing already stay there. It returns nothing
// if there is no room for all.
function pack(clusters, width, height, wanted, hold, standing = [], step = 8) {
  const centres = new Map(standing.map(([made, at]) => [made.root, at]));
  const done = standing.map(([made]) => made);
  // Without a limit, there is room for all of them one below another.
  const limited = Number.isFinite(height);
  const under = Math.max(0, ...standing.map(([made, at]) => at.y + made.ry + gap));
  const bottom = limited ? height : clusters.reduce((sum, made) => sum + 2 * made.ry + gap + 8, under);
  const down = limited ? height : width; // What a distance downwards is measured against.
  const apart = (a, x, y) => done.every(b => {
    const at = centres.get(b.root);
    const [across, deep] = [a.rx + b.rx + gap - .001, a.ry + b.ry + gap - .001];
    if (a.round && b.round) return Math.hypot(x - at.x, y - at.y) >= across;
    return Math.abs(x - at.x) >= across || Math.abs(y - at.y) >= deep;
  });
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
          const distance = Math.hypot((x - aim.x) / width, (y - aim.y) / down);
          if (distance < least && fits(made, x, y)) [best, least] = [{x, y}, distance];
        }
      }
    }
    if (!best) return undefined;
    centres.set(made.root, {x: best.x, y: best.y});
    done.push(made);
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
  const {width, height, level, tight, k} = arranged;
  const centres = new Map();
  const radii = new Map();
  const standing = [];
  const arrived = [];
  for (const {root, own, long, notes} of regions) {
    const was = arranged.radii.get(root);
    const at = was?.level ?? level;
    const made = {root, level: at, ...cluster(own, at, width / 2 - gap, was?.spots ?? new Map(), long, notes, true, tight, k, was?.stretch)};
    radii.set(root, made);
    const centre = arranged.centres.get(root);
    if (!centre) {
      arrived.push(made);
      continue;
    }
    centres.set(root, centre);
    standing.push([made, centre]);
  }
  for (const [root, centre] of pack(arrived, width, Infinity, new Map(), false, standing, 8 * k)) centres.set(root, centre);
  // A request that grows may reach past any side of the map, which can then be
  // moved that far, and no farther than what is drawn now. A map that is
  // scrolled stays long enough to stay so.
  const all = [...radii].map(([root, {rx, ry}]) => ({...centres.get(root), rx, ry}));
  const left = Math.floor(Math.min(0, ...all.map(({x, rx}) => x - rx)));
  const wide = Math.ceil(Math.max(width, ...all.map(({x, rx}) => x + rx)));
  const top = Math.floor(Math.min(0, ...all.map(({y, ry}) => y - ry)));
  const seen = Math.max(scrolled, scene.viewport.scrollTop) + height;
  const tall = Math.ceil(Math.max(height, seen, ...all.map(({y, ry}) => y + ry)));
  return {...arranged, key: key(level), left, wide, top, tall, centres, radii,
    clusters: new Map([...radii].map(([root, {spots}]) => [root, spots]))};
}

// Where everything stands in a room of this size. The same shapes in the same
// room stay where they are. Else each stays as near as it can to where it was.
function arrange(regions, width, height) {
  // Which shapes are named matters only where not all of them are. The order of
  // the requests does not: one that ends is read after those that have not.
  const key = level => JSON.stringify([closer(), width, height, regions.map(({root, ended, long, notes, own}) => [root, ended, long,
    notes, own.map(point => [point.task, point.look === "asks", point.title?.length,
      level === last && footprint(point, level)])]).sort(([a], [b]) => a < b ? -1 : 1)]);
  // What goes on has the top of the map, and alone decides how large it is drawn.
  // What has ended stands below it, at the smallest size, which it keeps when
  // nothing goes on.
  const going = regions.filter(region => !region.ended);
  const first = going.length ? going : regions;
  const later = regions.filter(region => !first.includes(region));
  if (arranged && key(arranged.level) === arranged.key) return arranged;
  if (closer()) return arranged = keepPlaces(regions, key);
  const same = arranged?.seen.width === width && arranged.seen.height === height;

  // The arrangement of one rank, if all of it fits. The ranks are the sizes, then
  // the last without the names of tasks, then without counts too, and then in
  // ever larger rooms. A part of the room can be left out, to see what is spare.
  function attempt(rank, part = 1) {
    const level = Math.min(rank, last);
    const tight = Math.max(0, Math.min(rank - last, 2));
    const k = 1.08 ** Math.max(0, rank - last - 2);
    const [wide, high] = [width, height].map(length => Math.round(length * k * part));
    const area = (of, at) => of.flatMap(({own}) => own).reduce((sum, point) => {
      const box = footprint(point, at, tight, k);
      return sum + box.width * box.height;
    }, 0);
    if (area(first, level) + area(later, last) > wide * high) return undefined;
    // Places made for a width or height that differs by more than a quarter, such
    // as before a phone was turned, are not kept: a new arrangement fits better.
    // Small changes are measured from the room in which the places were made.
    const near = (now, then) => Math.abs(now - then) <= then / 4;
    const kept = arranged?.level === level && arranged.tight === tight &&
      near(wide, arranged.basis.width) && near(high, arranged.basis.height);
    const basis = kept ? arranged.basis : {width: wide, height: high};
    const make = ({root, own, long, notes}, at) => {
      const laid = stretch => cluster(own, at, wide / 2 - gap,
        kept ? arranged.clusters.get(root) ?? new Map() : new Map(), long, notes, false, tight, k, stretch);
      let made = laid(1);
      // In a flat window, a request that is too high for it spreads sideways.
      if (tight && wide > high && 2 * made.ry > high) made = laid(wide / high);
      return {root, level: at, ...made};
    };
    const clusters = first.map(region => make(region, level));
    if (level < last && clusters.some(made => !made.round)) return undefined;
    const ended = later.map(region => make(region, last));
    const wanted = new Map([...arranged?.centres ?? []].map(([root, {x, y}]) =>
      [root, {x: x * wide / arranged.width, y: y * high / arranged.height}]));
    const corner = new Map(clusters.map(({root}) => [root, {x: 0, y: 0}]));
    const packed = (of, tallest, aims, hold) => pack(of, wide, tallest, aims, hold, [], 8 * k);
    // A request that takes the middle, or an old place, may leave no room for the
    // others. From a corner there is the most left, and one below another takes
    // the least height, which leaves the most for what has ended.
    const ways = [
      () => same && kept && arranged.width === wide ? packed(clusters, high, wanted, true) : undefined,
      () => packed(clusters, high, wanted, false),
      () => packed(clusters, high, corner, false),
      () => later.length ? packed(clusters, Infinity, new Map(), false) : undefined,
    ];
    for (const [way, find] of ways.entries()) {
      const centres = find();
      if (!centres) continue;
      if (way) {
        spread(clusters, centres, "x", "rx", wide);
        if (!later.length) spread(clusters, centres, "y", "ry", high);
      }
      if (later.length) {
        const top = Math.min(...clusters.map(made => centres.get(made.root).y - made.ry));
        for (const centre of centres.values()) centre.y -= top;
        const below = Math.max(...clusters.map(made => centres.get(made.root).y + made.ry)) + gap;
        for (const [root, {x, y}] of packed(ended, Infinity, new Map(), false)) {
          centres.set(root, {x, y: y + below});
        }
      }
      const all = [...clusters, ...ended];
      if (all.some(made => centres.get(made.root).y + made.ry > high + .001)) continue;
      return {width: wide, height: high, basis, left: 0, wide, top: 0, tall: high, level, tight, k, rank,
        fit: Math.min(width / wide, height / high), seen: {width, height}, centres,
        clusters: new Map(all.map(made => [made.root, made.spots])),
        radii: new Map(all.map(made => [made.root, made]))};
    }
    return undefined;
  }

  for (let rank = going.length ? 0 : last; ; rank++) {
    const made = attempt(rank);
    if (!made) continue;
    // A map that was tight gets larger again only once that leaves some room to
    // spare, so that it does not go back and forth between two sizes.
    if (same && arranged.rank > last && rank < arranged.rank && !attempt(rank, .94)) continue;
    return arranged = {...made, key: key(made.level)};
  }
}

// Where the whole map names no counts, the name of a request has one line, of a
// size that can be read, and takes what no other name or cluster covers.
function title(region, root, plan, taken) {
  const name = region.querySelector("h2");
  const centre = plan.centres.get(root);
  const made = plan.radii.get(root);
  const grown = 1 / plan.fit;
  name.style.maxWidth = "none";
  const line = name.offsetHeight;
  const top = centre.y - made.ry + 3 * grown;
  const natural = name.offsetWidth + 1;
  let half = Math.min(natural / 2, centre.x, plan.width - centre.x);
  for (const [other, {round, rx, ry}] of plan.radii) {
    if (other === root) continue;
    const at = plan.centres.get(other);
    const dy = Math.max(0, at.y - top - line, top - at.y);
    if (dy < ry) half = Math.min(half, Math.abs(at.x - centre.x) - (round ? Math.sqrt(rx * rx - dy * dy) : rx));
  }
  for (const box of taken) {
    if (top < box.top + box.line && box.top < top + line) half = Math.min(half, Math.abs(box.x - centre.x) - box.half);
  }
  // Too little to show some letters of a longer name is no room.
  const unnamed = 2 * half < Math.min(natural, 30 * grown);
  region.classList.toggle("unnamed", unnamed);
  name.style.maxWidth = (unnamed ? 2 * made.rx : Math.floor(2 * half)) + "px";
  if (!unnamed) taken.push({x: centre.x, top, line, half});
  name.style.left = centre.x + "px";
  name.style.top = top + "px";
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

// The space of the map that the inspector does not cover.
function room(viewport) {
  const aside = document.querySelector(".map-layout aside");
  const covered = getComputedStyle(aside).position === "absolute" && !closed ? aside.offsetWidth + 16 : 0;
  const style = getComputedStyle(viewport);
  const inside = (length, ...sides) => Math.floor(sides.reduce((rest, side) => rest - parseFloat(style[side]), length));
  // In a window too small for the floating controls, there is still some room.
  const least = 120;
  return {width: Math.max(least, inside(viewport.clientWidth, "paddingLeft", "paddingRight") - covered),
    height: Math.max(least, inside(viewport.clientHeight, "paddingTop", "paddingBottom"))};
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
  const {width, height} = closer() ? arranged.seen : room(viewport);
  const plan = arrange(regions, width, height);
  whole.scale = plan.fit;
  const size = sizes[plan.level];
  canvas.dataset.size = plan.level;
  canvas.classList.toggle("bare", plan.tight > 1);
  // Names are measured as they are on the whole map.
  canvas.style.setProperty("--scale", plan.fit);
  const taken = [];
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
    const {rx, ry} = made;
    for (const point of own) {
      const spot = plan.clusters.get(root).get(point.task);
      // The style sheet enlarges a question by how closely the map is looked at.
      const shape = point.look === "asks" ? Math.round(size.shape * 1.35) : spot.shape;
      Object.assign(point, {radius: shape / 2, x: Math.round(centre.x + spot.x),
        y: Math.round(centre.y + spot.y - spot.height / 2 + spot.ring + spot.shape / 2)});
      point.node.style.setProperty("--shape", shape + "px");
      point.node.classList.toggle("nameless", !spot.named);
      put(before, point.node, point.task, point.x, point.y);
    }
    const path = svg("path", {d: outline(centre, made, root)});
    if (ended) path.classList.add("ended");
    path.dataset.of = root;
    outlines.append(path);
    // One ended task may say the name already, where it is named.
    const called = region.querySelector("h2 a").firstChild.textContent;
    region.classList.toggle("alone", ended && own.length === 1 && own[0].title === called &&
      !own[0].node.classList.contains("nameless"));
    region.classList.add("placed");
    if (plan.tight > 1) {
      title(region, root, plan, taken);
      continue;
    }
    // The name stands at the top of the request, and within the map.
    region.classList.remove("unnamed");
    const name = region.querySelector("h2");
    name.style.maxWidth = 2 * rx - 8 + "px";
    const half = name.offsetWidth / 2;
    name.style.left = Math.max(half, Math.min(plan.width - half, centre.x)) + "px";
    name.style.top = centre.y - ry + 3 + "px";
  }
  for (const link of links.values()) {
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
  // A map that comes to be drawn smaller or larger glides there.
  if (!closer() && shown !== undefined && shown !== plan.fit) glide(transformed({scale: shown, x: 0, y: 0}));
  shown = plan.fit;
}

// Shows the map as closely as it is looked at. Of the request that is looked at,
// every task is named.
function apply() {
  const {canvas, viewport, regions} = scene;
  canvas.style.transform = shownAs();
  canvas.style.setProperty("--scale", view.scale);
  viewport.classList.toggle("closer", closer());
  // A page of an older server has no such link.
  document.querySelector(".everything")?.toggleAttribute("hidden", !closer());
  const named = view.near ?? view.root;
  // Below the smallest size, the names of tasks would cover one another.
  for (const {region, root} of regions) {
    region.classList.toggle("near", closer() && view.scale >= 1 && root === named);
  }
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
  return regions.reduce((best, region) => away(region) < away(best) ? region : best).root;
}

// The closest look: one task then fills much of the map.
const most = () => Math.max(1, .6 * Math.min(arranged.seen.width, arranged.seen.height) / sizes[arranged.level].shape);

// Ends a glide of the whole map, so that it can be measured where it goes.
const settle = () => scene.canvas.getAnimations().forEach(moving => moving.finish());

function glide(from) {
  if (reduced.matches) return;
  scene.canvas.animate({transform: [from, shownAs() || "none"]},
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
  const {fit} = arranged;
  if (scale < fit || (scale < 1.01 * fit && scale < view.scale)) return back();
  // The whole map is not moved here.
  if (scale === fit && !closer()) return;
  const {viewport} = scene;
  const seen = room(viewport);
  // A map that is not made larger could scroll less far once it is moved, so how
  // far it is scrolled becomes part of its position.
  if (scale === fit) {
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
  // Where the inspector lies over no map, it cannot be closed, so this is how a
  // selection ends that would hold every later look.
  if (asked && getComputedStyle(document.querySelector(".map-layout aside")).position !== "absolute") scene.end();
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
  settle();
  const {canvas, viewport} = scene;
  const from = getComputedStyle(canvas).transform;
  const {rx, ry} = arranged.radii.get(root);
  const centre = arranged.centres.get(root);
  const seen = room(viewport);
  const filling = Math.min(most(), seen.width / 2 / rx, seen.height / 2 / ry);
  // From a map that is drawn smaller, it comes near enough to hit its shapes.
  const scale = arranged.fit < 1 ? Math.max(1, filling) : filling;
  if (scale >= 1.01 * arranged.fit) {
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

// The room has changed: the window, or what the inspector covers of the map.
function resize() {
  if (!scene?.canvas.isConnected) return;
  // Looking closer keeps the places, until the window is turned or resized, or
  // there is more room than the map covers as closely as it is looked at.
  if (closer()) {
    const seen = room(scene.viewport);
    const short = (length, space) => length * view.scale < space - 1;
    if (innerWidth !== view.window || short(arranged.width, seen.width) || short(arranged.tall, seen.height)) back();
    // A map that was moved, also without being made larger, stays on what is drawn.
    else if (magnified() || view.x || view.y) look(view.scale, view.x, view.y, view.root);
    return;
  }
  const {width, height} = room(scene.viewport);
  if (width !== arranged.seen.width || height !== arranged.seen.height) place();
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
  const facts = new Map([...world.querySelectorAll(".point:not(.known), .unseen")]
    .map(read).map(fact => [fact.task, fact]));
  const canvas = world.querySelector(".canvas");
  if (!canvas) {
    expired ||= selected !== undefined;
    selected = undefined;
    previous = facts;
    arranged = scene = shown = undefined;
    view = whole;
    whole.scale = 1;
    stood.clear();
    watching.disconnect();
    refocus(world.querySelector(".nothing"));
    return;
  }
  const layout = canvas.closest(".map-layout");
  layout.classList.toggle("closed", closed);
  const key = layout.querySelector(".key");
  key.open = legend;
  key.ontoggle = () => { legend = key.open; };
  const inspect = document.getElementById("inspect");
  const viewport = canvas.parentElement;
  const links = new Map();
  const regions = [...canvas.querySelectorAll(".region")].map(region => ({region, root: region.dataset.root,
    ended: !!region.dataset.ended,
    long: region.classList.toggle("long", region.querySelector("h2 a").firstChild.textContent.length > 10),
    notes: region.querySelectorAll("h2 :is(.left-out, .more)").length,
    own: [...region.querySelectorAll(".point")].map(read).sort((a, b) => a.order - b.order)}));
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
  // Ends what is selected, and takes it out of the address, so that no later
  // reading selects it again.
  function end() {
    selected = undefined;
    expired = true;
    asked = false;
    const url = new URL(location);
    url.searchParams.delete("id");
    url.hash = "";
    history.replaceState(null, "", url);
    render();
  }
  scene = {canvas, viewport, regions, links, end};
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
    closed = false;
    layout.classList.remove("closed");
    // It may go back to the whole map, which would end the selection.
    resize();
    selected = id;
    asked = true;
    expired = false;
    remember(id);
    render();
  }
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
      // A question is a link to For you, not a button.
      if (point.look !== "asks") point.node.querySelector("a").setAttribute("aria-pressed", current);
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
  closed = control.dataset.panel === "close";
  control.closest(".map-layout").classList.toggle("closed", closed);
  resize();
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
  } else if ((closer() || event.pointerType === "mouse") &&
    (dragged || Math.hypot(finger.x - finger.fromX, finger.y - finger.fromY) > 8)) {
    // A drag of the mouse is no click, also where it moves nothing.
    dragged = true;
    if (!closer()) return;
    settle();
    look(view.scale, view.x + now.x - before.x, view.y + now.y - before.y);
  }
});
for (const type of ["pointerup", "pointercancel"]) {
  document.addEventListener(type, event => fingers.delete(event.pointerId));
}
// A click from the keyboard has no count, and is never the end of a drag.
document.addEventListener("click", event => {
  if (!dragged || !event.detail) return;
  dragged = false;
  event.preventDefault();
  event.stopPropagation();
}, true);
// Below the smallest size a finger can hardly hit a shape or a line, so a tap or
// click on one goes to its request first. A question stays large enough, and a
// key does what it always does.
document.addEventListener("click", event => {
  if (!scene || view.scale >= 1 || !event.detail || event.defaultPrevented) return;
  if (event.ctrlKey || event.metaKey || event.shiftKey) return;
  const link = event.target.closest?.(".viewport a");
  if (!link || link.closest("h2, .point.asks")) return;
  event.preventDefault();
  event.stopPropagation();
  visit(link.closest(".region")?.dataset.root ?? link.dataset.of);
}, true);
// The browser neither scrolls nor magnifies under two fingers on the map, nor
// under one while the map is closer.
document.addEventListener("touchmove", event => {
  if (event.cancelable && event.target.closest?.(".viewport") && (event.touches.length > 1 || closer())) {
    event.preventDefault();
  }
}, {passive: false});
// The wheel zooms, as does a trackpad's pinch, which arrives as a wheel with
// Ctrl. At the whole map, a turn without Ctrl that does not zoom in scrolls the
// page, so that nobody is caught on the map.
document.addEventListener("wheel", event => {
  if (!scene || !event.target.closest?.(".viewport")) return;
  if (!event.ctrlKey && (!event.deltaY || (event.deltaY > 0 && !closer()))) return;
  event.preventDefault();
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
// leaves the map, or the inspector is closed where it lies over the map. What the
// map selects by itself does not count.
function inspecting() {
  const aside = document.querySelector(".map-layout aside");
  return asked && (getComputedStyle(aside).position !== "absolute" || !closed);
}
// The wait is over. While something is selected, it starts again, since a new
// reading may clear the selection.
function rest() {
  if (!closer() || !scene) return;
  if (inspecting()) wake();
  else back();
}
document.addEventListener("keydown", event => {
  if (event.key === "Escape" && scene) back();
});

// A link that acts as a button also answers the space bar.
document.addEventListener("keydown", event => {
  const button = event.target.closest?.('[role="button"]');
  if (event.key !== " " || !button) return;
  event.preventDefault();
  button.dispatchEvent(new MouseEvent("click", {bubbles: true, cancelable: true}));
});

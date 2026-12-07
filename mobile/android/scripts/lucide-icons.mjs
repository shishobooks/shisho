// Writes the Lucide icons the Shisho app for Android uses as vector
// drawables, from the lucide-react the web app is built with, so both draw
// the same icons. They're the `lucide_*` drawables the `Lucide` enum in
// ui/Icons.kt names; a name ending in "_fill" is that icon with its shapes
// filled, as the web fills a rated star. Each is drawn on Lucide's 24 point
// grid with a stroke of 2, in black: `Icon` tints it.
//
// It also writes lucide-react's license, Lucide's and Feather's, into the
// app's assets as licenses/lucide/LICENSE for the Acknowledgements screen.
//
// `mise android:icons` writes them; commit what it writes. `--check` (run by
// `mise lint:icons`) writes nothing and fails when the drawables differ from
// what lucide-react draws now, as after a lucide-react bump.

import { mkdir, readdir, readFile, rm, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { iconData, license } from "../../scripts/lucide.mjs";

const check = process.argv.includes("--check");
const app = join(
  dirname(fileURLToPath(import.meta.url)),
  "..",
  "app",
  "src",
  "main",
);
const drawables = join(app, "res", "drawable");
const licenseFile = join(app, "assets", "licenses", "lucide", "LICENSE");
const source = join(
  app,
  "kotlin",
  "com",
  "shishobooks",
  "shisho",
  "ui",
  "Icons.kt",
);

// A vector drawable has only paths, so SVG's other shapes are drawn as one.
const circle = (cx, cy, rx, ry) =>
  `M${cx - rx},${cy}a${rx},${ry} 0 1 0 ${2 * rx},0a${rx},${ry} 0 1 0 ${-2 * rx},0z`;
const points = (list) =>
  list
    .trim()
    .split(/\s+/)
    .map((point, index) => (index ? "L" : "M") + point)
    .join("");
const shapes = {
  path: ({ d }) => d,
  line: ({ x1, y1, x2, y2 }) => `M${x1},${y1}L${x2},${y2}`,
  polyline: ({ points: list }) => points(list),
  polygon: ({ points: list }) => points(list) + "z",
  circle: ({ cx, cy, r }) => circle(+cx, +cy, +r, +r),
  ellipse: ({ cx, cy, rx, ry }) => circle(+cx, +cy, +rx, +ry),
  rect: ({ x = 0, y = 0, width, height, rx, ry }) => {
    const r = Math.min(+(rx ?? ry ?? 0), width / 2, height / 2);
    const arc = (dx, dy) => (r ? `a${r},${r} 0 0 1 ${dx},${dy}` : "");
    return (
      `M${+x + r},${y}h${width - 2 * r}${arc(r, r)}v${height - 2 * r}${arc(-r, r)}` +
      `h${-(width - 2 * r)}${arc(-r, -r)}v${-(height - 2 * r)}${arc(r, -r)}z`
    );
  },
};

// lucide-react's path data is minified: an arc's two flags run into the
// number after them ("a5 5 0 014 2" is flags 0 and 1, then 4), and a
// command repeats without its letter. Compose's parser reads "014" as one
// number, which draws the icon lopsided, so each segment is written out
// with its own letter and its numbers apart by spaces.
const params = { m: 2, l: 2, t: 2, h: 1, v: 1, c: 6, s: 4, q: 4, a: 7, z: 0 };
const number = /[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?/y;
const normalize = (d, name) => {
  let at = 0;
  const skip = () => {
    while (at < d.length && /[\s,]/.test(d[at])) at++;
  };
  const read = (flag) => {
    skip();
    if (flag) {
      if (d[at] !== "0" && d[at] !== "1")
        throw new Error(`${name} has an arc flag that isn't 0 or 1: ${d}`);
      return d[at++];
    }
    number.lastIndex = at;
    const match = number.exec(d);
    if (!match)
      throw new Error(
        `${name} has path data that isn't a number where one goes: ${d}`,
      );
    at = number.lastIndex;
    return String(Number(match[0]));
  };
  const segments = [];
  skip();
  while (at < d.length) {
    let command = d[at++];
    const count = params[command.toLowerCase()];
    if (count === undefined)
      throw new Error(`${name} has an unknown path command ${command}: ${d}`);
    do {
      const values = Array.from({ length: count }, (_, index) =>
        read(command.toLowerCase() === "a" && (index === 3 || index === 4)),
      );
      segments.push(command + values.join(" "));
      // More numbers after a move are lines, as SVG reads them.
      if (command === "M") command = "L";
      if (command === "m") command = "l";
      skip();
    } while (count && at < d.length && !/[a-zA-Z]/.test(d[at]));
  }
  return segments.join("");
};

const pathData = ([tag, attrs], name) => {
  if (!shapes[tag])
    throw new Error(`${name} has a <${tag}>, which isn't drawn`);
  return normalize(shapes[tag](attrs), name);
};

// Every drawable there should be, by file name.
const files = new Map();
const names = new Set(
  [
    ...(await readFile(source, "utf8")).matchAll(/R\.drawable\.(lucide_\w+)/g),
  ].map((match) => match[1]),
);
for (const drawable of names) {
  const filled = drawable.endsWith("_fill");
  const name = drawable
    .slice("lucide_".length, filled ? -"_fill".length : undefined)
    .replaceAll("_", "-");
  const { node } = await iconData(name);
  const paths = node.map(
    (element) =>
      `    <path android:pathData="${pathData(element, name)}" ` +
      (filled ? `android:fillColor="#000" ` : "") +
      `android:strokeColor="#000" android:strokeWidth="2" android:strokeLineCap="round" android:strokeLineJoin="round" />\n`,
  );
  files.set(
    `${drawable}.xml`,
    `<vector xmlns:android="http://schemas.android.com/apk/res/android" android:width="24dp" android:height="24dp"` +
      ` android:viewportWidth="24" android:viewportHeight="24">\n${paths.join("")}</vector>\n`,
  );
}

const committed = (await readdir(drawables)).filter((name) =>
  name.startsWith("lucide_"),
);
if (!check) {
  for (const name of committed) {
    if (!files.has(name)) await rm(join(drawables, name));
  }
  for (const [name, content] of files) {
    await writeFile(join(drawables, name), content);
  }
  await mkdir(dirname(licenseFile), { recursive: true });
  await writeFile(licenseFile, await license());
  console.log(`wrote ${files.size} icons to ${drawables}, and their license`);
} else {
  const problems = committed
    .filter((name) => !files.has(name))
    .map((name) => `${name} isn't a Lucide icon the app names`);
  for (const [name, content] of files) {
    const current = await readFile(join(drawables, name), "utf8").catch(
      () => null,
    );
    if (current !== content)
      problems.push(
        `${name} ${current === null ? "is missing" : "differs from lucide-react's"}`,
      );
  }
  const currentLicense = await readFile(licenseFile, "utf8").catch(() => null);
  if (currentLicense !== (await license()))
    problems.push(
      `licenses/lucide/LICENSE ${currentLicense === null ? "is missing" : "differs from lucide-react's"}`,
    );
  if (problems.length) {
    console.error(problems.join("\n"));
    console.error("Run `mise android:icons` and commit what it writes.");
    process.exit(1);
  }
  console.log(`the app's ${files.size} Lucide icons match lucide-react`);
}

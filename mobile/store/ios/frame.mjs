// Frames the App Store screenshots: each capture from `mise ios:screenshots`
// in a drawn device, under its caption, on a flat color like a book's cloth,
// both from screenshots.json. The device runs off the bottom edge. Each image
// comes out at its capture's own size, one App Store Connect accepts, as a PNG
// without the alpha it refuses.
//
//   node mobile/store/ios/frame.mjs
//
// A device with no captures is left out, and its last framed set left alone.

import {
  mkdir,
  mkdtemp,
  readFile,
  rename,
  rm,
  stat,
  writeFile,
} from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

import { chromium } from "@playwright/test";

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, "..", "..", "..");
const raw = join(root, "tmp/app-store/raw");
const out = join(root, "tmp/app-store/framed");
const font = pathToFileURL(
  join(
    root,
    "node_modules/@fontsource-variable/geist/files/geist-latin-wght-normal.woff2",
  ),
);

// Fractions of the image's width, except the corner radius and the island,
// which are of the screen's, and what shows of the screen's height: down to
// the tab bar, which a cut through its icons would spoil.
const devices = {
  iphone: {
    screen: 0.8,
    bezel: 0.0125,
    radius: 0.128,
    caption: 0.1,
    shows: 0.91,
    island: { top: 0.0295, width: 0.284, height: 0.084 },
  },
  ipad: {
    screen: 0.78,
    bezel: 0.022,
    radius: 0.026,
    caption: 0.066,
    shows: 0.94,
  },
};

const shots = JSON.parse(
  await readFile(join(here, "screenshots.json"), "utf8"),
);
const escape = (text) => text.replace(/&/g, "&amp;").replace(/</g, "&lt;");

function page({ shot, name, capture, width, height, device }) {
  const px = (fraction) => `${Math.round(fraction * width)}px`;
  const screen = Math.round(device.screen * width);
  const bezel = Math.round(device.bezel * width);
  const radius = Math.round(device.radius * screen);
  const top = Math.round(
    height - bezel - (device.shows * screen * height) / width,
  );
  const caption = (name === "ipad" && shot.ipadCaption) || shot.caption;
  const { island } = device;
  const of = (fraction) => `${Math.round(fraction * screen)}px`;
  return `<!doctype html><meta charset="utf-8"><style>
    @font-face { font-family: Geist; src: url("${font}"); font-weight: 100 900; }
    * { margin: 0; box-sizing: border-box; }
    body {
      width: ${width}px; height: ${height}px; overflow: hidden;
      position: relative; background: ${shot.cloth};
    }
    h1 {
      position: absolute; top: 0; height: ${top}px;
      left: ${px((1 - device.screen) / 2)}; right: ${px((1 - device.screen) / 2)};
      display: flex; align-items: center;
      font: 600 ${px(device.caption)}/1.06 Geist; letter-spacing: -0.03em;
      color: ${shot.ink}; text-wrap: balance;
    }
    .device {
      position: absolute; top: ${top}px;
      left: 50%; transform: translateX(-50%);
      width: ${screen + 2 * bezel}px; padding: ${bezel}px;
      border-radius: ${radius + bezel}px; background: #050506;
      box-shadow: 0 0 0 ${px(0.004)} #3a3b40, 0 ${px(0.02)} ${px(0.07)} rgb(0 0 0 / 28%);
    }
    img { display: block; width: 100%; border-radius: ${radius}px; }
    i {
      position: absolute; left: 50%; transform: translateX(-50%);
      border-radius: 999px; background: #000;
      ${island ? `top: calc(${bezel}px + ${of(island.top)}); width: ${of(island.width)}; height: ${of(island.height)};` : "display: none;"}
    }
  </style><h1>${escape(caption)}</h1><div class="device"><img src="${capture}"><i></i></div>`;
}

// A PNG's size is in its header.
const size = (png) => ({
  width: png.readUInt32BE(16),
  height: png.readUInt32BE(20),
});

const exists = (path) =>
  stat(path).then(
    () => true,
    () => false,
  );

const browser = await chromium.launch();
await mkdir(out, { recursive: true });
const work = await mkdtemp(`${out}-`);
try {
  for (const [name, device] of Object.entries(devices)) {
    if (!(await exists(join(raw, name)))) continue;
    const framed = await mkdtemp(join(work, `${name}-`));
    for (const shot of shots) {
      const png = await readFile(join(raw, name, `${shot.shot}.png`));
      const { width, height } = size(png);
      const tab = await browser.newPage({ viewport: { width, height } });
      const html = join(work, "page.html");
      await writeFile(
        html,
        page({
          shot,
          name,
          capture: `data:image/png;base64,${png.toString("base64")}`,
          width,
          height,
          device,
        }),
      );
      // From a file, so the page may load the font from one.
      await tab.goto(pathToFileURL(html).href);
      await tab.evaluate(() => globalThis.document.fonts.ready);
      await tab.screenshot({ path: join(framed, `${shot.shot}.png`) });
      await tab.close();
    }
    // Only a whole set replaces the last one.
    await rm(join(out, name), { recursive: true, force: true });
    await rename(framed, join(out, name));
  }
} finally {
  await browser.close();
  await rm(work, { recursive: true, force: true });
}
console.log("Framed screenshots in", out);

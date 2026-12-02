// Frames the App Store screenshots: each capture from `mise ios:screenshots`
// in a drawn device, under its caption from screenshots.json, in the web
// app's dark colors and Geist. Each comes out at its capture's own size, one
// App Store Connect accepts, as a PNG without the alpha it refuses.
//
//   node mobile/store/ios/frame.mjs
//
// A device with no captures is left out, and its last framed set left alone.

import { cp, mkdtemp, readFile, rm, stat, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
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

// Fractions of the image's width, except the corner radii, which are of the
// screen's.
const devices = {
  iphone: { screen: 0.8, bezel: 0.014, radius: 0.13, caption: 0.088, top: 0.1 },
  ipad: { screen: 0.8, bezel: 0.02, radius: 0.028, caption: 0.062, top: 0.06 },
};

const shots = JSON.parse(
  await readFile(join(here, "screenshots.json"), "utf8"),
);
const escape = (text) => text.replace(/&/g, "&amp;").replace(/</g, "&lt;");

function page({ caption, capture, width, height, device, index }) {
  const px = (fraction) => `${Math.round(fraction * width)}px`;
  const screen = Math.round(device.screen * width);
  const radius = Math.round(device.radius * screen);
  const bezel = Math.round(device.bezel * width);
  // The glow behind the device moves across the set.
  const glow = 15 + ((index * 37) % 70);
  return `<!doctype html><meta charset="utf-8"><style>
    @font-face { font-family: Geist; src: url("${font}"); font-weight: 100 900; }
    * { margin: 0; box-sizing: border-box; }
    body {
      width: ${width}px; height: ${height}px; overflow: hidden;
      display: flex; flex-direction: column; align-items: center;
      background:
        radial-gradient(90% 45% at ${glow}% 38%, oklch(0.45 0.18 280 / 60%), transparent),
        linear-gradient(oklch(0.2 0.03 280), oklch(0.14 0.01 280));
    }
    h1 {
      font: 700 ${px(device.caption)}/1.1 Geist; letter-spacing: -0.035em;
      color: oklch(0.985 0 0); text-align: center; text-wrap: balance;
      padding: 0 ${px(0.07)};
      /* Room for two lines, so the device sits at one height in every image. */
      flex: none; display: grid; place-items: center;
      height: ${px(device.caption * 2.2 + device.top)};
    }
    .device {
      flex: none; padding: ${bezel}px; border-radius: ${radius + bezel}px;
      background: #0b0b0d;
      box-shadow: 0 0 0 ${Math.max(2, Math.round(bezel / 5))}px oklch(0.42 0.02 280),
        0 ${px(0.03)} ${px(0.09)} rgb(0 0 0 / 60%);
    }
    img { display: block; width: ${screen}px; border-radius: ${radius}px; }
  </style><h1>${escape(caption)}</h1><div class="device"><img src="${capture}"></div>`;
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
const work = await mkdtemp(join(tmpdir(), "shisho-framed-"));
try {
  for (const [name, device] of Object.entries(devices)) {
    if (!(await exists(join(raw, name)))) continue;
    const framed = await mkdtemp(join(work, `${name}-`));
    for (const [index, { shot, caption }] of shots.entries()) {
      const png = await readFile(join(raw, name, `${shot}.png`));
      const { width, height } = size(png);
      const tab = await browser.newPage({ viewport: { width, height } });
      const html = join(work, "page.html");
      await writeFile(
        html,
        page({
          caption,
          capture: `data:image/png;base64,${png.toString("base64")}`,
          width,
          height,
          device,
          index,
        }),
      );
      // From a file, so the page may load the font from one.
      await tab.goto(pathToFileURL(html).href);
      await tab.evaluate(() => globalThis.document.fonts.ready);
      await tab.screenshot({ path: join(framed, `${shot}.png`) });
      await tab.close();
    }
    // Only a whole set replaces the last one.
    await rm(join(out, name), { recursive: true, force: true });
    await cp(framed, join(out, name), { recursive: true });
  }
} finally {
  await browser.close();
  await rm(work, { recursive: true, force: true });
}
console.log("Framed screenshots in", out);

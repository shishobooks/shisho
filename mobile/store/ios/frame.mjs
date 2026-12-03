// Frames the App Store screenshots: lays out the captures `mise
// ios:screenshots` takes, in both appearances, in drawn devices under their
// captions, as screenshots.mjs says for each device. Each image comes out at
// the size its device's captures are, one App Store Connect accepts, as a PNG
// without the alpha it refuses.
//
//   node mobile/store/ios/frame.mjs
//
// A device missing captures is left out, and its last framed set left alone.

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

import { captions, ipad, iphone } from "./screenshots.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, "..", "..", "..");
const raw = join(root, "tmp/app-store/raw");
const out = join(root, "tmp/app-store/framed");
const url = (path) => pathToFileURL(join(root, path)).href;

// Each device's size, and its frame: a straight-on render with the screen cut
// out, the plate's size in its own pixels, and the screen's place in it. The
// screen's corners and the iPhone's Dynamic Island are in capture pixels.
const devices = {
  iphone: {
    layout: iphone,
    width: 1320,
    height: 2868,
    plate: {
      file: "iphone.webp",
      width: 2580,
      screen: { left: 740.8245, top: 306.7912, width: 1098.3511 },
    },
    corner: 176,
    island: true,
    lockup: 1,
    caption: { top: 150, size: 126, subtitle: 46, width: 1000, inset: 100 },
  },
  ipad: {
    layout: ipad,
    width: 2064,
    height: 2752,
    plate: {
      file: "ipad.webp",
      width: 3150,
      screen: { left: 690.7262, top: 320.9683, width: 1768.5476 },
    },
    corner: 60,
    island: false,
    lockup: 1.4,
    caption: { top: 150, size: 172, subtitle: 62, width: 1500, inset: 150 },
  },
};

const tones = {
  dark: {
    ink: "#fafafa",
    accent: "#c4b5fd",
    mark: "#c4b5fd",
    icon: { color: "#c4b5fd", opacity: 0.16 },
    background: () =>
      "radial-gradient(ellipse 85% 60% at 50% 55%,#24212f 0%,#1a191e 55%,#151517 100%)",
  },
  light: {
    ink: "#1b1530",
    accent: "#4f42c9",
    mark: "#6a52c8",
    icon: { color: "#4f42c9", opacity: 0.13 },
    background: ([x, y]) =>
      `radial-gradient(ellipse 80% 45% at ${x}% ${y}%,#cfc0fa 0%,#e4dbfd 50%,#f8f6fe 100%)`,
  },
};

const shadows = {
  dark: "drop-shadow(0 40px 70px rgba(0,0,0,.55)) drop-shadow(0 8px 16px rgba(0,0,0,.4))",
  soft: "drop-shadow(0 10px 22px rgba(42,31,92,.2)) drop-shadow(0 30px 60px rgba(75,63,181,.12))",
  light:
    "drop-shadow(0 12px 24px rgba(42,31,92,.22)) drop-shadow(0 60px 120px rgba(75,63,181,.22))",
};

// The logo's mark: a row of books on a shelf.
const mark = (color) =>
  `<g fill="${color}"><rect x="4" y="40" width="40" height="4" rx="1"/><rect x="8" y="12" width="7" height="28" rx="1"/><rect x="17" y="8" width="6" height="32" rx="1" opacity=".7"/><rect x="25" y="16" width="8" height="24" rx="1"/><rect x="35" y="10" width="5" height="30" rx="1" opacity=".7"/></g>`;

const lucide = (name) =>
  readFile(
    join(
      root,
      `mobile/ios/Shisho/Resources/Assets.xcassets/Lucide/${name}.imageset/${name}.svg`,
    ),
    "utf8",
  );

// What screenshots.mjs draws with, for one device.
function tools(name, device) {
  const { width: W, height: H, plate } = device;
  const capture = (appearance, shot) =>
    pathToFileURL(join(raw, appearance, name, `${shot}.png`)).href;

  // A device, straight on: its screen width wide, its screen's top at top,
  // centered on cx, and turned. cover lays the top of another capture over
  // the screen's.
  const draw = (appearance, shot, [cx, top, width, turn], options = {}) => {
    const scale = width / W;
    const height = (width * H) / W;
    const k = width / plate.screen.width;
    const island = device.island ? `<i class="island"></i>` : "";
    const cover = options.cover
      ? `<div style="position:absolute;left:0;top:0;width:100%;height:${options.cover.height}px;overflow:hidden"><img src="${capture(appearance, options.cover.capture)}" style="width:${W}px;height:${H}px"></div>`
      : "";
    return `<div class="turn" style="transform:rotate(${turn}deg);transform-origin:${cx}px ${top + height / 2}px;z-index:${options.z ?? 1}">
      <div class="device" style="left:${cx - (plate.width * k) / 2}px;top:${top - plate.screen.top * k}px;width:${plate.width * k}px;filter:${shadows[options.shadow ?? "light"]}">
        <img class="plate" src="${url(`mobile/store/ios/devices/${plate.file}`)}">
        <div class="screen" style="width:${W}px;height:${H}px;border-radius:${device.corner}px;transform:translate(${plate.screen.left * k}px,${plate.screen.top * k}px) scale(${scale})"><img src="${capture(appearance, shot)}">${cover}${island}</div>
      </div>
    </div>`;
  };

  const piece = (
    appearance,
    shot,
    [x, y, w, h],
    [left, top],
    scale,
    turn,
    options,
  ) =>
    `<div class="lift${options.ring ? " ring" : ""}${options.plain ? " plain" : ""}" style="left:${left}px;top:${top}px;width:${w * scale}px;height:${h * scale}px;border-radius:${options.corner * scale}px;transform:rotate(${turn}deg);z-index:${options.z}"><img src="${capture(appearance, shot)}" style="left:${-x * scale}px;top:${-y * scale}px;width:${W * scale}px;height:${H * scale}px;${options.filter ? `filter:${options.filter}` : ""}"></div>`;

  // A piece of a device's screen lifted off it, where it sits, grown by
  // scale, turned more, and nudged by dx and dy.
  const lift = (
    appearance,
    shot,
    box,
    [cx, top, width, turn],
    scale,
    options = {},
  ) => {
    const [x, y, w, h] = box;
    const k = width / W;
    const middle = top + (width * H) / W / 2;
    const dx = cx - width / 2 + (x + w / 2) * k - cx;
    const dy = top + (y + h / 2) * k - middle;
    const a = (turn * Math.PI) / 180;
    const mx = cx + dx * Math.cos(a) - dy * Math.sin(a) + (options.dx ?? 0);
    const my = middle + dx * Math.sin(a) + dy * Math.cos(a) + (options.dy ?? 0);
    const s = k * scale;
    return piece(
      appearance,
      shot,
      box,
      [mx - (w * s) / 2, my - (h * s) / 2],
      s,
      turn + (options.turn ?? 0),
      {
        corner: options.corner ?? 30,
        z: 5,
        ...options,
      },
    );
  };

  // A piece of a capture on its own, centered on cx and cy.
  const float = (appearance, shot, box, cx, cy, scale, options = {}) => {
    const [, , w, h] = box;
    return piece(
      appearance,
      shot,
      box,
      [cx - (w * scale) / 2, cy - (h * scale) / 2],
      scale,
      options.turn ?? 0,
      {
        corner: options.corner ?? 20,
        z: 6,
        ...options,
      },
    );
  };

  // A slot across the image at y that what's drawn rises out of: cut off at
  // it, darkening toward it, above a groove with a lit lip.
  const slot = (y, inner) =>
    `<div style="position:absolute;inset:0;clip-path:inset(0 0 ${H - y}px 0);z-index:1">${inner}<div style="position:absolute;left:0;right:0;top:${y - 140}px;height:140px;background:linear-gradient(to bottom,transparent,rgba(42,31,92,.10));z-index:3"></div></div><div style="position:absolute;left:40px;right:40px;top:${y - 4}px;height:8px;border-radius:4px;background:rgba(42,31,92,.16);box-shadow:inset 0 2px 3px rgba(42,31,92,.22),0 2px 0 rgba(255,255,255,.9);-webkit-mask-image:linear-gradient(to right,transparent,#000 12%,#000 88%,transparent);z-index:2"></div>`;

  return { device: draw, lift, float, slot };
}

const glow = ([x, y, r, color, opacity]) =>
  `<div style="position:absolute;left:${x - r}px;top:${y - r}px;width:${2 * r}px;height:${2 * r}px;border-radius:50%;background:radial-gradient(circle,${color} 0%,transparent 70%);opacity:${opacity}"></div>`;

async function icon([name, x, y, size, turn], { color, opacity }) {
  const svg = (await lucide(name))
    .replace(/stroke="#000"/, `stroke="${color}"`)
    .replace(/stroke-width="2"/, 'stroke-width="1.6"')
    .replace(/width="24" height="24"/, `width="${size}" height="${size}"`);
  return `<div style="position:absolute;left:${x - size / 2}px;top:${y - size / 2}px;width:${size}px;height:${size}px;transform:rotate(${turn}deg);opacity:${opacity};z-index:0">${svg}</div>`;
}

async function page(name, device, key) {
  const tile = device.layout[key];
  const { headline, subtitle } = captions[key];
  const tone = tones[tile.tone];
  const caption = { ...device.caption, ...tile.caption };
  const align = caption.align ?? "center";
  const icons = await Promise.all(
    (tile.icons ?? []).map((i) => icon(i, tone.icon)),
  );
  const lockup = caption.lockup
    ? `<div class="lockup"><svg viewBox="4 6 40 38" style="width:56px;height:53px">${mark(tone.mark)}</svg><span>SHISHO</span><em>司書</em></div>`
    : "";
  return `<!doctype html><meta charset="utf-8"><style>
    @font-face { font-family: Geist; src: url("${url("node_modules/@fontsource-variable/geist/files/geist-latin-wght-normal.woff2")}"); font-weight: 100 900; }
    @font-face { font-family: Wordmark; src: url("${url("mobile/ios/Shisho/Resources/Fonts/ShishoWordmark-Bold.ttf")}"); }
    @font-face { font-family: WordmarkJP; src: url("${url("mobile/ios/Shisho/Resources/Fonts/ShishoWordmarkJP-Regular.ttf")}"); }
    * { margin: 0; box-sizing: border-box; }
    body {
      width: ${device.width}px; height: ${device.height}px; overflow: hidden;
      position: relative; background: ${tone.background(tile.light)};
    }
    .turn { position: absolute; inset: 0; }
    .device { position: absolute; }
    .plate {
      display: block; width: 100%;
      filter: saturate(.3) brightness(.72) contrast(1.08);
    }
    .screen {
      position: absolute; left: 0; top: 0; transform-origin: 0 0;
      overflow: hidden; background: #000;
    }
    .screen > img { display: block; width: 100%; height: 100%; }
    .island {
      position: absolute; left: 50%; top: 42px; width: 372px; height: 108px;
      margin-left: -186px; border-radius: 99px; background: #000;
    }
    .lift {
      position: absolute; overflow: hidden;
      box-shadow: 0 0 0 2px rgba(184,169,245,.26), 0 16px 38px rgba(20,12,50,.26), 0 3px 8px rgba(20,12,50,.16);
    }
    .lift::after {
      content: ""; position: absolute; inset: 0; border-radius: inherit;
      box-shadow: inset 0 0 0 2px rgba(255,255,255,.14);
    }
    .lift.ring { box-shadow: 0 0 0 3px rgba(196,181,253,.7), 0 22px 50px rgba(0,0,0,.55); }
    .lift.plain { box-shadow: 0 18px 44px rgba(0,0,0,.34), 0 4px 10px rgba(0,0,0,.2); }
    .lift img { position: absolute; max-width: none; }
    .caption {
      position: absolute; left: 0; right: 0; top: ${caption.top}px;
      padding: 0 ${align === "center" ? 0 : caption.inset}px;
      text-align: ${align}; color: ${tone.ink}; font-family: Geist;
    }
    h1 {
      font-size: ${caption.size}px; font-weight: 800; letter-spacing: -.022em;
      line-height: 1.04; white-space: nowrap;
    }
    h1 span:first-child { font-weight: 560; }
    h1 span:last-child { color: ${tone.accent}; }
    p {
      font-size: ${caption.subtitle}px; font-weight: 500; line-height: 1.3;
      max-width: ${caption.width}px; opacity: .72;
      margin: 30px ${align === "left" ? "auto 0 0" : "auto 0 auto"};
    }
    .lockup {
      zoom: ${device.lockup}; display: inline-flex; align-items: flex-end;
      gap: 12px; font: 700 58px/.8 Wordmark; letter-spacing: .04em;
      margin-bottom: ${caption.lockupGap ?? 40}px;
    }
    .lockup em {
      font: 400 29px WordmarkJP; letter-spacing: .04em;
      align-self: flex-start; color: ${tone.mark}; margin-left: -4px;
    }
  </style>
  ${(tile.glows ?? []).map(glow).join("")}
  ${icons.join("")}
  ${tile.draw(tools(name, device))}
  <div class="caption">${lockup}<h1>${headline.map((line) => `<span>${line}</span>`).join("<br>")}</h1><p>${subtitle}</p></div>`;
}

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
    const missing = [];
    for (const appearance of Object.keys(tones)) {
      if (!(await exists(join(raw, appearance, name))))
        missing.push(appearance);
    }
    if (missing.length > 0) {
      console.log(
        `No ${missing.join(" or ")} ${name} captures; leaving its screenshots`,
      );
      continue;
    }
    const framed = await mkdtemp(join(work, `${name}-`));
    for (const key of Object.keys(device.layout)) {
      const tab = await browser.newPage({
        viewport: { width: device.width, height: device.height },
      });
      const html = join(work, "page.html");
      await writeFile(html, await page(name, device, key));
      // From a file, so the page may load the captures and fonts from files.
      await tab.goto(pathToFileURL(html).href);
      await tab.evaluate(() => globalThis.document.fonts.ready);
      // A missing capture draws as nothing rather than failing the page.
      const broken = await tab.evaluate(() =>
        [...globalThis.document.images]
          .filter((image) => !image.complete || image.naturalWidth === 0)
          .map((image) => decodeURIComponent(new URL(image.src).pathname)),
      );
      if (broken.length > 0)
        throw new Error(`${name} ${key}: couldn't load ${broken.join(", ")}`);
      await tab.screenshot({ path: join(framed, `${key}.png`) });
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

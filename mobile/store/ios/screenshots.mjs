// The App Store screenshots, for frame.mjs: each one's caption, and how it's
// laid out on each device from the captures `mise ios:screenshots` takes,
// named in mobile/harness/screenshots/capture.yaml. App Store Connect shows
// them in the order of their keys, which name the framed files.
//
// Places and boxes are in pixels: a place is [center x, screen top, screen
// width, turn in degrees] on the image, and a box is [x, y, width, height] on
// a capture. A tile's tone, dark or light, picks its background, its ink and
// its icons' color, and alternates down the listing. Its icons are the app's
// own Lucide icons, faint behind everything: [name, x, y, size, turn].
//
// A lifted piece (lift) covers its place on the screen only while it's grown
// enough to: keep each offset within half of what it grows by.

const D = "dark";
const L = "light";

export const captions = {
  "1-library": {
    headline: ["Your library,", "in your pocket"],
    subtitle:
      "Access your ebooks, audiobooks, and comics on your own Shisho server from anywhere.",
  },
  "2-reader": {
    headline: ["Read", "your way"],
    subtitle: "Pick the font, size, spacing, margins, and theme that suit you.",
  },
  "3-player": {
    headline: ["Audiobooks", "at your pace"],
    subtitle:
      "Jump between chapters, add bookmarks, set a sleep timer, and listen over AirPlay or CarPlay.",
  },
  "4-comic": {
    headline: ["Comics", "and manga"],
    subtitle:
      "Read in each book's direction, scroll through webtoons, and pinch to zoom.",
  },
  "5-home": {
    headline: ["Pick up where", "you left off"],
    subtitle:
      "Every book you're reading or listening to, synced across all your devices.",
  },
  "6-downloads": {
    headline: ["Take it", "offline"],
    subtitle:
      "Download books to read without a connection. Your progress syncs once you're back online.",
  },
  "7-stats": {
    headline: ["See your", "reading add up"],
    subtitle:
      "Track books finished, time spent reading and listening, words read, and your average rating.",
  },
};

export const iphone = {
  "1-library": {
    tone: D,
    caption: { lockup: true, lockupGap: 150, width: 1060 },
    glows: [
      [660, 200, 520, "#b4a7f5", 0.13],
      [820, 1800, 950, "#5d4fc0", 0.3],
    ],
    icons: [
      ["book-open", 150, 1420, 150, -12],
      ["headphones", 190, 2050, 130, 10],
      ["layers", 120, 2620, 120, -6],
    ],
    draw: ({ device, lift }) => {
      const place = [860, 1080, 960, 0];
      return (
        device(D, "library", place, { shadow: "dark" }) +
        lift(D, "library", [44, 366, 556, 112], place, 1.35, {
          turn: -3,
          corner: 22,
          dx: -60,
          ring: true,
        })
      );
    },
  },
  "2-reader": {
    tone: L,
    light: [50, 58],
    caption: { width: 900 },
    icons: [
      ["palette", 110, 560, 120, -8],
      ["sun", 1210, 520, 120, 10],
    ],
    draw: ({ device }) =>
      device(L, "reader-light", [280, 1030, 700, -6], { shadow: "soft" }) +
      device(D, "reader-dark", [1040, 1030, 700, 6], { shadow: "soft" }) +
      device(L, "reader-sepia", [660, 800, 760, 0], { shadow: "soft", z: 2 }),
  },
  "3-player": {
    tone: D,
    caption: { top: 2290, width: 1060 },
    glows: [[660, 1100, 1000, "#4a3d86", 0.6]],
    icons: [
      ["list-music", 130, 700, 120, -8],
      ["moon", 1200, 860, 110, 10],
      ["bookmark-plus", 150, 1500, 110, 6],
      ["headphones", 1190, 1700, 130, -6],
    ],
    draw: ({ device, lift }) => {
      const place = [660, 170, 900, 0];
      return (
        device(D, "player", place, { shadow: "dark" }) +
        lift(D, "player", [50, 2566, 380, 230], place, 1.45, {
          turn: -3,
          corner: 36,
          dx: -40,
          dy: 40,
          ring: true,
        })
      );
    },
  },
  "4-comic": {
    tone: L,
    light: [45, 55],
    caption: { align: "left", width: 980 },
    icons: [
      ["arrow-down-up", 1180, 880, 120, 8],
      ["search", 1210, 1700, 110, -6],
      ["layers", 110, 2600, 120, 6],
    ],
    draw: ({ device, lift }) => {
      const place = [600, 700, 860, -5];
      // The page count, which the reader shows faintly on black.
      return (
        device(D, "comic", place, { shadow: "soft" }) +
        lift(D, "comic", [400, 2690, 520, 90], place, 2.2, {
          turn: 5,
          corner: 45,
          dx: 160,
          dy: -45,
          ring: true,
          filter: "brightness(1.7)",
        })
      );
    },
  },
  "5-home": {
    tone: D,
    caption: { width: 1000 },
    glows: [[560, 1500, 1000, "#4a3d86", 0.55]],
    icons: [
      ["history", 1225, 1250, 120, 8],
      ["bookmark", 1235, 1900, 110, -6],
      ["refresh-cw", 110, 640, 110, -8],
      ["headphones", 1230, 640, 110, 8],
    ],
    draw: ({ device, lift }) => {
      const place = [640, 860, 1060, -6];
      return (
        device(D, "home", place, { shadow: "dark" }) +
        lift(D, "home", [48, 582, 490, 406], place, 1.16, {
          turn: -3,
          corner: 34,
          dx: -36,
          ring: true,
        }) +
        lift(D, "home", [570, 582, 490, 406], place, 1.16, {
          turn: 3,
          corner: 34,
          dx: 30,
          dy: 20,
          ring: true,
        })
      );
    },
  },
  "6-downloads": {
    tone: L,
    light: [50, 35],
    caption: { top: 2220, width: 1000 },
    icons: [
      ["download", 170, 2740, 110, -8],
      ["wifi-off", 1150, 2730, 110, 8],
      ["refresh-cw", 90, 1500, 100, 10],
      ["arrow-down-to-line", 1235, 1100, 100, -6],
    ],
    draw: ({ device, lift }) => {
      // Off the top, cut below the header, so the rows fill the screen.
      const place = [660, -275, 1060, 0];
      return (
        device(L, "downloads", place) +
        lift(L, "downloads", [48, 879, 1222, 240], place, 1.12, {
          turn: -2,
          corner: 30,
          dx: -45,
        }) +
        lift(L, "downloads", [48, 1358, 1222, 240], place, 1.12, {
          turn: 2,
          corner: 30,
          dx: 45,
        }) +
        lift(L, "downloads", [48, 1838, 1222, 240], place, 1.12, {
          turn: -1.5,
          corner: 30,
          dx: -40,
        })
      );
    },
  },
  "7-stats": {
    tone: D,
    caption: { width: 1000 },
    glows: [[660, 1700, 1100, "#3d3560", 0.9]],
    icons: [
      ["chart-column", 130, 640, 120, -8],
      ["clock", 1200, 640, 120, 8],
      ["star", 120, 2600, 110, 6],
    ],
    draw: ({ device, float }) =>
      // Scrolled to the chart of reading and listening, whose capture shows
      // the page's title faintly behind the status bar: the top of the
      // unscrolled one covers it.
      device(L, "stats-time", [660, 820, 1000, 0], {
        shadow: "dark",
        cover: { capture: "stats", height: 180 },
      }) +
      // Books finished and Average Rating.
      float(L, "stats", [48, 620, 597, 276], 330, 1200, 0.95, {
        turn: -4,
        corner: 32,
        plain: true,
      }) +
      float(L, "stats", [675, 1233, 597, 276], 1000, 2330, 0.95, {
        turn: 3,
        corner: 32,
        plain: true,
      }),
  },
};

// The iPad's screens leave room below what they show, so most of its devices
// run off an edge rather than show blank screen.
export const ipad = {
  "1-library": {
    tone: D,
    caption: { top: 140, lockup: true, lockupGap: 110 },
    glows: [
      [1032, 200, 800, "#b4a7f5", 0.13],
      [1032, 1900, 1400, "#5d4fc0", 0.3],
    ],
    icons: [
      ["book-open", 190, 560, 180, -12],
      ["headphones", 1880, 620, 170, 10],
    ],
    draw: ({ device, lift }) => {
      const place = [1032, 1080, 1720, 0];
      return (
        device(D, "library", place, { shadow: "dark" }) +
        lift(D, "library", [24, 180, 984, 84], place, 1.3, {
          turn: -2,
          corner: 20,
          dx: -40,
          ring: true,
        })
      );
    },
  },
  "2-reader": {
    tone: L,
    light: [50, 58],
    caption: { width: 1300 },
    icons: [
      ["palette", 190, 560, 170, -8],
      ["sun", 1880, 520, 170, 10],
    ],
    draw: ({ device }) =>
      device(L, "reader-light", [470, 1090, 1100, -6], { shadow: "soft" }) +
      device(D, "reader-dark", [1594, 1090, 1100, 6], { shadow: "soft" }) +
      device(L, "reader-sepia", [1032, 860, 1250, 0], {
        shadow: "soft",
        z: 2,
      }),
  },
  "3-player": {
    tone: D,
    caption: { top: 2080 },
    glows: [[1032, 1050, 1400, "#4a3d86", 0.6]],
    icons: [
      ["list-music", 180, 600, 170, -8],
      ["moon", 1890, 820, 150, 10],
      ["bookmark-plus", 190, 1500, 150, 6],
      ["headphones", 1880, 1700, 170, -6],
    ],
    draw: ({ device, lift }) => {
      const place = [1032, 140, 1350, 0];
      return (
        device(D, "player", place, { shadow: "dark" }) +
        lift(D, "player", [416, 2562, 256, 118], place, 2.4, {
          turn: -3,
          corner: 26,
          dx: -60,
          dy: 30,
          ring: true,
        })
      );
    },
  },
  "4-comic": {
    tone: L,
    light: [45, 55],
    caption: { align: "left", width: 1300 },
    icons: [
      ["arrow-down-up", 1820, 300, 170, 8],
      ["search", 1860, 640, 150, -6],
    ],
    draw: ({ device, lift }) => {
      const place = [1060, 840, 1400, -4];
      return (
        device(D, "comic", place, { shadow: "soft" }) +
        lift(D, "comic", [860, 2640, 350, 76], place, 2.4, {
          turn: 4,
          corner: 38,
          dx: 150,
          dy: -30,
          ring: true,
          filter: "brightness(1.7)",
        })
      );
    },
  },
  "5-home": {
    tone: D,
    glows: [[900, 1600, 1400, "#4a3d86", 0.55]],
    icons: [
      ["refresh-cw", 180, 620, 160, -8],
      ["headphones", 1880, 620, 160, 8],
    ],
    draw: ({ device, lift }) => {
      const place = [1000, 940, 1800, -5];
      return (
        device(D, "home", place, { shadow: "dark" }) +
        lift(D, "home", [160, 324, 336, 280], place, 1.35, {
          turn: -3,
          corner: 24,
          dx: -40,
          dy: 12,
          ring: true,
        }) +
        lift(D, "home", [508, 324, 336, 280], place, 1.35, {
          turn: 3,
          corner: 24,
          dx: 35,
          dy: 18,
          ring: true,
        })
      );
    },
  },
  "6-downloads": {
    tone: L,
    light: [50, 40],
    caption: { top: 2110 },
    icons: [
      ["download", 420, 280, 160, -8],
      ["wifi-off", 1640, 300, 160, 8],
      ["refresh-cw", 1030, 200, 130, 10],
    ],
    draw: ({ device, lift, slot }) => {
      // Rising from a slot just below Remove All Downloads, which hides the
      // empty screen under it and leaves the caption room below.
      const y = 2010;
      const width = 1720;
      const place = [1032, y - (1800 * width) / 2064, width, 0];
      return (
        slot(y, device(L, "downloads", place)) +
        lift(L, "downloads", [385, 530, 1293, 160], place, 1.1, {
          turn: -2,
          corner: 24,
          dx: -45,
        }) +
        lift(L, "downloads", [385, 850, 1293, 160], place, 1.1, {
          turn: 2,
          corner: 24,
          dx: 45,
        }) +
        lift(L, "downloads", [385, 1170, 1293, 160], place, 1.1, {
          turn: -1.5,
          corner: 24,
          dx: -40,
        })
      );
    },
  },
  "7-stats": {
    tone: D,
    glows: [[1032, 1700, 1500, "#3d3560", 0.9]],
    icons: [
      ["chart-column", 180, 620, 160, -8],
      ["clock", 1880, 620, 160, 8],
    ],
    draw: ({ device, lift }) => {
      // The iPad's page fits both charts without scrolling.
      const place = [1032, 880, 1800, 0];
      return (
        device(L, "stats", place, { shadow: "dark" }) +
        // Books finished and Average Rating.
        lift(L, "stats", [160, 348, 572, 196], place, 1.22, {
          turn: -3,
          corner: 26,
          dx: -50,
          dy: 12,
          plain: true,
        }) +
        lift(L, "stats", [1330, 557, 574, 188], place, 1.22, {
          turn: 3,
          corner: 26,
          dx: 25,
          dy: 8,
          plain: true,
        })
      );
    },
  },
};

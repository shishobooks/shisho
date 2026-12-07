import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

// Reading Stats is drawn three times, by the web app and by the Shisho app
// on iOS and on Android, and they should say and look the same. These read
// each side's sources and fail when one gains, loses, or rewords an Overview
// card, tile, or note another doesn't, or when an app's chart or calendar
// colors drift from the web's. The Calendar tab's words aren't compared: a
// phone lays it out differently, with words of its own.

const read = (path: string) =>
  readFileSync(fileURLToPath(new URL(path, import.meta.url)), "utf8");

const webPage = read("../components/pages/ReadingStatsPage.tsx");
const webSections = read("../components/library/ReadingStatsSections.tsx");
const appStats = read("../../mobile/ios/Shisho/UI/ReadingStatsView.swift");
const android = "../../mobile/android/app/src/main/";
const androidStats = read(
  `${android}kotlin/com/shishobooks/shisho/ui/ReadingStatsScreen.kt`,
);
const androidCharts = read(
  `${android}kotlin/com/shishobooks/shisho/ui/StatsCharts.kt`,
);
const androidTheme = read(
  `${android}kotlin/com/shishobooks/shisho/ui/Theme.kt`,
);
const androidResources = read(`${android}res/values/strings.xml`);
const css = read("../index.css");

const squash = (text: string) => text.replace(/\s+/g, " ").trim();

const between = (source: string, start: string, end: string) => {
  const from = source.indexOf(start);
  const to = source.indexOf(end, from + start.length);
  if (from < 0 || to < 0) {
    throw new Error(`can't find ${start} … ${end}`);
  }
  return source.slice(from, to);
};

const all = (source: string, pattern: RegExp) =>
  [...source.matchAll(pattern)].flatMap((m) =>
    m.slice(1).filter((s): s is string => s !== undefined),
  );

// What the web's Overview shows: its tiles, its cards' titles (a range's
// two wordings included), their empty messages, and the notes under them.
const webStrings = () => {
  const body = between(webPage, "const StatsBody", "const FINISHED_PER_PAGE");
  return [
    // Plain or in braces: label="Kind" and label={"Kind"} alike.
    ...all(body, /label=\{?"([^"]+)"/g),
    ...all(body, /title=\{?"([^"]+)"/g),
    ...all(body, /title=\{\s*byYear\s*\?\s*"([^"]+)"\s*:\s*"([^"]+)"\s*\}/g),
    ...all(body, /emptyMessage=\{?"([^"]+)"/g),
    ...all(webSections, /<EmptyNote>([^<{]+)<\/EmptyNote>/g),
    ...all(
      between(webSections, "export const PaceList", "export const PlaceList"),
      /<p className="mt-3 text-xs text-muted-foreground">([^<]+)<\/p>/g,
    ),
  ].map(squash);
};

// The same from the iOS app's Overview.
const appStrings = () =>
  [
    ...all(
      appStats,
      /StatTile(?:Frame)?\(label: String\(localized: "([^"]+)"\)/g,
    ),
    ...all(appStats, /StatsCard\(title: String\(localized: "([^"]+)"\)/g),
    ...all(
      appStats,
      /StatsCard\(title: year == nil \? String\(localized: "([^"]+)"\)\s*:\s*String\(localized: "([^"]+)"\)/g,
    ),
    ...all(appStats, /emptyMessage: String\(localized: "([^"]+)"\)/g),
    ...all(appStats, /EmptyNote\(text: String\(localized: "([^"]+)"\)\)/g),
    ...all(
      between(appStats, "private struct PaceList", "private struct PlaceList"),
      /Text\("([^"]+)"\)/g,
    ),
  ].map(squash);

// Android's words are in strings.xml, by name, as Android escapes them.
const androidString = (name: string) => {
  const match = androidResources.match(
    new RegExp(`<string name="${name}"[^>]*>([^<]*)</string>`),
  );
  if (!match) throw new Error(`no string ${name} in strings.xml`);
  return match[1].replace(/\\(['"])/g, "$1");
};

// The same from the Android app's Overview, each R.string resolved.
const androidStrings = () =>
  [
    ...all(androidStats, /StatTile(?:Frame)?\(text\(R\.string\.(\w+)\)/g),
    ...all(androidStats, /StatsCard\(text\(R\.string\.(\w+)\)/g),
    ...all(
      androidStats,
      /StatsCard\(text\(if \(year == null\) R\.string\.(\w+) else R\.string\.(\w+)\)/g,
    ),
    ...all(androidStats, /emptyMessage = text\(R\.string\.(\w+)\)/g),
    ...all(androidStats, /EmptyNote\(text\(R\.string\.(\w+)\)\)/g),
    ...all(
      between(androidStats, "private fun PaceList", "private fun PlaceList"),
      /\bText\(text\(R\.string\.(\w+)\)/g,
    ),
  ]
    .map(androidString)
    .map(squash);

describe.each([
  {
    app: "iOS",
    strings: appStrings,
    // Swift spells its words in place.
    says: (s: string) => squash(appStats).includes(`"${s}"`),
  },
  {
    app: "Android",
    strings: androidStrings,
    says: (s: string) => androidStrings().includes(s),
  },
])(
  "Reading Stats on the web and in the Shisho app on $app",
  ({ strings, says }) => {
    it("finds what each side shows", () => {
      // A guard against the patterns silently matching nothing.
      expect(webStrings().length).toBeGreaterThan(15);
      expect(strings().length).toBeGreaterThan(15);
    });

    it("says everything the web says in the app", () => {
      const missing = webStrings().filter((s) => !says(s));
      expect(missing).toEqual([]);
    });

    it("says everything the app says on the web", () => {
      const web = squash(webPage + webSections);
      // A string the app fills in, like "No \(noun.many) match.", can't be
      // looked for word for word.
      const missing = strings()
        .filter((s) => !s.includes("\\(") && !s.includes("%1$"))
        .filter((s) => !web.includes(s));
      expect(missing).toEqual([]);
    });
  },
);

// OKLCH to 8-bit sRGB, as CSS Color 4 converts it, for comparing the web's
// colors with the app's asset catalog.
const oklchToSRGB = (l: number, c: number, h: number): number[] => {
  const a = c * Math.cos((h * Math.PI) / 180);
  const b = c * Math.sin((h * Math.PI) / 180);
  const lms = [
    l + 0.3963377774 * a + 0.2158037573 * b,
    l - 0.1055613458 * a - 0.0638541728 * b,
    l - 0.0894841775 * a - 1.291485548 * b,
  ].map((v) => v ** 3);
  const linear = [
    4.0767416621 * lms[0] - 3.3077115913 * lms[1] + 0.2309699292 * lms[2],
    -1.2684380046 * lms[0] + 2.6097574011 * lms[1] - 0.3413193965 * lms[2],
    -0.0041960863 * lms[0] - 0.7034186147 * lms[1] + 1.707614701 * lms[2],
  ];
  return linear.map((v) => {
    const x = Math.min(1, Math.max(0, v));
    const encoded = x <= 0.0031308 ? 12.92 * x : 1.055 * x ** (1 / 2.4) - 0.055;
    return Math.round(255 * encoded);
  });
};

const cssColor = (block: string, name: string) => {
  const match = block.match(
    new RegExp(`--${name}:\\s*oklch\\(([\\d.]+) ([\\d.]+) ([\\d.]+)\\)`),
  );
  if (!match) throw new Error(`no --${name} in that block of index.css`);
  return oklchToSRGB(Number(match[1]), Number(match[2]), Number(match[3]));
};

interface ColorSet {
  colors: {
    appearances?: { value: string }[];
    color: { components: { red: string; green: string; blue: string } };
  }[];
}

const assetColor = (name: string, dark: boolean) => {
  const set = JSON.parse(
    read(
      `../../mobile/ios/Shisho/Resources/Assets.xcassets/${name}.colorset/Contents.json`,
    ),
  ) as ColorSet;
  const entry = set.colors.find(
    (c) => (c.appearances?.some((a) => a.value === "dark") ?? false) === dark,
  );
  if (!entry)
    throw new Error(`${name} has no ${dark ? "dark" : "light"} color`);
  const { red, green, blue } = entry.color.components;
  return [red, green, blue].map((v) => Number.parseInt(v, 16));
};

// An Android color, Color(0xAARRGGBB), named in one of Theme.kt's palettes.
const androidColor = (palette: string, name: string) => {
  const match = palette.match(
    new RegExp(`${name} = Color\\(0x[0-9A-Fa-f]{2}([0-9A-Fa-f]{6})\\)`),
  );
  if (!match) throw new Error(`no ${name} in that palette of Theme.kt`);
  return [0, 2, 4].map((i) => Number.parseInt(match[1].slice(i, i + 2), 16));
};

describe("the Shisho app's chart colors", () => {
  it("draw reading and listening in the same steps as the web", () => {
    // Each side's own mapping, so neither can repoint a series alone.
    const light = between(css, ":root {", "}");
    expect(light).toMatch(/--reading:\s*var\(--chart-series-1\)/);
    expect(light).toMatch(/--listening:\s*var\(--chart-series-2\)/);
    expect(between(css, ".dark {", "}")).not.toMatch(/--(reading|listening):/);
    expect(appStats).toMatch(/static let reading = Color\("ChartSeries1"\)/);
    expect(appStats).toMatch(/static let listening = Color\("ChartSeries2"\)/);
    expect(androidCharts).toMatch(
      /val reading: Color @Composable get\(\) = Theme\.chartSeries1\b/,
    );
    expect(androidCharts).toMatch(
      /val listening: Color @Composable get\(\) = Theme\.chartSeries2\b/,
    );
  });

  it("give the calendar's Books the web's colors, in its order", () => {
    const hexes = (source: string, start: string, end: string) =>
      [...between(source, start, end).matchAll(/"(#[0-9a-fA-F]{6})"/g)].map(
        (m) => m[1].toLowerCase(),
      );
    const web = hexes(
      read("./readingCalendar.ts"),
      "export const BOOK_COLORS",
      "]",
    );
    const ios = hexes(
      read("../../mobile/ios/Shisho/UI/ReadingCalendarLayout.swift"),
      "static let bookColors: [String] = [",
      "]",
    );
    const android = hexes(
      read(
        "../../mobile/android/core/src/main/kotlin/com/shishobooks/shisho/core/CalendarLayout.kt",
      ),
      "val bookColors = listOf(",
      ")",
    );
    expect(web.length).toBeGreaterThan(0);
    expect(ios).toEqual(web);
    expect(android).toEqual(web);
  });

  const light = between(css, ":root {", "}");
  const dark = between(css, ".dark {", "}");

  const androidLight = between(
    androidTheme,
    "internal val light = Colors(",
    ")\n",
  );
  const androidDark = between(
    androidTheme,
    "internal val dark = Colors(",
    ")\n",
  );

  it.each([1, 2, 3])("match the web's --chart-series-%i", (step) => {
    const name = `chart-series-${step}`;
    const asset = `ChartSeries${step}`;
    // A channel off by one is rounding, not drift.
    for (const [want, got] of [
      [cssColor(light, name), assetColor(asset, false)],
      [cssColor(dark, name), assetColor(asset, true)],
      [cssColor(light, name), androidColor(androidLight, `chartSeries${step}`)],
      [cssColor(dark, name), androidColor(androidDark, `chartSeries${step}`)],
    ]) {
      want.forEach((channel, i) =>
        expect(Math.abs(channel - got[i])).toBeLessThanOrEqual(1),
      );
    }
  });
});

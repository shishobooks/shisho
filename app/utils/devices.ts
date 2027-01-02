import { DOCS_URL } from "@/constants/docs";
import {
  AppPlatformAndroid,
  AppPlatformIOS,
  ConnectionEReaderBrowser,
  ConnectionKoboSync,
  ConnectionKOReaderPlugin,
  ConnectionKOReaderSync,
  ConnectionOPDS,
  ConnectionShishoApp,
  DeviceTypeBrowser,
  DeviceTypeCrossInk,
  DeviceTypeCrossPoint,
  DeviceTypeKindle,
  DeviceTypeKobo,
  DeviceTypeKOReader,
  DeviceTypeOPDS,
  DeviceTypeShishoApp,
  ScopeLibrary,
  ScopeList,
  type AppPlatform,
  type Connection,
  type DeviceResponse,
  type DeviceType,
} from "@/types/generated/devices";
import type { BookDevice } from "@/types/generated/reach";

export const DEVICE_TYPE_LABELS: Record<DeviceType, string> = {
  [DeviceTypeKobo]: "Kobo",
  [DeviceTypeKindle]: "Kindle",
  [DeviceTypeKOReader]: "KOReader",
  [DeviceTypeCrossPoint]: "CrossPoint",
  [DeviceTypeCrossInk]: "CrossInk",
  [DeviceTypeOPDS]: "OPDS app",
  [DeviceTypeBrowser]: "Browser",
  [DeviceTypeShishoApp]: "Shisho app",
};

const APP_PLATFORM_LABELS: Record<AppPlatform, string> = {
  [AppPlatformIOS]: "Shisho iOS app",
  [AppPlatformAndroid]: "Shisho Android app",
};

/**
 * The name of one Device's type, which for a Shisho app Device names its
 * platform once the app has reported it.
 */
export const deviceTypeLabel = (
  device: Pick<DeviceResponse, "device_type" | "app_platform">,
) =>
  (isShishoApp(device) &&
    device.app_platform &&
    APP_PLATFORM_LABELS[device.app_platform]) ||
  DEVICE_TYPE_LABELS[device.device_type];

/**
 * Whether device is a Shisho app installation. The app made it by signing
 * in, and owns its type and credential; it reaches every Library its owner
 * can, with no Delivery Rules (ADR 0022).
 */
export const isShishoApp = (device: Pick<DeviceResponse, "device_type">) =>
  device.device_type === DeviceTypeShishoApp;

// The order Change Type offers the types in, with what each one is for.
export const DEVICE_TYPE_OPTIONS: { type: DeviceType; description: string }[] =
  [
    {
      type: DeviceTypeKobo,
      description:
        "A Kobo's built-in reader. Syncs over Wi-Fi and can also browse from the Kobo's web browser.",
    },
    {
      type: DeviceTypeKindle,
      description: "A Kindle's web browser.",
    },
    {
      type: DeviceTypeKOReader,
      description:
        "KOReader on any device. Signs in through the KOReader plugin, browses over OPDS, and syncs your reading position.",
    },
    {
      type: DeviceTypeCrossPoint,
      description:
        "CrossPoint on an Xteink X4, EEGOREAD A4, or other pocket e-reader. Browses over OPDS and syncs your reading position.",
    },
    {
      type: DeviceTypeCrossInk,
      description:
        "CrossInk, CrossPoint's fork, on the same pocket e-readers. Browses over OPDS and syncs your reading position.",
    },
    {
      type: DeviceTypeOPDS,
      description:
        "Another reading app that browses an OPDS catalog, such as Thorium, Panels, etc.",
    },
    {
      type: DeviceTypeBrowser,
      description:
        "Any other e-reader's web browser, such as a Boox or PocketBook.",
    },
  ];

/** One answer to "What do you read on?" in the Connect a device flow. */
export interface ConnectChoice {
  type: DeviceType;
  label: string;
  description: string;
  /** The name a new Device starts with. */
  name: string;
  /** The troubleshooting docs for this way of connecting. */
  troubleshootingURL: string;
}

// What the Connect a device flow offers, in plain words, each mapped to the
// Device type it creates.
// The choices show two to a row, so each pair sits beside its neighbor:
// Kobo's note points at KOReader next to it, and the two firmwares and the
// two browsers pair up. Keep related choices adjacent when adding one.
export const CONNECT_CHOICES: ConnectChoice[] = [
  {
    type: DeviceTypeKobo,
    label: "A Kobo",
    description:
      "Kobo's own built-in reader, synced over Wi-Fi. Using KOReader on your Kobo? Choose KOReader.",
    name: "Kobo",
    troubleshootingURL: `${DOCS_URL}/kobo-sync#troubleshooting`,
  },
  {
    type: DeviceTypeKOReader,
    label: "KOReader",
    description: "On a Kobo, Kindle, Android, PocketBook, and others.",
    name: "KOReader",
    troubleshootingURL: `${DOCS_URL}/koreader#troubleshooting`,
  },
  {
    type: DeviceTypeCrossPoint,
    label: "CrossPoint",
    description:
      "Firmware for the Xteink X4, EEGOREAD A4, and other pocket e-readers.",
    name: "CrossPoint",
    troubleshootingURL: `${DOCS_URL}/crosspoint#troubleshooting`,
  },
  {
    type: DeviceTypeCrossInk,
    label: "CrossInk",
    description: "CrossPoint's fork, for the same pocket e-readers.",
    name: "CrossInk",
    troubleshootingURL: `${DOCS_URL}/crosspoint#troubleshooting`,
  },
  {
    type: DeviceTypeKindle,
    label: "A Kindle's browser",
    description: "Download books in the Kindle's web browser.",
    name: "Kindle",
    troubleshootingURL: `${DOCS_URL}/ereader-browser#troubleshooting`,
  },
  {
    type: DeviceTypeBrowser,
    label: "Another e-reader's browser",
    description: "The web browser of a Boox, PocketBook, or other e-reader.",
    name: "E-reader",
    troubleshootingURL: `${DOCS_URL}/ereader-browser#troubleshooting`,
  },
  {
    type: DeviceTypeOPDS,
    label: "A reading app on a phone or tablet",
    description:
      "An app that can add an OPDS catalog, such as Panels or Thorium.",
    name: "Reading app",
    troubleshootingURL: `${DOCS_URL}/opds#troubleshooting`,
  },
];

/** The Connect a device choice that creates a Device of type. */
export const connectChoiceFor = (type: DeviceType): ConnectChoice =>
  CONNECT_CHOICES.find((choice) => choice.type === type) ?? CONNECT_CHOICES[0];

// uniqueName returns name, or name with the first number after it that no
// Device in taken uses, so a second Kobo starts as "Kobo 2".
export const uniqueName = (name: string, taken: string[]): string => {
  const used = new Set(taken.map((t) => t.toLowerCase()));
  if (!used.has(name.toLowerCase())) return name;
  let n = 2;
  while (used.has(`${name} ${n}`.toLowerCase())) n++;
  return `${name} ${n}`;
};

export const CONNECTION_LABELS: Record<Connection, string> = {
  [ConnectionKoboSync]: "Kobo sync",
  [ConnectionEReaderBrowser]: "eReader browser",
  [ConnectionOPDS]: "OPDS",
  [ConnectionKOReaderSync]: "KOReader progress sync",
  [ConnectionKOReaderPlugin]: "KOReader plugin",
  [ConnectionShishoApp]: "Shisho app",
};

// Where to unzip the KOReader plugin on each platform KOReader runs on, as
// the device shows its storage over USB or in a file manager. The setup
// asks which one KOReader runs on and shows only its folder.
export const KOREADER_PLUGIN_FOLDERS: { platform: string; folder: string }[] = [
  { platform: "Kobo", folder: ".adds/koreader/plugins" },
  { platform: "Kindle", folder: "koreader/plugins" },
  { platform: "PocketBook", folder: "applications/koreader/plugins" },
  { platform: "Android", folder: "koreader/plugins" },
  { platform: "Linux", folder: "~/.config/koreader/plugins" },
  {
    platform: "macOS",
    folder: "~/Library/Application Support/koreader/plugins",
  },
];

// The URL a Kobo's api_endpoint points at. It has no scope segment: the
// Device's scope decides what syncs.
export const koboSyncURL = (credential: string) =>
  `${window.location.origin}/kobo/${credential}`;

export const eReaderBrowserURL = (credential: string) =>
  `${window.location.origin}/ereader/key/${credential}/`;

// The catalog URL an OPDS app signs in to with the user's username and the
// Device's credential.
export const opdsCatalogURL = () => `${window.location.origin}/opds/v1/catalog`;

/**
 * Whether a Device type is CrossPoint or its fork CrossInk, which connect
 * the same way with their own menus.
 */
export const isCrossPointFamily = (
  deviceType: DeviceType,
): deviceType is typeof DeviceTypeCrossPoint | typeof DeviceTypeCrossInk =>
  deviceType === DeviceTypeCrossPoint || deviceType === DeviceTypeCrossInk;

// connectionLabel names a Device's connection. CrossPoint and CrossInk use
// KOReader's sync protocol but not KOReader, so theirs isn't named for it.
export const connectionLabel = (
  connection: Connection,
  deviceType: DeviceType,
): string =>
  isCrossPointFamily(deviceType) && connection === ConnectionKOReaderSync
    ? "Progress sync"
    : CONNECTION_LABELS[connection];

// What KOReader's progress sync takes as its custom sync server.
export const koreaderSyncURL = () => `${window.location.origin}/koreader`;

export const shortURL = (shortCode: string) =>
  `${window.location.origin}/e/${shortCode}`;

// deviceSummary describes a Device for lists of Devices: which books it
// reaches and how it connects, or, for a Shisho app Device, its version.
export const deviceSummary = (device: DeviceResponse): string => {
  if (isShishoApp(device)) {
    return device.app_version ? `App ${device.app_version}` : "Shisho app";
  }
  const connections = device.connections
    .map((connection) => connectionLabel(connection, device.device_type))
    .join(" · ");
  return `${scopeLabel(device)} · ${connections}`;
};

// scopeLabel describes which books a Device reaches, for lists of Devices.
export const scopeLabel = (device: DeviceResponse): string => {
  switch (device.scope_type) {
    case ScopeLibrary:
      return device.scope_name
        ? `Library: ${device.scope_name}`
        : "Library: deleted, reaches no books";
    case ScopeList:
      return device.scope_name
        ? `List: ${device.scope_name}`
        : "List: unavailable, reaches no books";
    default:
      return "All books";
  }
};

/** Whether a Kobo's next sync would change the book on it. */
export const deviceHasWarning = (line: BookDevice): boolean =>
  Boolean(line.type_switch) || line.edition_moves.length > 0;

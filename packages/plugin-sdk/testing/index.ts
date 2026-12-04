import { XMLParser } from "fast-xml-parser";
import { parseHTML } from "linkedom";
import { parse as parseYAML, stringify as stringifyYAML } from "yaml";

import type {
  Base64Options,
  FetchResponse,
  HtmlElement,
  ParsedURL,
  ShishoConfig,
  ShishoEncoding,
  ShishoFS,
  ShishoHostAPI,
  ShishoHTML,
  ShishoHTTP,
  ShishoLog,
  ShishoURL,
  ShishoXML,
  ShishoYAML,
  XMLElement,
} from "../index";

/** Configuration for a mock fetch response. */
export interface MockFetchResponse {
  /** HTTP status code (default: 200). */
  status?: number;
  /** Response body as string (default: ""). */
  body?: string;
  /** Response headers (default: {}). */
  headers?: Record<string, string>;
}

/** Options for createMockShisho(). */
export interface MockShishoOptions {
  /** Route-based fetch mock. Keys are URL strings, values are mock responses. */
  fetch?: Record<string, MockFetchResponse>;
  /** Config key-value pairs returned by shisho.config. */
  config?: Record<string, string>;
  /**
   * Path-based filesystem mock.
   * - string values are returned by readTextFile/readFile
   * - Uint8Array (or Buffer) values are returned by readFile (as ArrayBuffer)
   * - string[] values are returned by listDir
   */
  fs?: Record<string, string | Uint8Array | string[]>;
  /**
   * Override the `sleep` implementation. Defaults to a no-op so tests asserting
   * exponential backoff with e.g. `shisho.sleep(1000 * Math.pow(2, attempt))`
   * don't actually block for the cumulative wall-clock time. Wrap with your
   * test framework's spy helper (e.g. `vi.fn()`) if you want to assert the
   * arguments each retry passed.
   *
   * The override is still subject to the same validation rules as production
   * (no NaN/Infinity/negative).
   */
  sleep?: (ms: number) => void;
}

function statusText(status: number): string {
  const texts: Record<number, string> = {
    200: "OK",
    201: "Created",
    204: "No Content",
    301: "Moved Permanently",
    302: "Found",
    304: "Not Modified",
    400: "Bad Request",
    401: "Unauthorized",
    403: "Forbidden",
    404: "Not Found",
    500: "Internal Server Error",
    502: "Bad Gateway",
    503: "Service Unavailable",
  };
  return texts[status] || "Unknown";
}

function createMockFetchResponse(
  url: string,
  mock: MockFetchResponse,
): FetchResponse {
  const status = mock.status ?? 200;
  const body = mock.body ?? "";
  const headers = mock.headers ?? {};

  return {
    ok: status >= 200 && status < 300,
    status,
    statusText: statusText(status),
    headers,
    text(): string {
      return body;
    },
    json(): unknown {
      try {
        return JSON.parse(body);
      } catch {
        throw new Error(
          `Failed to parse response body as JSON for ${url}: ${body.slice(0, 100)}`,
        );
      }
    },
    arrayBuffer(): ArrayBuffer {
      const encoder = new TextEncoder();
      return encoder.encode(body).buffer as ArrayBuffer;
    },
  };
}

// ---------------------------------------------------------------------------
// XML implementation (pure JS, matches Go's namespace-aware tag matching)
// ---------------------------------------------------------------------------

function parseXML(content: string): XMLElement {
  const parser = new XMLParser({
    ignoreAttributes: false,
    attributeNamePrefix: "",
    preserveOrder: true,
    textNodeName: "#text",
    cdataPropName: "#cdata",
    commentPropName: "#comment",
  });
  const parsed = parser.parse(content);
  return convertXMLNode(parsed[0] ?? {});
}

function convertXMLNode(
  node: Record<string, unknown>,
  inheritedNamespaces?: Record<string, string>,
): XMLElement {
  // Inherit parent namespace map and add any new declarations from this element
  const namespaces = { ...(inheritedNamespaces ?? {}) };

  const attrs: Record<string, unknown> =
    (node[":@"] as Record<string, unknown>) ?? {};
  const attributes: Record<string, string> = {};
  for (const [k, v] of Object.entries(attrs)) {
    if (k.startsWith("xmlns:")) {
      namespaces[k.slice(6)] = String(v);
    } else if (k === "xmlns") {
      namespaces[""] = String(v);
    }
    attributes[k] = String(v);
  }

  const keys = Object.keys(node).filter(
    (k) => k !== ":@" && k !== "#text" && k !== "#cdata" && k !== "#comment",
  );
  const tagWithNs = keys[0] ?? "";
  const colonIdx = tagWithNs.indexOf(":");
  const tag = colonIdx >= 0 ? tagWithNs.slice(colonIdx + 1) : tagWithNs;
  const nsPrefix = colonIdx >= 0 ? tagWithNs.slice(0, colonIdx) : "";
  const namespace = namespaces[nsPrefix] ?? "";

  const childNodes = (node[tagWithNs] as unknown[]) ?? [];
  let text = "";
  const children: XMLElement[] = [];
  for (const child of childNodes) {
    if (typeof child === "object" && child !== null) {
      const c = child as Record<string, unknown>;
      if ("#text" in c) {
        text += String(c["#text"]);
      } else {
        children.push(convertXMLNode(c, namespaces));
      }
    }
  }

  return { tag, namespace, text, attributes, children };
}

function xmlQuerySelector(
  root: XMLElement,
  selector: string,
  namespaces?: Record<string, string>,
): XMLElement | null {
  const { nsURI, tagName, hasNS } = parseXMLSelector(selector, namespaces);
  if (matchesXMLSelector(root, nsURI, tagName, hasNS)) return root;
  for (const child of root.children) {
    const result = xmlQuerySelector(child, selector, namespaces);
    if (result) return result;
  }
  return null;
}

function xmlQuerySelectorAll(
  root: XMLElement,
  selector: string,
  namespaces?: Record<string, string>,
): XMLElement[] {
  const results: XMLElement[] = [];
  const { nsURI, tagName, hasNS } = parseXMLSelector(selector, namespaces);
  xmlCollectMatches(root, nsURI, tagName, hasNS, results);
  return results;
}

function xmlCollectMatches(
  elem: XMLElement,
  nsURI: string,
  tagName: string,
  hasNS: boolean,
  results: XMLElement[],
): void {
  if (matchesXMLSelector(elem, nsURI, tagName, hasNS)) results.push(elem);
  for (const child of elem.children) {
    xmlCollectMatches(child, nsURI, tagName, hasNS, results);
  }
}

function parseXMLSelector(
  selector: string,
  namespaces?: Record<string, string>,
): { nsURI: string; tagName: string; hasNS: boolean } {
  const idx = selector.indexOf("|");
  if (idx >= 0) {
    const prefix = selector.slice(0, idx);
    const tagName = selector.slice(idx + 1);
    const nsURI = namespaces?.[prefix] ?? "";
    return { nsURI, tagName, hasNS: true };
  }
  return { nsURI: "", tagName: selector, hasNS: false };
}

function matchesXMLSelector(
  elem: XMLElement,
  nsURI: string,
  tagName: string,
  hasNS: boolean,
): boolean {
  if (elem.tag !== tagName) return false;
  if (hasNS) return elem.namespace === nsURI;
  return true;
}

function createXMLImpl(): ShishoXML {
  return {
    parse(content: string): XMLElement {
      return parseXML(content);
    },
    querySelector(
      doc: XMLElement,
      selector: string,
      namespaces?: Record<string, string>,
    ): XMLElement | null {
      return xmlQuerySelector(doc, selector, namespaces);
    },
    querySelectorAll(
      doc: XMLElement,
      selector: string,
      namespaces?: Record<string, string>,
    ): XMLElement[] {
      return xmlQuerySelectorAll(doc, selector, namespaces);
    },
  };
}

// ---------------------------------------------------------------------------
// HTML implementation (linkedom for DOM parsing + CSS selectors)
// ---------------------------------------------------------------------------

function nodeToHtmlElement(node: Element): HtmlElement {
  const attributes: Record<string, string> = {};
  for (const attr of node.attributes) {
    attributes[attr.name] = attr.value;
  }
  const children: HtmlElement[] = [];
  for (const child of node.children) {
    children.push(nodeToHtmlElement(child));
  }
  return {
    tag: node.tagName.toLowerCase(),
    attributes,
    text: node.textContent ?? "",
    innerHTML: node.innerHTML,
    children,
  };
}

function createHTMLImpl(): ShishoHTML {
  return {
    parse(html: string): HtmlElement {
      const { document } = parseHTML(html);
      const root = document.documentElement;
      const elem = nodeToHtmlElement(root);
      // Store the original document for querySelector reuse
      Object.defineProperty(elem, "__document", {
        value: document,
        enumerable: false,
      });
      Object.defineProperty(elem, "__node", {
        value: root,
        enumerable: false,
      });
      return elem;
    },

    querySelector(doc: HtmlElement, selector: string): HtmlElement | null {
      // Try to use stored DOM node for efficient querying
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
      const node = (doc as any)["__node"] as Element | undefined;
      if (node) {
        const match = node.querySelector(selector);
        if (!match) return null;
        const elem = nodeToHtmlElement(match);
        Object.defineProperty(elem, "__node", {
          value: match,
          enumerable: false,
        });
        return elem;
      }
      // Fallback: re-parse innerHTML (for elements not from parse())
      const { document } = parseHTML(
        `<html><body>${doc.innerHTML}</body></html>`,
      );
      const match = document.querySelector(selector);
      if (!match) return null;
      return nodeToHtmlElement(match);
    },

    querySelectorAll(doc: HtmlElement, selector: string): HtmlElement[] {
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
      const node = (doc as any)["__node"] as Element | undefined;
      if (node) {
        const matches = node.querySelectorAll(selector);
        return Array.from(matches).map((m) => {
          const elem = nodeToHtmlElement(m);
          Object.defineProperty(elem, "__node", {
            value: m,
            enumerable: false,
          });
          return elem;
        });
      }
      // Fallback: re-parse
      const { document } = parseHTML(
        `<html><body>${doc.innerHTML}</body></html>`,
      );
      const matches = document.querySelectorAll(selector);
      return Array.from(matches).map((m) => nodeToHtmlElement(m));
    },
  };
}

// ---------------------------------------------------------------------------
// YAML implementation (eemeli/yaml — real parser, matches Go's yaml.v3 shape)
//
// Both this mock and the production runtime (gopkg.in/yaml.v3) target YAML
// 1.2 semantics, so booleans like `yes`/`no`/`on`/`off` stay as strings in
// both. Divergence is still possible on edge cases — empty documents,
// non-string mapping keys, mapping-key ordering — so plugin authors should
// run the real runtime when asserting against anything subtle.
// ---------------------------------------------------------------------------

function createYAMLImpl(): ShishoYAML {
  return {
    parse(content: string): unknown {
      try {
        return parseYAML(content);
      } catch (err) {
        const message = err instanceof Error ? err.message : String(err);
        throw new Error(`shisho.yaml.parse: ${message}`);
      }
    },
    stringify(value: unknown): string {
      try {
        return stringifyYAML(value);
      } catch (err) {
        const message = err instanceof Error ? err.message : String(err);
        throw new Error(`shisho.yaml.stringify: ${message}`);
      }
    },
  };
}

// ---------------------------------------------------------------------------
// Encoding implementation (btoa/atob and TextEncoder/TextDecoder)
// ---------------------------------------------------------------------------

function bytesOf(api: string, data: ArrayBuffer): Uint8Array {
  if (!(data instanceof ArrayBuffer)) {
    throw new Error(`${api}: data must be an ArrayBuffer`);
  }
  return new Uint8Array(data);
}

function bufferOf(bytes: Uint8Array): ArrayBuffer {
  return bytes.buffer.slice(
    bytes.byteOffset,
    bytes.byteOffset + bytes.byteLength,
  ) as ArrayBuffer;
}

function createEncodingImpl(): ShishoEncoding {
  return {
    base64Encode(data: ArrayBuffer, options?: Base64Options): string {
      let binary = "";
      for (const byte of bytesOf("shisho.encoding.base64Encode", data)) {
        binary += String.fromCharCode(byte);
      }
      let encoded = btoa(binary);
      if (options?.urlSafe) {
        encoded = encoded.replace(/\+/g, "-").replace(/\//g, "_");
      }
      if (options?.padding === false) {
        encoded = encoded.replace(/=+$/, "");
      }
      return encoded;
    },
    base64Decode(str: string, options?: Base64Options): ArrayBuffer {
      // Match the server: line breaks are skipped, and padding is optional
      // but must be complete when present.
      const input = str.replace(/[\r\n]/g, "");
      const alphabet = options?.urlSafe
        ? /^[A-Za-z0-9_-]*={0,2}$/
        : /^[A-Za-z0-9+/]*={0,2}$/;
      const padded = input.endsWith("=");
      if (
        !alphabet.test(input) ||
        (padded && input.length % 4 !== 0) ||
        (!padded && input.length % 4 === 1)
      ) {
        throw new Error("shisho.encoding.base64Decode: illegal base64 data");
      }
      let standard = input.replace(/-/g, "+").replace(/_/g, "/");
      while (standard.length % 4 !== 0) standard += "=";
      const binary = atob(standard);
      const bytes = new Uint8Array(binary.length);
      for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
      return bytes.buffer;
    },
    hexEncode(data: ArrayBuffer): string {
      return Array.from(bytesOf("shisho.encoding.hexEncode", data), (byte) =>
        byte.toString(16).padStart(2, "0"),
      ).join("");
    },
    hexDecode(str: string): ArrayBuffer {
      if (str.length % 2 !== 0 || !/^[0-9a-fA-F]*$/.test(str)) {
        throw new Error("shisho.encoding.hexDecode: invalid hex string");
      }
      const bytes = new Uint8Array(str.length / 2);
      for (let i = 0; i < bytes.length; i++) {
        bytes[i] = parseInt(str.slice(i * 2, i * 2 + 2), 16);
      }
      return bytes.buffer;
    },
    utf8Encode(str: string): ArrayBuffer {
      return bufferOf(new TextEncoder().encode(str));
    },
    utf8Decode(data: ArrayBuffer): string {
      // ignoreBOM keeps a leading byte order mark, as the server does.
      return new TextDecoder("utf-8", { ignoreBOM: true }).decode(
        bytesOf("shisho.encoding.utf8Decode", data),
      );
    },
  };
}

// ---------------------------------------------------------------------------
// Main factory
// ---------------------------------------------------------------------------

/**
 * Create a mock `shisho` host API object for testing plugins.
 *
 * Provides mock implementations of log, config, http, url, and fs.
 * Provides real implementations of xml, html, and yaml (backed by fast-xml-parser, linkedom, and the `yaml` package), and of encoding.
 * Stubs archive, ffmpeg, shell, crypto, and compress, which throw when called.
 *
 * @example
 * ```ts
 * const shisho = createMockShisho({
 *   fetch: {
 *     "https://api.example.com/search?q=test": {
 *       status: 200,
 *       body: JSON.stringify({ results: [] }),
 *     },
 *   },
 *   config: { apiKey: "test-key" },
 * });
 * ```
 */
export function createMockShisho(
  options: MockShishoOptions = {},
): ShishoHostAPI {
  const fetchRoutes = options.fetch ?? {};
  const configMap = options.config ?? {};
  const fsMap = options.fs ?? {};

  // --- log: silent no-ops ---
  const log: ShishoLog = {
    debug() {},
    info() {},
    warn() {},
    error() {},
  };

  // --- config: map-based ---
  const config: ShishoConfig = {
    get(key: string): string | undefined {
      return configMap[key];
    },
    getAll(): Record<string, string> {
      return { ...configMap };
    },
  };

  // --- http: route-based mock ---
  const http: ShishoHTTP = {
    fetch(url: string): FetchResponse {
      const mock = fetchRoutes[url];
      if (!mock) {
        const definedRoutes = Object.keys(fetchRoutes);
        const routeList =
          definedRoutes.length > 0
            ? definedRoutes.map((r) => `  - ${r}`).join("\n")
            : "  (none)";
        throw new Error(
          `Mock fetch: no route defined for URL "${url}".\n\nDefined routes:\n${routeList}`,
        );
      }
      return createMockFetchResponse(url, mock);
    },
  };

  // --- url: real implementations ---
  const url: ShishoURL = {
    encodeURIComponent(str: string): string {
      return encodeURIComponent(str);
    },

    decodeURIComponent(str: string): string {
      return decodeURIComponent(str);
    },

    searchParams(params: Record<string, unknown>): string {
      const keys = Object.keys(params).sort();
      const parts: string[] = [];

      for (const key of keys) {
        const value = params[key];
        if (value === null || value === undefined) {
          continue;
        }
        if (Array.isArray(value)) {
          for (const item of value) {
            parts.push(
              `${encodeURIComponent(key)}=${encodeURIComponent(String(item))}`,
            );
          }
        } else {
          parts.push(
            `${encodeURIComponent(key)}=${encodeURIComponent(String(value))}`,
          );
        }
      }

      return parts.join("&").replace(/%20/g, "+");
    },

    parse(urlStr: string): ParsedURL {
      const parsed = new URL(urlStr);

      // Build query map: single values as string, repeated keys as array
      const query: Record<string, string | string[]> = {};
      parsed.searchParams.forEach((value, key) => {
        const existing = query[key];
        if (existing === undefined) {
          query[key] = value;
        } else if (Array.isArray(existing)) {
          existing.push(value);
        } else {
          query[key] = [existing, value];
        }
      });

      return {
        href: parsed.href,
        protocol: parsed.protocol.replace(/:$/, ""),
        host: parsed.host,
        hostname: parsed.hostname,
        port: parsed.port,
        pathname: parsed.pathname,
        search: parsed.search,
        hash: parsed.hash,
        username: parsed.username,
        password: parsed.password,
        query,
      };
    },
  };

  // --- fs: path-based mock ---
  const fs: ShishoFS = {
    readFile(path: string): ArrayBuffer {
      const entry = fsMap[path];
      if (entry === undefined) {
        const definedPaths = Object.keys(fsMap);
        const pathList =
          definedPaths.length > 0
            ? definedPaths.map((p) => `  - ${p}`).join("\n")
            : "  (none)";
        throw new Error(
          `Mock fs.readFile: no entry for path "${path}".\n\nDefined paths:\n${pathList}`,
        );
      }
      if (Array.isArray(entry)) {
        throw new Error(
          `Mock fs.readFile: path "${path}" is a directory (string[]), not a file.`,
        );
      }
      if (typeof entry === "string") {
        const encoder = new TextEncoder();
        return encoder.encode(entry).buffer as ArrayBuffer;
      }
      return entry.buffer.slice(
        entry.byteOffset,
        entry.byteOffset + entry.byteLength,
      ) as ArrayBuffer;
    },

    readTextFile(path: string): string {
      const entry = fsMap[path];
      if (entry === undefined) {
        const definedPaths = Object.keys(fsMap);
        const pathList =
          definedPaths.length > 0
            ? definedPaths.map((p) => `  - ${p}`).join("\n")
            : "  (none)";
        throw new Error(
          `Mock fs.readTextFile: no entry for path "${path}".\n\nDefined paths:\n${pathList}`,
        );
      }
      if (Array.isArray(entry)) {
        throw new Error(
          `Mock fs.readTextFile: path "${path}" is a directory (string[]), not a file.`,
        );
      }
      if (typeof entry === "string") {
        return entry;
      }
      const decoder = new TextDecoder();
      return decoder.decode(entry);
    },

    writeFile(): void {
      // no-op
    },

    writeTextFile(): void {
      // no-op
    },

    exists(path: string): boolean {
      return path in fsMap;
    },

    mkdir(): void {
      // no-op
    },

    listDir(path: string): string[] {
      const entry = fsMap[path];
      if (entry === undefined) {
        const definedPaths = Object.keys(fsMap);
        const pathList =
          definedPaths.length > 0
            ? definedPaths.map((p) => `  - ${p}`).join("\n")
            : "  (none)";
        throw new Error(
          `Mock fs.listDir: no entry for path "${path}".\n\nDefined paths:\n${pathList}`,
        );
      }
      if (!Array.isArray(entry)) {
        throw new Error(
          `Mock fs.listDir: path "${path}" is a file, not a directory (string[]).`,
        );
      }
      return entry;
    },

    tempDir(): string {
      return "/tmp/shisho-mock-temp";
    },
  };

  // --- Stubs for APIs not covered by mock ---
  const notImplemented = (api: string) => () => {
    throw new Error(
      `Mock ${api}: not implemented. Use MockShishoOptions to configure the APIs you need, ` +
        `or provide your own mock for ${api}.`,
    );
  };

  // --- sleep: validate like production, then delegate ---
  // Defaults to a no-op because plugin tests asserting exponential backoff
  // (`shisho.sleep(1000 * Math.pow(2, attempt))`) would otherwise add several
  // seconds of wall-clock per retry path. Authors who want a real wait or
  // call tracking can pass `options.sleep` (e.g. a `vi.fn()` spy).
  const sleepImpl = options.sleep ?? (() => {});
  const sleep: ShishoHostAPI["sleep"] = (ms: number): void => {
    if (
      typeof ms !== "number" ||
      Number.isNaN(ms) ||
      !Number.isFinite(ms) ||
      ms < 0
    ) {
      throw new Error("shisho.sleep: ms must be a finite non-negative number");
    }
    sleepImpl(ms);
  };

  return {
    dataDir: "/tmp/shisho-mock-data",
    sleep,
    log,
    config,
    http,
    url,
    fs,
    archive: {
      extractZip: notImplemented("archive.extractZip") as never,
      createZip: notImplemented("archive.createZip") as never,
      readZipEntry: notImplemented("archive.readZipEntry") as never,
      listZipEntries: notImplemented("archive.listZipEntries") as never,
    },
    xml: createXMLImpl(),
    html: createHTMLImpl(),
    yaml: createYAMLImpl(),
    ffmpeg: {
      transcode: notImplemented("ffmpeg.transcode") as never,
      probe: notImplemented("ffmpeg.probe") as never,
      version: notImplemented("ffmpeg.version") as never,
    },
    shell: {
      exec: notImplemented("shell.exec") as never,
    },
    crypto: {
      hash: notImplemented("crypto.hash") as never,
      hmac: notImplemented("crypto.hmac") as never,
      randomBytes: notImplemented("crypto.randomBytes") as never,
      aes: {
        encrypt: notImplemented("crypto.aes.encrypt") as never,
        decrypt: notImplemented("crypto.aes.decrypt") as never,
      },
      rc4: {
        encrypt: notImplemented("crypto.rc4.encrypt") as never,
        decrypt: notImplemented("crypto.rc4.decrypt") as never,
      },
      rsa: {
        generateKey: notImplemented("crypto.rsa.generateKey") as never,
        encrypt: notImplemented("crypto.rsa.encrypt") as never,
        decrypt: notImplemented("crypto.rsa.decrypt") as never,
        sign: notImplemented("crypto.rsa.sign") as never,
        verify: notImplemented("crypto.rsa.verify") as never,
      },
      publicKeyFromCertificate: notImplemented(
        "crypto.publicKeyFromCertificate",
      ) as never,
      decodePKCS12: notImplemented("crypto.decodePKCS12") as never,
    },
    compress: {
      deflateRaw: notImplemented("compress.deflateRaw") as never,
      inflateRaw: notImplemented("compress.inflateRaw") as never,
      zlibCompress: notImplemented("compress.zlibCompress") as never,
      zlibDecompress: notImplemented("compress.zlibDecompress") as never,
    },
    encoding: createEncodingImpl(),
  };
}

import type * as NodeCrypto from "node:crypto";
import type { CipherGCMTypes, KeyObject } from "node:crypto";
import type * as NodeZlib from "node:zlib";

import { parseHTML } from "linkedom";
import { parse as parseYAML, stringify as stringifyYAML } from "yaml";

import type {
  AESMode,
  AESOptions,
  Base64Options,
  CompressOptions,
  DecompressOptions,
  DigestAlgorithm,
  FetchResponse,
  HashAlgorithm,
  HtmlElement,
  ParsedURL,
  PKCS12Bundle,
  RSAKeyPair,
  ShishoCompress,
  ShishoConfig,
  ShishoCrypto,
  ShishoCryptoAES,
  ShishoCryptoPC1,
  ShishoCryptoRC4,
  ShishoCryptoRSA,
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

function createMockFetchResponse(mock: MockFetchResponse): FetchResponse {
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
      } catch (err) {
        throw new Error(
          `shisho.http.fetch: response.json(): failed to parse JSON: ${err instanceof Error ? err.message : String(err)}`,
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
// XML implementation (pure JS, follows Go's encoding/xml as Shisho uses it)
// ---------------------------------------------------------------------------

// Shisho parses XML with Go's encoding/xml (pkg/plugins/hostapi_xml.go). This
// follows the same rules so a plugin sees the same tree, and the same errors,
// in its tests as in Shisho: the declaration, doctype, comments, and
// processing instructions are skipped; text keeps its whitespace and CDATA;
// a namespaced attribute is keyed by its namespace URI; and the last
// top-level element is the root.

const XML_NAMESPACE = "http://www.w3.org/XML/1998/namespace";

const XML_ENTITIES: Record<string, string> = {
  amp: "&",
  apos: "'",
  gt: ">",
  lt: "<",
  quot: '"',
};

interface OpenXMLElement {
  element: XMLElement;
  prefix: string;
  local: string;
  namespaces: Record<string, string>;
}

function splitXMLName(name: string): { prefix: string; local: string } {
  const i = name.indexOf(":");
  if (i < 1 || i > name.length - 2) return { prefix: "", local: name };
  return { prefix: name.slice(0, i), local: name.slice(i + 1) };
}

function isXMLNameChar(c: string): boolean {
  return /[A-Za-z0-9_:.-]/.test(c) || c.charCodeAt(0) >= 0x80;
}

// A valid XML name, by the same tables Shisho's parser (Go's encoding/xml)
// uses: XML_NAME_FIRST for the first character, either table after it.
// They follow XML 1.0's Appendix B, not today's Unicode letter classes.
function isXMLName(name: string): boolean {
  const codes = Array.from(name, (c) => c.codePointAt(0) ?? 0);
  if (codes.length === 0 || !inXMLNameTable(XML_NAME_FIRST, codes[0])) {
    return false;
  }
  return codes
    .slice(1)
    .every(
      (code) =>
        inXMLNameTable(XML_NAME_FIRST, code) ||
        inXMLNameTable(XML_NAME_SECOND, code),
    );
}

function inXMLNameTable(
  table: readonly (readonly [number, number, number])[],
  code: number,
): boolean {
  return table.some(
    ([lo, hi, stride]) =>
      code >= lo && code <= hi && (code - lo) % stride === 0,
  );
}

function isXMLChar(code: number): boolean {
  return (
    code === 0x09 ||
    code === 0x0a ||
    code === 0x0d ||
    (code >= 0x20 && code <= 0xd7ff) ||
    (code >= 0xe000 && code <= 0xfffd) ||
    (code >= 0x10000 && code <= 0x10ffff)
  );
}

function parseXML(content: string): XMLElement {
  const src = content;
  let pos = 0;
  let namespaces: Record<string, string> = {};
  const open: OpenXMLElement[] = [];
  let root: XMLElement | null = null;

  const syntaxError = (message: string): Error => {
    const line = src.slice(0, pos).split("\n").length;
    return new Error(
      `XML parse error: XML syntax error on line ${line}: ${message}`,
    );
  };

  const readName = (): string => {
    const start = pos;
    while (pos < src.length && isXMLNameChar(src[pos])) pos++;
    return src.slice(start, pos);
  };

  const skipSpace = () => {
    while (pos < src.length && /[ \t\r\n]/.test(src[pos])) pos++;
  };

  // Reads a name as encoding/xml's nsname does: "" when there is none or it
  // has more than one colon, which the caller reports in its own words.
  const readQualifiedName = (): string => {
    const name = readName();
    if (name === "") return "";
    if (!isXMLName(name)) throw syntaxError(`invalid XML name: ${name}`);
    return name.split(":").length > 2 ? "" : name;
  };

  const expectMore = () => {
    if (pos >= src.length) throw syntaxError("unexpected EOF");
  };

  // Rejects characters XML doesn't allow, after entities are decoded.
  const checkChars = (text: string) => {
    for (const ch of text) {
      const code = ch.codePointAt(0) ?? 0;
      if (!isXMLChar(code)) {
        const hex = code.toString(16).toUpperCase().padStart(4, "0");
        throw syntaxError(`illegal character code U+${hex}`);
      }
    }
  };

  // Reads one entity or character reference at "&".
  const readEntity = (): string => {
    pos++; // "&"
    let entity = "&";
    expectMore();
    let value: string | undefined;
    if (src[pos] === "#") {
      entity += "#";
      pos++;
      expectMore();
      let base = 10;
      if (src[pos] === "x") {
        base = 16;
        entity += "x";
        pos++;
        expectMore();
      }
      const digit = base === 16 ? /[0-9a-fA-F]/ : /[0-9]/;
      let digits = "";
      while (digit.test(src[pos] ?? "")) {
        digits += src[pos];
        pos++;
        expectMore();
      }
      entity += digits;
      if (src[pos] === ";") {
        pos++;
        entity += ";";
        const point = digits === "" ? NaN : parseInt(digits, base);
        if (point <= 0x10ffff) {
          // Go turns a surrogate into U+FFFD.
          value =
            point >= 0xd800 && point <= 0xdfff
              ? "\uFFFD"
              : String.fromCodePoint(point);
        }
      }
    } else {
      const name = readName();
      expectMore();
      entity += name;
      if (src[pos] === ";") {
        pos++;
        entity += ";";
        if (
          isXMLName(name) &&
          Object.prototype.hasOwnProperty.call(XML_ENTITIES, name)
        ) {
          value = XML_ENTITIES[name];
        }
      }
    }
    if (value !== undefined) return value;
    if (!entity.endsWith(";")) entity += " (no semicolon)";
    throw syntaxError(`invalid character entity ${entity}`);
  };

  // Reads character data up to "<", or an attribute value up to and past
  // its closing quote, turning line endings into "\n" and decoding entities
  // as encoding/xml does in strict mode.
  const readText = (quote: string): string => {
    let out = "";
    for (;;) {
      if (pos >= src.length) {
        if (quote) throw syntaxError("unexpected EOF");
        break;
      }
      const c = src[pos];
      if (quote && c === quote) {
        pos++;
        break;
      }
      if (c === "<") {
        if (!quote) break;
        pos++;
        throw syntaxError("unescaped < inside quoted string");
      }
      if (!quote && src.startsWith("]]>", pos)) {
        pos += 3;
        throw syntaxError("unescaped ]]> not in CDATA section");
      }
      if (c === "&") {
        out += readEntity();
        continue;
      }
      pos++;
      if (c === "\r") {
        out += "\n";
        if (src[pos] === "\n") pos++;
        continue;
      }
      out += c;
    }
    checkChars(out);
    return out;
  };

  const appendText = (text: string) => {
    if (open.length > 0) open[open.length - 1].element.text += text;
  };

  const resolve = (
    prefix: string,
    local: string,
    isElement: boolean,
  ): string => {
    if (prefix === "xmlns") return prefix;
    if (prefix === "" && !isElement) return "";
    if (prefix === "xml") return XML_NAMESPACE;
    if (prefix === "" && local === "xmlns") return "";
    if (Object.prototype.hasOwnProperty.call(namespaces, prefix)) {
      return namespaces[prefix];
    }
    return prefix;
  };

  const readStartTag = () => {
    pos++; // "<"
    const rawName = readQualifiedName();
    if (rawName === "") throw syntaxError("expected element name after <");
    const rawAttributes: [string, string][] = [];
    let selfClosing = false;
    for (;;) {
      skipSpace();
      if (pos >= src.length) throw syntaxError("unexpected EOF");
      if (src[pos] === "/") {
        pos++;
        if (src[pos] !== ">") {
          pos++;
          throw syntaxError("expected /> in element");
        }
        pos++;
        selfClosing = true;
        break;
      }
      if (src[pos] === ">") {
        pos++;
        break;
      }
      const attrName = readQualifiedName();
      if (attrName === "") {
        throw syntaxError("expected attribute name in element");
      }
      skipSpace();
      if (src[pos] !== "=") {
        pos++;
        throw syntaxError("attribute name without = in element");
      }
      pos++;
      skipSpace();
      expectMore();
      const quote = src[pos];
      pos++;
      if (quote !== '"' && quote !== "'") {
        throw syntaxError("unquoted or missing attribute value in element");
      }
      rawAttributes.push([attrName, readText(quote)]);
    }

    const parentNamespaces = namespaces;
    namespaces = { ...namespaces };
    for (const [attrName, value] of rawAttributes) {
      const { prefix, local } = splitXMLName(attrName);
      if (prefix === "xmlns") namespaces[local] = value;
      if (prefix === "" && local === "xmlns") namespaces[""] = value;
    }

    const { prefix, local } = splitXMLName(rawName);
    const attributes: Record<string, string> = {};
    for (const [attrName, value] of rawAttributes) {
      const attr = splitXMLName(attrName);
      const space = resolve(attr.prefix, attr.local, false);
      attributes[space ? `${space}:${attr.local}` : attr.local] = value;
    }
    const element: XMLElement = {
      tag: local,
      namespace: resolve(prefix, local, true),
      text: "",
      attributes,
      children: [],
    };

    if (open.length > 0) {
      open[open.length - 1].element.children.push(element);
    } else {
      root = element;
    }
    if (selfClosing) {
      namespaces = parentNamespaces;
    } else {
      open.push({ element, prefix, local, namespaces: parentNamespaces });
    }
  };

  const readEndTag = () => {
    pos += 2; // "</"
    const rawName = readQualifiedName();
    if (rawName === "") throw syntaxError("expected element name after </");
    const { prefix, local } = splitXMLName(rawName);
    skipSpace();
    expectMore();
    if (src[pos] !== ">") {
      pos++;
      throw syntaxError(`invalid characters between </${local} and >`);
    }
    pos++;
    const top = open.pop();
    if (!top) throw syntaxError(`unexpected end element </${rawName}>`);
    if (top.local !== local) {
      throw syntaxError(`element <${top.local}> closed by </${local}>`);
    }
    if (top.prefix !== prefix) {
      throw syntaxError(
        `element <${top.local}> in space ${top.prefix} closed by </${local}> in space ${prefix}`,
      );
    }
    namespaces = top.namespaces;
  };

  const readProcessingInstruction = () => {
    const end = src.indexOf("?>", pos + 2);
    if (end < 0) {
      pos = src.length;
      throw syntaxError("unexpected EOF");
    }
    pos += 2;
    const target = readName();
    const body = src.slice(pos, end);
    pos = end + 2;
    if (target !== "xml") return;
    const pseudo = (key: string) =>
      new RegExp(`${key}\\s*=\\s*(['"])(.*?)\\1`).exec(body)?.[2] ?? "";
    const version = pseudo("version");
    if (version !== "" && version !== "1.0") {
      throw new Error(
        `XML parse error: xml: unsupported version "${version}"; only version 1.0 is supported`,
      );
    }
    const encoding = pseudo("encoding");
    if (encoding !== "" && encoding.toLowerCase() !== "utf-8") {
      throw new Error(
        `XML parse error: xml: encoding "${encoding}" declared but Decoder.CharsetReader is nil`,
      );
    }
  };

  const readComment = () => {
    const end = src.indexOf("--", pos + 4);
    if (end < 0) {
      pos = src.length;
      throw syntaxError("unexpected EOF");
    }
    if (src[end + 2] !== ">") {
      pos = end + 3;
      throw syntaxError('invalid sequence "--" not allowed in comments');
    }
    pos = end + 3;
  };

  const readCDATA = () => {
    const start = pos + "<![CDATA[".length;
    const end = src.indexOf("]]>", start);
    if (end < 0) {
      pos = src.length;
      throw syntaxError("unexpected EOF in CDATA section");
    }
    pos = end + 3;
    const text = src.slice(start, end).replace(/\r\n?/g, "\n");
    checkChars(text);
    appendText(text);
  };

  // A doctype or other "<!" directive, skipped with its quoted strings,
  // nested brackets, and comments.
  const readDirective = () => {
    pos += 2;
    let depth = 0;
    let quote = "";
    while (pos < src.length) {
      const c = src[pos];
      if (quote) {
        if (c === quote) quote = "";
      } else if (c === '"' || c === "'") {
        quote = c;
      } else if (src.startsWith("<!--", pos)) {
        const end = src.indexOf("-->", pos + 4);
        if (end < 0) break;
        pos = end + 2;
      } else if (c === "<") {
        depth++;
      } else if (c === ">") {
        if (depth === 0) {
          pos++;
          return;
        }
        depth--;
      }
      pos++;
    }
    pos = src.length;
    throw syntaxError("unexpected EOF");
  };

  while (pos < src.length) {
    if (src[pos] !== "<") {
      appendText(readText(""));
    } else if (src.startsWith("<?", pos)) {
      readProcessingInstruction();
    } else if (src.startsWith("<!--", pos)) {
      readComment();
    } else if (src.startsWith("<![CDATA[", pos)) {
      readCDATA();
    } else if (src.startsWith("<!", pos)) {
      readDirective();
    } else if (src.startsWith("</", pos)) {
      readEndTag();
    } else {
      readStartTag();
    }
  }

  if (open.length > 0) throw syntaxError("unexpected EOF");
  if (!root) throw new Error("no root element found");
  return root;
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
      try {
        return parseXML(String(content));
      } catch (err) {
        throw new Error(
          `shisho.xml.parse: ${err instanceof Error ? err.message : String(err)}`,
        );
      }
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
        fail("shisho.yaml.parse", message);
      }
    },
    stringify(value: unknown): string {
      try {
        return stringifyYAML(value);
      } catch (err) {
        const message = err instanceof Error ? err.message : String(err);
        fail("shisho.yaml.stringify", message);
      }
    },
  };
}

// ---------------------------------------------------------------------------
// Encoding implementation (btoa/atob and TextEncoder/TextDecoder)
// ---------------------------------------------------------------------------

// Node's builtins load on first use, so the testing entry still imports
// where they don't exist, such as a browser test runner, for plugins that
// never call crypto or compress.
function nodeBuiltin<T>(id: string): T {
  const mod = (
    globalThis as {
      process?: { getBuiltinModule?: (id: string) => unknown };
    }
  ).process?.getBuiltinModule?.(id);
  if (!mod) {
    throw new Error(
      `Mock shisho.crypto and shisho.compress need Node.js 20.16 or later, for ${id}.`,
    );
  }
  return mod as T;
}

function nodeCrypto(): typeof NodeCrypto {
  return nodeBuiltin<typeof NodeCrypto>("node:crypto");
}

function nodeZlib(): typeof NodeZlib {
  return nodeBuiltin<typeof NodeZlib>("node:zlib");
}

/** Throws a host API error the way Shisho does. */
function fail(api: string, message: string): never {
  throw new Error(`${api}: ${message}`);
}

const arrayBufferByteLength = Object.getOwnPropertyDescriptor(
  ArrayBuffer.prototype,
  "byteLength",
)!.get!;

function isArrayBuffer(value: unknown): value is ArrayBuffer {
  // The getter checks the internal slot, so unlike instanceof it accepts an
  // ArrayBuffer from another realm, such as a test environment's window,
  // and unlike the toString tag it can't be faked.
  try {
    arrayBufferByteLength.call(value);
    return true;
  } catch {
    return false;
  }
}

function bytesOf(api: string, data: unknown, name = "data"): Uint8Array {
  if (!isArrayBuffer(data)) {
    fail(api, `${name} must be an ArrayBuffer`);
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
        fail("shisho.encoding.base64Decode", "illegal base64 data");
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
        fail("shisho.encoding.hexDecode", "invalid hex string");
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
// Crypto and compress implementations (node:crypto and node:zlib)
// ---------------------------------------------------------------------------
//
// These follow pkg/plugins/hostapi_crypto.go and hostapi_compress.go:
// the same argument checks, defaults, limits, and error messages. Padding
// and OAEP are done here rather than by OpenSSL, because OpenSSL can't
// set the OAEP MGF1 hash apart from the label hash, and its PKCS#1 v1.5
// decryption returns random bytes instead of failing on a bad message.

const MAX_RANDOM_BYTES = 65536;
const MIN_RSA_BITS = 1024;
const MAX_RSA_BITS = 4096;
const DEFAULT_MAX_DECOMPRESSED_SIZE = 256 * 1024 * 1024;
const MAX_DECOMPRESSED_SIZE = 1024 * 1024 * 1024;
const AES_BLOCK_SIZE = 16;
const GCM_TAG_SIZE = 16;
const MAX_GCM_NONCE_SIZE = 128;

const DIGEST_SIZES: Record<DigestAlgorithm, number> = {
  md5: 16,
  sha1: 20,
  sha256: 32,
  sha512: 64,
};

function quoted(value: unknown): string {
  return JSON.stringify(String(value));
}

function isDigest(name: string): name is DigestAlgorithm {
  return Object.prototype.hasOwnProperty.call(DIGEST_SIZES, name);
}

function digestOf(api: string, name: unknown): DigestAlgorithm {
  const digest = String(name);
  if (!isDigest(digest)) {
    fail(
      api,
      `unknown hash ${quoted(digest)} (use md5, sha1, sha256, or sha512)`,
    );
  }
  return digest;
}

/** Like bytesOf, but null and undefined give no bytes. */
function optionalBytesOf(api: string, data: unknown, name: string): Uint8Array {
  if (data === null || data === undefined) {
    return new Uint8Array(0);
  }
  return bytesOf(api, data, name);
}

/** Reads an option, treating null as absent, as the server does. */
function optionOf(options: unknown, name: string): unknown {
  if (options === null || options === undefined) {
    return undefined;
  }
  const value = (Object(options) as Record<string, unknown>)[name];
  return value === null ? undefined : value;
}

/** Returns value when it is a number holding an integer in range. */
function integerIn(
  value: unknown,
  lowest: number,
  highest: number,
): number | undefined {
  return typeof value === "number" &&
    Number.isInteger(value) &&
    value >= lowest &&
    value <= highest
    ? value
    : undefined;
}

let crc32Table: Uint32Array | undefined;

/** CRC-32 (IEEE), as Go's hash/crc32.NewIEEE computes it. */
function crc32(bytes: Uint8Array): number {
  if (!crc32Table) {
    crc32Table = new Uint32Array(256);
    for (let n = 0; n < 256; n++) {
      let c = n;
      for (let k = 0; k < 8; k++) {
        c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
      }
      crc32Table[n] = c >>> 0;
    }
  }
  let crc = 0xffffffff;
  for (const byte of bytes) {
    crc = crc32Table[(crc ^ byte) & 0xff] ^ (crc >>> 8);
  }
  return (crc ^ 0xffffffff) >>> 0;
}

function aesBlockMode(
  api: string,
  algorithm: string,
  key: Uint8Array,
  iv: Uint8Array | null,
  data: Uint8Array,
  padding: boolean,
  encrypt: boolean,
): Uint8Array {
  let input = data;
  if (encrypt && padding) {
    const n = AES_BLOCK_SIZE - (data.length % AES_BLOCK_SIZE);
    input = new Uint8Array(data.length + n);
    input.set(data);
    input.fill(n, data.length);
  }
  if (input.length % AES_BLOCK_SIZE !== 0) {
    fail(
      api,
      encrypt
        ? `data must be a multiple of 16 bytes when padding is off, got ${input.length}`
        : `data must be a multiple of 16 bytes, got ${input.length}`,
    );
  }

  const cipher = encrypt
    ? nodeCrypto().createCipheriv(algorithm, key, iv)
    : nodeCrypto().createDecipheriv(algorithm, key, iv);
  cipher.setAutoPadding(false);
  const out = Buffer.concat([cipher.update(input), cipher.final()]);
  if (encrypt || !padding) {
    return out;
  }

  if (out.length === 0) {
    fail(api, "data must be a multiple of 16 bytes, got 0");
  }
  const n = out[out.length - 1];
  const badPadding = "bad padding (wrong key or iv, or the data isn't padded)";
  if (n === 0 || n > AES_BLOCK_SIZE) {
    fail(api, badPadding);
  }
  for (const byte of out.subarray(out.length - n)) {
    if (byte !== n) {
      fail(api, badPadding);
    }
  }
  return out.subarray(0, out.length - n);
}

function aesGCM(
  api: string,
  algorithm: CipherGCMTypes,
  key: Uint8Array,
  nonce: Uint8Array,
  data: Uint8Array,
  additionalData: Uint8Array,
  encrypt: boolean,
): Uint8Array {
  const options = { authTagLength: GCM_TAG_SIZE };
  if (encrypt) {
    const cipher = nodeCrypto().createCipheriv(algorithm, key, nonce, options);
    cipher.setAAD(additionalData);
    return Buffer.concat([
      cipher.update(data),
      cipher.final(),
      cipher.getAuthTag(),
    ]);
  }
  const authFailed =
    "authentication failed (wrong key, nonce, or additional data, or the data was changed)";
  if (data.length < GCM_TAG_SIZE) {
    fail(api, authFailed);
  }
  const decipher = nodeCrypto().createDecipheriv(
    algorithm,
    key,
    nonce,
    options,
  );
  decipher.setAuthTag(data.subarray(data.length - GCM_TAG_SIZE));
  decipher.setAAD(additionalData);
  try {
    return Buffer.concat([
      decipher.update(data.subarray(0, data.length - GCM_TAG_SIZE)),
      decipher.final(),
    ]);
  } catch {
    return fail(api, authFailed);
  }
}

function createAESImpl(): ShishoCryptoAES {
  const run =
    (api: string, encrypt: boolean) =>
    (
      mode: AESMode,
      key: ArrayBuffer,
      iv: ArrayBuffer | null,
      data: ArrayBuffer,
      options?: AESOptions,
    ): ArrayBuffer => {
      const modeName = String(mode);
      const keyBytes = bytesOf(api, key, "key");
      const ivBytes = optionalBytesOf(api, iv, "iv");
      const input = bytesOf(api, data);
      if (![16, 24, 32].includes(keyBytes.length)) {
        fail(api, `key must be 16, 24, or 32 bytes, got ${keyBytes.length}`);
      }
      const bits = keyBytes.length * 8;

      switch (modeName) {
        case "cbc":
        case "ecb": {
          if (modeName === "cbc" && ivBytes.length !== AES_BLOCK_SIZE) {
            fail(api, `iv must be 16 bytes for cbc, got ${ivBytes.length}`);
          }
          const paddingOption = optionOf(options, "padding");
          return bufferOf(
            aesBlockMode(
              api,
              `aes-${bits}-${modeName}`,
              keyBytes,
              modeName === "cbc" ? ivBytes : null,
              input,
              paddingOption === undefined ? true : Boolean(paddingOption),
              encrypt,
            ),
          );
        }
        case "gcm": {
          if (ivBytes.length === 0 || ivBytes.length > MAX_GCM_NONCE_SIZE) {
            fail(
              api,
              `iv must be a nonce of 1 to ${MAX_GCM_NONCE_SIZE} bytes for gcm (12 bytes is standard), got ${ivBytes.length}`,
            );
          }
          const additionalData = optionalBytesOf(
            api,
            optionOf(options, "additionalData"),
            "additionalData",
          );
          return bufferOf(
            aesGCM(
              api,
              `aes-${bits}-gcm` as CipherGCMTypes,
              keyBytes,
              ivBytes,
              input,
              additionalData,
              encrypt,
            ),
          );
        }
        default:
          return fail(
            api,
            `unknown mode ${quoted(modeName)} (use cbc, ecb, or gcm)`,
          );
      }
    };
  return {
    encrypt: run("shisho.crypto.aes.encrypt", true),
    decrypt: run("shisho.crypto.aes.decrypt", false),
  };
}

function createRC4Impl(): ShishoCryptoRC4 {
  // OpenSSL 3 dropped RC4 from its default provider, so this is the
  // textbook cipher.
  const run =
    (api: string) =>
    (key: ArrayBuffer, data: ArrayBuffer): ArrayBuffer => {
      const keyBytes = bytesOf(api, key, "key");
      const input = bytesOf(api, data);
      if (keyBytes.length < 1 || keyBytes.length > 256) {
        fail(api, `key must be 1 to 256 bytes, got ${keyBytes.length}`);
      }
      const s = new Uint8Array(256);
      for (let i = 0; i < 256; i++) s[i] = i;
      for (let i = 0, j = 0; i < 256; i++) {
        j = (j + s[i] + keyBytes[i % keyBytes.length]) & 0xff;
        [s[i], s[j]] = [s[j], s[i]];
      }
      const out = new Uint8Array(input.length);
      for (let n = 0, i = 0, j = 0; n < input.length; n++) {
        i = (i + 1) & 0xff;
        j = (j + s[i]) & 0xff;
        [s[i], s[j]] = [s[j], s[i]];
        out[n] = input[n] ^ s[(s[i] + s[j]) & 0xff];
      }
      return bufferOf(out);
    };
  return {
    encrypt: run("shisho.crypto.rc4.encrypt"),
    decrypt: run("shisho.crypto.rc4.decrypt"),
  };
}

function createPC1Impl(): ShishoCryptoPC1 {
  // Node has no PC1, so this is the textbook cipher.
  const run =
    (api: string, decrypt: boolean) =>
    (key: ArrayBuffer, data: ArrayBuffer): ArrayBuffer => {
      const keyBytes = bytesOf(api, key, "key");
      const input = bytesOf(api, data);
      if (keyBytes.length !== 16) {
        fail(api, `key must be 16 bytes, got ${keyBytes.length}`);
      }
      const w = new Uint16Array(8);
      for (let i = 0; i < 8; i++) {
        w[i] = (keyBytes[2 * i] << 8) | keyBytes[2 * i + 1];
      }
      const out = new Uint8Array(input.length);
      let sum1 = 0;
      let sum2 = 0;
      for (let n = 0; n < input.length; n++) {
        let t = 0;
        let x = 0;
        for (let j = 0; j < 8; j++) {
          t ^= w[j];
          sum2 = ((sum2 + j) * 20021 + sum1) & 0xffff;
          sum1 = (t * 346) & 0xffff;
          sum2 = (sum2 + sum1) & 0xffff;
          t = (t * 20021 + 1) & 0xffff;
          x ^= t ^ sum2;
        }
        const c = input[n];
        const p = (c ^ (x >> 8) ^ x) & 0xff;
        const k = (decrypt ? p : c) * 257;
        for (let j = 0; j < 8; j++) w[j] ^= k;
        out[n] = p;
      }
      return bufferOf(out);
    };
  return {
    encrypt: run("shisho.crypto.pc1.encrypt", false),
    decrypt: run("shisho.crypto.pc1.decrypt", true),
  };
}

/**
 * Reports whether der is exactly one DER value. OpenSSL ignores bytes after
 * the value; Go refuses them for every encoding but PKCS#8.
 */
function isSingleDER(der: Uint8Array): boolean {
  return derLength(der) === der.length;
}

/** The length of the DER value der starts with, or -1 if it can't tell. */
function derLength(der: Uint8Array): number {
  if (der.length < 2) {
    return -1;
  }
  let length = der[1];
  let header = 2;
  if (length & 0x80) {
    const count = length & 0x7f;
    if (count === 0 || count > 4 || der.length < 2 + count) {
      return -1;
    }
    length = 0;
    for (let i = 0; i < count; i++) {
      length = length * 256 + der[2 + i];
    }
    header += count;
  }
  return header + length;
}

function parseRSAPrivateKey(der: Uint8Array): KeyObject | undefined {
  for (const type of ["pkcs1", "pkcs8"] as const) {
    if (type === "pkcs1" && !isSingleDER(der)) {
      continue;
    }
    try {
      const key = nodeCrypto().createPrivateKey({
        key: Buffer.from(der),
        format: "der",
        type,
      });
      if (key.asymmetricKeyType === "rsa") {
        return key;
      }
    } catch {
      // Try the next encoding.
    }
  }
  return undefined;
}

function rsaPrivateKey(api: string, data: unknown): KeyObject {
  const key = parseRSAPrivateKey(bytesOf(api, data, "privateKey"));
  if (!key) {
    fail(api, "privateKey is not an RSA private key in PKCS#1 or PKCS#8 DER");
  }
  return key;
}

function rsaPublicKey(api: string, data: unknown): KeyObject {
  const der = bytesOf(api, data, "publicKey");
  for (const type of ["spki", "pkcs1"] as const) {
    if (!isSingleDER(der)) {
      break;
    }
    try {
      const key = nodeCrypto().createPublicKey({
        key: Buffer.from(der),
        format: "der",
        type,
      });
      if (key.asymmetricKeyType === "rsa") {
        return key;
      }
    } catch {
      // Try the next encoding.
    }
  }
  const privateKey = parseRSAPrivateKey(der);
  if (privateKey) {
    return nodeCrypto().createPublicKey(privateKey);
  }
  return fail(
    api,
    "publicKey is not an RSA key in SPKI, PKCS#1, or PKCS#8 DER",
  );
}

function rsaBits(key: KeyObject): number {
  return key.asymmetricKeyDetails?.modulusLength ?? 0;
}

/** Go's crypto/rsa refuses keys under 1024 bits in every operation. */
function checkRSAKeySize(api: string, key: KeyObject): void {
  const bits = rsaBits(key);
  if (bits < MIN_RSA_BITS) {
    fail(
      api,
      `crypto/rsa: ${bits}-bit keys are insecure (see https://go.dev/pkg/crypto/rsa#hdr-Minimum_key_size)`,
    );
  }
}

function digest(hash: DigestAlgorithm, ...parts: Uint8Array[]): Uint8Array {
  const h = nodeCrypto().createHash(hash);
  for (const part of parts) h.update(part);
  return h.digest();
}

function mgf1(
  hash: DigestAlgorithm,
  seed: Uint8Array,
  length: number,
): Uint8Array {
  const out = new Uint8Array(length);
  const counter = new Uint8Array(4);
  for (let offset = 0, i = 0; offset < length; i++) {
    new DataView(counter.buffer).setUint32(0, i);
    const block = digest(hash, seed, counter);
    out.set(block.subarray(0, length - offset), offset);
    offset += block.length;
  }
  return out;
}

function xorInto(target: Uint8Array, mask: Uint8Array): void {
  for (let i = 0; i < target.length; i++) target[i] ^= mask[i];
}

/** Random bytes with no zeros, for PKCS#1 v1.5 encryption padding. */
function nonzeroRandomBytes(length: number): Uint8Array {
  const out = new Uint8Array(length);
  for (let i = 0; i < length;) {
    const byte = nodeCrypto().randomBytes(1)[0];
    if (byte !== 0) out[i++] = byte;
  }
  return out;
}

interface OAEPParams {
  hash: DigestAlgorithm;
  mgfHash: DigestAlgorithm;
  label: Uint8Array;
}

function oaepParams(api: string, options: unknown): OAEPParams {
  const hashOption = optionOf(options, "hash");
  const hash = hashOption === undefined ? "sha256" : digestOf(api, hashOption);
  const mgfOption = optionOf(options, "mgfHash");
  const mgfHash = mgfOption === undefined ? hash : digestOf(api, mgfOption);
  const label = optionalBytesOf(api, optionOf(options, "label"), "label");
  return { hash, mgfHash, label };
}

function rsaEncrypt(
  api: string,
  key: KeyObject,
  padding: "pkcs1v15" | "oaep",
  message: Uint8Array,
  options: unknown,
): Uint8Array {
  const tooLong = "crypto/rsa: message too long for RSA key size";
  const params = padding === "oaep" ? oaepParams(api, options) : undefined;
  checkRSAKeySize(api, key);
  const k = Math.ceil(rsaBits(key) / 8);
  const em = new Uint8Array(k);
  if (params) {
    // RFC 8017 section 7.1.1, EME-OAEP encoding.
    const hLen = DIGEST_SIZES[params.hash];
    if (message.length > k - 2 * hLen - 2) {
      fail(api, tooLong);
    }
    const db = new Uint8Array(k - hLen - 1);
    db.set(digest(params.hash, params.label));
    db[db.length - message.length - 1] = 1;
    db.set(message, db.length - message.length);
    const seed = new Uint8Array(nodeCrypto().randomBytes(hLen));
    xorInto(db, mgf1(params.mgfHash, seed, db.length));
    xorInto(seed, mgf1(params.mgfHash, db, hLen));
    em.set(seed, 1);
    em.set(db, 1 + hLen);
  } else {
    // RFC 8017 section 7.2.1, EME-PKCS1-v1_5 encoding.
    if (message.length > k - 11) {
      fail(api, tooLong);
    }
    em[1] = 2;
    em.set(nonzeroRandomBytes(k - message.length - 3), 2);
    em.set(message, k - message.length);
  }
  return nodeCrypto().publicEncrypt(
    { key, padding: nodeCrypto().constants.RSA_NO_PADDING },
    em,
  );
}

/** Returns undefined for any failure, which the caller reports as one. */
function rsaDecrypt(
  key: KeyObject,
  ciphertext: Uint8Array,
  params: OAEPParams | undefined,
): Uint8Array | undefined {
  if (rsaBits(key) < MIN_RSA_BITS) {
    return undefined;
  }
  const k = Math.ceil(rsaBits(key) / 8);
  if (ciphertext.length !== k) {
    return undefined;
  }
  let em: Uint8Array;
  try {
    em = nodeCrypto().privateDecrypt(
      { key, padding: nodeCrypto().constants.RSA_NO_PADDING },
      ciphertext,
    );
  } catch {
    return undefined;
  }
  if (em.length !== k || em[0] !== 0) {
    return undefined;
  }
  if (params) {
    const hLen = DIGEST_SIZES[params.hash];
    if (k < 2 * hLen + 2) {
      return undefined;
    }
    const seed = em.slice(1, 1 + hLen);
    const db = em.slice(1 + hLen);
    xorInto(seed, mgf1(params.mgfHash, db, hLen));
    xorInto(db, mgf1(params.mgfHash, seed, db.length));
    const labelHash = digest(params.hash, params.label);
    if (!db.subarray(0, hLen).every((byte, i) => byte === labelHash[i])) {
      return undefined;
    }
    let i = hLen;
    while (i < db.length && db[i] === 0) i++;
    if (i === db.length || db[i] !== 1) {
      return undefined;
    }
    return db.slice(i + 1);
  }
  if (em[1] !== 2) {
    return undefined;
  }
  const end = em.indexOf(0, 2);
  // The padding string is at least eight bytes.
  if (end < 10) {
    return undefined;
  }
  return em.slice(end + 1);
}

function createRSAImpl(): ShishoCryptoRSA {
  return {
    generateKey(bits: number): RSAKeyPair {
      const api = "shisho.crypto.rsa.generateKey";
      const size = integerIn(bits, MIN_RSA_BITS, MAX_RSA_BITS);
      if (size === undefined) {
        fail(
          api,
          `bits must be from ${MIN_RSA_BITS} to ${MAX_RSA_BITS}, got ${String(bits)}`,
        );
      }
      const pair = nodeCrypto().generateKeyPairSync("rsa", {
        modulusLength: size,
        publicExponent: 0x10001,
        privateKeyEncoding: { type: "pkcs8", format: "der" },
        publicKeyEncoding: { type: "spki", format: "der" },
      });
      const made = rsaBits(
        nodeCrypto().createPublicKey({
          key: pair.publicKey,
          format: "der",
          type: "spki",
        }),
      );
      if (made !== size) {
        // OpenSSL rounds some sizes, such as 2049 bits, down; Go doesn't.
        fail(
          api,
          `Node made a ${made}-bit key instead of ${size}; stub generateKey to test this size`,
        );
      }
      return {
        privateKey: bufferOf(pair.privateKey),
        publicKey: bufferOf(pair.publicKey),
      };
    },
    encrypt(padding, publicKey, data, options): ArrayBuffer {
      const api = "shisho.crypto.rsa.encrypt";
      const paddingName = String(padding);
      const key = rsaPublicKey(api, publicKey);
      const message = bytesOf(api, data);
      if (paddingName !== "pkcs1v15" && paddingName !== "oaep") {
        fail(
          api,
          `unknown padding ${quoted(paddingName)} (use pkcs1v15 or oaep)`,
        );
      }
      return bufferOf(rsaEncrypt(api, key, paddingName, message, options));
    },
    decrypt(padding, privateKey, data, options): ArrayBuffer {
      const api = "shisho.crypto.rsa.decrypt";
      const paddingName = String(padding);
      const key = rsaPrivateKey(api, privateKey);
      const ciphertext = bytesOf(api, data);
      if (paddingName !== "pkcs1v15" && paddingName !== "oaep") {
        fail(
          api,
          `unknown padding ${quoted(paddingName)} (use pkcs1v15 or oaep)`,
        );
      }
      const params =
        paddingName === "oaep" ? oaepParams(api, options) : undefined;
      const out = rsaDecrypt(key, ciphertext, params);
      if (!out) {
        fail(
          api,
          "decryption failed (wrong key or padding, or the data was changed)",
        );
      }
      return bufferOf(out);
    },
    sign(padding, hash, privateKey, data): ArrayBuffer {
      const api = "shisho.crypto.rsa.sign";
      const paddingName = String(padding);
      const hashName = digestOf(api, hash);
      const key = rsaPrivateKey(api, privateKey);
      const message = bytesOf(api, data);
      if (paddingName !== "pkcs1v15" && paddingName !== "pss") {
        fail(
          api,
          `unknown padding ${quoted(paddingName)} (use pkcs1v15 or pss)`,
        );
      }
      checkRSAKeySize(api, key);
      try {
        return bufferOf(
          nodeCrypto().sign(hashName, message, {
            key,
            ...(paddingName === "pss"
              ? {
                  padding: nodeCrypto().constants.RSA_PKCS1_PSS_PADDING,
                  // The server signs with a salt as long as the hash.
                  saltLength: nodeCrypto().constants.RSA_PSS_SALTLEN_DIGEST,
                }
              : { padding: nodeCrypto().constants.RSA_PKCS1_PADDING }),
          }),
        );
      } catch (err) {
        const message = err instanceof Error ? err.message : String(err);
        // A hash and salt too long for the key; this is Go's wording.
        return fail(
          api,
          message.includes("data too large for key size")
            ? "crypto/rsa: message too long for RSA key size"
            : message,
        );
      }
    },
    verify(padding, hash, publicKey, data, signature): boolean {
      const api = "shisho.crypto.rsa.verify";
      const paddingName = String(padding);
      const hashName = digestOf(api, hash);
      const key = rsaPublicKey(api, publicKey);
      const message = bytesOf(api, data);
      const sig = bytesOf(api, signature, "signature");
      if (paddingName !== "pkcs1v15" && paddingName !== "pss") {
        fail(
          api,
          `unknown padding ${quoted(paddingName)} (use pkcs1v15 or pss)`,
        );
      }
      if (rsaBits(key) < MIN_RSA_BITS) {
        return false;
      }
      try {
        return nodeCrypto().verify(
          hashName,
          message,
          {
            key,
            ...(paddingName === "pss"
              ? {
                  padding: nodeCrypto().constants.RSA_PKCS1_PSS_PADDING,
                  // The server accepts any salt length.
                  saltLength: nodeCrypto().constants.RSA_PSS_SALTLEN_AUTO,
                }
              : { padding: nodeCrypto().constants.RSA_PKCS1_PADDING }),
          },
          sig,
        );
      } catch {
        return false;
      }
    },
  };
}

function createCryptoImpl(): ShishoCrypto {
  return {
    hash(algorithm: HashAlgorithm, data: ArrayBuffer): ArrayBuffer {
      const api = "shisho.crypto.hash";
      const name = String(algorithm);
      const bytes = bytesOf(api, data);
      if (name === "crc32") {
        const out = new Uint8Array(4);
        new DataView(out.buffer).setUint32(0, crc32(bytes));
        return out.buffer;
      }
      if (!isDigest(name)) {
        fail(
          api,
          `unknown algorithm ${quoted(name)} (use md5, sha1, sha256, sha512, or crc32)`,
        );
      }
      return bufferOf(digest(name, bytes));
    },
    hmac(
      algorithm: DigestAlgorithm,
      key: ArrayBuffer,
      data: ArrayBuffer,
    ): ArrayBuffer {
      const api = "shisho.crypto.hmac";
      const name = String(algorithm);
      if (!isDigest(name)) {
        fail(
          api,
          `unknown algorithm ${quoted(name)} (use md5, sha1, sha256, or sha512)`,
        );
      }
      const keyBytes = bytesOf(api, key, "key");
      const bytes = bytesOf(api, data);
      return bufferOf(
        nodeCrypto().createHmac(name, keyBytes).update(bytes).digest(),
      );
    },
    randomBytes(length: number): ArrayBuffer {
      const n = integerIn(length, 0, MAX_RANDOM_BYTES);
      if (n === undefined) {
        fail(
          "shisho.crypto.randomBytes",
          `length must be an integer from 0 to ${MAX_RANDOM_BYTES}, got ${String(length)}`,
        );
      }
      return bufferOf(nodeCrypto().randomBytes(n));
    },
    aes: createAESImpl(),
    rc4: createRC4Impl(),
    pc1: createPC1Impl(),
    rsa: createRSAImpl(),
    publicKeyFromCertificate(certificate: ArrayBuffer): ArrayBuffer {
      const api = "shisho.crypto.publicKeyFromCertificate";
      const der = bytesOf(api, certificate, "certificate");
      try {
        // Node also reads PEM and ignores trailing bytes; the server takes
        // only DER, which is one SEQUENCE.
        if (der[0] !== 0x30) {
          throw new Error("not DER");
        }
        const length = derLength(der);
        if (length >= 0 && length < der.length) {
          throw new Error("x509: trailing data");
        }
        const cert = new (nodeCrypto().X509Certificate)(Buffer.from(der));
        return bufferOf(cert.publicKey.export({ type: "spki", format: "der" }));
      } catch (err) {
        return fail(
          api,
          `not a DER X.509 certificate (${err instanceof Error ? err.message : String(err)})`,
        );
      }
    },
    decodePKCS12(): PKCS12Bundle {
      return fail(
        "shisho.crypto.decodePKCS12",
        "not supported in the SDK mock; replace it with a stub that returns your fixture's keys",
      );
    },
  };
}

function createCompressImpl(): ShishoCompress {
  const compress =
    (api: string, run: (data: Uint8Array, level: number) => Uint8Array) =>
    (data: ArrayBuffer, options?: CompressOptions): ArrayBuffer => {
      const bytes = bytesOf(api, data);
      let level = -1;
      const levelOption = optionOf(options, "level");
      if (levelOption !== undefined) {
        const value = integerIn(levelOption, -1, 9);
        if (value === undefined) {
          fail(
            api,
            `level must be an integer from -1 to 9, got ${String(levelOption)}`,
          );
        }
        level = value;
      }
      return bufferOf(run(bytes, level));
    };
  const decompress =
    (
      api: string,
      run: (
        data: Uint8Array,
        maxOutputLength: number,
        finishFlush?: number,
      ) => Uint8Array,
    ) =>
    (data: ArrayBuffer, options?: DecompressOptions): ArrayBuffer => {
      const bytes = bytesOf(api, data);
      let limit = DEFAULT_MAX_DECOMPRESSED_SIZE;
      const limitOption = optionOf(options, "maxOutputSize");
      if (limitOption !== undefined) {
        const value = integerIn(limitOption, 1, MAX_DECOMPRESSED_SIZE);
        if (value === undefined) {
          fail(
            api,
            `maxOutputSize must be an integer from 1 to ${MAX_DECOMPRESSED_SIZE}, got ${String(limitOption)}`,
          );
        }
        limit = value;
      }
      const tooLarge = `output is larger than maxOutputSize (${limit} bytes)`;
      let out: Uint8Array;
      try {
        // One byte past the limit tells "exactly the limit" from "more".
        out = run(bytes, limit + 1);
      } catch (err) {
        const code = (err as { code?: string }).code;
        if (code === "ERR_BUFFER_TOO_LARGE") {
          return fail(api, tooLarge);
        }
        // Input that ends early. Go reads up to the limit before it sees
        // the end, so a truncated stream whose output already passes the
        // limit is too large there; otherwise this is Go's wording. Other
        // errors keep zlib's, which differs from Go's.
        if (code === "Z_BUF_ERROR") {
          let partial: Uint8Array | undefined;
          try {
            partial = run(bytes, limit + 1, nodeZlib().constants.Z_SYNC_FLUSH);
          } catch (retryErr) {
            if (
              (retryErr as { code?: string }).code === "ERR_BUFFER_TOO_LARGE"
            ) {
              return fail(api, tooLarge);
            }
          }
          if (partial && partial.length > limit) {
            return fail(api, tooLarge);
          }
          return fail(api, "unexpected EOF");
        }
        return fail(api, err instanceof Error ? err.message : String(err));
      }
      if (out.length > limit) {
        fail(api, tooLarge);
      }
      return bufferOf(out);
    };
  return {
    deflateRaw: compress("shisho.compress.deflateRaw", (data, level) =>
      nodeZlib().deflateRawSync(data, { level }),
    ),
    zlibCompress: compress("shisho.compress.zlibCompress", (data, level) =>
      nodeZlib().deflateSync(data, { level }),
    ),
    inflateRaw: decompress("shisho.compress.inflateRaw", (data, max, flush) =>
      nodeZlib().inflateRawSync(data, {
        maxOutputLength: max,
        finishFlush: flush,
      }),
    ),
    zlibDecompress: decompress(
      "shisho.compress.zlibDecompress",
      (data, max, flush) =>
        nodeZlib().inflateSync(data, {
          maxOutputLength: max,
          finishFlush: flush,
        }),
    ),
  };
}

// ---------------------------------------------------------------------------
// Main factory
// ---------------------------------------------------------------------------

/**
 * Create a mock `shisho` host API object for testing plugins.
 *
 * Provides mock implementations of log, config, http, url, and fs.
 * Provides real implementations of xml, html, and yaml (the XML parser following Shisho's, linkedom, and the `yaml` package), and of encoding.
 * Provides real implementations of crypto and compress, backed by Node's
 * `node:crypto` and `node:zlib`, except crypto.decodePKCS12, which throws.
 * Stubs archive, ffmpeg, and shell, which throw when called.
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
      return createMockFetchResponse(mock);
    },
  };

  // --- url: real implementations ---
  const url: ShishoURL = {
    encodeURIComponent(str: string): string {
      return encodeURIComponent(str);
    },

    decodeURIComponent(str: string): string {
      try {
        return decodeURIComponent(str);
      } catch (err) {
        return fail(
          "shisho.url.decodeURIComponent",
          err instanceof Error ? err.message : String(err),
        );
      }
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
      let parsed: URL;
      try {
        parsed = new URL(urlStr);
      } catch (err) {
        return fail(
          "shisho.url.parse",
          err instanceof Error ? err.message : String(err),
        );
      }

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

    detectMimeType(): string {
      throw new Error(
        "Mock fs.detectMimeType: not implemented. Provide your own mock for fs.detectMimeType.",
      );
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
      fail("shisho.sleep", "ms must be a finite non-negative number");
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
      extract: notImplemented("archive.extract") as never,
      listEntries: notImplemented("archive.listEntries") as never,
      readEntry: notImplemented("archive.readEntry") as never,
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
    crypto: createCryptoImpl(),
    compress: createCompressImpl(),
    encoding: createEncodingImpl(),
  };
}

// Go's encoding/xml name tables (the first and second variables in
// encoding/xml/xml.go), generated from them as [low, high, stride] ranges,
// as unicode.Range16 holds them. A stride above 1 matches every stride-th
// code point from low.
const XML_NAME_FIRST: readonly (readonly [number, number, number])[] = [
  [0x003a, 0x003a, 1],
  [0x0041, 0x005a, 1],
  [0x005f, 0x005f, 1],
  [0x0061, 0x007a, 1],
  [0x00c0, 0x00d6, 1],
  [0x00d8, 0x00f6, 1],
  [0x00f8, 0x00ff, 1],
  [0x0100, 0x0131, 1],
  [0x0134, 0x013e, 1],
  [0x0141, 0x0148, 1],
  [0x014a, 0x017e, 1],
  [0x0180, 0x01c3, 1],
  [0x01cd, 0x01f0, 1],
  [0x01f4, 0x01f5, 1],
  [0x01fa, 0x0217, 1],
  [0x0250, 0x02a8, 1],
  [0x02bb, 0x02c1, 1],
  [0x0386, 0x0386, 1],
  [0x0388, 0x038a, 1],
  [0x038c, 0x038c, 1],
  [0x038e, 0x03a1, 1],
  [0x03a3, 0x03ce, 1],
  [0x03d0, 0x03d6, 1],
  [0x03da, 0x03e0, 2],
  [0x03e2, 0x03f3, 1],
  [0x0401, 0x040c, 1],
  [0x040e, 0x044f, 1],
  [0x0451, 0x045c, 1],
  [0x045e, 0x0481, 1],
  [0x0490, 0x04c4, 1],
  [0x04c7, 0x04c8, 1],
  [0x04cb, 0x04cc, 1],
  [0x04d0, 0x04eb, 1],
  [0x04ee, 0x04f5, 1],
  [0x04f8, 0x04f9, 1],
  [0x0531, 0x0556, 1],
  [0x0559, 0x0559, 1],
  [0x0561, 0x0586, 1],
  [0x05d0, 0x05ea, 1],
  [0x05f0, 0x05f2, 1],
  [0x0621, 0x063a, 1],
  [0x0641, 0x064a, 1],
  [0x0671, 0x06b7, 1],
  [0x06ba, 0x06be, 1],
  [0x06c0, 0x06ce, 1],
  [0x06d0, 0x06d3, 1],
  [0x06d5, 0x06d5, 1],
  [0x06e5, 0x06e6, 1],
  [0x0905, 0x0939, 1],
  [0x093d, 0x093d, 1],
  [0x0958, 0x0961, 1],
  [0x0985, 0x098c, 1],
  [0x098f, 0x0990, 1],
  [0x0993, 0x09a8, 1],
  [0x09aa, 0x09b0, 1],
  [0x09b2, 0x09b2, 1],
  [0x09b6, 0x09b9, 1],
  [0x09dc, 0x09dd, 1],
  [0x09df, 0x09e1, 1],
  [0x09f0, 0x09f1, 1],
  [0x0a05, 0x0a0a, 1],
  [0x0a0f, 0x0a10, 1],
  [0x0a13, 0x0a28, 1],
  [0x0a2a, 0x0a30, 1],
  [0x0a32, 0x0a33, 1],
  [0x0a35, 0x0a36, 1],
  [0x0a38, 0x0a39, 1],
  [0x0a59, 0x0a5c, 1],
  [0x0a5e, 0x0a5e, 1],
  [0x0a72, 0x0a74, 1],
  [0x0a85, 0x0a8b, 1],
  [0x0a8d, 0x0a8d, 1],
  [0x0a8f, 0x0a91, 1],
  [0x0a93, 0x0aa8, 1],
  [0x0aaa, 0x0ab0, 1],
  [0x0ab2, 0x0ab3, 1],
  [0x0ab5, 0x0ab9, 1],
  [0x0abd, 0x0ae0, 35],
  [0x0b05, 0x0b0c, 1],
  [0x0b0f, 0x0b10, 1],
  [0x0b13, 0x0b28, 1],
  [0x0b2a, 0x0b30, 1],
  [0x0b32, 0x0b33, 1],
  [0x0b36, 0x0b39, 1],
  [0x0b3d, 0x0b3d, 1],
  [0x0b5c, 0x0b5d, 1],
  [0x0b5f, 0x0b61, 1],
  [0x0b85, 0x0b8a, 1],
  [0x0b8e, 0x0b90, 1],
  [0x0b92, 0x0b95, 1],
  [0x0b99, 0x0b9a, 1],
  [0x0b9c, 0x0b9c, 1],
  [0x0b9e, 0x0b9f, 1],
  [0x0ba3, 0x0ba4, 1],
  [0x0ba8, 0x0baa, 1],
  [0x0bae, 0x0bb5, 1],
  [0x0bb7, 0x0bb9, 1],
  [0x0c05, 0x0c0c, 1],
  [0x0c0e, 0x0c10, 1],
  [0x0c12, 0x0c28, 1],
  [0x0c2a, 0x0c33, 1],
  [0x0c35, 0x0c39, 1],
  [0x0c60, 0x0c61, 1],
  [0x0c85, 0x0c8c, 1],
  [0x0c8e, 0x0c90, 1],
  [0x0c92, 0x0ca8, 1],
  [0x0caa, 0x0cb3, 1],
  [0x0cb5, 0x0cb9, 1],
  [0x0cde, 0x0cde, 1],
  [0x0ce0, 0x0ce1, 1],
  [0x0d05, 0x0d0c, 1],
  [0x0d0e, 0x0d10, 1],
  [0x0d12, 0x0d28, 1],
  [0x0d2a, 0x0d39, 1],
  [0x0d60, 0x0d61, 1],
  [0x0e01, 0x0e2e, 1],
  [0x0e30, 0x0e30, 1],
  [0x0e32, 0x0e33, 1],
  [0x0e40, 0x0e45, 1],
  [0x0e81, 0x0e82, 1],
  [0x0e84, 0x0e84, 1],
  [0x0e87, 0x0e88, 1],
  [0x0e8a, 0x0e8d, 3],
  [0x0e94, 0x0e97, 1],
  [0x0e99, 0x0e9f, 1],
  [0x0ea1, 0x0ea3, 1],
  [0x0ea5, 0x0ea7, 2],
  [0x0eaa, 0x0eab, 1],
  [0x0ead, 0x0eae, 1],
  [0x0eb0, 0x0eb0, 1],
  [0x0eb2, 0x0eb3, 1],
  [0x0ebd, 0x0ebd, 1],
  [0x0ec0, 0x0ec4, 1],
  [0x0f40, 0x0f47, 1],
  [0x0f49, 0x0f69, 1],
  [0x10a0, 0x10c5, 1],
  [0x10d0, 0x10f6, 1],
  [0x1100, 0x1100, 1],
  [0x1102, 0x1103, 1],
  [0x1105, 0x1107, 1],
  [0x1109, 0x1109, 1],
  [0x110b, 0x110c, 1],
  [0x110e, 0x1112, 1],
  [0x113c, 0x1140, 2],
  [0x114c, 0x1150, 2],
  [0x1154, 0x1155, 1],
  [0x1159, 0x1159, 1],
  [0x115f, 0x1161, 1],
  [0x1163, 0x1169, 2],
  [0x116d, 0x116e, 1],
  [0x1172, 0x1173, 1],
  [0x1175, 0x119e, 41],
  [0x11a8, 0x11ab, 3],
  [0x11ae, 0x11af, 1],
  [0x11b7, 0x11b8, 1],
  [0x11ba, 0x11ba, 1],
  [0x11bc, 0x11c2, 1],
  [0x11eb, 0x11f0, 5],
  [0x11f9, 0x11f9, 1],
  [0x1e00, 0x1e9b, 1],
  [0x1ea0, 0x1ef9, 1],
  [0x1f00, 0x1f15, 1],
  [0x1f18, 0x1f1d, 1],
  [0x1f20, 0x1f45, 1],
  [0x1f48, 0x1f4d, 1],
  [0x1f50, 0x1f57, 1],
  [0x1f59, 0x1f5b, 2],
  [0x1f5d, 0x1f5d, 1],
  [0x1f5f, 0x1f7d, 1],
  [0x1f80, 0x1fb4, 1],
  [0x1fb6, 0x1fbc, 1],
  [0x1fbe, 0x1fbe, 1],
  [0x1fc2, 0x1fc4, 1],
  [0x1fc6, 0x1fcc, 1],
  [0x1fd0, 0x1fd3, 1],
  [0x1fd6, 0x1fdb, 1],
  [0x1fe0, 0x1fec, 1],
  [0x1ff2, 0x1ff4, 1],
  [0x1ff6, 0x1ffc, 1],
  [0x2126, 0x2126, 1],
  [0x212a, 0x212b, 1],
  [0x212e, 0x212e, 1],
  [0x2180, 0x2182, 1],
  [0x3007, 0x3007, 1],
  [0x3021, 0x3029, 1],
  [0x3041, 0x3094, 1],
  [0x30a1, 0x30fa, 1],
  [0x3105, 0x312c, 1],
  [0x4e00, 0x9fa5, 1],
  [0xac00, 0xd7a3, 1],
];
const XML_NAME_SECOND: readonly (readonly [number, number, number])[] = [
  [0x002d, 0x002e, 1],
  [0x0030, 0x0039, 1],
  [0x00b7, 0x00b7, 1],
  [0x02d0, 0x02d1, 1],
  [0x0300, 0x0345, 1],
  [0x0360, 0x0361, 1],
  [0x0387, 0x0387, 1],
  [0x0483, 0x0486, 1],
  [0x0591, 0x05a1, 1],
  [0x05a3, 0x05b9, 1],
  [0x05bb, 0x05bd, 1],
  [0x05bf, 0x05bf, 1],
  [0x05c1, 0x05c2, 1],
  [0x05c4, 0x0640, 124],
  [0x064b, 0x0652, 1],
  [0x0660, 0x0669, 1],
  [0x0670, 0x0670, 1],
  [0x06d6, 0x06dc, 1],
  [0x06dd, 0x06df, 1],
  [0x06e0, 0x06e4, 1],
  [0x06e7, 0x06e8, 1],
  [0x06ea, 0x06ed, 1],
  [0x06f0, 0x06f9, 1],
  [0x0901, 0x0903, 1],
  [0x093c, 0x093c, 1],
  [0x093e, 0x094c, 1],
  [0x094d, 0x094d, 1],
  [0x0951, 0x0954, 1],
  [0x0962, 0x0963, 1],
  [0x0966, 0x096f, 1],
  [0x0981, 0x0983, 1],
  [0x09bc, 0x09bc, 1],
  [0x09be, 0x09bf, 1],
  [0x09c0, 0x09c4, 1],
  [0x09c7, 0x09c8, 1],
  [0x09cb, 0x09cd, 1],
  [0x09d7, 0x09d7, 1],
  [0x09e2, 0x09e3, 1],
  [0x09e6, 0x09ef, 1],
  [0x0a02, 0x0a3c, 58],
  [0x0a3e, 0x0a3f, 1],
  [0x0a40, 0x0a42, 1],
  [0x0a47, 0x0a48, 1],
  [0x0a4b, 0x0a4d, 1],
  [0x0a66, 0x0a6f, 1],
  [0x0a70, 0x0a71, 1],
  [0x0a81, 0x0a83, 1],
  [0x0abc, 0x0abc, 1],
  [0x0abe, 0x0ac5, 1],
  [0x0ac7, 0x0ac9, 1],
  [0x0acb, 0x0acd, 1],
  [0x0ae6, 0x0aef, 1],
  [0x0b01, 0x0b03, 1],
  [0x0b3c, 0x0b3c, 1],
  [0x0b3e, 0x0b43, 1],
  [0x0b47, 0x0b48, 1],
  [0x0b4b, 0x0b4d, 1],
  [0x0b56, 0x0b57, 1],
  [0x0b66, 0x0b6f, 1],
  [0x0b82, 0x0b83, 1],
  [0x0bbe, 0x0bc2, 1],
  [0x0bc6, 0x0bc8, 1],
  [0x0bca, 0x0bcd, 1],
  [0x0bd7, 0x0bd7, 1],
  [0x0be7, 0x0bef, 1],
  [0x0c01, 0x0c03, 1],
  [0x0c3e, 0x0c44, 1],
  [0x0c46, 0x0c48, 1],
  [0x0c4a, 0x0c4d, 1],
  [0x0c55, 0x0c56, 1],
  [0x0c66, 0x0c6f, 1],
  [0x0c82, 0x0c83, 1],
  [0x0cbe, 0x0cc4, 1],
  [0x0cc6, 0x0cc8, 1],
  [0x0cca, 0x0ccd, 1],
  [0x0cd5, 0x0cd6, 1],
  [0x0ce6, 0x0cef, 1],
  [0x0d02, 0x0d03, 1],
  [0x0d3e, 0x0d43, 1],
  [0x0d46, 0x0d48, 1],
  [0x0d4a, 0x0d4d, 1],
  [0x0d57, 0x0d57, 1],
  [0x0d66, 0x0d6f, 1],
  [0x0e31, 0x0e31, 1],
  [0x0e34, 0x0e3a, 1],
  [0x0e46, 0x0e46, 1],
  [0x0e47, 0x0e4e, 1],
  [0x0e50, 0x0e59, 1],
  [0x0eb1, 0x0eb1, 1],
  [0x0eb4, 0x0eb9, 1],
  [0x0ebb, 0x0ebc, 1],
  [0x0ec6, 0x0ec6, 1],
  [0x0ec8, 0x0ecd, 1],
  [0x0ed0, 0x0ed9, 1],
  [0x0f18, 0x0f19, 1],
  [0x0f20, 0x0f29, 1],
  [0x0f35, 0x0f39, 2],
  [0x0f3e, 0x0f3f, 1],
  [0x0f71, 0x0f84, 1],
  [0x0f86, 0x0f8b, 1],
  [0x0f90, 0x0f95, 1],
  [0x0f97, 0x0f97, 1],
  [0x0f99, 0x0fad, 1],
  [0x0fb1, 0x0fb7, 1],
  [0x0fb9, 0x0fb9, 1],
  [0x20d0, 0x20dc, 1],
  [0x20e1, 0x3005, 3876],
  [0x302a, 0x302f, 1],
  [0x3031, 0x3035, 1],
  [0x3099, 0x309a, 1],
  [0x309d, 0x309e, 1],
  [0x30fc, 0x30fe, 1],
];

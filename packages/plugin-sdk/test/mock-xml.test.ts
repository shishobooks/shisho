import { describe, expect, it } from "vitest";

import { createMockShisho } from "../testing/index.ts";
import fixture from "./fixtures/xml-parse.json";

// pkg/plugins/hostapi_xml_test.go checks the same cases against Shisho's own
// parser, so the mock and the server agree on trees and errors.
interface ParseCase {
  name: string;
  input: string;
  result?: unknown;
  error?: string;
}

const cases: ParseCase[] = fixture;

const shisho = createMockShisho();

describe("shisho.xml.parse matches Shisho", () => {
  it.each(cases)("$name", ({ input, result, error }) => {
    if (error !== undefined) {
      expect(() => shisho.xml.parse(input)).toThrow(
        expect.objectContaining({ message: error }),
      );
    } else {
      expect(shisho.xml.parse(input)).toEqual(result);
    }
  });
});

import { describe, expect, it } from "vitest";

import { cropScale, inArea, splitAtGaps } from "./textRecognition";

const word = (
  text: string,
  x0: number,
  x1: number,
  confidence = 95,
  y0 = 100,
  y1 = 140,
) => ({
  text,
  confidence,
  bbox: { x0, y0, x1, y1 },
});

describe("splitAtGaps", () => {
  it("splits a line that runs across two columns", () => {
    const lines = splitAtGaps(
      [
        word("The", 100, 180),
        word("Storm", 195, 330),
        word("1", 460, 480),
        word("Embers", 720, 880),
        word("25", 1050, 1100),
      ],
      1200,
      1600,
    );
    // The gap between a title and its number is wide too; the server joins
    // the number back by its height.
    expect(lines.map((l) => l.text)).toEqual([
      "The Storm",
      "1",
      "Embers",
      "25",
    ]);
    expect(lines[0].box).toEqual({
      left: 100 / 1200,
      top: 100 / 1600,
      right: 330 / 1200,
      bottom: 140 / 1600,
    });
  });

  it("keeps a line with ordinary spaces whole", () => {
    const lines = splitAtGaps(
      [
        word("Chapter", 100, 260),
        word("1:", 280, 320),
        word("Ashes", 340, 470),
        word("9", 500, 520),
      ],
      1200,
      1600,
    );
    expect(lines.map((l) => l.text)).toEqual(["Chapter 1: Ashes 9"]);
  });

  it("leaves out blank words", () => {
    expect(splitAtGaps([word(" ", 100, 120)], 1200, 1600)).toEqual([]);
  });

  // Tesseract reads artwork as text it isn't sure of. A page number is
  // kept at lower confidence than words, since digits in a small font read
  // less surely.
  it("leaves out lines recognition isn't sure of", () => {
    const lines = splitAtGaps(
      [
        word("The", 100, 180),
        word("Storm", 195, 330),
        word("cesses", 420, 480, 0),
        word("061", 570, 620, 42),
        word("NN", 720, 760, 60),
        word("\\", 770, 780, 20),
        word("|", 790, 800, 30),
        word("100", 900, 960, 25),
      ],
      1200,
      1600,
    );
    expect(lines.map((l) => l.text)).toEqual(["The Storm", "061"]);
  });
});

describe("reading an area of the page", () => {
  // Small text reads better enlarged, up to twice its size, until the
  // area's longer side is about 2400 pixels.
  it("enlarges a small area up to twice its size", () => {
    expect(cropScale(300, 600)).toBe(2);
    expect(cropScale(1200, 1600)).toBe(1.5);
    expect(cropScale(3000, 2000)).toBe(1);
    // A huge area shrinks to fit a canvas iOS Safari can draw.
    expect(cropScale(5000, 7000) * cropScale(5000, 7000) * 35e6).toBeCloseTo(
      16e6,
    );
  });

  it("places a line read in an area on the whole page", () => {
    const line = {
      text: "Ashes 12",
      box: { left: 0.5, top: 0, right: 1, bottom: 0.5 },
    };
    const placed = inArea(line, {
      left: 0.2,
      top: 0.4,
      right: 0.6,
      bottom: 0.8,
    });
    expect(placed.text).toBe("Ashes 12");
    expect(placed.box.left).toBeCloseTo(0.4);
    expect(placed.box.top).toBeCloseTo(0.4);
    expect(placed.box.right).toBeCloseTo(0.6);
    expect(placed.box.bottom).toBeCloseTo(0.6);
  });
});

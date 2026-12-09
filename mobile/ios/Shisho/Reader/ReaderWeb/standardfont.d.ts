// For the web app's unit test of standardfont.js.
import type { PageFontFace } from "./styles.js";

export interface StandardFont {
  family: string;
  fallback: string;
  aliases: string[];
  faces: PageFontFace[];
}
export declare const standardFontCSS: (font: StandardFont) => string;
export declare const preferStandardFont: (
  doc: Document,
  family: string,
) => void;

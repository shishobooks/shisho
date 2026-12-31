# CrossPoint host probe

The probe builds unmodified CrossPoint 2.1.0 `ProgressMapper`, `ChapterXPathResolver`,
`normalizeEpubBodies`, Expat, UTF-8 and entity handling. The host supplies a single
decompressed XHTML spine item. The renderer is empty and every page-cache lookup
misses. A zero percentage makes fallback obvious. This measures text anchors only.
It does not run the EPUB loader, SD storage, layout, page selection, Wi-Fi or firmware.

From this directory on macOS with Apple Clang and the experiment's generated EPUB:

```sh
work=$(mktemp -d)
git clone --depth 1 --branch 2.1.0 https://github.com/crosspoint-reader/crosspoint-reader.git "$work/source"
test "$(git -C "$work/source" rev-parse HEAD)" = 67cd59b8ee37008f0d766fd36ee4be4cebf0fb50
bash build.sh "$work/source" "$work/crosspoint"
mise exec -- go run .. "$work"
printf '%s\n' 171 172 609 \
  '/body/DocFragment/body/p[2]/em/text().0' \
  '/body/DocFragment[1]/body/p[2]/em/text().0' \
  '/body/DocFragment[1]/body/p[3]/text().25' \
  | "$work/crosspoint" "$work/chapter.xhtml"
```

Each input line is an XPointer or zero-based CrossPoint visible codepoint offset.
TSV columns are input, normalized or generated XPointer, resolved offset, regenerated
XPointer, and second resolved offset. A missing content offset is -1. A repeated
offset alone cannot establish that the anchor still names the intended word.

## Observations on The Last Train

- CrossPoint counts decoded body codepoints, including inter-paragraph newlines.
  Offset 171 is the newline before Stop002. It anchors forward at 172.
- KOReader's unindexed `DocFragment` at the start of the italic phrase in Stop002
  resolves to 172 (paragraph start). With `DocFragment[1]` it resolves to 214
  (the word "half"). CrossPoint's ancestry parser requires the index. Normalize a
  verified single fragment before resolving, then check the word.
- KOReader's offset 25 in Stop003 means "two" after whitespace collapse. CrossPoint
  resolves that to 349, two spaces short of "two" at 351. The firmware's
  `ChapterHtmlSlimParser::characterData` counts each codepoint before tokenization.
- The separate FreeInk 32 px probe starts page 2 with Stop005 at 603. In this
  XHTML, Stop005 starts at 609 in CrossPoint (four newlines and two extra spaces).
  At 24 px, page 2 starts with "said" at 1056 versus 1064 in CrossPoint.

Map text positions per renderer and per text run, including whitespace handling.
Keep the source anchor independent of the displayed page boundary. Test the word
in context on both sides, especially after markup, repeated spaces and reflow.

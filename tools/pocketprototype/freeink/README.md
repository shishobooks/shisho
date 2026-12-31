# FreeInkBook host probe

Run these commands from the Shisho root on macOS with the Xcode command line
tools installed. The probe uses the SDK commit pinned by CrossPoint 2.1.0
and its test font, DejaVu Sans.

```sh
out=$(mktemp -d)
sdk=$(mktemp -d)
curl -fsSL https://codeload.github.com/Free-Ink/freeink-sdk/tar.gz/f588436f25c226d4d9e9de53ab042d1871a885ac | tar xzf - -C "$sdk" --strip-components=1
mise exec -- go run ./tools/pocketprototype "$out"
bash tools/pocketprototype/freeink/run.sh "$sdk" "$out/fixture.epub" "$out"
```

An optional fourth argument to the script chooses a zero-based chapter
character offset. By default it uses the first visible character of the
middle 24 px page. Each run writes `freeink-24.csv` and `freeink-32.csv`
with one-based page numbers, half-open character ranges, and the first and
last text runs on each page. The two matching PGM files are 552 by 768
grayscale renderings of the pages containing the chosen character.

## Observations on The Last Train

Both layouts count 18,960 characters. Joining the decoded paragraph texts
after collapsing whitespace within each paragraph gives that count. The
first characters of Stop001, Stop002, Stop003, and Stop004 have offsets 0,
171, 322, and 461. Within Stop002 the italic text starts at 213 and
“North & West” at 271. Within Stop003 the first letter of “two children”
is at 347 because three spaces after “café” become one.

| Font size | Pages | Page containing 9246 | Start | Exclusive end |
| --- | ---: | ---: | ---: | ---: |
| 24 px | 19 | 10 | 9246 | 10270 |
| 32 px | 32 | 16 | 9074 | 9651 |

Offset 9246 lands on “at the empty road.” Changing the font size and
keeping that offset brings the reader back to page 10 when they return to
24 px. Saving the start of the 32 px page instead moves them back to page
9. Keep the original position until the reader actually navigates.

The probe checks both ends of each cached page range with `pageForChar`.
It uses in-memory storage and a single text-only chapter. The grayscale
output shows the engine's glyph rasterization before device quantization.
It cannot establish physical panel quality, device memory use, battery
life, or cross-reader position compatibility.

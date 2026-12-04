# Table of contents pages are read on each client and parsed on the server

Generating a **Page-based** File's chapters from its **Table of contents page** splits the work in two. The server turns a page's lines into chapter rows for every client: it orders the lines into columns, parses titles and **Printed pages** with a suggested start page for each row, and works out the starting **Page offset**. For a PDF page with a usable text layer, the server pulls the text itself with PDFium, which Shisho already ships. Every other page, meaning every CBZ page and every PDF page without one, is read by OCR on the client, which sends the server the lines it read, each with its bounding box: tesseract.js in the web app, whose WASM and English model are served from Shisho's own assets and load only when the dialog opens; Apple's Vision on iOS; and ML Kit's bundled model on Android.

## Considered options

- **Tesseract on the server.** It would give every client one OCR, but the server binary is built with `CGO_ENABLED=0` and runs PDFium as WebAssembly under wazero. The usual Go binding needs CGO, so the alternatives were giving up the CGO-free build, shipping a `tesseract` binary in the image and shelling out to it, or building and maintaining a Tesseract WASM to run under wazero. Each also adds tens of MB of Tesseract, Leptonica, and language data to every install, and puts OCR on a NAS CPU for a feature used now and then, while the user waits on a device of their own. Vision and ML Kit are also expected to read stylized pages better than Tesseract does, though that hasn't been measured on representative pages.
- **Parsing on each client.** The Shisho app's platforms share no code (ADR 0021), so the parsing rules would be written three times, in TypeScript, Swift, and Kotlin, and kept in step by tests. On the server they are written and tested once, and the text-layer path needs no route of its own.

## Consequences

- **The same table of contents page can give different rows on different clients**, because each reads it with its own OCR. The user reviews every row before anything is saved, so this is accepted.
- **The web's OCR assets ship in the embedded frontend**: the tesseract.js worker, its WASM core builds, and the English model. Their size depends on which core builds are kept, and each language added later grows it by its model.
- **A client sends every page read so far with each request**, so the server keeps no state between pages and a title that wraps from one table of contents page onto the next parses as one row.
- **The app ships without "Use table of contents page" for now**, decided after this ADR along with its other editing screens (#908), so the web's tesseract.js is the only client OCR, for the pages without a usable text layer. Parsing stays on the server, so an app client could be added later without rewriting the parsing rules.

# KePub Format

`pkg/kepub` converts EPUBs into Kobo EPUBs (`.kepub.epub`), and strips a KePub back to plain EPUB (`Strip`). `pkg/fixedlayout` writes the plain fixed-layout EPUB that both the CBZ to KePub and CBZ to EPUB Conversions deliver. `pkg/filegen` runs them as Conversion steps for downloads.

- **Conversion is idempotent.** Converting an existing KePub must not double-wrap spans, and text is preserved exactly: only wrapping is added.
- **Content rewrites read `html.NewTokenizer` tokens and copy every token and attribute they don't change as it was**, never `html.Parse` and `html.Render`: Go's HTML5 parser drops the XML declaration, restructures XHTML that isn't valid HTML (a div in a p, a self-closed `<a/>`), and re-renders the rest. Read the tokens through `EachToken`, never a tokenizer of your own: it turns on `AllowCDATA`, without which a CDATA section holding a `>` ends there and the rest reads as markup, and calls `NextIsNotRawText` after a self-closing tag, without which a self-closed `<script/>` or `<title/>` swallows what follows as raw text.
- **An element is what its local name says**, as readers resolve it: `<opf:item>` is an item and `<s:svg>` an svg. `TagName` and `TokenAttrs` give a token's local name (lint rejects the tokenizer's own `TagName`), and a pattern that finds an element by name in markup allows a prefix with `prefixPattern`. Markup copied through keeps the tag as written.
- **Every archive writer puts the `mimetype` entry first and uncompressed (`zip.Store`)**, as the EPUB spec requires, and writes it only once.

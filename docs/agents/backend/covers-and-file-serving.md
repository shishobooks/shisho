# Covers and File Serving

## Cover paths

- **`file.CoverImageFilename` stores the filename only**, never a path; readers join it with the file's directory, so a stored path doubles. When renaming, store `filepath.Base` of the new cover path.
- **Resolve cover paths from the file, never the book.** `book.Filepath` can be a synthetic organized-folder path that does not exist on disk. Read with `covers.FileCoverPath(file)`, never an inline join; write into `filepath.Dir(file.Filepath)`. A new root-level file sits at the library root until it is organized, even when its Book's folder already exists, and organizing moves only the covers next to the file.
- Serving covers: see `pkg/covers/AGENTS.md`.

## Cover writes never destroy a working cover

1. Write the replacement with `fileutils.WriteFileAtomic`.
2. Collect older covers at other extensions with `fileutils.OtherCoverExtensions`.
3. Update the row, then remove the stale covers with `books.RemoveStaleCovers` only after that write succeeds. Whoever owns the `UpdateFile` owns the removal, so extractors return the stale list instead of deleting.

For image bytes from outside the file (enricher, download, upload), the validity gate is `fileutils.NormalizeImage`'s error, which decodes every pixel. `fileutils.ImageResolution` reads only the header and accepts a truncated body, so it only compares resolutions.

## Serving file bytes

- **Every route that serves a file from disk calls `httputil.ServeFile`** (forbidigo enforces it), or `books.Download.Serve`, which sends a Generated File still being built with `httputil.ServeStream`. The route sets no `Cache-Control`, `Content-Type`, `Content-Disposition`, or `ETag` before that call: Echo's error handler keeps preset headers, so a failure would go out cacheable, typed as an image, or as an attachment. A route that builds its own body sets headers only after the body is ready.
- **Book files pass an explicit content type** (`models.FileTypeMimeType`), because the Alpine image's mime table has no entry for most book formats.
- **Check existence with `books.RequireFileOnDisk`**, not an inline `os.Stat`, before serving or before a cache lookup keyed on the source.
- **Never parse `Range` by hand**; `http.ServeContent` handles it.
- **Each serving route has a test that `chmod 000`s the file** and asserts a 500 with a JSON body and no success headers. `pkg/books/handlers_file_faults_test.go` is the model.

## Cache-Control

Every file-serving response carries `Cache-Control`; without it, reverse proxies heuristically cache anything with `Last-Modified` and keep serving stale content after Shisho's caches clear. All are `private`. A URL versioned with a `?v=` key, or a Kobo cover whose image id carries the cover's cache key, is immutable for a year; an unversioned URL (other device covers, plugin icons) is `no-cache` so it revalidates; generated downloads and streams are `no-store`, since they change without the URL changing.

## Downloads

Book downloads go through `books.Download.Serve`. **Device and Share Link downloads fall back to the original only for a File's own File Type; a failed Conversion never falls back, and web routes and download menu entries never fall back.** A device or recipient has no Download unmodified file button, so every channel on Delivery Rules (OPDS, the eReader browser, Kobo sync) sends with `books.ResolveDeliveryDownload`, which falls back only when the delivered File Type is the File's own, and a Share Link's main download, always the File's own type, uses `books.ResolveFallbackDownload`. The web app's download routes report the generation error instead, and so does a Share Link's Download as entry for another File Type, through `books.GeneratedDownload`: the original is not the File Type the recipient picked.

**A route that serves a Generated File gets it from `books.GeneratedDownload`, `books.ResolveDeliveryDownload`, or `books.ResolveFallbackDownload`**, which stream the file while it is built and answer HEAD from the preparation step alone (ADR 0010). The cache's `GetOrGenerate` waits for the whole build, so a route calling it sends nothing until the file is complete and devices time out; it is for bulk download, which runs as a job. The one exception is the Shisho app, which waits that long for Range support and a known size (ADR 0022): its routes use `books.ServePreparedDownload`, and no other route does.

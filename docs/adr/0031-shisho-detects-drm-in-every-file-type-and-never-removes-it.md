# Shisho detects DRM in every File Type and never removes it

Shisho turns down a DRM-protected file of any File Type at parse time, as it already does for MOBI and AZW3 (ADR 0009) and KePub. That now covers EPUBs that declare encrypted content, other than fonts obfuscated the standard way, and PDFs whose `/Encrypt` dictionary names a security handler other than `/Standard`. Shisho never decrypts a DRM-protected file or removes its DRM, in core or in an official plugin. A file's DRM status does not change whether input converters receive it.

## Considered options

- **Removing DRM in Shisho or an official plugin.** Rejected. Shisho is a public project with a published image and an app in the App Store, and US law (DMCA section 1201) restricts distributing tools that circumvent DRM, whether or not the user owns the book. The widely used tools are also GPL-licensed, so their code could not be folded into Shisho's MIT-licensed codebase.
- **Importing DRM-protected EPUBs and PDFs as before.** Rejected. Shisho cannot read them, so they show up as Books that cannot be opened in the reader or word counted, and any DRM-free copy beside one would join the same Book as a second main File.

## Consequences

- DRM-protected EPUB and PDF main Files already in a library are removed. An ordinary scan skips Files that haven't changed on disk, so the first scan after upgrading checks every EPUB and PDF main File once. Until now such Files could still be downloaded or delivered to a device authorized to open them, and that stops.
- A PDF protected only by a standard password, whether to open it or to restrict permissions, is not DRM-protected, and the new check leaves it as it is today.

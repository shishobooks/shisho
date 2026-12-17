# RAR fixtures

These archives are committed, which tests normally never do: they generate
their files when they run. Nothing a test can run is able to write these.
Open libraries write only plain, uncompressed RARs, so compressed, solid,
password-protected, and multi-part ones need RARLAB's own `rar` tool, which
must never go into the repository, the image, or CI. The RAR library ships no
test archives either.

Keep them as small as each case allows, and make every other case from them in
the test: a damaged archive by cutting one short, a mislabeled `.cbz` by
writing one under that name.

## What they hold

Each comic holds `ComicInfo.xml` with the title "Fixture Comic", and one
16x16 PNG page in each of the folders `Chapter 1` and `Chapter 2`.
`internal/testgen/rar.go` names them.

| File | Case | Tool |
|---|---|---|
| `rar4.rar` | RAR 4, compressed | RAR 6.24 |
| `rar5.rar` | RAR 5, compressed | RAR 7.30 |
| `solid.rar` | RAR 5, solid | RAR 7.30 |
| `encrypted.rar` | file contents encrypted, names readable | RAR 7.30 |
| `encrypted-headers.rar` | names encrypted too | RAR 7.30 |
| `multi.part1.rar`, `multi.part2.rar` | one file split in two parts | RAR 7.30 |
| `symlink.rar` | a Unix symlink entry, `link.png` to `/etc/hosts` | RAR 7.30 |
| `traversal.rar` | one entry named `../escaped.png` | RAR 7.30 |

RAR 7 can't write RAR 4, so `rar4.rar` needs a 6.x version. Both come from
rarlab.com as trials for macOS (`rarmacos-arm-624.tar.gz` and
`rarmacos-arm64-730.tar.gz`).

## How they were made

The pages and `ComicInfo.xml` come from this script, run as
`python3 pages.py DIR`. Each PNG is 16x16 pixels of one color with its image
data stored uncompressed (zlib level 0), so RAR has something to compress.
Smaller pages are stored as they are, which wouldn't test the decoder.

```python
import struct, zlib, sys, os
def png(r,g,b):
    raw = b''.join(b'\x00' + bytes([r,g,b])*16 for _ in range(16))
    def chunk(t,d): return struct.pack('>I',len(d))+t+d+struct.pack('>I',zlib.crc32(t+d)&0xffffffff)
    return b'\x89PNG\r\n\x1a\n'+chunk(b'IHDR',struct.pack(">IIBBBBB",16,16,8,2,0,0,0))+chunk(b'IDAT',zlib.compress(raw,0))+chunk(b'IEND',b'')
out=sys.argv[1]
os.makedirs(out+'/Chapter 1',exist_ok=True); os.makedirs(out+'/Chapter 2',exist_ok=True)
open(out+'/ComicInfo.xml','w').write('<ComicInfo><Title>Fixture Comic</Title></ComicInfo>\n')
open(out+'/Chapter 1/001.png','wb').write(png(200,30,30))
open(out+'/Chapter 2/002.png','wb').write(png(30,30,200))
```

From `DIR`, with `rar6` and `rar7` the two tools:

```sh
rar6 a -idq -ma4 -m5 -r rar4.rar ComicInfo.xml "Chapter 1" "Chapter 2"
rar7 a -idq -ma5 -m5 -r rar5.rar ComicInfo.xml "Chapter 1" "Chapter 2"
rar7 a -idq -ma5 -m5 -s -r solid.rar ComicInfo.xml "Chapter 1" "Chapter 2"
rar7 a -idq -ma5 -m5 -pshisho -r encrypted.rar ComicInfo.xml "Chapter 1" "Chapter 2"
rar7 a -idq -ma5 -m5 -hpshisho -r encrypted-headers.rar ComicInfo.xml "Chapter 1" "Chapter 2"
```

The multi-part archive splits 3000 random bytes:

```sh
head -c 3000 /dev/urandom > noise.bin
rar7 a -idq -ma5 -m0 -v2k multi.rar noise.bin
```

The symlink archive stores the link itself (`-ol`), beside a copy of
`ComicInfo.xml`:

```sh
ln -s /etc/hosts link.png
rar7 a -idq -ma5 -ol symlink.rar ComicInfo.xml link.png
```

The traversal archive stores a one-byte file under `../` (`-ap..`):

```sh
printf x > escaped.png
rar7 a -idq -ma5 -ap.. traversal.rar escaped.png
```

The password for both encrypted archives is `shisho`.

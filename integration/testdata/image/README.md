# testdata/image

The image tier's inputs, one or more per docproc route the tier submits from a file; the tier
writes its mail message, its ZIP, its text, and its hostile SVG itself. They are committed and
never generated in the check.

| File | Route | Source | License | Bytes | SHA-256 |
| --- | --- | --- | --- | --- | --- |
| `clean.pdf` | document | docproc v0.11.0, `document/testdata/clean.pdf` | Apache-2.0, docproc's | 41290 | `d849622ac7cc02d640e15ec590897ccdd6cb1ac514be4f865f659558a5ab16bc` |
| `media.libreoffice.docx` | office | docproc v0.11.0, `office/testdata/ooxml/media.libreoffice.docx`, from spike-ai-pipeline-office v0.1.0 | Apache-2.0, office's | 22180 | `07f3a8c5d58d9345fcbbf42b725ee32c92ed722bc9de31d5fad5f84169159af7` |
| `two-images.heic` | vision-converted | docproc v0.11.0, `picture/testdata/two-images.heic` | Apache-2.0, docproc's | 1488 | `4029abf08a0f58f3c8f7e33f5d7f2eb9d1e4d8cb0aefe684768d341618c377cc` |
| `oriented.webp` | vision-converted | docproc v0.11.0, `picture/testdata/oriented.webp` | Apache-2.0, docproc's | 100 | `26af1e195bf5ab390081b5a21a9fd9eada865baf752afab8be7689142d098dfc` |
| `animated.avif` | vision-converted | docproc v0.11.0, `picture/testdata/animated.avif` | Apache-2.0, docproc's | 1234 | `107fc1d31eeee15ba1b071bc626ffc436c062db296c1ee005ea90e0d9f8472ac` |
| `shapes.svg` | vision-converted | docproc v0.11.0, `picture/testdata/shapes.svg` | Apache-2.0, docproc's | 681 | `e85f8bee8ba14bdd82b211d973e75d9d47a7a2b4f20dc825d0d787aa0e454d7e` |
| `exif-none.png` | vision | docproc v0.11.0, `picture/testdata/exif-none.png` | Apache-2.0, docproc's | 127 | `56488a2881be4377efcc9c92312d106c0d65639111131601021ea23b020904a4` |
| `AlternativePackaging.one` | onenote | [Interop-TestSuites](https://github.com/OfficeDev/Interop-TestSuites) at `fe87ed3253de01804a2ae6e1d0015943da6023f8`, `FileSyncandWOPI/Source/MS-ONESTORE/TestSuite/Resources/AlternativePackaging.one`, through docproc v0.11.0's `tools/onenote/tests/fixtures/interop/` | MIT, `interop.LICENSE` | 20495 | `640cc0fade1984b81457e052aed628a4dab6429977439d4a828a20e9e18f6d76` |
| `interop.LICENSE` | | Interop-TestSuites' `LICENSE` at the same commit | MIT | 1074 | `85ae63489b69170ae3d74ade5fe7c4c149c2c9af00b3be4b52888b82e7bdcd16` |
| `tone.flac` | audio | generated for this tier | Apache-2.0, this repository's | 26392 | `1070f1e65d8e0b3eaff4f56a19ae0014ebd592d69798c584a0a967987445d791` |
| `pattern.mkv` | video | generated for this tier | Apache-2.0, this repository's | 35747 | `5fe974f0825fcb99739aa042d63cd3f8fc2c0c34f0a35fd6ce19b6a876ecb99e` |

Each file from docproc is copied byte for byte; docproc's fixture READMEs, beside each at its tag,
give the generated files' recipes and the office fixture's provenance in full.

- `clean.pdf`: six letter-size pages with a text layer: prose, two columns, a table, 8 pt print,
  a filled-in form, and a figure.
- `media.libreoffice.docx`: a Word document of headings, a table, PNG pictures, a linked picture,
  and an EMF, which soffice renders to PNG under the base configuration's `soffice_memory`.
- `two-images.heic`: a HEIC of two top-level images, which ImageMagick converts through libheif.
- `oriented.webp`: a lossless 48x32 WebP under EXIF orientation 6, which ImageMagick converts
  through libwebp.
- `animated.avif`: three lossless 24x16 AVIF frames, red, green, and blue, which ImageMagick
  converts through libheif.
- `shapes.svg`: shapes and a line of text, which rsvg-convert renders.
- `exif-none.png`: a 4x4 blue PNG, which the vision route takes as stored.
- `AlternativePackaging.one`: a OneNote section of one page, "Test Suite Sample".
- `tone.flac`: 3 s of a 440 Hz sine, 16 kHz mono.
- `pattern.mkv`: 3 s of FFmpeg's `testsrc` at 160x90 and 10 fps, MPEG-4 Part 2, beside the same
  sine as FLAC.

The two media files were generated once with FFmpeg n9.0.2, in this directory:

```sh
ffmpeg -f lavfi -i "sine=frequency=440:sample_rate=16000:duration=3" -ac 1 -c:a flac \
  -fflags +bitexact -flags:a +bitexact tone.flac
ffmpeg -f lavfi -i "testsrc=size=160x90:rate=10:duration=3" \
  -f lavfi -i "sine=frequency=440:sample_rate=16000:duration=3" \
  -c:v mpeg4 -q:v 5 -g 20 -bf 0 -threads 1 -c:a flac -ac 1 \
  -fflags +bitexact -flags +bitexact -map_metadata -1 pattern.mkv
```

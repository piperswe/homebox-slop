# Local attachment preview decoders

HomeBox serves one content-addressed classic worker per decoder family. The browser fetches the
packaged WebAssembly and transfers a copy to the worker together with the original file bytes.
The worker has no credentials or original URL. The response policy disables network access,
importScripts, dynamic JavaScript compilation, and nested workers. Worker code is outside the
Nuxt module graph and the service worker precache.

## Building native decoders

From the repository root, install the mise tools and native host dependencies, then build the WASM packages.

```sh
mise install
mise bootstrap packages apply
mise exec -- task wasm:build
mise exec -- task attachment-decoders:assets
cd frontend
mise exec -- pnpm run build
mise exec -- node decoders/check-assets.mjs .output/public
```

The attachment decoder packaging task bundles the workers, assigns hashes and writes the manifest. To use a
different native build directory, set `HOMEBOX_DECODER_NATIVE`. For a host with
a local mirror of the source archives, set `HOMEBOX_DECODER_DOWNLOAD_CACHE`
to that directory. Every archive is verified against the same checksum. Both desktop and compact builds
use one WebAssembly memory, a 32 MiB initial allocation and a 512 or 256 MiB maximum. Both are single-threaded and use regular WebAssembly memory. The npm raster artifacts use their published WASM heaps. HEIF and TIFF check
dimensions before allocating pixel output. JPEG XL and AVIF check output
dimensions after the packaged decoder returns. Input limits and timeouts
apply to all four, and HomeBox terminates the worker on close, cancellation
or timeout.

Container packaging consumes the label WASM in `frontend/lib/ptouch/pkg/`
and native decoder artifacts in `frontend/.attachment-native/`. Run
`mise exec -- task wasm:build` before building an image from a source checkout.
CI image jobs consume the API binary with both packages already embedded.

CI builds LibRaw, LibreDWG and OCCT in separate jobs. Each job restores its exact
finished artifacts before installing build tools, and saves them as soon as
that family finishes. On a miss, the job restores the most recent compatible
768 MiB sccache store for that family. Emscripten routes Clang through sccache
for CMake, Make and direct compilations. Binary links still run on an exact
artifact miss. An interrupted job can only reuse caches already saved by a
previous job.

To use an on-disk cache on a developer machine, set
`HOMEBOX_DECODER_SCCACHE` to its absolute path and
`HOMEBOX_DECODER_WORK_ROOT` to an absolute scratch directory. The build deletes
its source/build tree on exit, and reuses the same path on the next invocation.
Use a dedicated sccache server port if running cached builds concurrently on
one machine. The build prints cache statistics before exiting.

The label-printing job separately caches Cargo outputs and uses sccache for
Rust library compilations for the WASM target and native tests. Cargo still
builds and tests the package, including targets that require linking.

## Native source and relinking

`native/build.sh` and the per-family scripts record the compiler and linker options. Mise verifies the SHA-256 of the immutable Emscripten 6.0.0 compiler archive on Linux and macOS. CMake 4.2.3 is pinned by the same tool configuration. The LibRaw, DNG SDK, libjpeg-turbo, GoPro GPR and OCCT downloads are SHA-256 checked. LibreDWG, OCCT import JS and their submodules are pinned by Git object ID.

| Component | Version | Terms |
| --- | --- | --- |
| LibRaw | 0.22.3 | LGPL 2.1 option |
| Adobe DNG SDK | 1.7.1 build 2835 | Adobe DNG SDK license, includes source modification and redistribution |
| GPR SDK | 446c736a38fb14f51343605c0780d347dc602f89 | MIT option |
| libjpeg-turbo | 3.1.3 | IJG, BSD and zlib |
| zlib | Emscripten 6.0.0 port | zlib |
| libjxl, Highway, Brotli, skcms | Adobe SDK bundled revisions | BSD-3-Clause, Apache-2.0, MIT, BSD-3-Clause respectively |
| OCCT import JS / OCCT | 0.0.23 / 7.6.1 | LGPL 2.1 and OCCT exception |
| LibreDWG Web | 0.10.1 | GPL 3.0 or later |

HomeBox supplies the decoder source archives and notices under
`attachment-decoders/licenses/`. The raw module uses static linking with
`USE_X3FTOOLS`, `USE_6BY9RPI`, `USE_ZLIB`, `USE_JPEG`, `USE_JPEG8`, `USE_DNGSDK`
and `USE_GPRSDK`. Rebuild with a modified LibRaw by replacing its source directory before the
`emmake` step. To relink independently of the bridge, extract `raw-relink.tar.gz`, build a
replacement `libraw.a` with the same flags and compiler, and run the two linker invocations
from `native/build.sh` using the extracted bridge and supplementary archives.
Update the decoder manifest by running `build-assets.mjs` with the rebuilt output.

| Frontend dependency | Version | Terms |
| --- | --- | --- |
| SheetJS CE | 0.20.3 (locked tarball integrity) | Apache-2.0 |
| cfb / MSGReader | 1.2.2 / 1.30.2 | Apache-2.0 |
| PostalMime | 4.3.1 | MIT-0 |
| zip.js / smol-toml | 2.33.0 / 1.9.1 | BSD-3-Clause |
| yaml / saxes | 2.9.1 / 6.0.0 | ISC |
| Three.js / Noble Hashes / UTIF | 0.188.0 / 2.5.1 / 3.1.0 | MIT |
| ical.js | 2.2.1 | MPL-2.0 |
| libheif-js | 1.23.7 | LGPL-3.0 |
| jSquash JPEG XL / AVIF | 1.3.0 / 2.1.1 | Apache-2.0 wrapper packages |

The frontend lockfile records the transitive pins, including Pako for TIFF,
the RTF and character encoding helpers for MSG, the checksum helpers for CFB,
and wasm-feature-detect for jSquash. The local decoder distribution includes
the available license files from the installed packages.

## Feasibility verification

Run the browser fixture gate against a CGO-disabled HomeBox build that embeds the
generated frontend. The base can be the root or a subpath and must end in `/`.

```sh
cd frontend
mise exec -- node test/fixtures/attachment-previews/run-gate.mjs http://127.0.0.1:7745/
```

The gate asserts decoded content or geometry in a Chromium classic worker
with the exact production policy on its response. It covers binary DOC, XLS
and PPT, OOXML and OpenDocument documents, EPUB chapters, ZIP entries, ASCII
STL, OBJ, GLB and 3MF triangles, KiCad outlines and schematic wiring, Gerber
and Excellon, STEP and IGES solids, DXF and AC1032 DWG circles, HEIC, AVIF and
JXL pixels, route plots, binary plists, capture metadata, XAR indexes and
firmware addresses. See the [fixture provenance](../test/fixtures/attachment-previews/README.md)
for corresponding files.

LibRaw reports capability mask 246 for the six required options. Tests
developed the following sensor or linear buffers rather than using the embedded
thumbnails. The desktop builds keep both the 512 MiB WASM heap and 24 MP
output limit.

| Input | Source dimensions | Preview dimensions | Decode path |
| --- | ---: | ---: | --- |
| Synthetic Bayer DNG | 128 × 96 | 128 × 96 | Packed DNG |
| Synthetic 45 MP Bayer DNG | 8256 × 5504 | 4128 × 2752 | Packed DNG, half size |
| 115 MiB synthetic linear RGB DNG | 5504 × 3664 | 5504 × 3664 | Packed DNG |
| Adobe JPEG XL linear RGB DNG | 9504 × 6336 | 6000 × 3999 | Adobe SDK/JPEG XL, RGB decimation |
| Adobe JPEG XL Bayer DNG | 9600 × 6376 | 4800 × 3188 | Adobe SDK/JPEG XL, half size |
| GoPro HERO5 GPR | 4000 × 3000 | 4000 × 3000 | GoPro VC-5 |

The browser harness inspects WASM imports and checks that none supply an
external memory. A test worker using the same Go route confirmed that fetch,
XMLHttpRequest, WebSocket, `importScripts` and dynamic JavaScript compilation
were blocked while WASM compilation succeeded. Nuxt development serves the
same CSP and returns HTTP 404 for missing decoder scripts.

Support follows LibRaw's pinned decoder table. A camera model in that table
can still have compression modes that LibRaw does not implement. The public
fixture set does not cover every raw sensor, enhancement variant, camera
specific container, HEIF codec, TIFF compression, DWG entity, or Office
version. The capability assertion includes Sigma X3F and Raspberry Pi 6by9.
The gate exercises Raspberry Pi 6by9 with a synthetic JPEG and Broadcom RAW8
trailer, as well as monochrome and rotated linear DNG. Additional host validation uses
8368 × 5584 monochrome DNG at 512 MiB and 6000 × 4000 at 256 MiB, plus a
rotated linear fixture with a non-identity camera matrix. Representative Sigma X3F,
physical Raspberry Pi sensor captures, and enhanced or 8-bit SDK-path DNG samples remain coverage gaps. The preview supports developed pixels, text and geometry within the
active memory, input, expansion and rendering limits. Always retain the original
when a preview has been reduced or reports a partial result.

The packaged libheif decoder can be replaced independently. Use the matching
[libheif-js distribution sources](https://github.com/catdad-experiments/libheif-js)
and [libheif source release](https://github.com/strukturag/libheif/releases/tag/v1.23.7)
to rebuild it. Substitute the rebuilt worker glue and WASM before running
`build-assets.mjs` to regenerate the asset hashes.

## On-demand loading

Item and location pages can open the file inspector without downloading a decoder.
Native text and PDF viewers are async Vue components. PDF.js, its worker and PDF
data load when a PDF opens. Three.js and the mesh canvas load when a decoded mesh
is displayed, and the markup component loads its sanitizer when a result has HTML.
Workbox excludes those viewer chunks and all assets under `attachment-decoders/`
from its installation precache.

Worker entry points isolate spreadsheets, legacy Office, ZIP-based Office,
individual mesh formats, individual raster codecs, mail, Markdown, YAML, TOML,
and calendars. The common worker contains the lightweight text, structured and
static metadata parsers. ZIP-based formats share ZIP support, and compound
formats can use a small directory classifier for ambiguous files. The manifest
and JavaScript for a worker load when that decoder is needed. WASM is requested
only for its matching worker. Native HEIF, AVIF or JXL display leaves the fallback
unloaded unless the original image fails. The build checks the actual inputs
retained in each worker bundle and checks the production precache.

If a lazy viewer chunk is missing or the browser is offline, the dialog shows
the reload message in the preview area. The original download, file inspector
and close controls remain available, and the edit page keeps unsaved values.

## Embedded metadata

The separate photo and tagged-audio workers use ExifReader (MPL-2.0) and
music-metadata (MIT), respectively. Debian control archive preview uses
fzstd (MIT) and xz-decompress (MIT). The latter packages its decoder WASM
inside the worker script and uses the existing worker WASM policy. RPM reads
only header records. The media workers return selected tags and omit GPS
and cover images.

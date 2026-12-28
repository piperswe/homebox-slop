"""Apply the single-threaded SDK and LibRaw GoPro/DNG 1.7 API changes."""
from pathlib import Path
import sys


def replace_once(text, before, after):
    if text.count(before) != 1:
        raise ValueError(f"Unexpected source for patch: {before!r}")
    return text.replace(before, after, 1)


sdk, gpr, libraw = map(Path, sys.argv[1:])
path = sdk / "dng_jxl.cpp"
jxl = path.read_text()
jxl = replace_once(jxl, "#if 1\n\n\t// This seems slightly faster",
                   "#if !defined(__EMSCRIPTEN__)\n\n\t// This seems slightly faster")
jxl = replace_once(jxl, "\t\t// XMP.\n", "\t\t#if qDNGUseXMP\n\t\t// XMP.\n")
jxl = replace_once(jxl, "} // xmp", "} // xmp\n\t\t#endif")
function = jxl.index("void dng_jxl_decoder::ProcessXMPBox")
start = jxl.index("\n\tif (fInfo)", function)
stop = jxl.index("\n\t}", jxl.index("// Not XMP -- ignore.", start) + 20)
path.write_text(jxl[:start] + "\n\t#if qDNGUseXMP" + jxl[start:stop] + "\n\t#endif" + jxl[stop:])

# This GoPro revision removed the duplicate ccVc5 constant. Adapt the
# ReadTile override and base call as in LibRaw's dng16/dng17 patches.
for ext in ("h", "cpp"):
    path = gpr / f"gpr_read_image.{ext}"
    text = replace_once(path.read_text(), "AutoPtr<dng_memory_block> &compressedBuffer",
                        "std::shared_ptr<dng_memory_block> &compressedBuffer")
    text = replace_once(text, "&subTileBlockBuffer)", "&subTileBlockBuffer, bool usingMultipleThreads)")
    if ext == "cpp":
        text = replace_once(text, "subTileBlockBuffer);", "subTileBlockBuffer, usingMultipleThreads);")
    path.write_text(text)

path = libraw / "libraw/libraw_datastream.h"
path.write_text(replace_once(path.read_text(), "#define qDNGThreadSafe 1", "#define qDNGThreadSafe 0"))

# Makefile.dist uses host ar/ranlib directly. Apple's tools cannot index WASM.
path = libraw / "Makefile.dist"
path.write_text(path.read_text().replace("\tar crv ", "\t$(AR) crv ").replace("\tranlib ", "\t$(RANLIB) "))

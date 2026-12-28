"""Apply the bounded, no-eval CAD WASM settings to the pinned sources."""
from pathlib import Path
import sys


def replace(path, old, new):
    text = path.read_text()
    if text.count(old) != 1:
        raise ValueError(f"Unexpected source for patch: {path}, {old!r}")
    path.write_text(text.replace(old, new, 1))


if sys.argv[1] == "dwg":
    replace(
        Path("bindings/javascript/embind/binding_func.cpp"),
        "int error = dwg_read_file(input_filename.c_str(), &dwg);",
        'const bool dxf = input_filename.size() > 4 && input_filename.substr(input_filename.size() - 4) == ".dxf";\n'
        '  int error = dxf ? dxf_read_file(input_filename.c_str(), &dwg) : dwg_read_file(input_filename.c_str(), &dwg);',
    )
else:
    replace(Path("occt-import-js/src/js-interface.cpp"), "#ifdef EMSCRIPTEN", "#ifdef __EMSCRIPTEN__")
    source = Path("CMakeLists.txt")
    replace(
        source, "target_compile_options (OcctImportJS PUBLIC -fwasm-exceptions)",
        'target_compile_options (OcctImportJS PUBLIC -fwasm-exceptions)\n'
        '    set_source_files_properties(occt-import-js/src/js-interface.cpp PROPERTIES COMPILE_OPTIONS "-std=c++17")',
    )
    replace(
        source, "target_link_options (OcctImportJS PUBLIC --bind)",
        'target_link_options (OcctImportJS PUBLIC --bind)\n'
        '    target_link_options (OcctImportJS PUBLIC -sDYNAMIC_EXECUTION=0 -sENVIRONMENT=worker '
        '-sINITIAL_MEMORY=32MB "-sMAXIMUM_MEMORY=${HOMEBOX_MAX_MEMORY}MB")',
    )

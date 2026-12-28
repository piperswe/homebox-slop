#!/usr/bin/env bash
set -euo pipefail

here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
destination=$(mkdir -p "$1" && cd -- "$1" && pwd)
case ${2:-all} in
    all) decoders=(raw dwg occt) ;;
    raw|dwg|occt) decoders=("$2") ;;
    *) printf 'Unknown decoder family: %s\n' "$2" >&2; exit 1 ;;
esac
if [[ -n ${HOMEBOX_DECODER_WORK_ROOT:-} ]]; then
    # CI uses the same absolute build path on each clean runner. mkdir also
    # prevents sharing the build tree with another process.
    work="$HOMEBOX_DECODER_WORK_ROOT/${2:-all}"
    mkdir -p "$HOMEBOX_DECODER_WORK_ROOT"
    mkdir "$work"
else
    work=$(mktemp -d)
fi
out=$(mktemp -d "$destination/.building.XXXXXX")
cleanup() {
    if [[ -n ${HOMEBOX_DECODER_SCCACHE:-} ]]; then
        sccache --show-stats || true
        sccache --stop-server >/dev/null || true
    fi
    rm -rf "$work" "$out"
}
trap cleanup EXIT
toolchain=$(mise where http:emscripten@6.0.0)
export PATH="$toolchain/emscripten:$PATH"
export EM_CONFIG="$work/emscripten-config"
export EM_LLVM_ROOT="$toolchain/bin"
if [[ -n ${HOMEBOX_DECODER_SCCACHE:-} ]]; then
    export SCCACHE_DIR="$HOMEBOX_DECODER_SCCACHE"
    export SCCACHE_CACHE_SIZE=768M
    export HOMEBOX_SCCACHE_EXECUTABLE
    HOMEBOX_SCCACHE_EXECUTABLE=$(command -v sccache)
    export HOMEBOX_CLANG_WRAPPERS="$work/compiler"
    mkdir "$HOMEBOX_CLANG_WRAPPERS"
    # The Emscripten Clang binary has no default target. Give sccache's
    # compiler-detection probe a target, and let real compiler flags override it.
    # Include the underlying compiler digest in what sccache fingerprints.
    for compiler in clang clang++; do
        binary="$EM_LLVM_ROOT/$compiler"
        digest=$(python3 -c 'import hashlib, sys; print(hashlib.file_digest(open(sys.argv[1], "rb"), "sha256").hexdigest())' "$binary")
        printf '#!/usr/bin/env bash\n# Clang SHA-256: %s\nexec %q --target=wasm32-unknown-emscripten "$@"\n' \
            "$digest" "$binary" > "$HOMEBOX_CLANG_WRAPPERS/$compiler"
        chmod +x "$HOMEBOX_CLANG_WRAPPERS/$compiler"
    done
    export EM_COMPILER_WRAPPER="$here/sccache-clang.sh"
    sccache --zero-stats
fi
export EM_BINARYEN_ROOT="$toolchain"
export EM_NODE_JS
EM_NODE_JS=$(command -v node)
touch "$EM_CONFIG"
jobs=${JOBS:-4}
compiler_version=$(emcc --version)
if [[ $compiler_version != *" 6.0.0"* || $compiler_version != *"(afa15e0c56d1292e073c2c91bafc1d5e0cdf0dd3)"* ]]; then
    printf '%s\n' "The pinned Emscripten compiler is required." >&2
    exit 1
fi
if command -v glibtoolize >/dev/null 2>&1; then
    export LIBTOOLIZE
    LIBTOOLIZE=$(command -v glibtoolize)
fi
if ! command -v makeinfo >/dev/null 2>&1 && command -v brew >/dev/null 2>&1; then
    export PATH="$(brew --prefix texinfo)/bin:$PATH"
fi

download() {
    local cached="${HOMEBOX_DECODER_DOWNLOAD_CACHE:-}/$3"
    if [[ -n ${HOMEBOX_DECODER_DOWNLOAD_CACHE:-} && -f $cached ]]; then
        cp "$cached" "$3"
    else
        curl --fail --location --silent --show-error --retry 3 --connect-timeout 20 --speed-time 90 --speed-limit 8192 "$1" -o "$3"
    fi
    python3 - "$2" "$3" <<'PYTHON'
from hashlib import file_digest
from pathlib import Path
import sys

expected, path = sys.argv[1:]
with Path(path).open("rb") as downloaded:
    actual = file_digest(downloaded, "sha256").hexdigest()
if actual != expected:
    raise SystemExit(f"{path}: unexpected SHA-256 {actual}")
print(f"{path}: checksum verified")
PYTHON
}

checkout() {
    git init -q "$3"
    git -C "$3" fetch -q --depth 1 "$1" "$2"
    git -C "$3" checkout -q --detach FETCH_HEAD
    test "$(git -C "$3" rev-parse HEAD)" = "$2"
}

for decoder in "${decoders[@]}"; do
    (cd "$work" && source "$here/$decoder.sh")
done

mv "$out/"* "$destination/"

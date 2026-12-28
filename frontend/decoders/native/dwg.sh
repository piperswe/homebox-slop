# Sourced by build.sh in a clean working directory.
checkout https://github.com/mlightcad/libredwg-web.git 47407cbc7dc489f58451c3b1acbbec8ad3966657 dwg
git -C dwg submodule update --init --depth 1
cd dwg
python3 "$here/patch-cad.py" dwg
autoreconf -fi
mkdir build-wasm
cd build-wasm
emconfigure ../configure CFLAGS="-O2 -sUSE_ZLIB=1 -DNDEBUG" \
    CC="$toolchain/emscripten/emcc" CXX="$toolchain/emscripten/em++" \
    AR="$toolchain/emscripten/emar" RANLIB="$toolchain/emscripten/emranlib" \
    --enable-release --disable-docs --disable-python --disable-bindings --disable-shared --disable-json
emmake make -C src -j "$jobs"
mkdir bindings
for source in ../bindings/javascript/embind/*.cpp; do
    em++ -c "$source" -O2 -std=c++17 -I src -I ../src -I ../include -o "bindings/$(basename "$source").o"
done
for memory in 256 512; do
    em++ bindings/*.o src/*.o -O2 -lembind \
        -sENVIRONMENT=worker -sMODULARIZE=1 -sEXPORT_NAME=HomeBoxLibreDWG -sDYNAMIC_EXECUTION=0 \
        -sALLOW_MEMORY_GROWTH=1 -sINITIAL_MEMORY=32MB "-sMAXIMUM_MEMORY=${memory}MB" -sSTACK_SIZE=5MB \
        -sEXPORTED_RUNTIME_METHODS=FS,ENV,ccall,cwrap,UTF8ToString,stringToNewUTF8,setValue -o "$out/dwg-${memory}.js"
done

cd "$work"
tar --exclude=.git --exclude=build-wasm --exclude=test/test-data --exclude='*/wasm/*.wasm' \
    -czf "$out/libredwg-source.tar.gz" dwg
cp "$work/dwg/COPYING" "$out/LibreDWG-GPL.txt"

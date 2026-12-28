#!/usr/bin/env bash
set -euo pipefail

here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
out=$(mkdir -p "$1" && cd -- "$1" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
jobs=${JOBS:-4}

download() {
    curl --fail --location --silent --show-error --retry 3 "$1" -o "$3"
    printf '%s  %s\n' "$2" "$3" | sha256sum --check
}

checkout() {
    git init -q "$3"
    git -C "$3" fetch -q --depth 1 "$1" "$2"
    git -C "$3" checkout -q --detach FETCH_HEAD
    test "$(git -C "$3" rev-parse HEAD)" = "$2"
}

cd "$work"
download https://www.libraw.org/data/LibRaw-0.22.3.tar.gz \
    789f3c33466210a1a0907f747a97c715d21bbf4af712f257fcbbd90111b227e4 libraw.tar.gz
tar -xzf libraw.tar.gz
download https://download.adobe.com/pub/adobe/dng/dng_sdk_1_7_1_2835_20261208.zip \
    4bd01a0346ab1cd41f971e644b94a94e4119311a7a7dea5568e3a258526294f3 dng.zip
unzip -q dng.zip -x 'dng_sdk_1_7_1/sample_files/*'
download https://codeload.github.com/libjpeg-turbo/libjpeg-turbo/tar.gz/refs/tags/3.1.3 \
    3a13a5ba767dc8264bc40b185e41368a80d5d5f945944d1dbaa4b2fb0099f4e5 jpeg-turbo.tar.gz
tar -xzf jpeg-turbo.tar.gz
checkout https://github.com/gopro/gpr.git 446c736a38fb14f51343605c0780d347dc602f89 gpr

sdk=$PWD/dng_sdk_1_7_1/dng_sdk/source
jxl=$PWD/dng_sdk_1_7_1/libjxl/libjxl
gpr=$PWD/gpr/source/lib
junction=$PWD/jxl-build
jpeg=$PWD/jpeg-build
jpeg_src=$PWD/libjpeg-turbo-3.1.3/src
python3 "$here/patch-raw.py" "$sdk" "$gpr/gpr_sdk/private" "$PWD/LibRaw-0.22.3"

emcmake cmake -S libjpeg-turbo-3.1.3 -B "$jpeg" -DCMAKE_BUILD_TYPE=Release \
    -DWITH_SIMD=OFF -DWITH_JPEG8=ON -DENABLE_SHARED=OFF -DWITH_TOOLS=OFF -DWITH_TESTS=OFF
cmake --build "$jpeg" --parallel "$jobs" --target jpeg-static

emcmake cmake -S "$jxl" -B "$junction" -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF -DBUILD_TESTING=OFF \
    -DJPEGXL_ENABLE_TOOLS=OFF -DJPEGXL_ENABLE_MANPAGES=OFF -DJPEGXL_ENABLE_BENCHMARK=OFF \
    -DJPEGXL_ENABLE_EXAMPLES=OFF -DJPEGXL_ENABLE_JNI=OFF -DJPEGXL_ENABLE_SJPEG=OFF \
    -DJPEGXL_ENABLE_OPENEXR=OFF -DJPEGXL_ENABLE_JPEGLI=OFF -DJPEGXL_BUNDLE_LIBPNG=OFF -DJPEGXL_ENABLE_VIEWERS=OFF
cmake --build "$junction" --parallel "$jobs" --target jxl

mkdir sdk-objects gpr-objects
export sdk jxl junction jpeg jpeg_src
find "$sdk" -maxdepth 1 -name '*.cpp' ! -name dng_validate.cpp ! -name dng_lossless_jpeg_shared.cpp \
    ! -name dng_update_meta.cpp ! -name dng_xmp_sdk.cpp -print0 |
    xargs -0 -n1 -P "$jobs" bash -ec '
        em++ -c -std=c++17 -O2 -fexceptions -sUSE_ZLIB=1 -DqLinux=1 -DqDNGThreadSafe=0 \
            -DqDNGUseXMP=0 -DqDNGUseLibJPEG=1 -I"$jxl/lib/include" -I"$junction/lib/include" \
            -I"$jpeg" -I"$jpeg_src" -o "sdk-objects/$(basename "$1" .cpp).o" "$1"
    ' _
emar rcs "$work/libdng.a" sdk-objects/*.o
inc=(-I"$sdk" -I"$jxl/lib/include" -I"$junction/lib/include" -I"$gpr/common/private" \
     -I"$gpr/common/public" -I"$gpr/vc5_common" -I"$gpr/vc5_decoder" -I"$gpr/gpr_sdk/public")
for source in "$gpr"/{vc5_common,vc5_decoder}/*.c "$gpr"/common/private/*.c; do
    emcc -DNDEBUG -D_LINUX -O2 -c "${inc[@]}" "$source" -o "gpr-objects/$(basename "$(dirname "$source")")-$(basename "$source").o"
done
for source in "$gpr"/common/private/*.cpp "$gpr"/gpr_sdk/private/{gpr_read_image,gpr_utils}.cpp; do
    em++ -std=c++17 -fexceptions -DNDEBUG -D_LINUX -DqLinux=1 -DqDNGThreadSafe=0 -DqDNGUseXMP=0 \
        -DqDNGUseLibJPEG=1 -DGPR_READING=1 -DGPR_WRITING=0 -O2 -c "${inc[@]}" "$source" \
        -o "gpr-objects/$(basename "$source").o"
done
emar rcs "$work/libgpr.a" gpr-objects/*.o

cd "$work/LibRaw-0.22.3"
defines=(-DUSE_X3FTOOLS -DUSE_6BY9RPI -DUSE_ZLIB -DUSE_JPEG -DUSE_JPEG8 -DUSE_DNGSDK -DUSE_GPRSDK \
         -DGPR_READING=1 -DqLinux=1 -DqDNGThreadSafe=0 -DqDNGUseXMP=0 -DqDNGUseLibJPEG=1)
inc=(-I. -I"$sdk" -I"$jxl/lib/include" -I"$junction/lib/include" -I"$jpeg" -I"$jpeg_src" \
     -I"$gpr/gpr_sdk/private" -I"$gpr/common/private" -I"$gpr/common/public")
flags=(-std=c++17 -O2 -fexceptions -sUSE_ZLIB=1)
emmake make -j "$jobs" -f Makefile.dist lib/libraw.a CXX=em++ CFLAGS="${flags[*]} ${defines[*]} ${inc[*]}"
em++ "${flags[@]}" "${defines[@]}" "${inc[@]}" -c "$here/../libraw/preview.cpp" -o "$out/preview.o"
for memory in 256 512; do
    em++ "${flags[@]}" "$out/preview.o" lib/libraw.a "$work/libgpr.a" "$work/libdng.a" "$jpeg/libjpeg.a" \
        "$junction"/lib/{libjxl,libjxl_cms}.a "$junction"/third_party/highway/libhwy.a "$junction"/third_party/brotli/libbrotli*.a \
        --no-entry -sMODULARIZE=1 -sEXPORT_NAME=HomeBoxLibRaw -sENVIRONMENT=worker -sSTACK_SIZE=4MB \
        -sDYNAMIC_EXECUTION=0 -sFILESYSTEM=0 -sALLOW_MEMORY_GROWTH=1 -sINITIAL_MEMORY=32MB "-sMAXIMUM_MEMORY=${memory}MB" \
        -sEXPORTED_FUNCTIONS=_malloc,_free,_capabilities,_decoder_name,_decode_raw \
        -sEXPORTED_RUNTIME_METHODS=UTF8ToString,HEAPU8,HEAPU32 -o "$out/libraw-${memory}.js"
done

cd "$work"
checkout https://github.com/mlightcad/libredwg-web.git 47407cbc7dc489f58451c3b1acbbec8ad3966657 dwg
git -C dwg submodule update --init --depth 1
cd dwg
sed -i 's/int error = dwg_read_file(input_filename.c_str(), \&dwg);/int error = input_filename.size() > 4 \&\& input_filename.substr(input_filename.size() - 4) == ".dxf" ? dxf_read_file(input_filename.c_str(), \&dwg) : dwg_read_file(input_filename.c_str(), \&dwg);/' bindings/javascript/embind/binding_func.cpp
autoreconf -fi
mkdir build-wasm
cd build-wasm
emconfigure ../configure CFLAGS="-O2 -sUSE_ZLIB=1 -DNDEBUG" CC=emcc \
    --enable-release --disable-docs --disable-python --disable-bindings --disable-shared --disable-json
emmake make -C src -j "$jobs"
for memory in 256 512; do
    em++ ../bindings/javascript/embind/*.cpp src/*.o -O2 -lembind -std=c++17 -I src -I ../src -I ../include \
        -sENVIRONMENT=worker -sMODULARIZE=1 -sEXPORT_NAME=HomeBoxLibreDWG -sDYNAMIC_EXECUTION=0 \
        -sALLOW_MEMORY_GROWTH=1 -sINITIAL_MEMORY=32MB "-sMAXIMUM_MEMORY=${memory}MB" -sSTACK_SIZE=5MB \
        -sEXPORTED_RUNTIME_METHODS=FS,ENV,ccall,cwrap,UTF8ToString,stringToNewUTF8,setValue -o "$out/dwg-${memory}.js"
done

cd "$work"
checkout https://github.com/kovacsv/occt-import-js.git c2148e54b456b571238d35cac037d304053d64b2 occt
download https://codeload.github.com/Open-Cascade-SAS/OCCT/tar.gz/d2abb6d844231cb8f29be6894440874a4700e4a5 \
    2715d89a1bc44dfd34dab88f729c445ea93f6b57d6539b0c89614a80ae144a6c occt.tar.gz
tar -xzf occt.tar.gz -C occt/occt --strip-components=1
cd occt
sed -i '1s/EMSCRIPTEN/__EMSCRIPTEN__/' occt-import-js/src/js-interface.cpp
sed -i '/target_compile_options (OcctImportJS PUBLIC -fwasm-exceptions)/a\
    set_source_files_properties(occt-import-js/src/js-interface.cpp PROPERTIES COMPILE_OPTIONS "-std=c++17")
' CMakeLists.txt
sed -i '/target_link_options (OcctImportJS PUBLIC --bind)/a\
    target_link_options (OcctImportJS PUBLIC -sDYNAMIC_EXECUTION=0 -sENVIRONMENT=worker -sINITIAL_MEMORY=32MB "-sMAXIMUM_MEMORY=${HOMEBOX_MAX_MEMORY}MB")
' CMakeLists.txt
for memory in 256 512; do
    emcmake cmake -S . -B build -DCMAKE_BUILD_TYPE=Release "-DHOMEBOX_MAX_MEMORY=$memory"
    cmake --build build --parallel "$jobs"
    cp build/Release/occt-import-js.js "$out/occt-$memory.js"
    cp build/Release/occt-import-js.wasm "$out/occt-$memory.wasm"
done

# Corresponding source and linker inputs are distributed alongside the
# decoder assets. Omit upstream binaries and examples from these archives.
cd "$work"
tar --exclude=.git --exclude=build-wasm --exclude=test/test-data --exclude='*/wasm/*.wasm' \
    -czf "$out/libredwg-source.tar.gz" dwg
tar --exclude=.git --exclude=build --exclude=dist --exclude=test -czf "$out/occt-source.tar.gz" occt
tar --exclude='*.o' --exclude='*.a' --exclude='gpr/data' --exclude='gpr/source/lib/dng_sdk' --exclude='gpr/.git' \
    -czf "$out/raw-source.tar.gz" LibRaw-0.22.3 dng_sdk_1_7_1 libjpeg-turbo-3.1.3 gpr
cp "$work/LibRaw-0.22.3/LICENSE.LGPL" "$out/LibRaw-LGPL.txt"
cp "$work/dng_sdk_1_7_1/LICENSE.txt" "$out/Adobe-DNG-license.txt"
cp "$work/dwg/COPYING" "$out/LibreDWG-GPL.txt"
cp "$work/occt/dist/"license.*.txt "$out/"
for archive in "$work/libgpr.a" "$work/libdng.a" "$jpeg/libjpeg.a" "$junction"/lib/{libjxl,libjxl_cms}.a \
               "$junction"/third_party/highway/libhwy.a "$junction"/third_party/brotli/libbrotli*.a; do
    cp "$archive" "$out/"
done
tar -C "$out" -czf "$out/raw-relink.tar.gz" preview.o libgpr.a libdng.a libjpeg.a libjxl.a libjxl_cms.a \
    libhwy.a libbrotlicommon.a libbrotlidec.a libbrotlienc.a

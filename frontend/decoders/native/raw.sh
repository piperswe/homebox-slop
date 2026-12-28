# Sourced by build.sh in a clean working directory.
download https://www.libraw.org/data/LibRaw-0.22.3.tar.gz \
    789f3c33466210a1a0907f747a97c715d21bbf4af712f257fcbbd90111b227e4 libraw.tar.gz
tar -xzf libraw.tar.gz
download https://download.adobe.com/pub/adobe/dng/dng_sdk_1_7_1_2835_20261208.zip \
    4bd01a0346ab1cd41f971e644b94a94e4119311a7a7dea5568e3a258526294f3 dng.zip
unzip -q dng.zip -x 'dng_sdk_1_7_1/sample_files/*'
download https://codeload.github.com/libjpeg-turbo/libjpeg-turbo/tar.gz/refs/tags/3.1.3 \
    3a13a5ba767dc8264bc40b185e41368a80d5d5f945944d1dbaa4b2fb0099f4e5 jpeg-turbo.tar.gz
tar -xzf jpeg-turbo.tar.gz
download https://codeload.github.com/gopro/gpr/tar.gz/446c736a38fb14f51343605c0780d347dc602f89 \
    ddb09f4910f07f43e7d93dbda41d20a6af572be5ac7032052f2fa24b33aeeb0c gpr.tar.gz
mkdir gpr
tar -xzf gpr.tar.gz -C gpr --strip-components=1 --exclude='*/data/*'


sdk=$PWD/dng_sdk_1_7_1/dng_sdk/source
jxl=$PWD/dng_sdk_1_7_1/libjxl/libjxl
gpr=$PWD/gpr/source/lib
junction=$PWD/jxl-build
jpeg=$PWD/jpeg-build
jpeg_src=$PWD/libjpeg-turbo-3.1.3/src
python3 "$here/patch-raw.py" "$sdk" "$gpr/gpr_sdk/private" "$PWD/LibRaw-0.22.3"

emcmake cmake -S libjpeg-turbo-3.1.3 -B "$jpeg" -DCMAKE_BUILD_TYPE=Release -DCMAKE_POLICY_VERSION_MINIMUM=3.5 \
    -DWITH_SIMD=OFF -DWITH_JPEG8=ON -DENABLE_SHARED=OFF -DWITH_TOOLS=OFF -DWITH_TESTS=OFF
cmake --build "$jpeg" --parallel "$jobs" --target jpeg-static

emcmake cmake -S "$jxl" -B "$junction" -DCMAKE_BUILD_TYPE=Release -DCMAKE_POLICY_VERSION_MINIMUM=3.5 -DBUILD_SHARED_LIBS=OFF -DBUILD_TESTING=OFF \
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
emmake make -j "$jobs" -f Makefile.dist lib/libraw.a CXX="$toolchain/emscripten/em++" AR="$toolchain/emscripten/emar" RANLIB="$toolchain/emscripten/emranlib" CFLAGS="${flags[*]} ${defines[*]} ${inc[*]}"
em++ "${flags[@]}" "${defines[@]}" "${inc[@]}" -c "$here/../libraw/preview.cpp" -o "$work/preview.o"
for memory in 256 512; do
    em++ "${flags[@]}" "$work/preview.o" lib/libraw.a "$work/libgpr.a" "$work/libdng.a" "$jpeg/libjpeg.a" \
        "$junction"/lib/{libjxl,libjxl_cms}.a "$junction"/third_party/highway/libhwy.a "$junction"/third_party/brotli/libbrotli*.a \
        --no-entry -sMODULARIZE=1 -sEXPORT_NAME=HomeBoxLibRaw -sENVIRONMENT=worker -sSTACK_SIZE=4MB \
        -sDYNAMIC_EXECUTION=0 -sFILESYSTEM=0 -sALLOW_MEMORY_GROWTH=1 -sINITIAL_MEMORY=32MB "-sMAXIMUM_MEMORY=${memory}MB" \
        -sEXPORTED_FUNCTIONS=_malloc,_free,_capabilities,_decoder_name,_decode_raw \
        -sEXPORTED_RUNTIME_METHODS=UTF8ToString,HEAPU8,HEAPU32 -o "$out/libraw-${memory}.js"
done

cd "$work"
tar --exclude='*.o' --exclude='*.a' --exclude='gpr/data' --exclude='gpr/source/lib/dng_sdk' --exclude='gpr/.git' \
    -czf "$out/raw-source.tar.gz" LibRaw-0.22.3 dng_sdk_1_7_1 libjpeg-turbo-3.1.3 gpr
cp "$work/LibRaw-0.22.3/LICENSE.LGPL" "$out/LibRaw-LGPL.txt"
cp "$work/dng_sdk_1_7_1/LICENSE.txt" "$out/Adobe-DNG-license.txt"
for archive in "$work/libgpr.a" "$work/libdng.a" "$jpeg/libjpeg.a" "$junction"/lib/{libjxl,libjxl_cms}.a \
               "$junction"/third_party/highway/libhwy.a "$junction"/third_party/brotli/libbrotli*.a; do
    cp "$archive" "$out/"
done
cp "$work/preview.o" "$out/"
tar -C "$out" -czf "$out/raw-relink.tar.gz" preview.o libgpr.a libdng.a libjpeg.a libjxl.a libjxl_cms.a \
    libhwy.a libbrotlicommon.a libbrotlidec.a libbrotlienc.a

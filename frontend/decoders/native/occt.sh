# Sourced by build.sh in a clean working directory.
checkout https://github.com/kovacsv/occt-import-js.git c2148e54b456b571238d35cac037d304053d64b2 occt
download https://codeload.github.com/Open-Cascade-SAS/OCCT/tar.gz/d2abb6d844231cb8f29be6894440874a4700e4a5 \
    2715d89a1bc44dfd34dab88f729c445ea93f6b57d6539b0c89614a80ae144a6c occt.tar.gz
tar -xzf occt.tar.gz -C occt/occt --strip-components=1
cd occt
python3 "$here/patch-cad.py" occt
for memory in 256 512; do
    emcmake cmake -S . -B build -DCMAKE_BUILD_TYPE=Release -DCMAKE_POLICY_VERSION_MINIMUM=3.5 "-DHOMEBOX_MAX_MEMORY=$memory"
    cmake --build build --parallel "$jobs"
    cp build/Release/occt-import-js.js "$out/occt-$memory.js"
    cp build/Release/occt-import-js.wasm "$out/occt-$memory.wasm"
    # Keep the objects but force the next heap variant to link, including
    # when Make sees the regenerated link command in the same timestamp tick.
    rm build/Release/occt-import-js.js build/Release/occt-import-js.wasm
done

cd "$work"
tar --exclude=.git --exclude=build --exclude=dist --exclude=test -czf "$out/occt-source.tar.gz" occt
cp "$work/occt/dist/"license.*.txt "$out/"

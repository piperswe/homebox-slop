/* global HomeBoxLibRaw */
// This file is appended to the Emscripten factory to create a classic worker.
// The parent supplies both byte buffers. The worker has no network permissions.
self.onmessage = async ({ data: { wasm, input, maxPixels, memoryMiB } }) => {
  try {
    const decoder = await HomeBoxLibRaw({ wasmBinary: wasm });
    const pointer = decoder._malloc(input.byteLength);
    if (!pointer) throw new Error("RAW input exceeds the decoder memory limit");
    decoder.HEAPU8.set(new Uint8Array(input), pointer);
    try {
      const result = decoder._decode_raw(pointer, input.byteLength, maxPixels, memoryMiB);
      if (!result) throw new Error("Unable to develop RAW image within the decoder limits");
      const [sourceWidth, sourceHeight, width, height, byteLength, pixels] = decoder.HEAPU32.subarray(
        result / 4,
        result / 4 + 6
      );
      if (!width || !height || byteLength !== width * height * 3) throw new Error("Invalid RAW output");
      const scale = Math.min(1, Math.sqrt(maxPixels / (width * height)));
      const outputWidth = Math.max(1, Math.floor(width * scale));
      const outputHeight = Math.max(1, Math.floor(height * scale));
      const rgb = new Uint8Array(outputWidth * outputHeight * 3);
      for (let y = 0; y < outputHeight; y++) {
        const sourceRow = Math.floor((y * height) / outputHeight) * width;
        for (let x = 0; x < outputWidth; x++) {
          const source = pixels + 3 * (sourceRow + Math.floor((x * width) / outputWidth));
          const target = 3 * (y * outputWidth + x);
          rgb[target] = decoder.HEAPU8[source];
          rgb[target + 1] = decoder.HEAPU8[source + 1];
          rgb[target + 2] = decoder.HEAPU8[source + 2];
        }
      }
      self.postMessage(
        {
          sourceWidth,
          sourceHeight,
          width: outputWidth,
          height: outputHeight,
          capabilities: decoder._capabilities(),
          decoder: decoder.UTF8ToString(decoder._decoder_name()),
          rgb,
        },
        [rgb.buffer]
      );
    } finally {
      decoder._free(pointer);
      self.close();
    }
  } catch (error) {
    self.postMessage({ error: String(error) });
    self.close();
  }
};

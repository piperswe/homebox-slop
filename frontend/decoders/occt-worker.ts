import type { PreviewLimits } from "./parsers/types";

type OcctResult = {
  success: boolean;
  meshes: { attributes: { position: { array: number[] } }; index: { array: number[] } }[];
};

declare function occtimportjs(options: { wasmBinary: ArrayBuffer }): Promise<{
  ReadStepFile(bytes: Uint8Array, params: null): OcctResult;
  ReadIgesFile(bytes: Uint8Array, params: null): OcctResult;
}>;

self.onmessage = async ({
  data,
}: MessageEvent<{
  input: ArrayBuffer;
  wasm: ArrayBuffer;
  format: "step" | "iges";
  limits: PreviewLimits;
}>) => {
  try {
    const { input, wasm, format, limits } = data;
    const decoder = await occtimportjs({ wasmBinary: wasm });
    const parse = format === "step" ? decoder.ReadStepFile : decoder.ReadIgesFile;
    const result = parse(new Uint8Array(input), null);
    if (!result.success) throw new Error("CAD model could not be triangulated");
    let vertexValues = 0;
    let indexCount = 0;
    for (const mesh of result.meshes) {
      vertexValues += mesh.attributes.position.array.length;
      indexCount += mesh.index.array.length;
    }
    if (!indexCount || vertexValues / 3 > 3 * limits.triangles || indexCount / 3 > limits.triangles) {
      throw new Error("CAD model exceeds the preview triangle limit or contains no surfaces");
    }
    const positions = new Float32Array(vertexValues);
    const indices = new Uint32Array(indexCount);
    let vertexOffset = 0;
    let indexOffset = 0;
    for (const mesh of result.meshes) {
      const vertices = mesh.attributes.position.array;
      positions.set(vertices, vertexOffset);
      for (const index of mesh.index.array) indices[indexOffset++] = index + vertexOffset / 3;
      vertexOffset += vertices.length;
    }
    self.postMessage({ format, mesh: { positions, indices } }, { transfer: [positions.buffer, indices.buffer] });
  } catch (error) {
    self.postMessage({ error: String(error) });
  } finally {
    self.close();
  }
};

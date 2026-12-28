import { embeddedMetadata, type EmbeddedMetadata } from "./metadata";
import { Matrix4, Vector3, type BufferGeometry, type Mesh, type Object3D } from "three";
import { STLLoader } from "three/addons/loaders/STLLoader.js";
import { OBJLoader } from "three/addons/loaders/OBJLoader.js";
import type { PreviewArchive } from "./archive";
import type { DecodedPreview } from "./types";
import { descendants, parseXML } from "./xml";
import { SaxesParser } from "saxes";

type MeshData = NonNullable<DecodedPreview["mesh"]>;

function combine(meshes: { vertices: ArrayLike<number>; faces?: ArrayLike<number> }[], limit: number): MeshData {
  let vertices = 0,
    faces = 0;
  for (const mesh of meshes) {
    vertices += mesh.vertices.length;
    faces += mesh.faces?.length ?? mesh.vertices.length / 3;
  }
  if (!faces || faces % 3 || vertices % 3 || faces / 3 > limit || vertices / 9 > limit) {
    throw new Error("Model is empty or exceeds the preview triangle limit");
  }
  const positions = new Float32Array(vertices);
  const indices = new Uint32Array(faces);
  let vertexOffset = 0,
    faceOffset = 0;
  for (const mesh of meshes) {
    const vertexCount = mesh.vertices.length / 3;
    positions.set(mesh.vertices, vertexOffset);
    for (let i = 0; i < (mesh.faces?.length ?? vertexCount); i++) {
      const index = mesh.faces?.[i] ?? i;
      if (!Number.isInteger(index) || index < 0 || index >= vertexCount) throw new Error("Invalid mesh index");
      indices[faceOffset++] = index + vertexOffset / 3;
    }
    vertexOffset += mesh.vertices.length;
  }
  if (!positions.every(Number.isFinite)) throw new Error("Invalid mesh coordinates");
  return { positions, indices };
}

function geometry(geometry: BufferGeometry, limit: number): MeshData {
  try {
    const positions = geometry.getAttribute("position").array;
    return combine([{ vertices: positions, faces: geometry.getIndex()?.array }], limit);
  } finally {
    geometry.dispose();
  }
}

export function stl(bytes: Uint8Array<ArrayBuffer>, limit: number): DecodedPreview {
  if (bytes.length >= 84) {
    const triangles = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength).getUint32(80, true);
    if (84 + triangles * 50 === bytes.length && triangles > limit) throw new Error("STL triangle limit exceeded");
  }
  return { format: "stl", mesh: geometry(new STLLoader().parse(bytes.buffer), limit) };
}

export function obj(bytes: Uint8Array<ArrayBuffer>, limit: number): DecodedPreview {
  const root = new OBJLoader().parse(new TextDecoder().decode(bytes));
  const entries: { vertices: ArrayLike<number>; faces?: ArrayLike<number> }[] = [];
  root.traverse((object: Object3D) => {
    const mesh = object as Mesh;
    if (!mesh.isMesh) return;
    entries.push({ vertices: mesh.geometry.getAttribute("position").array, faces: mesh.geometry.getIndex()?.array });
    mesh.geometry.dispose();
    for (const material of Array.isArray(mesh.material) ? mesh.material : [mesh.material]) material.dispose();
  });
  return { format: "obj", mesh: combine(entries, limit) };
}

export async function manufacturingModel(archive: PreviewArchive, limit: number): Promise<DecodedPreview> {
  type Attributes = Record<string, string>;
  type ModelObject = { vertices: number[]; faces: number[]; components: Attributes[] };
  type Model = { objects: Map<string, ModelObject>; items: Attributes[] };
  const models = new Map<string, Model>();
  const metadata: EmbeddedMetadata = {};
  const origin = "https://3mf.invalid";
  function resolveModel(reference: string, containing = "") {
    const url = new URL(reference, origin + "/" + containing);
    if (url.origin !== origin || url.search || url.hash || !/^\/3D\/.+\.model$/i.test(url.pathname))
      throw new Error("Invalid 3MF model path");
    return decodeURIComponent(url.pathname.slice(1));
  }
  const relationshipEntry = archive.entries.find(entry => entry.filename === "_rels/.rels");
  const relationship = relationshipEntry
    ? [...descendants(parseXML(await archive.text(relationshipEntry.filename)), "Relationship")].find(
        node => node.attrs.TargetMode !== "External" && /\/3dmodel$/i.test(node.attrs.Type ?? "")
      )
    : undefined;
  const directModels = archive.entries.filter(entry => /^3D\/[^/]+\.model$/i.test(entry.filename));
  const rootPath = relationship?.attrs.Target
    ? resolveModel(relationship.attrs.Target)
    : directModels.length === 1
      ? directModels[0]?.filename
      : undefined;
  if (!rootPath) throw new Error("3MF root model is missing");
  let sourceTriangles = 0;
  let sourceVertices = 0;

  async function readModel(path: string): Promise<Model> {
    const cached = models.get(path);
    if (cached) return cached;
    const model: Model = { objects: new Map(), items: [] };
    let object: ModelObject | undefined;
    let metadataKey: keyof EmbeddedMetadata | undefined;
    const metadataFields: Readonly<Record<string, keyof EmbeddedMetadata>> = Object.freeze({
      Title: "title",
      Designer: "author",
      Description: "description",
      LicenseTerms: "license",
      CreationDate: "created",
      ModificationDate: "modified",
    });
    const stack: string[] = [];
    const parser = new SaxesParser({ xmlns: false });
    parser.on("doctype", () => {
      throw new Error("3MF document types are unsupported");
    });
    parser.on("opentag", ({ name: qualified, attributes }) => {
      const name = qualified.split(":").pop()!;
      const parent = stack.at(-1);
      if (stack.length >= 64) throw new Error("3MF nesting exceeds the preview limits");
      stack.push(name);
      if (path === rootPath && stack.length === 2 && parent === "model" && name === "metadata") {
        const key = attributes.name;
        if (key && Object.hasOwn(metadataFields, key)) metadataKey = metadataFields[key];
      }
      if (name === "object" && parent === "resources") {
        if (!attributes.id || model.objects.has(attributes.id) || model.objects.size >= 5000)
          throw new Error("Invalid 3MF object");
        object = { vertices: [], faces: [], components: [] };
        model.objects.set(attributes.id, object);
      } else if (object && name === "vertex" && parent === "vertices") {
        if (++sourceVertices > limit * 3) throw new Error("3MF vertex limit exceeded");
        object.vertices.push(Number(attributes.x), Number(attributes.y), Number(attributes.z));
      } else if (object && name === "triangle" && parent === "triangles") {
        if (++sourceTriangles > limit) throw new Error("3MF triangle limit exceeded");
        object.faces.push(Number(attributes.v1), Number(attributes.v2), Number(attributes.v3));
      } else if (object && name === "component" && parent === "components") {
        if (object.components.length >= 5000) throw new Error("3MF component limit exceeded");
        object.components.push(attributes);
      } else if (name === "item" && parent === "build") {
        if (model.items.length >= 5000) throw new Error("3MF item limit exceeded");
        model.items.push(attributes);
      }
    });
    const appendMetadata = (text: string) => {
      if (!metadataKey || stack.length !== 2) return;
      const previous = metadata[metadataKey] ?? "";
      metadata[metadataKey] = previous + text.slice(0, 4096 - previous.length);
    };
    parser.on("text", appendMetadata);
    parser.on("cdata", appendMetadata);
    parser.on("closetag", () => {
      if (stack.length === 2) metadataKey = undefined;
      if (stack.pop() === "object") object = undefined;
    });
    parser.write(await archive.text(path, 96 * 1024 * 1024)).close();
    models.set(path, model);
    return model;
  }
  const root = await readModel(rootPath);
  const meshes: { vertices: ArrayLike<number>; faces?: ArrayLike<number> }[] = [];
  let triangles = 0;

  function transform(value: string | undefined) {
    if (!value) return new Matrix4();
    const m = value.trim().split(/\s+/).map(Number);
    if (m.length !== 12 || !m.every(Number.isFinite)) throw new Error("Invalid 3MF transform");
    return new Matrix4().set(
      m[0]!,
      m[3]!,
      m[6]!,
      m[9]!,
      m[1]!,
      m[4]!,
      m[7]!,
      m[10]!,
      m[2]!,
      m[5]!,
      m[8]!,
      m[11]!,
      0,
      0,
      0,
      1
    );
  }

  let instances = 0;
  async function instance(path: string, id: string | undefined, matrix: Matrix4, depth: number) {
    if (depth > 32 || ++instances > 5000) throw new Error("3MF instance limit exceeded");
    const object = (await readModel(path)).objects.get(id ?? "");
    if (!object) throw new Error("3MF object is missing");
    if (object.faces.length) {
      triangles += object.faces.length / 3;
      if (triangles > limit) throw new Error("3MF triangle limit exceeded");
      const vertices = new Float32Array(object.vertices.length);
      const point = new Vector3();
      for (let index = 0; index < vertices.length; index += 3) {
        point.fromArray(object.vertices, index).applyMatrix4(matrix);
        point.toArray(vertices, index);
      }
      meshes.push({ vertices, faces: object.faces });
    }
    for (const component of object.components) {
      const reference = Object.entries(component).find(([key]) => key.endsWith(":path"))?.[1];
      const target = reference ? resolveModel(reference, path) : path;
      await instance(target, component.objectid, matrix.clone().multiply(transform(component.transform)), depth + 1);
    }
  }

  for (const item of root.items) await instance(rootPath, item.objectid, transform(item.transform), 0);
  return { format: "3mf", mesh: combine(meshes, limit), partial: true, metadata: embeddedMetadata(metadata) };
}

interface GlbJSON {
  bufferViews?: { buffer: number; byteOffset?: number; byteLength: number; byteStride?: number }[];
  accessors?: {
    bufferView: number;
    byteOffset?: number;
    count: number;
    componentType: number;
    type: string;
    sparse?: unknown;
  }[];
  meshes?: { primitives: { attributes: { POSITION?: number }; indices?: number; mode?: number }[] }[];
  nodes?: {
    mesh?: number;
    children?: number[];
    matrix?: number[];
    translation?: [number, number, number];
    rotation?: [number, number, number, number];
    scale?: [number, number, number];
  }[];
  scenes?: { nodes?: number[] }[];
  scene?: number;
}

export function glb(bytes: Uint8Array, limit: number): DecodedPreview {
  const data = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  if (
    data.getUint32(0, true) !== 0x46546c67 ||
    data.getUint32(4, true) !== 2 ||
    data.getUint32(8, true) !== bytes.length
  ) {
    throw new Error("Invalid or unsupported GLB");
  }
  const jsonLength = data.getUint32(12, true);
  const binaryHeader = 20 + jsonLength;
  if (
    jsonLength > 4 * 1024 * 1024 ||
    binaryHeader + 8 > bytes.length ||
    data.getUint32(16, true) !== 0x4e4f534a ||
    data.getUint32(binaryHeader + 4, true) !== 0x004e4942
  )
    throw new Error("Invalid GLB chunks");
  const model: GlbJSON = JSON.parse(new TextDecoder().decode(bytes.subarray(20, binaryHeader)));
  const binaryOffset = binaryHeader + 8;
  const binaryLength = data.getUint32(binaryHeader, true);
  if (binaryOffset + binaryLength > bytes.length) throw new Error("Truncated GLB buffer");
  const meshes: { vertices: ArrayLike<number>; faces?: ArrayLike<number> }[] = [];
  let partial = false;
  let triangles = 0;
  let instances = 0;

  function accessor(index: number | undefined, positions: boolean) {
    if (index === undefined) throw new Error("GLB mesh accessor is missing");
    const info = model.accessors?.[index];
    const view = info && model.bufferViews?.[info.bufferView];
    const sizes: Record<number, number> = { 5121: 1, 5123: 2, 5125: 4, 5126: 4 };
    const size = info && sizes[info.componentType];
    if (
      !info ||
      !view ||
      !size ||
      info.sparse ||
      view.buffer !== 0 ||
      !Number.isInteger(info.count) ||
      info.count < 1 ||
      info.count > limit * 3 ||
      (positions
        ? info.type !== "VEC3" || info.componentType !== 5126
        : info.type !== "SCALAR" || info.componentType === 5126)
    ) {
      throw new Error("Unsupported GLB accessor");
    }
    const tuple = positions ? 3 : 1;
    const stride = view.byteStride ?? size * tuple;
    const offset = info.byteOffset ?? 0;
    const start = view.byteOffset ?? 0;
    if (
      ![stride, offset, start, view.byteLength].every(value => Number.isInteger(value) && value >= 0) ||
      stride < size * tuple ||
      offset + (info.count - 1) * stride + size * tuple > view.byteLength ||
      start + view.byteLength > binaryLength
    ) {
      throw new Error("Invalid GLB buffer view");
    }
    return { info, start: binaryOffset + start + offset, stride };
  }

  function instance(id: number, parent: Matrix4, level: number) {
    if (level > 32 || ++instances > 5000) throw new Error("GLB instance limit exceeded");
    const node = model.nodes?.[id];
    if (!node) throw new Error("GLB node is missing");
    const local = new Matrix4();
    if (node.matrix?.length === 16) local.fromArray(node.matrix);
    else {
      if (node.rotation) {
        const [x, y, z, w] = node.rotation;
        // Matrix from a glTF quaternion in x, y, z, w order.
        local.set(
          1 - 2 * (y * y + z * z),
          2 * (x * y - z * w),
          2 * (x * z + y * w),
          0,
          2 * (x * y + z * w),
          1 - 2 * (x * x + z * z),
          2 * (y * z - x * w),
          0,
          2 * (x * z - y * w),
          2 * (y * z + x * w),
          1 - 2 * (x * x + y * y),
          0,
          0,
          0,
          0,
          1
        );
      }
      if (node.scale) local.scale(new Vector3(...node.scale));
      if (node.translation) local.setPosition(...node.translation);
    }
    const matrix = parent.clone().multiply(local);
    if (node.mesh !== undefined)
      for (const primitive of model.meshes?.[node.mesh]?.primitives ?? []) {
        if (primitive.mode !== undefined && primitive.mode !== 4) {
          partial = true;
          continue;
        }
        const positions = accessor(primitive.attributes.POSITION, true);
        const indices = primitive.indices === undefined ? undefined : accessor(primitive.indices, false);
        triangles += (indices?.info.count ?? positions.info.count) / 3;
        if (triangles > limit) throw new Error("GLB triangle limit exceeded");
        const vertices = new Float32Array(positions.info.count * 3);
        const vector = new Vector3();
        for (let i = 0; i < positions.info.count; i++) {
          const base = positions.start + i * positions.stride;
          vector
            .set(data.getFloat32(base, true), data.getFloat32(base + 4, true), data.getFloat32(base + 8, true))
            .applyMatrix4(matrix);
          vertices.set([vector.x, vector.y, vector.z], i * 3);
        }
        const faces =
          indices &&
          Uint32Array.from({ length: indices.info.count }, (_, i) => {
            const offset = indices.start + i * indices.stride;
            if (indices.info.componentType === 5121) return data.getUint8(offset);
            if (indices.info.componentType === 5123) return data.getUint16(offset, true);
            return data.getUint32(offset, true);
          });
        meshes.push({ vertices, faces });
      }
    for (const child of node.children ?? []) instance(child, matrix, level + 1);
  }

  for (const index of model.scenes?.[model.scene ?? 0]?.nodes ?? []) instance(index, new Matrix4(), 0);
  return { format: "glb", mesh: combine(meshes, limit), partial };
}

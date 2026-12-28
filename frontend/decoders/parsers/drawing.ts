import { embeddedMetadata } from "./metadata";
import { Vector4 } from "three";
import { NURBSCurve } from "three/addons/curves/NURBSCurve.js";
import type { DecodedPreview, PreviewPath } from "./types";

type Point = [number, number];
type SExpr = string | SExpr[];

function sExpression(text: string): SExpr[] {
  const root: SExpr[] = [];
  const stack = [root];
  let count = 0;
  let skip = 0;
  for (const match of text.matchAll(/\(|\)|"(?:\\.|[^"\\])*"|[^\s()"]+/g)) {
    const token = match[0];
    if (skip) {
      if (token === "(") skip++;
      if (token === ")") skip--;
      continue;
    }
    if (token === "(" && /^\s*(?:filled_polygon|fill_segments)\b/.test(text.slice(match.index + 1, match.index + 40))) {
      skip = 1;
      continue;
    }
    if (++count > 500_000) throw new Error("KiCad token limit exceeded");
    const current = stack.at(-1)!;
    if (token === "(") {
      if (stack.length >= 64) throw new Error("KiCad nesting limit exceeded");
      const next: SExpr[] = [];
      current.push(next);
      stack.push(next);
    } else if (token === ")") {
      if (stack.length < 2) throw new Error("Unbalanced KiCad expression");
      stack.pop();
    } else current.push(token[0] === '"' ? token.slice(1, -1).replace(/\\(["\\])/g, "$1") : token);
  }
  if (skip || stack.length !== 1 || !Array.isArray(root[0])) throw new Error("Invalid KiCad document");
  return root[0];
}

const children = (node: SExpr[], kind?: string): SExpr[][] =>
  node.filter((child): child is SExpr[] => Array.isArray(child) && (!kind || child[0] === kind));
const get = (node: SExpr[], kind: string) => children(node, kind)[0] ?? [];
const point = (node: SExpr[]): Point => [Number(node[1]), Number(node[2])];
const circle = (center: Point, radius: number): Point[] =>
  Array.from({ length: 32 }, (_, index) => {
    const angle = (index * Math.PI) / 16;
    return [center[0] + Math.cos(angle) * radius, center[1] + Math.sin(angle) * radius];
  });

function arc(center: Point, start: Point, end: Point, clockwise: boolean) {
  const radius = Math.hypot(start[0] - center[0], start[1] - center[1]);
  const from = Math.atan2(start[1] - center[1], start[0] - center[0]);
  const to = Math.atan2(end[1] - center[1], end[0] - center[0]);
  const turn = 2 * Math.PI;
  const delta = clockwise ? -((from - to + turn) % turn || turn) : (to - from + turn) % turn || turn;
  return Array.from({ length: 33 }, (_, index): Point => {
    const angle = from + (delta * index) / 32;
    return [center[0] + Math.cos(angle) * radius, center[1] + Math.sin(angle) * radius];
  });
}

function polylineBulges(points: Point[], bulges: number[], closed: boolean): Point[] {
  const result: Point[] = [];
  for (const [index, start] of points.entries()) {
    const end = points[index + 1] ?? (closed ? points[0] : undefined);
    const bulge = bulges[index] ?? 0;
    result.push(start);
    if (!end || !Number.isFinite(bulge) || Math.abs(bulge) < 1e-8) continue;
    const [dx, dy] = [end[0] - start[0], end[1] - start[1]];
    if (dx === 0 && dy === 0) continue;
    const offset = (1 - bulge * bulge) / (4 * bulge);
    const center: Point = [(start[0] + end[0]) / 2 - dy * offset, (start[1] + end[1]) / 2 + dx * offset];
    result.push(...arc(center, start, end, bulge < 0).slice(1, -1));
    if (result.length > 200_000) throw new Error("DXF polyline limit exceeded");
  }
  return result;
}

function threePointArc(start: Point, middle: Point, end: Point): Point[] {
  const [ax, ay] = start;
  const [bx, by] = middle;
  const [cx, cy] = end;
  const det = 2 * (ax * (by - cy) + bx * (cy - ay) + cx * (ay - by));
  if (!det) return [start, middle, end];
  const a = ax * ax + ay * ay,
    b = bx * bx + by * by,
    c = cx * cx + cy * cy;
  const center: Point = [
    (a * (by - cy) + b * (cy - ay) + c * (ay - by)) / det,
    (a * (cx - bx) + b * (ax - cx) + c * (bx - ax)) / det,
  ];
  return arc(center, start, end, det < 0);
}

function transform(origin: Point, degrees: number, flipY = false) {
  const theta = (-degrees * Math.PI) / 180;
  const cos = Math.cos(theta);
  const sin = Math.sin(theta);
  return ([x, y]: Point): Point => {
    const vertical = flipY ? -y : y;
    return [origin[0] + x * cos - vertical * sin, origin[1] + x * sin + vertical * cos];
  };
}

export function kicad(text: string, format: "schematic" | "pcb"): DecodedPreview {
  const root = sExpression(text);
  if (root[0] !== (format === "pcb" ? "kicad_pcb" : "kicad_sch")) throw new Error("Invalid KiCad root");
  const paths: PreviewPath[] = [];
  const symbols = new Map(children(get(root, "lib_symbols"), "symbol").map(node => [node[1], node]));
  const add = (points: Point[], layer?: string, closed?: boolean) => {
    if (points.length >= 2 && points.every(pair => pair.every(Number.isFinite))) paths.push({ points, layer, closed });
    if (paths.length > 50_000) throw new Error("KiCad geometry limit exceeded");
  };

  function geometry(node: SExpr[], convert = (value: Point) => value, inherited?: string) {
    const kind = String(node[0]).replace(/^(?:gr_|fp_)/, "");
    const layer = String(get(node, "layer")[1] ?? inherited ?? (kind === "wire" ? "Wires" : "Symbols"));
    const start = point(get(node, "start"));
    const end = point(get(node, "end"));
    if (kind === "line" || kind === "segment") add([start, end].map(convert), layer);
    if (kind === "wire" || kind === "bus" || kind === "polyline" || kind === "poly") {
      add(children(get(node, "pts"), "xy").map(point).map(convert), layer, kind === "poly");
    }
    if (kind === "rect" || kind === "rectangle") {
      const corners: Point[] = [start, [end[0], start[1]], end, [start[0], end[1]]];
      add(corners.map(convert), layer, true);
    }
    if (kind === "arc") {
      const mid = get(node, "mid");
      if (mid.length) add(threePointArc(start, point(mid), end).map(convert), layer);
      else {
        const sweep = (Number(get(node, "angle")[1]) * Math.PI) / 180;
        const delta: Point = [end[0] - start[0], end[1] - start[1]];
        const points = Array.from({ length: 33 }, (_, index): Point => {
          const theta = (sweep * index) / 32;
          return [
            start[0] + delta[0] * Math.cos(theta) - delta[1] * Math.sin(theta),
            start[1] + delta[0] * Math.sin(theta) + delta[1] * Math.cos(theta),
          ];
        });
        add(points.map(convert), layer);
      }
    }
    if (["text", "label", "global_label", "hierarchical_label", "property", "text_box"].includes(kind)) {
      const effects = get(node, "effects");
      const labelIndex = kind === "property" || node[0] === "fp_text" ? 2 : 1;
      const hidden =
        node.slice(labelIndex + 1).includes("hide") ||
        effects.includes("hide") ||
        get(effects, "hide")[1] === "yes" ||
        get(node, "hide")[1] === "yes";
      const at = convert(point(get(node, "at")));
      const label = String(node[labelIndex] ?? "").slice(0, 256);
      if (hidden) return;
      if (label && at.every(Number.isFinite) && paths.length < 50_000) paths.push({ points: [at], layer, label });
    }
    if (kind === "circle" || kind === "via" || kind === "junction" || kind === "pad") {
      const center = point(get(node, kind === "circle" ? "center" : "at"));
      const radius =
        kind === "circle"
          ? Math.hypot(end[0] - center[0], end[1] - center[1]) || Number(get(node, "radius")[1])
          : Number(get(node, "size")[1] ?? 0.6) / 2;
      add(circle(center, radius).map(convert), layer, true);
    }
    if (kind === "pin") {
      const at = get(node, "at");
      const start = point(at);
      const length = Number(get(node, "length")[1]);
      const angle = (Number(at[3]) * Math.PI) / 180;
      const end: Point = [start[0] + length * Math.cos(angle), start[1] + length * Math.sin(angle)];
      add([start, end].map(convert), layer);
    }
  }

  for (const node of children(root)) {
    if (node[0] === "symbol") {
      const symbol = symbols.get(get(node, "lib_id")[1]);
      if (!symbol) continue;
      const at = get(node, "at");
      const origin = point(at);
      const rotate = transform([0, 0], Number(at[3] ?? 0), true);
      const mirror = get(node, "mirror")[1];
      const convert = (point: Point): Point => {
        const [x, y] = rotate(point);
        return [origin[0] + (mirror === "y" ? -x : x), origin[1] + (mirror === "x" ? -y : y)];
      };
      for (const label of children(node, "property")) geometry(label);
      const unit = Number(get(node, "unit")[1] ?? 1);
      for (const part of children(symbol, "symbol")) {
        const suffix = /_(\d+)_([01])$/.exec(String(part[1]));
        if (!suffix || Number(suffix[1]) === 0 || Number(suffix[1]) === unit) {
          for (const body of children(part)) geometry(body, convert);
        }
      }
    } else if (node[0] === "footprint" || node[0] === "module") {
      const at = get(node, "at");
      const convert = transform(point(at), Number(at[3] ?? 0));
      for (const shape of children(node)) geometry(shape, convert, String(get(node, "layer")[1] ?? "Footprints"));
    } else geometry(node);
  }
  const titleBlock = get(root, "title_block");
  return {
    format,
    paths,
    partial: true,
    metadata: embeddedMetadata({
      title: get(titleBlock, "title")[1],
      company: get(titleBlock, "company")[1],
      revision: get(titleBlock, "rev")[1],
      created: get(titleBlock, "date")[1],
    }),
  };
}

export function gerber(text: string): DecodedPreview {
  const paths: PreviewPath[] = [];
  const apertures = new Map<number, { type: string; w: number; h: number }>();
  let previous: Point = [0, 0];
  let tool = 0;
  let operation = 2;
  let interpolation = 1;
  let unit = 1;
  let scale = [1e4, 1e4];
  let partial = false;
  for (const raw of text.split("*")) {
    if (paths.length >= 50_000) return { format: "gerber", paths, partial: true };
    const command = raw.replace(/[\s%]/g, "");
    if (/^(?:G04|T[FAOD])/.test(command)) continue;
    const precision = /^FSLA?X\d(\d)Y\d(\d)/.exec(command);
    if (precision) scale = [10 ** Number(precision[1]), 10 ** Number(precision[2])];
    if (command === "MOIN") unit = 25.4;
    if (command === "MOMM") unit = 1;
    const aperture = /^ADD(\d+)([CRO]),([\d.]+)(?:X([\d.]+))?/.exec(command);
    if (aperture) {
      apertures.set(Number(aperture[1]), {
        type: aperture[2]!,
        w: Number(aperture[3]) * unit,
        h: Number(aperture[4] ?? aperture[3]) * unit,
      });
      continue;
    }
    if (/^(?:AM|LP[C]|SR|FS[T])/.test(command)) partial = true;
    const g = /G0?([123])(?=[A-Z]|$)/.exec(command);
    if (g) interpolation = Number(g[1]);
    const d = /D(\d+)$/.exec(command);
    if (d) {
      const code = Number(d[1]);
      if (code >= 10) tool = code;
      else operation = code;
    }
    const x = /X(-?\d+)/.exec(command);
    const y = /Y(-?\d+)/.exec(command);
    if (!x && !y) continue;
    const next: Point = [
      x ? (Number(x[1]) * unit) / scale[0]! : previous[0],
      y ? (Number(y[1]) * unit) / scale[1]! : previous[1],
    ];
    if (operation === 1) {
      const i = (Number(/I(-?\d+)/.exec(command)?.[1] ?? 0) * unit) / scale[0]!;
      const j = (Number(/J(-?\d+)/.exec(command)?.[1] ?? 0) * unit) / scale[1]!;
      const points =
        interpolation === 1
          ? [previous, next]
          : arc([previous[0] + i, previous[1] + j], previous, next, interpolation === 2);
      paths.push({ points });
    }
    if (operation === 3) {
      const shape = apertures.get(tool);
      if (!shape) partial = true;
      else {
        const [a, b] = next;
        const w = shape.w / 2,
          h = shape.h / 2;
        const points: Point[] =
          shape.type === "R"
            ? [
                [a - w, b - h],
                [a + w, b - h],
                [a + w, b + h],
                [a - w, b + h],
              ]
            : circle(next, w).map(([x, y]) => [x, b + ((y - b) * h) / w]);
        paths.push({ points, closed: true });
      }
    }
    previous = next;
  }
  return { format: "gerber", paths, partial };
}

export function excellon(text: string): DecodedPreview {
  const paths: PreviewPath[] = [];
  const tools = new Map<number, number>();
  let tool = 0;
  let unit = 1;
  let digits = 3;
  let integerDigits = 3;
  let explicitFormat = false;
  let trailingOmitted = false;
  let position: Point = [0, 0];
  let partial = false;
  for (const raw of text.split(/\r?\n/)) {
    if (paths.length >= 50_000) return { format: "drill", paths, partial: true };
    const line = raw.trim().toUpperCase();
    if (line.startsWith("INCH") || line === "M72") {
      unit = 25.4;
      if (!explicitFormat) {
        digits = 4;
        integerDigits = 2;
      }
    }
    if (line.startsWith("METRIC") || line === "M71") {
      unit = 1;
      if (!explicitFormat) {
        digits = 3;
        integerDigits = 3;
      }
    }
    if (/^(?:INCH|METRIC)(?:,|$)/.test(line)) {
      trailingOmitted = /,LZ(?:,|$)/.test(line);
      const format = /,(0+)\.(0+)$/.exec(line);
      if (format) {
        explicitFormat = true;
        integerDigits = format[1]!.length;
        digits = format[2]!.length;
      }
      continue;
    }
    const format = /^;\s*FILE_FORMAT=(\d+):(\d+)$/.exec(line);
    if (format) {
      explicitFormat = true;
      integerDigits = Number(format[1]);
      digits = Number(format[2]);
      continue;
    }
    if (line.startsWith(";")) continue;
    const change = /^T(\d+)(?:(?:[FS][\d.]+)*C([\d.]+))?/.exec(line);
    if (change) {
      tool = Number(change[1]);
      if (change[2]) tools.set(tool, (Number(change[2]) * unit) / 2);
      continue;
    }
    const x = /X(-?[\d.]+)/.exec(line)?.[1];
    const y = /Y(-?[\d.]+)/.exec(line)?.[1];
    if (x === undefined && y === undefined) continue;
    if (/G(?:00|01|85)|M1[56]/.test(line)) {
      partial = true;
      continue;
    }
    const coordinate = (value: string | undefined, old: number) => {
      if (value === undefined) return old;
      if (value.includes(".")) return Number(value) * unit;
      const significant = value.replace(/^-/, "").length;
      const exponent = trailingOmitted ? significant - integerDigits : digits;
      return (Number(value) * unit) / 10 ** exponent;
    };
    position = [coordinate(x, position[0]), coordinate(y, position[1])];
    paths.push({
      points: circle(position, tools.get(tool) ?? 0.25),
      layer: `T${tool}`,
      closed: true,
    });
  }
  return { format: "drill", paths, partial };
}

export function dxf(text: string): DecodedPreview {
  interface Entity {
    kind: string;
    layer: string;
    name?: string;
    values: Map<number, number[]>;
    bulges: number[];
  }
  const lines = text.split(/\r?\n/);
  const paths: PreviewPath[] = [];
  const model: Entity[] = [];
  const blocks = new Map<string, { origin: Point; entities: Entity[] }>();
  let section = "";
  let record: Entity | undefined;
  let block: { origin: Point; entities: Entity[] } | undefined;
  let partial = false;
  const valueAt = (entity: Entity, code: number, fallback = 0) => entity.values.get(code)?.[0] ?? fallback;
  const coordinate = (entity: Entity, code = 10): Point => [valueAt(entity, code), valueAt(entity, code + 10)];

  function collect() {
    if (!record) return;
    if (section === "ENTITIES") model.push(record);
    else if (section === "BLOCKS") {
      if (record.kind === "BLOCK" && record.name) {
        block = { origin: coordinate(record), entities: [] };
        blocks.set(record.name, block);
      } else if (record.kind === "ENDBLK") block = undefined;
      else block?.entities.push(record);
    }
    record = undefined;
  }

  let count = 0;
  for (let index = 0; index + 1 < lines.length; index += 2) {
    const code = Number(lines[index]?.trim());
    const value = lines[index + 1]?.trim() ?? "";
    if (code === 0) {
      collect();
      if (value === "SECTION") section = lines[index + 3]?.trim() ?? "";
      else if (value === "ENDSEC") section = "";
      else if (section === "ENTITIES" || section === "BLOCKS") {
        if (++count > 100_000) throw new Error("DXF entity limit exceeded");
        record = { kind: value, layer: "0", values: new Map(), bulges: [] };
      }
    } else if (record && code === 2) record.name = value;
    else if (record && code === 8) record.layer = value;
    else if (record && ((code >= 10 && code <= 79) || [210, 220, 230].includes(code))) {
      const list = record.values.get(code) ?? [];
      if (list.length >= 50_000) throw new Error("DXF entity limit exceeded");
      list.push(Number(value));
      if (record.kind === "LWPOLYLINE" && code === 42) {
        const vertex = (record.values.get(10)?.length ?? 0) - 1;
        if (vertex >= 0) record.bulges[vertex] = Number(value);
      }
      record.values.set(code, list);
    }
  }
  collect();

  let expanded = 0;
  function render(entities: Entity[], convert: (value: Point) => Point, parentLayer?: string, depth = 0) {
    if (depth > 24) throw new Error("DXF block nesting limit exceeded");
    for (let index = 0; index < entities.length; index++) {
      if (++expanded > 100_000 || paths.length >= 50_000) throw new Error("DXF geometry limit exceeded");
      const entity = entities[index]!;
      if (valueAt(entity, 210) !== 0 || valueAt(entity, 220) !== 0 || valueAt(entity, 230, 1) !== 1) partial = true;
      const a = coordinate(entity);
      const get = (code: number, fallback = 0) => valueAt(entity, code, fallback);
      const layer = entity.layer === "0" ? (parentLayer ?? entity.layer) : entity.layer;
      let points: Point[] = [];
      let closed = false;
      switch (entity.kind) {
        case "LINE":
          points = [a, coordinate(entity, 11)];
          break;
        case "CIRCLE":
          points = circle(a, get(40));
          closed = true;
          break;
        case "ARC": {
          const radius = get(40);
          const endpoint = (angle: number): Point => [
            a[0] + radius * Math.cos((angle * Math.PI) / 180),
            a[1] + radius * Math.sin((angle * Math.PI) / 180),
          ];
          points = arc(a, endpoint(get(50)), endpoint(get(51)), false);
          break;
        }
        case "ELLIPSE": {
          const [x, y] = coordinate(entity, 11);
          const ratio = get(40);
          const from = get(41),
            to = get(42, 2 * Math.PI);
          closed = Math.abs(to - from) >= 2 * Math.PI - 0.0001;
          points = Array.from({ length: 49 }, (_, i) => {
            const angle = from + ((to - from) * i) / 48;
            return [
              a[0] + x * Math.cos(angle) - y * ratio * Math.sin(angle),
              a[1] + y * Math.cos(angle) + x * ratio * Math.sin(angle),
            ];
          });
          break;
        }
        case "SPLINE": {
          const degree = get(71);
          const xs = entity.values.get(10) ?? [];
          const knots = entity.values.get(40) ?? [];
          if (
            !Number.isInteger(degree) ||
            degree < 1 ||
            degree > 8 ||
            xs.length <= degree ||
            knots.length !== xs.length + degree + 1 ||
            knots.some((knot, i) => !Number.isFinite(knot) || (i > 0 && knot < knots[i - 1]!))
          ) {
            partial = true;
            points = (entity.values.get(11) ?? []).map((x, i) => [x, entity.values.get(21)?.[i] ?? 0]);
            break;
          }
          const controls = xs.map(
            (x, i) => new Vector4(x, entity.values.get(20)?.[i] ?? 0, 0, entity.values.get(41)?.[i] ?? 1)
          );
          const curve = new NURBSCurve(degree, knots, controls, degree, xs.length);
          points = curve.getPoints(Math.min(512, Math.max(32, xs.length * 4))).map(({ x, y }) => [x, y]);
          closed = Boolean(get(70) & 1);
          break;
        }
        case "LWPOLYLINE":
          points = (entity.values.get(10) ?? []).map((x, i) => [x, entity.values.get(20)?.[i] ?? 0]);
          closed = Boolean(get(70) & 1);
          points = polylineBulges(points, entity.bulges, closed);
          break;
        case "POLYLINE": {
          const bulges = [];
          while (entities[index + 1]?.kind === "VERTEX") {
            const vertex = entities[++index]!;
            points.push(coordinate(vertex));
            bulges.push(valueAt(vertex, 42));
          }
          if (entities[index + 1]?.kind === "SEQEND") index++;
          closed = Boolean(get(70) & 1);
          points = polylineBulges(points, bulges, closed);
          break;
        }
        case "SOLID":
          points = [a, coordinate(entity, 11), coordinate(entity, 13), coordinate(entity, 12)];
          closed = true;
          break;
        case "3DFACE":
          points = [a, coordinate(entity, 11), coordinate(entity, 12), coordinate(entity, 13)];
          closed = true;
          break;
        case "INSERT": {
          const shape = entity.name ? blocks.get(entity.name) : undefined;
          if (!shape) {
            partial = true;
            break;
          }
          const sx = get(41, 1),
            sy = get(42, 1);
          const theta = (get(50) * Math.PI) / 180;
          const cos = Math.cos(theta),
            sin = Math.sin(theta);
          if (get(70, 1) > 1 || get(71, 1) > 1) partial = true;
          render(
            shape.entities,
            ([x, y]) => {
              const px = (x - shape.origin[0]) * sx,
                py = (y - shape.origin[1]) * sy;
              return convert([a[0] + px * cos - py * sin, a[1] + px * sin + py * cos]);
            },
            layer,
            depth + 1
          );
          break;
        }
        default:
          partial = true;
      }
      if (points.length >= 2) {
        points = points.map(convert);
        if (points.every(pair => pair.every(Number.isFinite))) paths.push({ points, layer, closed });
      }
    }
  }
  render(model, value => value);
  if (!paths.length) throw new Error("No supported CAD geometry was found");
  return { format: "dxf", paths, partial };
}

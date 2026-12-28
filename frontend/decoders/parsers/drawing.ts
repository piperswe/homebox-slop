import type { DecodedPreview, PreviewPath } from "./types";

type Point = [number, number];
type SExpr = string | SExpr[];

function sExpression(text: string): SExpr[] {
  const root: SExpr[] = [];
  const stack = [root];
  let count = 0;
  for (const match of text.matchAll(/\(|\)|"(?:\\.|[^"\\])*"|[^\s()"]+/g)) {
    if (++count > 500_000) throw new Error("KiCad token limit exceeded");
    const token = match[0];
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
  if (stack.length !== 1 || !Array.isArray(root[0])) throw new Error("Invalid KiCad document");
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
    if (kind === "arc") add(threePointArc(start, point(get(node, "mid")), end).map(convert), layer);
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
      const convert = transform(point(at), Number(at[3] ?? 0), true);
      const unit = Number(get(node, "unit")[1] ?? 1);
      for (const part of children(symbol, "symbol")) {
        const suffix = /_(\d+)_([01])$/.exec(String(part[1]));
        if (!suffix || Number(suffix[1]) === 0 || Number(suffix[1]) === unit) {
          for (const body of children(part)) geometry(body, convert);
        }
      }
    } else if (node[0] === "footprint") {
      const at = get(node, "at");
      const convert = transform(point(at), Number(at[3] ?? 0));
      for (const shape of children(node)) geometry(shape, convert, String(get(node, "layer")[1] ?? "Footprints"));
    } else geometry(node);
  }
  return { format, paths, partial: true };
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
    if (command.startsWith("G04")) continue;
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
  let position: Point = [0, 0];
  let partial = false;
  for (const raw of text.split(/\r?\n/)) {
    if (paths.length >= 50_000) return { format: "drill", paths, partial: true };
    const line = raw.trim().toUpperCase();
    if (line.startsWith("INCH") || line === "M72") {
      unit = 25.4;
      digits = 4;
    }
    if (line.startsWith("METRIC") || line === "M71") {
      unit = 1;
      digits = 3;
    }
    const format = /0+\.(0+)/.exec(line);
    if (format) digits = format[1]!.length;
    const change = /^T(\d+)(?:C([\d.]+))?/.exec(line);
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
    const coordinate = (value: string | undefined, old: number) =>
      value === undefined ? old : (Number(value) * unit) / (value.includes(".") ? 1 : 10 ** digits);
    position = [coordinate(x, position[0]), coordinate(y, position[1])];
    paths.push({ points: circle(position, tools.get(tool) ?? 0.25), layer: `T${tool}`, closed: true });
  }
  return { format: "drill", paths, partial };
}

export function dxf(text: string): DecodedPreview {
  const source = text.split(/\r?\n/);
  const paths: PreviewPath[] = [];
  let entity = "";
  let layer = "0";
  let values = new Map<number, number[]>();
  let partial = false;
  const emit = () => {
    const get = (code: number, index = 0) => values.get(code)?.[index] ?? 0;
    const a: Point = [get(10), get(20)];
    let points: Point[] = [];
    let closed = false;
    if (entity === "LINE") points = [a, [get(11), get(21)]];
    if (entity === "CIRCLE") {
      points = circle(a, get(40));
      closed = true;
    }
    if (entity === "ARC") {
      const endpoint = (angle: number): Point => [
        a[0] + get(40) * Math.cos((angle * Math.PI) / 180),
        a[1] + get(40) * Math.sin((angle * Math.PI) / 180),
      ];
      points = arc(a, endpoint(get(50)), endpoint(get(51)), false);
    }
    if (entity === "LWPOLYLINE") {
      points = (values.get(10) ?? []).map((x, index) => [x, get(20, index)]);
      closed = Boolean(get(70) & 1);
      if (values.has(42)) partial = true;
    }
    if (entity === "SOLID" || entity === "3DFACE") {
      points = [a, [get(11), get(21)], [get(13), get(23)], [get(12), get(22)]];
      closed = true;
    }
    if (!points.length && entity) partial = true;
    if (points.length >= 2 && points.every(pair => pair.every(Number.isFinite))) paths.push({ points, layer, closed });
  };
  let active = false;
  for (let index = 0; index + 1 < source.length; index += 2) {
    const code = Number(source[index]?.trim());
    const value = source[index + 1]?.trim() ?? "";
    if (code === 0 && value === "SECTION" && source[index + 3]?.trim() === "ENTITIES") {
      active = true;
      continue;
    }
    if (!active) continue;
    if (code === 0) {
      emit();
      if (value === "ENDSEC") break;
      if (paths.length >= 50_000) {
        partial = true;
        break;
      }
      entity = value;
      layer = "0";
      values = new Map();
    } else if (code === 8) layer = value;
    else if (code >= 10 && code <= 79 && values.size < 70) {
      const list = values.get(code) ?? [];
      if (list.length >= 50_000) throw new Error("DXF entity limit exceeded");
      list.push(Number(value));
      values.set(code, list);
    }
  }
  return { format: "dxf", paths, partial };
}

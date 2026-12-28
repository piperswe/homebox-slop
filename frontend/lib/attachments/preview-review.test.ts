import { describe, expect, it } from "vitest";
import { CFB, utils, write } from "xlsx";
import { dxf, excellon, gerber, kicad } from "../../decoders/parsers/drawing";
import { compoundFile, sheets } from "../../decoders/parsers/office";
import { initialAttachmentFormat, isRaspberryPiRawJpeg } from "./preview-formats";

describe("attachment preview regressions", () => {
  it("identifies the image/jpg alias without a filename extension", () => {
    expect(initialAttachmentFormat({ title: "Scan", mimeType: "image/jpg" })).toBe("image");
  });

  it("distinguishes a Broadcom trailer at a known offset from ordinary JPEG contents", () => {
    const jpeg = new Uint8Array(445_450);
    jpeg.set([0xff, 0xd8]);
    jpeg.set(new TextEncoder().encode("BRCM"), 12);
    expect(isRaspberryPiRawJpeg(jpeg)).toBe(false);
    jpeg.copyWithin(10, 12, 16);
    expect(isRaspberryPiRawJpeg(jpeg)).toBe(true);
  });

  it("ignores Gerber attribute values that resemble coordinates or aperture changes", () => {
    const source = [
      "%FSLAX24Y24*%",
      "%MOMM*%",
      "%ADD10C,0.4*%",
      "%ADD11C,0.8*%",
      "D11*",
      "%TO.P,Y1,2*%",
      "%TO.N,NetD10*%",
      "X010000Y020000D03*",
      "M02*",
    ].join("\n");
    const result = gerber(source);
    expect(result.paths).toHaveLength(1);
    expect(result.paths?.[0]?.points[0]).toEqual([1.4, 2]);
  });

  it("keeps Excellon drill diameters separate from the LZ coordinate format", () => {
    const result = excellon("M48\nINCH,LZ,00.0000\nT1C0.0320\n%\nT1\nX01Y02\nM30");
    const first = result.paths?.[0]?.points[0];
    expect(first?.[0]).toBeCloseTo(25.4 + (0.032 * 25.4) / 2);
    expect(first?.[1]).toBeCloseTo(50.8);
  });

  it.each([
    [";FILE_FORMAT=2:5", "INCH,TZ", "X0100000Y0200000", 25.4, 50.8, (0.032 * 25.4) / 2],
    [";FILE_FORMAT=4:4", "METRIC,LZ", "X001Y002", 10, 20, 0.032 / 2],
  ])(
    "preserves declared drill precision %s and accepts tool feeds and speeds",
    (format, units, coordinates, x, y, radius) => {
      const result = excellon(`M48\n${format}\n${units}\nT1F00S00C0.03200\n%\nT1\n${coordinates}\nM30`);
      const first = result.paths?.[0]?.points[0];
      expect(first?.[0]).toBeCloseTo(Number(x) + Number(radius));
      expect(first?.[1]).toBeCloseTo(Number(y));
    }
  );

  it("rotates KiCad symbols before applying mirror and omits hidden labels", () => {
    const result = kicad(
      `(kicad_sch
      (lib_symbols (symbol "Fixture" (symbol "Fixture_0_1" (polyline (pts (xy 0 0) (xy 1 2))))))
      (symbol (lib_id "Fixture") (at 0 0 90) (mirror x)
        (property "Footprint" "Hidden" (at 4 4 0) (effects (hide yes)))))`,
      "schematic"
    );
    expect(result.paths?.some(path => path.label === "Hidden")).toBe(false);
    const end = result.paths?.[0]?.points.at(-1);
    expect(end?.[0]).toBeCloseTo(-2);
    expect(end?.[1]).toBeCloseTo(1);
    const board = kicad('(kicad_pcb (module Resistor (at 4 5) (fp_text reference "R1" (at 1 1))))', "pcb");
    expect(board.paths?.[0]?.label).toBe("R1");
  });

  it("renders R12 bulges and a quadratic spline in a DXF without a header", () => {
    const source = [
      "0",
      "SECTION",
      "2",
      "ENTITIES",
      "0",
      "POLYLINE",
      "8",
      "curve",
      "70",
      "0",
      "0",
      "VERTEX",
      "10",
      "0",
      "20",
      "0",
      "42",
      "1",
      "0",
      "VERTEX",
      "10",
      "2",
      "20",
      "0",
      "0",
      "SEQEND",
      "0",
      "SPLINE",
      "8",
      "spline",
      "71",
      "2",
      "40",
      "0",
      "40",
      "0",
      "40",
      "0",
      "40",
      "1",
      "40",
      "1",
      "40",
      "1",
      "10",
      "0",
      "20",
      "0",
      "10",
      "1",
      "20",
      "2",
      "10",
      "2",
      "20",
      "0",
      "0",
      "ENDSEC",
      "0",
      "EOF",
    ].join("\n");
    const paths = dxf(source).paths!;
    expect(paths[0]?.points.some(([, y]) => Math.abs(y) > 0.99)).toBe(true);
    expect(paths[1]?.points.some(([, y]) => y > 0.99)).toBe(true);
  });

  it.each([
    { name: "rectangular 3DFACE", kind: "3DFACE", fourth: [0, 1], order: [0, 1, 2, 3] },
    { name: "triangular 3DFACE", kind: "3DFACE", fourth: [2, 1], order: [0, 1, 2, 3] },
    { name: "SOLID", kind: "SOLID", fourth: [0, 1], order: [0, 1, 3, 2] },
  ])("preserves the perimeter order of a $name", ({ kind, fourth, order }) => {
    const corners = [[0, 0], [2, 0], [2, 1], fourth];
    const coordinates = corners.flatMap(([x, y], index) => [10 + index, x, 20 + index, y, 30 + index, 0]);
    const result = dxf([0, "SECTION", 2, "ENTITIES", 0, kind, ...coordinates, 0, "ENDSEC", 0, "EOF"].join("\n"));
    expect(result.partial).toBe(false);
    expect(result.paths).toMatchObject([{ closed: true, points: order.map(index => corners[index]) }]);
  });

  it("renders legacy KiCad footprints and arcs after a large fill cache", () => {
    const zone = "(zone (filled_polygon (pts " + "(xy 1 2) ".repeat(120_000) + ")))";
    const result = kicad(
      `(kicad_pcb (version 20171130) ${zone}
        (module Connector (layer F.Cu) (at 3 4) (fp_arc (start 0 0) (end 1 0) (angle 90) (layer F.SilkS))))`,
      "pcb"
    );
    expect(result.paths?.[0]?.points.at(-1)?.[0]).toBeCloseTo(3);
    expect(result.paths?.[0]?.points.at(-1)?.[1]).toBeCloseTo(5);
  });

  it("retains schematic labels and mirrors symbol geometry", () => {
    const result = kicad(
      `(kicad_sch (lib_symbols (symbol "Fixture" (symbol "Fixture_0_1" (polyline (pts (xy 0 0) (xy 1 2))))))
        (symbol (lib_id "Fixture") (at 5 5 0) (mirror x) (property "Reference" "U1" (at 4 4 0)))
        (label "DATA" (at 5 1 0)))`,
      "schematic"
    );
    expect(result.paths?.some(path => path.label === "DATA")).toBe(true);
    expect(result.paths?.some(path => path.points.at(-1)?.[1] === 7)).toBe(true);
  });

  it("keeps a visible KiCad label literally named hide", () => {
    const result = kicad('(kicad_sch (label "hide" (at 4 5 0)))', "schematic");
    expect(result.paths?.[0]?.label).toBe("hide");
  });

  it("retains later sheets after a saturated first sheet and ignores embedded Word streams", () => {
    const book = utils.book_new();
    utils.book_append_sheet(book, utils.aoa_to_sheet(Array.from({ length: 2500 }, (_, i) => [i])), "Full");
    utils.book_append_sheet(book, utils.aoa_to_sheet([["still visible"]]), "Next");
    const xls = new Uint8Array(write(book, { bookType: "xls", type: "array" }));
    expect(sheets(xls).sections?.[1]?.rows?.[0]).toEqual(["still visible"]);
    const compound = CFB.read(xls, { type: "array" });
    CFB.utils.cfb_add(compound, "ObjectPool/Embedded/WordDocument", new Uint8Array(12));
    expect(compoundFile(new Uint8Array(CFB.write(compound, { type: "array" }))).format).toBe("sheet");
  });
});

import type { LabelmakerLabelPreset, LabelmakerSheetLayout } from "./api/types/data-contracts";

const between = (value: number, min: number, max: number) => Number.isFinite(value) && value >= min && value <= max;
const dimension = (value: number) => value > 0 && value <= 1000;

export const sheetCountLimits = { columns: 50, rows: 100 } as const;

export function validSheetGeometry(layout: LabelmakerSheetLayout | null, offsetX: number, offsetY: number): boolean {
  return (
    between(offsetX, -50, 50) &&
    between(offsetY, -50, 50) &&
    (!layout ||
      (dimension(layout.pageWidth) &&
        dimension(layout.pageHeight) &&
        Number.isInteger(layout.columns) &&
        between(layout.columns, 1, sheetCountLimits.columns) &&
        Number.isInteger(layout.rows) &&
        between(layout.rows, 1, sheetCountLimits.rows) &&
        [layout.marginLeft, layout.marginTop, layout.gutterH, layout.gutterV].every(value => between(value, 0, 500))))
  );
}

export function sheetArtworkOverflows(
  layout: LabelmakerSheetLayout,
  width: number,
  height: number,
  offsetX: number,
  offsetY: number,
  stock: LabelmakerLabelPreset | null
): boolean {
  const cellWidth = stock?.width ?? width;
  const cellHeight = stock?.height ?? height;
  const rotated = stock && width === stock.height && height === stock.width;
  const artworkWidth = rotated ? height : width;
  const artworkHeight = rotated ? width : height;
  if (artworkWidth > cellWidth || artworkHeight > cellHeight) return true;
  const left = layout.marginLeft + offsetX + (cellWidth - artworkWidth) / 2;
  const top = layout.marginTop + offsetY + (cellHeight - artworkHeight) / 2;
  const right = left + (layout.columns - 1) * (cellWidth + layout.gutterH) + artworkWidth;
  const bottom = top + (layout.rows - 1) * (cellHeight + layout.gutterV) + artworkHeight;
  return left < -0.01 || top < -0.01 || right > layout.pageWidth + 0.01 || bottom > layout.pageHeight + 0.01;
}

export function validLabelTemplate(input: {
  name: string;
  description: string;
  width: number;
  height: number;
  dpi: number;
  outputFormat: string;
}): boolean {
  return (
    between([...input.name.trim()].length, 1, 255) &&
    [...input.description].length <= 1000 &&
    dimension(input.width) &&
    dimension(input.height) &&
    Number.isInteger(input.dpi) &&
    between(input.dpi, 72, 1200) &&
    (input.outputFormat === "png" || input.outputFormat === "pdf")
  );
}

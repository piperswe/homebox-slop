import type { EmbeddedMetadata } from "./metadata";

export interface PreviewSection {
  title: string;
  text?: string;
  html?: string;
  columns?: string[];
  rows?: string[][];
}

export interface PreviewPath {
  points: [number, number][];
  layer?: string;
  closed?: boolean;
  label?: string;
}

export interface DecodedPreview {
  format: string;
  metadata?: EmbeddedMetadata;
  sections?: PreviewSection[];
  paths?: PreviewPath[];
  image?: { width: number; height: number; rgba: Uint8ClampedArray };
  mesh?: { positions: Float32Array; indices?: Uint32Array };
  partial?: boolean;
}

export interface PreviewLimits {
  expansion: number;
  pixels: number;
  triangles: number;
}

export const MAX_TEXT = 512 * 1024;
export const MAX_ROWS = 2000;
export const MAX_PAGES = 100;

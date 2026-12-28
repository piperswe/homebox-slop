import { Textbox } from "fabric";

/** Custom data carried by a text element; the server renderer reads the same keys. */
export interface TextBoxData {
  autofit?: boolean;
  /**
   * true: wrap at the frame width; false: keep one line. Undefined marks a box
   * from before frames existed, which grows with its text and never clips.
   */
  wrap?: boolean;
  maxFontSize?: number;
  fixedWidth?: number | null;
  fixedHeight?: number | null;
}

export type FrameTextbox = Textbox & { data?: TextBoxData };

/**
 * A text frame keeps the size the user gave it: text wraps (or not) inside it
 * and anything past its edges is cut off, in the editor and in print.
 */
export function isTextFrame(obj: { data?: TextBoxData } | null | undefined): boolean {
  return typeof obj?.data?.wrap === "boolean" || obj?.data?.autofit === true;
}

interface TextboxInternals {
  _wrapText(lines: string[], desiredWidth: number): string[][];
  calcTextHeight(): number;
  initDimensions(): void;
  _render(ctx: CanvasRenderingContext2D): void;
  graphemeSplit(text: string): string[];
}

const frameWidthControls = new WeakSet<Textbox>();

const originalTextHeight = Symbol.for("homebox.fabric.originalTextHeight");
type FrameSupportPrototype = TextboxInternals & { [originalTextHeight]?: TextboxInternals["calcTextHeight"] };

/**
 * Fabric's Textbox always wraps and always grows to fit its text. Three small
 * hooks make a frame behave like the renderer: no wrapping when wrap is off,
 * the frame height instead of the text height, and a clip at the frame edges.
 * Boxes without frame data keep Fabric's behaviour.
 */
export function installTextFrameSupport() {
  const proto = Textbox.prototype as unknown as FrameSupportPrototype;
  if (proto[originalTextHeight]) return;

  const baseWrapText = proto._wrapText;
  const baseCalcTextHeight = proto.calcTextHeight;
  const baseRender = proto._render;
  const baseInitDimensions = proto.initDimensions;
  proto[originalTextHeight] = baseCalcTextHeight;

  proto.initDimensions = function (this: FrameTextbox & TextboxInternals) {
    const width = this.data?.fixedWidth;
    if (isTextFrame(this) && typeof width === "number" && width > 0) this.width = width;
    baseInitDimensions.call(this);
    if (isTextFrame(this) && typeof width === "number" && width > 0) this.width = width;
  };

  proto._wrapText = function (this: FrameTextbox & TextboxInternals, lines: string[], desiredWidth: number) {
    if (this.data?.wrap === false) return lines.map(line => this.graphemeSplit(line));
    return baseWrapText.call(this, lines, desiredWidth);
  };

  proto.calcTextHeight = function (this: FrameTextbox & TextboxInternals) {
    const textHeight = baseCalcTextHeight.call(this);
    const frameHeight = this.data?.fixedHeight;
    return isTextFrame(this) && frameHeight && frameHeight > 0 ? frameHeight : textHeight;
  };

  proto._render = function (this: FrameTextbox & TextboxInternals, ctx: CanvasRenderingContext2D) {
    if (!isTextFrame(this)) {
      baseRender.call(this, ctx);
      return;
    }
    ctx.save();
    ctx.beginPath();
    ctx.rect(-this.width / 2, -this.height / 2, this.width, this.height);
    ctx.clip();
    baseRender.call(this, ctx);
    ctx.restore();
  };
}

/**
 * Re-measure a text box after its data changed. Frames show the top and bottom
 * handles so their height can be dragged; a legacy box grows with its text, so
 * those handles would do nothing there.
 */
export function applyTextFrame(obj: FrameTextbox) {
  if (!frameWidthControls.has(obj)) {
    frameWidthControls.add(obj);
    for (const handle of [obj.controls.ml, obj.controls.mr]) {
      if (!handle) continue;
      const resize = handle.actionHandler;
      if (!resize) continue;
      handle.actionHandler = (event, transform, x, y) => {
        if (!isTextFrame(obj)) return resize(event, transform, x, y);
        const data = obj.data;
        obj.data = { ...data, fixedWidth: null };
        try {
          const changed = resize(event, transform, x, y);
          obj.data.fixedWidth = changed ? obj.width : data?.fixedWidth;
          return changed;
        } catch (error) {
          obj.data = data;
          throw error;
        }
      };
    }
  }
  const frame = isTextFrame(obj);
  obj.setControlsVisibility({ mt: frame, mb: frame });
  obj.initDimensions();
  obj.setCoords();
  // Only data changed, which Fabric does not watch: drop the cached drawing.
  obj.dirty = true;
}

/**
 * Height of the wrapped text itself, ignoring the frame height. A frame
 * reports its own height to Fabric, so autofit measures overflow with this.
 */
export function naturalTextHeight(obj: FrameTextbox): number {
  const internals = obj as unknown as TextboxInternals;
  const original = (Textbox.prototype as unknown as FrameSupportPrototype)[originalTextHeight];
  return original ? original.call(internals) : internals.calcTextHeight();
}

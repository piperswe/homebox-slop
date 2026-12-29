/** What the editor changes when a different label preset is picked. */

interface Preset {
  key: string;
  height: number;
  tapeMm?: number;
}

interface Saved {
  preset: string;
  width: number;
  height: number;
  dpi: number;
  autoLength: boolean;
}

export function changePreset(key: string, saved: Saved, presets: Preset[]) {
  const preset = presets.find(p => p.key === key);
  // Tape has one printable height and resolution, and its length follows the content.
  const tape = preset?.tapeMm ? { height: preset.height, dpi: 180 } : undefined;

  if (key === saved.preset) {
    // Picking another preset may have changed these; put the saved ones back.
    const restored = { height: saved.height, dpi: saved.dpi, ...tape };
    return {
      settings: { width: saved.width, ...restored },
      autoLength: saved.autoLength,
      dropSheetLayout: false,
    };
  }
  const savedIsTape = presets.some(p => p.key === saved.preset && p.tapeMm);
  return { settings: tape ?? { dpi: savedIsTape ? 300 : saved.dpi }, autoLength: !!tape, dropSheetLayout: true };
}

// A newly picked preset starts at its own default size. Continuous paper
// tape may be resized afterwards; P-touch tape has a fixed printable height
// and printer resolution.
export function labelPresetDimensions(preset: { width: number; height: number; tapeMm?: number }) {
  return {
    width: preset.width,
    height: preset.height,
    ...(preset.tapeMm ? { dpi: 180 } : {}),
  };
}

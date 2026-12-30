import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { themes } from "./data/themes";
import { hslTripletToHex } from "./theme";

const css = readFileSync(new URL("../assets/css/main.css", import.meta.url), "utf8");

type Color = [number, number, number];

function tokens(theme: string) {
  const selector = theme === "homebox" ? ":root,.homebox" : `.theme-${theme}`;
  const start = css.indexOf(`  ${selector} {`);
  if (start < 0) throw new Error(`main.css has no block for ${theme}`);
  const block = css.slice(start, css.indexOf("}", start));
  return (name: string): Color => {
    const hex = hslTripletToHex(block.match(new RegExp(`--${name}: ([^;]+);`))?.[1] ?? "");
    if (!hex) throw new Error(`${theme} has no usable --${name}`);
    return [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16)) as Color;
  };
}

/** `color` at `alpha` painted over `base`. */
const over = (color: Color, alpha: number, base: Color) =>
  color.map((channel, i) => channel * alpha + base[i]! * (1 - alpha)) as Color;

function luminance(color: Color) {
  const [r, g, b] = color.map(channel => {
    const value = channel / 255;
    return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
  }) as Color;
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a: Color, b: Color) {
  const [light, dark] = [luminance(a), luminance(b)].sort((x, y) => y - x) as [number, number];
  return (light + 0.05) / (dark + 0.05);
}

describe.each(themes.map(theme => theme.value))("%s theme", theme => {
  const token = tokens(theme);
  const background = token("background");
  const foreground = token("foreground");
  const fields = { background, popover: token("popover") };
  // Everything that body and helper text sit on. The page area is background-accent.
  const surfaces = {
    ...fields,
    card: token("card"),
    muted: token("muted"),
    "sidebar-background": token("sidebar-background"),
    "background-accent": token("background-accent"),
    "primary/5": over(token("primary"), 0.05, background),
  };

  it.each(Object.entries(surfaces))("keeps body and helper text readable on %s", (_name, surface) => {
    expect(contrast(foreground, surface)).toBeGreaterThanOrEqual(4.5);
    expect(contrast(token("muted-foreground"), surface)).toBeGreaterThanOrEqual(4.5);
  });

  it.each(Object.entries(fields))("keeps placeholders readable on %s", (_name, surface) => {
    expect(contrast(token("placeholder"), surface)).toBeGreaterThanOrEqual(4.5);
  });

  it.each(["muted-foreground", "placeholder"])("ranks %s visibly below body text", name => {
    expect(contrast(foreground, token(name))).toBeGreaterThanOrEqual(1.3);
    expect(contrast(token(name), background)).toBeLessThan(contrast(foreground, background));
  });

  it("keeps text on highlighted rows readable", () => {
    expect(contrast(token("accent-foreground"), token("accent"))).toBeGreaterThanOrEqual(4.5);
  });

  it("keeps the label of a destructive button readable", () => {
    const destructive = token("destructive");
    expect(contrast(token("destructive-foreground"), destructive)).toBeGreaterThanOrEqual(4.5);
    // bg-destructive/90 on hover. Mid-tone reds cannot reach 4.5 on both fills.
    expect(contrast(token("destructive-foreground"), over(destructive, 0.9, background))).toBeGreaterThanOrEqual(4.1);
  });

  it("keeps error and delete text readable", () => {
    const text = token("destructive-text");
    const tinted = {
      "destructive/10 on card": over(token("destructive"), 0.1, surfaces.card),
      "destructive/10 on the page": over(token("destructive"), 0.1, surfaces["background-accent"]),
    };
    for (const [name, surface] of Object.entries({ ...surfaces, ...tinted })) {
      expect(contrast(text, surface), name).toBeGreaterThanOrEqual(4.5);
    }
  });

  it("keeps the label of a primary button and of a badge readable", () => {
    expect(contrast(token("primary-foreground"), token("primary"))).toBeGreaterThanOrEqual(4.5);
    // Badges, such as the location on a card.
    expect(contrast(token("secondary-foreground"), token("secondary"))).toBeGreaterThanOrEqual(4.5);
  });

  it("shows a switch and its thumb in both states", () => {
    const outlineOff = token("muted-foreground");
    const outlineOn = over(foreground, 0.6, token("primary"));
    for (const surface of Object.values(surfaces)) {
      expect(contrast(outlineOff, surface)).toBeGreaterThanOrEqual(3);
      expect(contrast(outlineOn, surface)).toBeGreaterThanOrEqual(3);
    }
    expect(contrast(token("muted-foreground"), token("muted"))).toBeGreaterThanOrEqual(3);
    expect(contrast(token("primary-foreground"), token("primary"))).toBeGreaterThanOrEqual(3);
  });
});

// Measures what is on screen now. Results are leads to look at, not findings.
// Not detected: controls cut off by a box inside the page, text on pictures or
// see-through layers, and text that is too small. Text on a drawn shape (SVG) is
// compared with the colour behind the shape.

const controls = new Set(
  "button link textbox searchbox combobox listbox checkbox radio switch slider spinbutton tab menuitem".split(" "),
);

/** Controls for which the browser has no name to give to a screen reader. */
async function unnamedControls(page, within) {
  const client = await page.context().newCDPSession(page);
  try {
    const expression = `document.querySelector(${JSON.stringify(within)})`;
    const { result } = await client.send("Runtime.evaluate", { expression });
    const { nodes } = await client.send("Accessibility.queryAXTree", { objectId: result.objectId });
    const found = nodes.filter(
      node => !node.ignored && controls.has(node.role?.value) && !node.name?.value?.trim() && node.backendDOMNodeId,
    );
    const html = await Promise.all(
      found.map(node => client.send("DOM.getOuterHTML", { backendNodeId: node.backendDOMNodeId })),
    );
    return [...new Set(html.map(({ outerHTML }) => outerHTML.slice(0, 160)))];
  } finally {
    await client.detach();
  }
}

/** Chromium only. `within` limits it to one part, such as "[role=dialog]". */
export async function measure(page, within = "body") {
  return { ...(await page.evaluate(measureInPage, within)), unnamed: await unnamedControls(page, within) };
}

/** Runs in the page. */
function measureInPage(within) {
  const root = document.querySelector(within);
  const box = element => element.getBoundingClientRect();
  const visible = element => {
    const { width, height } = box(element);
    const style = getComputedStyle(element);
    return width > 1 && height > 1 && style.visibility !== "hidden" && Number(style.opacity) > 0;
  };
  const name = element =>
    (
      element.getAttribute("aria-label") ||
      element.textContent ||
      element.getAttribute("placeholder") ||
      element.tagName
    )
      .trim()
      .replace(/\s+/g, " ")
      .slice(0, 50);
  const unique = list => [...new Set(list)];
  const scroller = element => {
    for (let parent = element.parentElement; parent; parent = parent.parentElement) {
      if (/auto|scroll/.test(getComputedStyle(parent).overflowX) && parent.scrollWidth > parent.clientWidth + 2)
        return parent;
    }
  };

  const cut = [];
  const scrolls = [];
  for (const element of root.querySelectorAll("button,a,input,select,textarea,[role=combobox],h1,h2,h3,td")) {
    if (!visible(element) || (box(element).right <= innerWidth + 4 && box(element).left >= -4)) continue;
    if (element.closest("[data-sidebar],.sr-only")) continue;
    (scroller(element) ? scrolls : cut).push(name(element));
  }

  const small = [];
  for (const element of root.querySelectorAll("button,input:not([type=hidden]),select,[role=combobox],a:not(p a)")) {
    if (!visible(element) || element.closest("[aria-hidden=true]")) continue;
    // Clicking a label around a control also works.
    const { width, height } = box(element.closest("label") ?? element);
    // A link in words is as tall as its text; the sidebar's edge is also a button.
    const exempt = (element.tagName === "A" && element.textContent.trim()) || element.dataset.sidebar === "rail";
    if (!exempt && (width < 24 || height < 24)) {
      const checkbox = element.type === "checkbox" || element.getAttribute("role") === "checkbox";
      small.push(`${checkbox ? "checkbox" : name(element)} ${Math.round(width)}x${Math.round(height)}`);
    }
  }

  // Colours go through a canvas, so that any CSS colour syntax works.
  const context = Object.assign(document.createElement("canvas"), {
    width: 1,
    height: 1,
  }).getContext("2d", {
    willReadFrequently: true,
  });
  const rgba = color => {
    context.clearRect(0, 0, 1, 1);
    context.fillStyle = color;
    context.fillRect(0, 0, 1, 1);
    const [r, g, b, a] = context.getImageData(0, 0, 1, 1).data;
    return [r, g, b, a / 255];
  };
  const luminance = rgb => {
    const [r, g, b] = rgb.map(v => (v / 255 <= 0.03928 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4));
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  /** undefined where the text is on a picture or a see-through layer: look at those. */
  const background = element => {
    for (let parent = element; parent; parent = parent.parentElement) {
      const style = getComputedStyle(parent);
      if (style.backgroundImage !== "none") return undefined;
      const color = rgba(style.backgroundColor);
      if (color[3] > 0.99) return color;
      if (color[3] > 0) return undefined;
    }
    return [255, 255, 255, 1];
  };
  const opacity = element => {
    let value = 1;
    for (let parent = element; parent; parent = parent.parentElement) value *= Number(getComputedStyle(parent).opacity);
    return value;
  };
  const lowContrast = {};
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  while (walker.nextNode()) {
    const text = walker.currentNode.textContent.trim();
    const element = walker.currentNode.parentElement;
    if (!text || !visible(element) || element.closest("[disabled],[aria-disabled=true],.sr-only")) continue;
    const back = background(element);
    if (!back) continue;
    const style = getComputedStyle(element);
    const front = rgba(style.color);
    front[3] *= opacity(element);
    const mixed = front.slice(0, 3).map((v, i) => v * front[3] + back[i] * (1 - front[3]));
    const [light, darker] = [luminance(mixed), luminance(back.slice(0, 3))].sort((a, b) => b - a);
    const ratio = (light + 0.05) / (darker + 0.05);
    const size = parseFloat(style.fontSize);
    const large = size >= 24 || (size >= 18.66 && Number(style.fontWeight) >= 700);
    const label = text.slice(0, 40);
    if (ratio < (large ? 3 : 4.5)) lowContrast[label] = Math.min(lowContrast[label] ?? 21, Number(ratio.toFixed(2)));
  }

  return {
    title: document.title,
    theme: document.documentElement.dataset.theme ?? "homebox",
    h1: [...root.querySelectorAll("h1")].filter(visible).map(name),
    pageScrollsSideways: document.documentElement.scrollWidth > innerWidth + 1,
    cut: unique(cut),
    insideSidewaysScroll: unique(scrolls).length,
    small: unique(small),
    lowContrast,
  };
}

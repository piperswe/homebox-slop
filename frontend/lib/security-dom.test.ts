// @vitest-environment jsdom
import { describe, expect, it } from "vitest";

describe("frontend DOM test runtime", () => {
  it("parses ordinary HTML with the updated parser", () => {
    const fragment = document.createElement("template");
    fragment.innerHTML = "<p>Hello <b>world</b> &amp; friends</p>";
    expect(fragment.content.querySelector("p")?.textContent).toBe("Hello world & friends");
  });
});

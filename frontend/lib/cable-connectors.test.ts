import { expect, it } from "vitest";
import { filterConnectors } from "./cable-connectors";

const connectors = [
  { key: "usb.c", label: "USB Type-C", aliases: ["USB-C", "Type C"] },
  { key: "modular.8p8c", label: "8P8C", aliases: ["RJ45"] },
  { key: "custom.dock", label: "Dock plug" },
];
const find = (search: string) => filterConnectors(connectors, search).map(c => c.key);

it("finds connectors by name, alias and key", () => {
  expect(find("")).toEqual(["usb.c", "modular.8p8c", "custom.dock"]);
  expect(find("usb c")).toEqual(["usb.c"]);
  expect(find("rj-45")).toEqual(["modular.8p8c"]);
  expect(find("DOCK")).toEqual(["custom.dock"]);
  expect(find("usb.c")).toEqual(["usb.c"]);
  expect(find("hdmi")).toEqual([]);
});

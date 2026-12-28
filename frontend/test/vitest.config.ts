export default async () => {
  const { defineConfig } = await import("vitest/config");
  const path = await import("path");

  const root = path.resolve(__dirname, "..");

  return defineConfig({
    root,
    test: {
      globalSetup: "./test/setup.ts",
      include: ["**/*.test.ts"],
    },
    resolve: {
      alias: {
        "@": root,
        "@@": root,
        "~": root,
        "~~": root,
      },
    },
  });
};

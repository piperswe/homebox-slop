// Nuxt replaces the initial URL with a query object during hydration. Vue
// Router also objectifies string replacements. Keep the literal query on
// detail routes when the parsed values are unchanged, including repeated QR
// parameters. Leave routing, base paths and history writes to the router.
export default defineNuxtPlugin(nuxtApp => {
  const router = nuxtApp.$router;
  const initial = router.options.history.location;
  let hydrating = true;
  nuxtApp.hook("app:mounted", () => {
    hydrating = false;
  });
  router.beforeResolve(to => {
    if (!/^\/(item|garage)\/[^/]+\/?$/.test(to.path)) return;
    const raw = hydrating ? initial : router.options.history.location;
    if (!raw.includes("?")) return;
    const source = router.resolve(raw);
    if (source.params.id !== to.params.id || !/^\/(item|garage)\//.test(source.path)) return;
    const literal = raw.split("#", 1)[0]!.split("?").slice(1).join("?");
    const navigation = new Set(["tab", "section", "visit", "appointment", "setup", "focus", "record", "edit"]);
    const rawParts = literal
      .split("&")
      .filter(part => !navigation.has(new URLSearchParams(part).keys().next().value ?? ""));
    if (!rawParts.length) return;
    const targetQuery = to.fullPath.split("#", 1)[0]!.split("?").slice(1).join("?");
    const selected = targetQuery
      .split("&")
      .filter(part => navigation.has(new URLSearchParams(part).keys().next().value ?? ""));
    const query = [...rawParts, ...selected].join("&");
    const hash = to.fullPath.includes("#") ? to.fullPath.slice(to.fullPath.indexOf("#")) : "";
    const candidate = to.path + "?" + query + hash;
    const parsed = router.resolve(candidate).query;
    const keys = Object.keys(to.query);
    if (
      keys.length === Object.keys(parsed).length &&
      keys.every(key => JSON.stringify(to.query[key]) === JSON.stringify(parsed[key]))
    ) {
      to.fullPath = candidate;
    }
  });
});

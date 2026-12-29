// Starts the app, and with it the stylesheets of the first page, once the browser
// is done with the document. WebKit remembers a stylesheet that is still loading at
// that point, and from then on scrolls back to the #section in the address whenever
// a style element is added, which every list does when it opens. Only scrolling by
// hand ends that, so the list of a field reached with the keyboard opened off screen.
export default defineNuxtPlugin({
  name: "homebox:document-parsed",
  // Before Nuxt's router, which loads the page.
  order: -50,
  async setup() {
    const [navigation] = performance.getEntriesByType("navigation") as PerformanceNavigationTiming[];
    if (document.readyState === "complete" || navigation?.domContentLoadedEventStart) return;
    // WebKit looks after the event, so wait for the next task.
    await new Promise(resolve =>
      document.addEventListener("DOMContentLoaded", () => setTimeout(resolve), { once: true })
    );
  },
});

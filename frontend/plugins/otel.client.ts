/**
 * Nuxt plugin to initialize OpenTelemetry on the client side.
 * This ensures tracing is set up early in the application lifecycle.
 *
 * The plugin automatically enables telemetry when the backend has it enabled,
 * by querying the /api/v1/status endpoint.
 */

import { initializeOTel } from "../lib/otel";
import { usePublicApi } from "../composables/use-api";

// Timeout for the status API call to prevent blocking the app
const STATUS_API_TIMEOUT_MS = 3000;

/**
 * Fetch backend status with a timeout to prevent blocking app startup.
 */
async function fetchBackendTelemetryStatus(debug: boolean): Promise<boolean> {
  if (!navigator.onLine) return false;

  const api = usePublicApi();
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), STATUS_API_TIMEOUT_MS);

  try {
    const { data, error, fromCache } = await api.status({ signal: controller.signal, cache: "no-store" });
    const enabled = !error && !fromCache && !controller.signal.aborted && data?.telemetry?.enabled === true;

    if (debug) {
      console.log("[OTel] Backend telemetry status:", enabled);
    }
    return enabled;
  } catch (error) {
    if (debug) {
      console.warn("[OTel] Failed to fetch backend status:", error);
    }
    return false;
  } finally {
    clearTimeout(timer);
  }
}

export default defineNuxtPlugin(async () => {
  const runtimeConfig = useRuntimeConfig();
  const otelDebug = String(runtimeConfig.public?.otelDebug || "false") === "true";

  // Check if backend has telemetry enabled via the status endpoint
  const backendTelemetryEnabled = await fetchBackendTelemetryStatus(otelDebug);

  // Only enable if backend telemetry is enabled
  if (!backendTelemetryEnabled) {
    if (otelDebug) {
      console.log("[OTel] Telemetry disabled (backend telemetry not enabled)");
    }
    return {
      provide: {
        otelEnabled: false,
      },
    };
  }

  const otelConfig = {
    enabled: true,
    serviceName: String(runtimeConfig.public?.otelServiceName || "homebox-frontend"),
    serviceVersion: String(runtimeConfig.public?.otelServiceVersion || "1.0.0"),
    useBackendProxy: true, // Always use backend proxy for security
    sampleRate: parseFloat(String(runtimeConfig.public?.otelSampleRate || "1.0")),
    debug: otelDebug,
  };

  // Initialize OpenTelemetry
  initializeOTel(otelConfig);

  return {
    provide: {
      otelEnabled: true,
    },
  };
});

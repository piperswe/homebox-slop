import { computed, ref, shallowRef, onBeforeUnmount, onMounted } from "vue";
import {
  App,
  applyDocumentTheme,
  applyHostStyleVariables,
  applyHostFonts,
  type McpUiHostContext,
} from "@modelcontextprotocol/ext-apps";
import { defaultAppConfig, normalizeAppConfig } from "./appConfig";
import type { AppConfig } from "./types";

import { requireResultData, type CallToolResponse } from "./result";

export function useMcpApp<TResult = unknown>(appName: string) {
  const app = shallowRef<App | null>(null);
  const connected = ref(false);
  const config = ref<AppConfig>(defaultAppConfig());
  const toolInput = ref<Record<string, unknown> | null>(null);
  const toolResult = ref<TResult | null>(null);
  const remotePending = ref(false);
  const transportError = ref<string | null>(null);
  const linkError = ref<string | null>(null);
  const error = computed(() => transportError.value ?? linkError.value);
  let owner: App | null = null;
  let linkRequest = 0;

  function reset() {
    const instance = owner;
    owner = null;
    linkRequest++;
    app.value = null;
    connected.value = false;
    config.value = defaultAppConfig();
    remotePending.value = false;
    return instance;
  }

  function close(instance: App | null) {
    if (instance) void instance.close().catch(() => {});
  }

  function clearTransportError() {
    transportError.value = null;
  }

  onBeforeUnmount(() => close(reset()));

  function applyHostContext(ctx: McpUiHostContext | undefined) {
    if (!ctx) return;
    if (ctx.theme === "dark" || ctx.theme === "light") {
      applyDocumentTheme(ctx.theme);
      document.documentElement.classList.toggle("dark", ctx.theme === "dark");
    }
    if (ctx.styles?.variables) {
      applyHostStyleVariables(ctx.styles.variables);
    }
    if (ctx.styles?.css?.fonts) {
      applyHostFonts(ctx.styles.css.fonts);
    }
  }

  async function callTool<T = unknown>(name: string, args: Record<string, unknown> = {}): Promise<T> {
    const instance = app.value;
    if (!instance) throw new Error("MCP App is not connected");
    const res = (await instance.callServerTool({ name, arguments: args })) as CallToolResponse;
    if (owner !== instance) throw new Error("MCP App disconnected");
    const value = requireResultData<T>(res, `Tool ${name}`);
    clearTransportError();
    return value;
  }

  async function openLink(url: string) {
    if (!url) return;
    const request = ++linkRequest;
    try {
      if (app.value) {
        const res = (await app.value.openLink({ url })) as { isError?: boolean } | undefined;
        if (res?.isError) throw new Error(`Host refused to open link: ${url}`);
      } else {
        window.open(url, "_blank", "noopener,noreferrer");
      }
      if (request === linkRequest) linkError.value = null;
    } catch (err) {
      if (request === linkRequest) linkError.value = err instanceof Error ? err.message : String(err);
    }
  }

  onMounted(async () => {
    const instance = new App({ name: appName, version: "1.0.0" });
    owner = instance;
    const current = () => owner === instance;
    try {
      instance.onteardown = () => {
        if (current()) {
          const ended = reset();
          // Let the SDK acknowledge the host before closing the transport.
          setTimeout(() => close(ended), 0);
        }
        return {};
      };

      instance.ontoolinput = params => {
        if (!current()) return;
        remotePending.value = true;
        transportError.value = null;
        toolResult.value = null;
        toolInput.value = (params?.arguments ?? {}) as Record<string, unknown>;
      };

      instance.ontoolresult = params => {
        if (!current()) return;
        try {
          toolResult.value = requireResultData<TResult>(params as CallToolResponse);
          transportError.value = null;
        } catch (err) {
          toolResult.value = null;
          transportError.value = err instanceof Error ? err.message : String(err);
        } finally {
          remotePending.value = false;
        }
      };

      instance.onhostcontextchanged = ctx => {
        if (!current()) return;
        applyHostContext(ctx);
      };

      instance.onerror = err => {
        if (!current()) return;
        remotePending.value = false;
        transportError.value = err instanceof Error ? err.message : String(err);
      };

      await instance.connect();
      if (!current()) {
        close(instance);
        return;
      }
      app.value = instance;
      connected.value = true;

      applyHostContext(instance.getHostContext?.());

      try {
        const result = await callTool("app_config_get");
        if (current()) config.value = normalizeAppConfig(result);
      } catch {
        // Keep safe defaults (readonly: true) if config tool is unavailable.
      }
    } catch (err) {
      if (current()) {
        close(reset());
        transportError.value = err instanceof Error ? err.message : String(err);
      }
    }
  });

  return {
    app,
    connected,
    config,
    toolInput,
    toolResult,
    remotePending,
    error,
    clearTransportError,
    callTool,
    openLink,
  };
}

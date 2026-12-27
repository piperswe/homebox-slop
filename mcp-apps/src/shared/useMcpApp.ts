import { ref, shallowRef, onMounted } from "vue";
import {
  App,
  applyDocumentTheme,
  applyHostStyleVariables,
  applyHostFonts,
  type McpUiHostContext,
} from "@modelcontextprotocol/ext-apps";
import type { AppConfig } from "./types";

import { requireResultData, type CallToolResponse } from "./result";

export function useMcpApp<TResult = unknown>(appName: string) {
  const app = shallowRef<App | null>(null);
  const connected = ref(false);
  const toolInput = ref<Record<string, unknown> | null>(null);
  const toolResult = ref<TResult | null>(null);
  const remotePending = ref(false);
  const error = ref<string | null>(null);
  const config = ref<AppConfig>({
    readonly: true,
    webUrl: "",
    appBase: "/",
    tenantId: "",
    currency: "USD",
  });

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
    if (!app.value) {
      throw new Error("MCP App is not connected");
    }
    const res = (await app.value.callServerTool({ name, arguments: args })) as CallToolResponse;
    return requireResultData<T>(res, `Tool ${name}`);
  }

  async function openLink(url: string) {
    if (!url) return;
    try {
      if (app.value) {
        const res = (await app.value.openLink({ url })) as { isError?: boolean } | undefined;
        if (res?.isError) {
          error.value = `Host refused to open link: ${url}`;
        }
      } else {
        window.open(url, "_blank", "noopener,noreferrer");
      }
    } catch (err) {
      error.value = err instanceof Error ? err.message : String(err);
    }
  }

  onMounted(async () => {
    try {
      const instance = new App({ name: appName, version: "1.0.0" });

      instance.ontoolinput = params => {
        remotePending.value = true;
        error.value = null;
        toolResult.value = null;
        toolInput.value = (params?.arguments ?? {}) as Record<string, unknown>;
      };

      instance.ontoolresult = params => {
        try {
          toolResult.value = requireResultData<TResult>(params as CallToolResponse);
          error.value = null;
        } catch (err) {
          toolResult.value = null;
          error.value = err instanceof Error ? err.message : String(err);
        } finally {
          remotePending.value = false;
        }
      };

      instance.onhostcontextchanged = ctx => {
        applyHostContext(ctx);
      };

      instance.onerror = err => {
        remotePending.value = false;
        error.value = err instanceof Error ? err.message : String(err);
      };

      await instance.connect();
      app.value = instance;
      connected.value = true;

      applyHostContext(instance.getHostContext?.());

      try {
        config.value = await callTool<AppConfig>("app_config_get");
      } catch {
        // Keep safe defaults (readonly: true) if config tool is unavailable.
      }
    } catch (err) {
      error.value = err instanceof Error ? err.message : String(err);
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
    callTool,
    openLink,
  };
}

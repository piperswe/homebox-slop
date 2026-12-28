export interface CallToolResponse {
  content?: Array<{ type: string; text?: string }>;
  structuredContent?: unknown;
  isError?: boolean;
}

export function extractResultData<T>(result: CallToolResponse | undefined | null): T | null {
  if (!result) return null;
  if (result.structuredContent !== undefined && result.structuredContent !== null) {
    return result.structuredContent as T;
  }
  for (const block of result.content ?? []) {
    if (block.type !== "text" || !block.text) continue;
    try {
      const parsed = JSON.parse(block.text) as T | null;
      if (parsed !== null) return parsed;
    } catch {
      // A tool can include a human-readable message before its JSON result.
    }
  }
  return null;
}

// Both host-pushed results and direct tool calls use the same error contract.
export function requireResultData<T>(result: CallToolResponse | undefined | null, name = "Tool"): T {
  if (result?.isError) {
    const message = result.content?.find(c => c.type === "text" && c.text)?.text;
    throw new Error(message || `${name} failed`);
  }
  const data = extractResultData<T>(result);
  if (data === null) {
    throw new Error(`${name} returned no structured data`);
  }
  return data;
}

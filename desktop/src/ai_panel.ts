export type AIProviderId = "openai" | "anthropic" | "gemini" | "ollama";

export const DEFAULT_MCP_ENDPOINT = "http://127.0.0.1:1206/mcp";

export interface AIProviderSpec {
  id: AIProviderId;
  label: string;
  defaultBaseUrl: string;
  defaultModel: string;
  requiresApiKey: boolean;
}

export const AI_PROVIDER_SPECS: Readonly<Record<AIProviderId, AIProviderSpec>> = {
  openai: {
    id: "openai",
    label: "OpenAI",
    defaultBaseUrl: "https://api.openai.com/v1",
    defaultModel: "gpt-4.1-mini",
    requiresApiKey: true,
  },
  anthropic: {
    id: "anthropic",
    label: "Anthropic Claude",
    defaultBaseUrl: "https://api.anthropic.com",
    defaultModel: "claude-sonnet-4-20250514",
    requiresApiKey: true,
  },
  gemini: {
    id: "gemini",
    label: "Google Gemini",
    defaultBaseUrl: "https://generativelanguage.googleapis.com",
    defaultModel: "gemini-2.5-flash",
    requiresApiKey: true,
  },
  ollama: {
    id: "ollama",
    label: "Ollama (本地)",
    defaultBaseUrl: "http://127.0.0.1:11434",
    defaultModel: "qwen2.5-coder:14b",
    requiresApiKey: false,
  },
};

export interface AIProviderConfig {
  provider: AIProviderId;
  baseUrl?: string;
  model: string;
  apiKey?: string;
  temperature?: number;
  maxTokens?: number;
  systemPrompt?: string;
}

export interface ViewportScreenshotAttachment {
  dataUrl: string;
  mimeType: string;
  base64: string;
  width?: number;
  height?: number;
}

export interface MCPToolActionProposal {
  name: string;
  arguments: Record<string, unknown>;
  description?: string;
}

export interface AIChatMessage {
  id: string;
  role: "user" | "assistant" | "system";
  text: string;
  timestamp: number;
  attachment?: ViewportScreenshotAttachment;
  proposedActions?: MCPToolActionProposal[];
  applyStatus?: "idle" | "applying" | "applied" | "conflict" | "error";
  applyMessage?: string;
  conflictExpectedRevision?: number | null;
  conflictActualRevision?: number | null;
}

export interface NormalizedProviderRequest {
  provider: AIProviderId;
  url: string;
  method: "POST";
  headers: Record<string, string>;
  body: Record<string, unknown>;
}

export interface ParsedProviderResponse {
  provider: AIProviderId;
  text: string;
  model?: string;
  finishReason?: string;
  toolCalls: MCPToolActionProposal[];
  usage?: {
    inputTokens?: number;
    outputTokens?: number;
    totalTokens?: number;
  };
  raw: unknown;
}

export const DEFAULT_CAD_SYSTEM_PROMPT =
  "You are an openSolid parametric CAD assistant. When proposing model modifications, emit a ```json block containing {\"actions\": [{\"name\": \"...\", \"arguments\": {...}}]} using openSolid MCP tools (create_primitive, create_feature, sketch, inspect).";

export function getDefaultProviderConfig(provider: AIProviderId): AIProviderConfig {
  const spec = AI_PROVIDER_SPECS[provider];
  return {
    provider,
    baseUrl: spec.defaultBaseUrl,
    model: spec.defaultModel,
    apiKey: "",
    temperature: 0.2,
    maxTokens: 2048,
    systemPrompt: DEFAULT_CAD_SYSTEM_PROMPT,
  };
}

/**
 * Normalizes provider base URLs or full endpoint URLs into canonical chat/generation endpoints.
 */
export function normalizeProviderEndpoint(
  provider: AIProviderId,
  baseUrl?: string,
  model?: string,
): string {
  const spec = AI_PROVIDER_SPECS[provider];
  const raw = (baseUrl ?? "").trim();
  const clean = (raw || spec.defaultBaseUrl).replace(/\/+$/, "");

  switch (provider) {
    case "openai": {
      if (clean.endsWith("/chat/completions") || clean.endsWith("/responses")) {
        return clean;
      }
      if (clean.endsWith("/v1")) {
        return `${clean}/chat/completions`;
      }
      return `${clean}/v1/chat/completions`;
    }
    case "anthropic": {
      if (clean.endsWith("/v1/messages") || clean.endsWith("/messages")) {
        return clean;
      }
      if (clean.endsWith("/v1")) {
        return `${clean}/messages`;
      }
      return `${clean}/v1/messages`;
    }
    case "gemini": {
      if (clean.includes(":generateContent") || clean.includes(":streamGenerateContent")) {
        return clean;
      }
      const resolvedModel = encodeURIComponent((model ?? spec.defaultModel).trim() || spec.defaultModel);
      if (/\/v1(beta)?\/models$/i.test(clean)) {
        return `${clean}/${resolvedModel}:generateContent`;
      }
      if (/\/v1(beta)?$/i.test(clean)) {
        return `${clean}/models/${resolvedModel}:generateContent`;
      }
      return `${clean}/v1beta/models/${resolvedModel}:generateContent`;
    }
    case "ollama": {
      if (clean.endsWith("/api/chat") || clean.endsWith("/api/generate")) {
        return clean;
      }
      if (clean.endsWith("/api")) {
        return `${clean}/chat`;
      }
      return `${clean}/api/chat`;
    }
  }
}

export function parseDataUrlAttachment(
  dataUrl: string,
  dims?: { width?: number; height?: number },
): ViewportScreenshotAttachment {
  const trimmed = dataUrl.trim();
  const match = /^data:([^;,]+);base64,(.+)$/i.exec(trimmed);
  if (!match) {
    throw new Error("Invalid screenshot data URL: expected data:<mime>;base64,<payload>");
  }
  const mimeType = match[1] ?? "image/png";
  const base64 = match[2] ?? "";
  return {
    dataUrl: trimmed,
    mimeType,
    base64,
    width: dims?.width,
    height: dims?.height,
  };
}

export type ChatTurnInput = Pick<AIChatMessage, "role" | "text" | "attachment">;

export function buildProviderRequest(
  config: AIProviderConfig,
  messages: ChatTurnInput[],
  options: { systemPrompt?: string } = {},
): NormalizedProviderRequest {
  const provider = config.provider;
  const spec = AI_PROVIDER_SPECS[provider];
  const model = (config.model || spec.defaultModel).trim();
  const apiKey = (config.apiKey ?? "").trim();
  const systemPrompt = (options.systemPrompt ?? config.systemPrompt ?? "").trim();
  const temperature =
    config.temperature !== undefined && Number.isFinite(config.temperature)
      ? Math.min(2, Math.max(0, config.temperature))
      : 0.2;
  const maxTokens =
    config.maxTokens !== undefined && Number.isFinite(config.maxTokens)
      ? Math.max(1, Math.round(config.maxTokens))
      : 2048;

  const url = normalizeProviderEndpoint(provider, config.baseUrl, model);
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
  };

  switch (provider) {
    case "openai": {
      if (apiKey) {
        headers.Authorization = `Bearer ${apiKey}`;
      }
      const apiMessages: Array<Record<string, unknown>> = [];
      if (systemPrompt) {
        apiMessages.push({ role: "system", content: systemPrompt });
      }
      for (const m of messages) {
        if (m.role === "system") {
          apiMessages.push({ role: "system", content: m.text });
          continue;
        }
        if (m.attachment) {
          apiMessages.push({
            role: m.role,
            content: [
              { type: "text", text: m.text },
              { type: "image_url", image_url: { url: m.attachment.dataUrl } },
            ],
          });
        } else {
          apiMessages.push({ role: m.role, content: m.text });
        }
      }
      return {
        provider,
        url,
        method: "POST",
        headers,
        body: {
          model,
          messages: apiMessages,
          temperature,
          max_tokens: maxTokens,
        },
      };
    }

    case "anthropic": {
      if (apiKey) {
        headers["x-api-key"] = apiKey;
      }
      headers["anthropic-version"] = "2023-06-01";
      const systemChunks: string[] = systemPrompt ? [systemPrompt] : [];
      const apiMessages: Array<Record<string, unknown>> = [];
      for (const m of messages) {
        if (m.role === "system") {
          if (m.text.trim()) systemChunks.push(m.text.trim());
          continue;
        }
        if (m.attachment) {
          apiMessages.push({
            role: m.role,
            content: [
              {
                type: "image",
                source: {
                  type: "base64",
                  media_type: m.attachment.mimeType,
                  data: m.attachment.base64,
                },
              },
              { type: "text", text: m.text },
            ],
          });
        } else {
          apiMessages.push({ role: m.role, content: m.text });
        }
      }
      const body: Record<string, unknown> = {
        model,
        messages: apiMessages,
        max_tokens: maxTokens,
        temperature,
      };
      if (systemChunks.length > 0) {
        body.system = systemChunks.join("\n\n");
      }
      return {
        provider,
        url,
        method: "POST",
        headers,
        body,
      };
    }

    case "gemini": {
      if (apiKey) {
        headers["x-goog-api-key"] = apiKey;
      }
      const systemChunks: string[] = systemPrompt ? [systemPrompt] : [];
      const contents: Array<Record<string, unknown>> = [];
      for (const m of messages) {
        if (m.role === "system") {
          if (m.text.trim()) systemChunks.push(m.text.trim());
          continue;
        }
        const parts: Array<Record<string, unknown>> = [];
        if (m.text) {
          parts.push({ text: m.text });
        }
        if (m.attachment) {
          parts.push({
            inlineData: {
              mimeType: m.attachment.mimeType,
              data: m.attachment.base64,
            },
          });
        }
        contents.push({
          role: m.role === "assistant" ? "model" : "user",
          parts,
        });
      }
      const body: Record<string, unknown> = {
        contents,
        generationConfig: {
          temperature,
          maxOutputTokens: maxTokens,
        },
      };
      if (systemChunks.length > 0) {
        body.systemInstruction = {
          parts: [{ text: systemChunks.join("\n\n") }],
        };
      }
      return {
        provider,
        url,
        method: "POST",
        headers,
        body,
      };
    }

    case "ollama": {
      const apiMessages: Array<Record<string, unknown>> = [];
      if (systemPrompt) {
        apiMessages.push({ role: "system", content: systemPrompt });
      }
      for (const m of messages) {
        const entry: Record<string, unknown> = {
          role: m.role,
          content: m.text,
        };
        if (m.attachment) {
          entry.images = [m.attachment.base64];
        }
        apiMessages.push(entry);
      }
      return {
        provider,
        url,
        method: "POST",
        headers,
        body: {
          model,
          messages: apiMessages,
          stream: false,
          options: {
            temperature,
            num_predict: maxTokens,
          },
        },
      };
    }
  }
}

function asRecord(v: unknown): Record<string, unknown> | null {
  return v !== null && typeof v === "object" && !Array.isArray(v)
    ? (v as Record<string, unknown>)
    : null;
}

function parseJsonObjectSafe(raw: unknown): Record<string, unknown> {
  if (typeof raw === "string") {
    try {
      const parsed: unknown = JSON.parse(raw);
      return asRecord(parsed) ?? {};
    } catch {
      return {};
    }
  }
  return asRecord(raw) ?? {};
}

export function extractMCPActionsFromText(text: string): MCPToolActionProposal[] {
  const proposals: MCPToolActionProposal[] = [];
  const blockRegex = /```(?:json)?\s*([\s\S]*?)```/gi;
  let match: RegExpExecArray | null;
  while ((match = blockRegex.exec(text)) !== null) {
    const body = match[1]?.trim();
    if (!body) continue;
    try {
      const parsed: unknown = JSON.parse(body);
      const rec = asRecord(parsed);
      if (!rec) continue;
      if (Array.isArray(rec.actions)) {
        for (const item of rec.actions) {
          const act = asRecord(item);
          if (act && typeof act.name === "string" && act.name.trim()) {
            proposals.push({
              name: act.name.trim(),
              arguments: parseJsonObjectSafe(act.arguments),
              description: typeof act.description === "string" ? act.description : undefined,
            });
          }
        }
      } else if (typeof rec.name === "string" && rec.name.trim()) {
        proposals.push({
          name: rec.name.trim(),
          arguments: parseJsonObjectSafe(rec.arguments),
          description: typeof rec.description === "string" ? rec.description : undefined,
        });
      }
    } catch {
      // Ignore non-JSON fenced blocks
    }
  }
  return proposals;
}

export function parseProviderResponse(
  provider: AIProviderId,
  payload: unknown,
): ParsedProviderResponse {
  const root = asRecord(payload);
  if (!root) {
    throw new Error(`Invalid ${provider} response payload`);
  }

  const errRec = asRecord(root.error);
  if (errRec) {
    const errMsg =
      typeof errRec.message === "string" ? errRec.message : JSON.stringify(errRec);
    throw new Error(`${provider} API error: ${errMsg}`);
  }
  if (typeof root.error === "string" && root.error.trim()) {
    throw new Error(`${provider} API error: ${root.error}`);
  }

  let text = "";
  let model = typeof root.model === "string" ? root.model : undefined;
  let finishReason: string | undefined;
  const toolCalls: MCPToolActionProposal[] = [];
  let usage: ParsedProviderResponse["usage"];

  switch (provider) {
    case "openai": {
      const choices = Array.isArray(root.choices) ? root.choices : [];
      const first = asRecord(choices[0]);
      if (!first) {
        throw new Error("OpenAI response missing choices[0]");
      }
      finishReason = typeof first.finish_reason === "string" ? first.finish_reason : undefined;
      const msg = asRecord(first.message);
      if (msg) {
        if (typeof msg.content === "string") {
          text = msg.content;
        } else if (Array.isArray(msg.content)) {
          text = msg.content
            .map((part) => {
              const p = asRecord(part);
              return p && typeof p.text === "string" ? p.text : "";
            })
            .filter(Boolean)
            .join("\n");
        }
        if (Array.isArray(msg.tool_calls)) {
          for (const tc of msg.tool_calls) {
            const tcRec = asRecord(tc);
            const fn = asRecord(tcRec?.function);
            if (fn && typeof fn.name === "string" && fn.name.trim()) {
              toolCalls.push({
                name: fn.name.trim(),
                arguments: parseJsonObjectSafe(fn.arguments),
              });
            }
          }
        }
      }
      const usageRec = asRecord(root.usage);
      if (usageRec) {
        usage = {
          inputTokens: typeof usageRec.prompt_tokens === "number" ? usageRec.prompt_tokens : undefined,
          outputTokens:
            typeof usageRec.completion_tokens === "number" ? usageRec.completion_tokens : undefined,
          totalTokens: typeof usageRec.total_tokens === "number" ? usageRec.total_tokens : undefined,
        };
      }
      break;
    }

    case "anthropic": {
      finishReason = typeof root.stop_reason === "string" ? root.stop_reason : undefined;
      const content = Array.isArray(root.content) ? root.content : [];
      if (content.length === 0) {
        throw new Error("Anthropic response missing content blocks");
      }
      const parts: string[] = [];
      for (const block of content) {
        const b = asRecord(block);
        if (!b) continue;
        if (b.type === "text" && typeof b.text === "string") {
          parts.push(b.text);
        } else if (b.type === "tool_use" && typeof b.name === "string" && b.name.trim()) {
          toolCalls.push({
            name: b.name.trim(),
            arguments: parseJsonObjectSafe(b.input),
          });
        }
      }
      text = parts.join("\n");
      const usageRec = asRecord(root.usage);
      if (usageRec) {
        const inTok = typeof usageRec.input_tokens === "number" ? usageRec.input_tokens : undefined;
        const outTok =
          typeof usageRec.output_tokens === "number" ? usageRec.output_tokens : undefined;
        usage = {
          inputTokens: inTok,
          outputTokens: outTok,
          totalTokens: inTok !== undefined && outTok !== undefined ? inTok + outTok : undefined,
        };
      }
      break;
    }

    case "gemini": {
      const candidates = Array.isArray(root.candidates) ? root.candidates : [];
      const first = asRecord(candidates[0]);
      if (!first) {
        throw new Error("Gemini response missing candidates[0]");
      }
      finishReason = typeof first.finishReason === "string" ? first.finishReason : undefined;
      model = typeof root.modelVersion === "string" ? root.modelVersion : model;
      const content = asRecord(first.content);
      const parts = Array.isArray(content?.parts) ? content.parts : [];
      const textParts: string[] = [];
      for (const part of parts) {
        const p = asRecord(part);
        if (!p) continue;
        if (typeof p.text === "string") {
          textParts.push(p.text);
        }
        const fc = asRecord(p.functionCall);
        if (fc && typeof fc.name === "string" && fc.name.trim()) {
          toolCalls.push({
            name: fc.name.trim(),
            arguments: parseJsonObjectSafe(fc.args),
          });
        }
      }
      text = textParts.join("\n");
      const usageRec = asRecord(root.usageMetadata);
      if (usageRec) {
        usage = {
          inputTokens:
            typeof usageRec.promptTokenCount === "number" ? usageRec.promptTokenCount : undefined,
          outputTokens:
            typeof usageRec.candidatesTokenCount === "number"
              ? usageRec.candidatesTokenCount
              : undefined,
          totalTokens:
            typeof usageRec.totalTokenCount === "number" ? usageRec.totalTokenCount : undefined,
        };
      }
      break;
    }

    case "ollama": {
      finishReason = typeof root.done_reason === "string" ? root.done_reason : undefined;
      const msg = asRecord(root.message);
      if (msg) {
        if (typeof msg.content === "string") {
          text = msg.content;
        }
        if (Array.isArray(msg.tool_calls)) {
          for (const tc of msg.tool_calls) {
            const tcRec = asRecord(tc);
            const fn = asRecord(tcRec?.function);
            if (fn && typeof fn.name === "string" && fn.name.trim()) {
              toolCalls.push({
                name: fn.name.trim(),
                arguments: parseJsonObjectSafe(fn.arguments),
              });
            }
          }
        }
      } else if (typeof root.response === "string") {
        text = root.response;
      } else {
        throw new Error("Ollama response missing message.content");
      }
      if (
        typeof root.prompt_eval_count === "number" ||
        typeof root.eval_count === "number"
      ) {
        const inTok =
          typeof root.prompt_eval_count === "number" ? root.prompt_eval_count : undefined;
        const outTok = typeof root.eval_count === "number" ? root.eval_count : undefined;
        usage = {
          inputTokens: inTok,
          outputTokens: outTok,
          totalTokens: inTok !== undefined && outTok !== undefined ? inTok + outTok : undefined,
        };
      }
      break;
    }
  }

  if (toolCalls.length === 0 && text) {
    toolCalls.push(...extractMCPActionsFromText(text));
  }

  return {
    provider,
    text,
    model,
    finishReason,
    toolCalls,
    usage,
    raw: payload,
  };
}

export async function sendProviderChat(
  config: AIProviderConfig,
  messages: ChatTurnInput[],
  options: { fetchImpl?: typeof fetch; systemPrompt?: string } = {},
): Promise<ParsedProviderResponse> {
  const fetchFn = options.fetchImpl ?? globalThis.fetch;
  if (!fetchFn) {
    throw new Error("fetch is not available in this environment");
  }
  const req = buildProviderRequest(config, messages, { systemPrompt: options.systemPrompt });
  const res = await fetchFn(req.url, {
    method: req.method,
    headers: req.headers,
    body: JSON.stringify(req.body),
  });
  const payload = (await res.json().catch(() => null)) as unknown;
  if (!res.ok) {
    const rec = asRecord(payload);
    const errRec = asRecord(rec?.error);
    const detail =
      (typeof errRec?.message === "string" && errRec.message) ||
      (typeof rec?.error === "string" && rec.error) ||
      res.statusText ||
      `HTTP ${res.status}`;
    throw new Error(`${config.provider} HTTP ${res.status}: ${detail}`);
  }
  return parseProviderResponse(config.provider, payload);
}

// ---- Local MCP Bridge (http://127.0.0.1:1206/mcp) with ifRevision guard ----

export interface MCPBridgeState {
  endpoint: string;
  docId: string | null;
  revision: number | null;
  sessionId: string | null;
}

export interface MCPCallResult {
  ok: boolean;
  conflict: boolean;
  rolledBack: boolean;
  expectedRevision: number | null;
  actualRevision: number | null;
  docId: string | null;
  toolName: string;
  data?: unknown;
  error?: string;
}

export interface MCPBridgeClientOptions {
  endpoint?: string;
  fetchImpl?: typeof fetch;
  initialRevision?: number | null;
  initialDocId?: string | null;
  onConflictRollback?: (restoredState: MCPBridgeState) => void;
}

export interface MCPCallOptions {
  guardRevision?: boolean;
  ifRevision?: number;
  preflightCheck?: boolean;
}

function extractRevisionAndDocId(data: unknown): {
  revision: number | null;
  docId: string | null;
  actualRevision: number | null;
  conflict: boolean;
  message?: string;
} {
  const rec = asRecord(data);
  if (!rec) {
    return { revision: null, docId: null, actualRevision: null, conflict: false };
  }
  const revision = typeof rec.revision === "number" ? rec.revision : null;
  const actualRevision =
    typeof rec.actualRevision === "number"
      ? rec.actualRevision
      : typeof rec.currentRevision === "number"
        ? rec.currentRevision
        : revision;
  const docId = typeof rec.docId === "string" ? rec.docId : null;
  const conflict = rec.conflict === true;
  const message =
    typeof rec.error === "string"
      ? rec.error
      : typeof rec.message === "string"
        ? rec.message
        : undefined;
  return { revision, docId, actualRevision, conflict, message };
}

function extractToolPayload(rpcResult: unknown): {
  isError: boolean;
  data: unknown;
  text: string;
} {
  const rec = asRecord(rpcResult);
  if (!rec) {
    return { isError: false, data: rpcResult, text: "" };
  }
  const isError = rec.isError === true;
  const content = Array.isArray(rec.content) ? rec.content : [];
  const text = content
    .map((c) => {
      const b = asRecord(c);
      return b && b.type === "text" && typeof b.text === "string" ? b.text : "";
    })
    .filter(Boolean)
    .join("\n");

  if (rec.structuredContent !== undefined) {
    return { isError, data: rec.structuredContent, text };
  }
  if (text) {
    try {
      return { isError, data: JSON.parse(text), text };
    } catch {
      return { isError, data: text, text };
    }
  }
  return { isError, data: rec, text };
}

function isConflictSignal(
  httpStatus: number,
  rpcErrorCode: number | undefined,
  message: string,
  structuredConflict: boolean,
): boolean {
  if (httpStatus === 409 || structuredConflict || rpcErrorCode === -32009) {
    return true;
  }
  const lower = message.toLowerCase();
  return (
    lower.includes("stale") ||
    lower.includes("conflict") ||
    (lower.includes("revision") &&
      (lower.includes("mismatch") ||
        lower.includes("expected") ||
        lower.includes("changed") ||
        lower.includes("outdated")))
  );
}

/**
 * Local MCP JSON-RPC 2.0 client bound to `http://127.0.0.1:1206/mcp` with automatic
 * `ifRevision` optimistic concurrency guarding and safe state rollback on conflict.
 */
export class MCPBridgeClient {
  private state: MCPBridgeState;
  private fetchImpl: typeof fetch;
  private nextId = 1;
  private onConflictRollback?: (restoredState: MCPBridgeState) => void;

  constructor(options: MCPBridgeClientOptions = {}) {
    this.state = {
      endpoint: (options.endpoint ?? DEFAULT_MCP_ENDPOINT).trim() || DEFAULT_MCP_ENDPOINT,
      docId: options.initialDocId ?? null,
      revision: options.initialRevision ?? null,
      sessionId: null,
    };
    const fn = options.fetchImpl ?? globalThis.fetch;
    if (!fn) {
      throw new Error("fetch is not available for MCPBridgeClient");
    }
    this.fetchImpl = fn;
    this.onConflictRollback = options.onConflictRollback;
  }

  getState(): MCPBridgeState {
    return { ...this.state };
  }

  setRevision(revision: number | null, docId?: string | null): void {
    this.state.revision = revision;
    if (docId !== undefined) {
      this.state.docId = docId;
    }
  }

  private async postJsonRpc(
    method: string,
    params: Record<string, unknown>,
  ): Promise<{
    httpStatus: number;
    rpcResult?: unknown;
    rpcError?: { code?: number; message?: string; data?: unknown };
  }> {
    const headers: Record<string, string> = {
      "Content-Type": "application/json",
      Accept: "application/json",
    };
    if (this.state.sessionId) {
      headers["Mcp-Session-Id"] = this.state.sessionId;
    }
    const res = await this.fetchImpl(this.state.endpoint, {
      method: "POST",
      headers,
      body: JSON.stringify({
        jsonrpc: "2.0",
        id: this.nextId++,
        method,
        params,
      }),
    });

    const sid = res.headers?.get?.("Mcp-Session-Id");
    if (sid) {
      this.state.sessionId = sid;
    }

    const payload = (await res.json().catch(() => null)) as unknown;
    const rec = asRecord(payload);
    if (!rec) {
      return {
        httpStatus: res.status,
        rpcError: { code: -32603, message: `HTTP ${res.status}: non-JSON MCP response` },
      };
    }

    const errRec = asRecord(rec.error);
    if (errRec) {
      return {
        httpStatus: res.status,
        rpcError: {
          code: typeof errRec.code === "number" ? errRec.code : undefined,
          message: typeof errRec.message === "string" ? errRec.message : "MCP error",
          data: errRec.data,
        },
      };
    }

    return {
      httpStatus: res.status,
      rpcResult: rec.result,
    };
  }

  /**
   * Queries `inspect(what="summary")` to synchronize tracked `docId` and `revision`.
   */
  async syncRevision(): Promise<{ docId: string | null; revision: number | null }> {
    const resp = await this.postJsonRpc("tools/call", {
      name: "inspect",
      arguments: { what: "summary" },
    });
    if (resp.rpcError || resp.httpStatus >= 400) {
      throw new Error(
        resp.rpcError?.message ?? `MCP inspect failed with HTTP ${resp.httpStatus}`,
      );
    }
    const toolOut = extractToolPayload(resp.rpcResult);
    if (toolOut.isError) {
      throw new Error(toolOut.text || "MCP inspect returned an error");
    }
    const info = extractRevisionAndDocId(toolOut.data);
    if (info.revision !== null) {
      this.state.revision = info.revision;
    }
    if (info.docId !== null) {
      this.state.docId = info.docId;
    }
    return { docId: this.state.docId, revision: this.state.revision };
  }

  async callTool(
    name: string,
    args: Record<string, unknown> = {},
    options: MCPCallOptions = {},
  ): Promise<MCPCallResult> {
    const prevState: MCPBridgeState = { ...this.state };
    const shouldGuard = options.guardRevision !== false && name !== "inspect";
    const expectedRevision =
      options.ifRevision !== undefined ? options.ifRevision : this.state.revision;

    if (shouldGuard && options.preflightCheck && expectedRevision !== null) {
      try {
        const inspectResp = await this.postJsonRpc("tools/call", {
          name: "inspect",
          arguments: { what: "summary" },
        });
        if (!inspectResp.rpcError && inspectResp.httpStatus < 400) {
          const toolOut = extractToolPayload(inspectResp.rpcResult);
          const info = extractRevisionAndDocId(toolOut.data);
          if (info.revision !== null && info.revision !== expectedRevision) {
            this.rollbackTo(prevState);
            return {
              ok: false,
              conflict: true,
              rolledBack: true,
              expectedRevision,
              actualRevision: info.revision,
              docId: info.docId ?? prevState.docId,
              toolName: name,
              error: `修订冲突：本地修订 r${expectedRevision} 已过期，服务端当前为 r${info.revision}，已安全回滚。`,
            };
          }
        }
      } catch (err) {
        this.rollbackTo(prevState);
        return {
          ok: false,
          conflict: false,
          rolledBack: true,
          expectedRevision,
          actualRevision: prevState.revision,
          docId: prevState.docId,
          toolName: name,
          error: `修订检查失败，已安全回滚: ${err instanceof Error ? err.message : String(err)}`,
        };
      }
    }

    const callArgs: Record<string, unknown> = { ...args };
    if (shouldGuard && expectedRevision !== null && callArgs.ifRevision === undefined) {
      callArgs.ifRevision = expectedRevision;
    }
    if (shouldGuard && this.state.docId !== null && callArgs.docId === undefined) {
      callArgs.docId = this.state.docId;
    }

    try {
      const resp = await this.postJsonRpc("tools/call", {
        name,
        arguments: callArgs,
      });

      if (resp.rpcError) {
        const errData = extractRevisionAndDocId(resp.rpcError.data);
        const msg = resp.rpcError.message ?? `MCP error ${resp.rpcError.code ?? ""}`;
        const conflict = isConflictSignal(
          resp.httpStatus,
          resp.rpcError.code,
          msg,
          errData.conflict,
        );
        this.rollbackTo(prevState);
        return {
          ok: false,
          conflict,
          rolledBack: true,
          expectedRevision,
          actualRevision: errData.actualRevision ?? prevState.revision,
          docId: errData.docId ?? prevState.docId,
          toolName: name,
          error: conflict
            ? `修订冲突 (${name})：${msg}，已安全回滚至 r${prevState.revision ?? "?"}。`
            : msg,
        };
      }

      const toolOut = extractToolPayload(resp.rpcResult);
      const info = extractRevisionAndDocId(toolOut.data);

      if (toolOut.isError || resp.httpStatus >= 400 || info.conflict) {
        const msg = info.message || toolOut.text || `HTTP ${resp.httpStatus}`;
        const conflict = isConflictSignal(resp.httpStatus, undefined, msg, info.conflict);
        this.rollbackTo(prevState);
        return {
          ok: false,
          conflict,
          rolledBack: true,
          expectedRevision,
          actualRevision: info.actualRevision ?? prevState.revision,
          docId: info.docId ?? prevState.docId,
          toolName: name,
          data: toolOut.data,
          error: conflict
            ? `修订冲突 (${name})：${msg}，已安全回滚至 r${prevState.revision ?? "?"}。`
            : msg,
        };
      }

      if (info.revision !== null) {
        this.state.revision = info.revision;
      }
      if (info.docId !== null) {
        this.state.docId = info.docId;
      }

      return {
        ok: true,
        conflict: false,
        rolledBack: false,
        expectedRevision,
        actualRevision: this.state.revision,
        docId: this.state.docId,
        toolName: name,
        data: toolOut.data,
      };
    } catch (err) {
      this.rollbackTo(prevState);
      return {
        ok: false,
        conflict: false,
        rolledBack: true,
        expectedRevision,
        actualRevision: prevState.revision,
        docId: prevState.docId,
        toolName: name,
        error: `MCP 调用异常，已安全回滚: ${err instanceof Error ? err.message : String(err)}`,
      };
    }
  }

  /**
   * Executes a sequence of proposed MCP actions under `ifRevision` optimistic locking.
   * Any failure or stale-revision conflict aborts remaining steps and rolls back tracked client state.
   */
  async applyActions(
    actions: MCPToolActionProposal[],
    options: MCPCallOptions = {},
  ): Promise<{
    ok: boolean;
    results: MCPCallResult[];
    conflict: boolean;
    rolledBack: boolean;
    expectedRevision: number | null;
    actualRevision: number | null;
    error?: string;
  }> {
    const batchSnapshot: MCPBridgeState = { ...this.state };
    const results: MCPCallResult[] = [];
    let nextIfRevision = options.ifRevision;

    for (let i = 0; i < actions.length; i++) {
      const act = actions[i];
      if (!act) continue;
      const res = await this.callTool(act.name, act.arguments, {
        ...options,
        ifRevision: nextIfRevision,
        // Preflight on first step if requested
        preflightCheck: i === 0 ? options.preflightCheck : false,
      });
      results.push(res);

      if (!res.ok) {
        this.rollbackTo(batchSnapshot);
        return {
          ok: false,
          results,
          conflict: res.conflict,
          rolledBack: true,
          expectedRevision: res.expectedRevision,
          actualRevision: res.actualRevision,
          error: res.error,
        };
      }
      if (res.actualRevision !== null) {
        nextIfRevision = res.actualRevision;
      }
    }

    return {
      ok: true,
      results,
      conflict: false,
      rolledBack: false,
      expectedRevision: batchSnapshot.revision,
      actualRevision: this.state.revision,
    };
  }

  private rollbackTo(snapshot: MCPBridgeState): void {
    this.state = { ...snapshot };
    this.onConflictRollback?.({ ...snapshot });
  }
}

// ---- Lightweight DOM Panel Renderer ----

export type ViewportScreenshotHook = () =>
  | Promise<string | ViewportScreenshotAttachment | null>
  | string
  | ViewportScreenshotAttachment
  | null;

export interface AIPanelOptions {
  container: HTMLElement;
  initialConfig?: Partial<AIProviderConfig>;
  mcpClient?: MCPBridgeClient;
  mcpEndpoint?: string;
  fetchImpl?: typeof fetch;
  captureViewportScreenshot?: ViewportScreenshotHook;
  onAfterApply?: (results: MCPCallResult[]) => void;
  onClose?: () => void;
}

export interface AIPanelHandle {
  root: HTMLElement;
  getConfig(): AIProviderConfig;
  setConfig(patch: Partial<AIProviderConfig>): void;
  getHistory(): AIChatMessage[];
  sendPrompt(promptText: string, options?: { attachScreenshot?: boolean }): Promise<AIChatMessage>;
  applyMessageActions(messageId: string): Promise<void>;
  retryMessage(messageId: string): Promise<void>;
  syncRevision(): Promise<void>;
  dispose(): void;
}

export function createAIPanel(options: AIPanelOptions): AIPanelHandle {
  const initialProvider: AIProviderId = options.initialConfig?.provider ?? "openai";
  let config: AIProviderConfig = {
    ...getDefaultProviderConfig(initialProvider),
    ...options.initialConfig,
  };

  const fetchImpl = options.fetchImpl ?? globalThis.fetch;
  const mcp =
    options.mcpClient ??
    new MCPBridgeClient({
      endpoint: options.mcpEndpoint ?? DEFAULT_MCP_ENDPOINT,
      fetchImpl,
    });

  let history: AIChatMessage[] = [];
  let seq = 1;
  let settingsOpen = false;
  let busy = false;
  let attachScreenshot = false;
  let statusText = "就绪";

  const root = document.createElement("aside");
  root.className = "os-ai-panel";
  root.setAttribute("aria-label", "AI 建模助手");

  // Header
  const header = document.createElement("div");
  header.className = "os-ai-header";

  const titleWrap = document.createElement("div");
  titleWrap.className = "os-ai-title-wrap";
  const titleEl = document.createElement("span");
  titleEl.className = "os-ai-title";
  titleEl.textContent = "AI 建模助手";
  const revBadge = document.createElement("span");
  revBadge.className = "os-ai-rev-badge tabular";
  titleWrap.append(titleEl, revBadge);

  const headerActions = document.createElement("div");
  headerActions.className = "os-ai-header-actions";
  const syncBtn = document.createElement("button");
  syncBtn.type = "button";
  syncBtn.className = "os-ai-btn os-ai-btn-ghost";
  syncBtn.textContent = "同步";
  syncBtn.title = "同步 MCP 文档修订号";

  const settingsToggleBtn = document.createElement("button");
  settingsToggleBtn.type = "button";
  settingsToggleBtn.className = "os-ai-btn os-ai-btn-ghost";
  settingsToggleBtn.textContent = "配置";

  headerActions.append(syncBtn, settingsToggleBtn);
  if (options.onClose) {
    const closeBtn = document.createElement("button");
    closeBtn.type = "button";
    closeBtn.className = "os-ai-btn os-ai-btn-ghost";
    closeBtn.textContent = "✕";
    closeBtn.title = "关闭 AI 面板";
    closeBtn.addEventListener("click", () => options.onClose?.());
    headerActions.append(closeBtn);
  }
  header.append(titleWrap, headerActions);

  // Settings drawer
  const settingsBox = document.createElement("div");
  settingsBox.className = "os-ai-settings";
  settingsBox.hidden = true;

  const providerSelect = document.createElement("select");
  providerSelect.className = "os-ai-input";
  for (const id of Object.keys(AI_PROVIDER_SPECS) as AIProviderId[]) {
    const opt = document.createElement("option");
    opt.value = id;
    opt.textContent = AI_PROVIDER_SPECS[id].label;
    providerSelect.append(opt);
  }

  const endpointInput = document.createElement("input");
  endpointInput.type = "url";
  endpointInput.className = "os-ai-input";
  endpointInput.placeholder = "API Endpoint / Base URL";

  const modelInput = document.createElement("input");
  modelInput.type = "text";
  modelInput.className = "os-ai-input";
  modelInput.placeholder = "模型名称";

  const apiKeyInput = document.createElement("input");
  apiKeyInput.type = "password";
  apiKeyInput.className = "os-ai-input";
  apiKeyInput.placeholder = "API Key (Ollama 可留空)";

  const tempInput = document.createElement("input");
  tempInput.type = "number";
  tempInput.step = "0.1";
  tempInput.min = "0";
  tempInput.max = "2";
  tempInput.className = "os-ai-input";

  settingsBox.append(
    makeFieldRow("服务商", providerSelect),
    makeFieldRow("接口地址", endpointInput),
    makeFieldRow("模型", modelInput),
    makeFieldRow("密钥", apiKeyInput),
    makeFieldRow("温度", tempInput),
  );

  // History list
  const historyEl = document.createElement("div");
  historyEl.className = "os-ai-history";

  // Composer
  const composer = document.createElement("div");
  composer.className = "os-ai-composer";

  const composerTools = document.createElement("div");
  composerTools.className = "os-ai-composer-tools";

  const shotLabel = document.createElement("label");
  shotLabel.className = "os-ai-shot-toggle";
  const shotCheckbox = document.createElement("input");
  shotCheckbox.type = "checkbox";
  shotCheckbox.disabled = !options.captureViewportScreenshot;
  const shotText = document.createElement("span");
  shotText.textContent = "附带视口截图";
  shotLabel.append(shotCheckbox, shotText);

  const statusEl = document.createElement("span");
  statusEl.className = "os-ai-status";
  composerTools.append(shotLabel, statusEl);

  const inputRow = document.createElement("div");
  inputRow.className = "os-ai-input-row";
  const promptInput = document.createElement("textarea");
  promptInput.className = "os-ai-prompt";
  promptInput.rows = 3;
  promptInput.placeholder = "输入建模需求或修改指令 (Cmd/Ctrl + Enter 发送)…";

  const sendBtn = document.createElement("button");
  sendBtn.type = "button";
  sendBtn.className = "os-ai-btn os-ai-btn-primary";
  sendBtn.textContent = "发送";

  inputRow.append(promptInput, sendBtn);
  composer.append(composerTools, inputRow);

  root.append(header, settingsBox, historyEl, composer);
  options.container.append(root);

  function syncInputsFromConfig(): void {
    providerSelect.value = config.provider;
    endpointInput.value = config.baseUrl ?? AI_PROVIDER_SPECS[config.provider].defaultBaseUrl;
    modelInput.value = config.model;
    apiKeyInput.value = config.apiKey ?? "";
    tempInput.value = String(config.temperature ?? 0.2);
  }

  function renderStatus(): void {
    const mcpState = mcp.getState();
    revBadge.textContent =
      mcpState.revision !== null ? `r${mcpState.revision}` : "r—";
    revBadge.title = mcpState.docId ? `Doc: ${mcpState.docId}` : "未同步文档";
    statusEl.textContent = statusText;
    sendBtn.disabled = busy;
    sendBtn.textContent = busy ? "请求中…" : "发送";
  }

  function renderHistory(): void {
    historyEl.replaceChildren();
    if (history.length === 0) {
      const empty = document.createElement("div");
      empty.className = "os-ai-empty";
      empty.textContent = "发送指令后可生成并应用 MCP 建模操作（自动附带 ifRevision 并发保护）。";
      historyEl.append(empty);
      return;
    }

    for (const msg of history) {
      const item = document.createElement("div");
      item.className = `os-ai-msg os-ai-msg-${msg.role}`;
      item.dataset.msgId = msg.id;

      const meta = document.createElement("div");
      meta.className = "os-ai-msg-meta";
      meta.textContent =
        msg.role === "user" ? "用户" : msg.role === "assistant" ? "AI" : "系统";
      item.append(meta);

      if (msg.attachment) {
        const badge = document.createElement("div");
        badge.className = "os-ai-msg-attachment";
        badge.textContent = `已附带视口截图 (${msg.attachment.mimeType})`;
        item.append(badge);
      }

      const body = document.createElement("div");
      body.className = "os-ai-msg-body";
      body.textContent = msg.text;
      item.append(body);

      if (msg.proposedActions && msg.proposedActions.length > 0) {
        const actionsBox = document.createElement("div");
        actionsBox.className = "os-ai-actions-box";

        const summary = document.createElement("div");
        summary.className = "os-ai-actions-summary";
        summary.textContent = `待执行操作 (${msg.proposedActions.length}): ${msg.proposedActions
          .map((a) => a.name)
          .join(", ")}`;
        actionsBox.append(summary);

        const btnBar = document.createElement("div");
        btnBar.className = "os-ai-actions-bar";

        const applyBtn = document.createElement("button");
        applyBtn.type = "button";
        applyBtn.className = "os-ai-btn os-ai-btn-primary";
        applyBtn.textContent =
          msg.applyStatus === "applied"
            ? "已应用"
            : msg.applyStatus === "conflict"
              ? "同步修订并重试"
              : msg.applyStatus === "error"
                ? "重试应用"
                : "应用到模型";
        applyBtn.disabled = msg.applyStatus === "applying" || msg.applyStatus === "applied";
        applyBtn.addEventListener("click", () => {
          if (msg.applyStatus === "conflict") {
            void retryMessage(msg.id);
          } else {
            void applyMessageActions(msg.id);
          }
        });
        btnBar.append(applyBtn);

        if (msg.applyStatus === "error" || msg.applyStatus === "conflict") {
          const retryPromptBtn = document.createElement("button");
          retryPromptBtn.type = "button";
          retryPromptBtn.className = "os-ai-btn os-ai-btn-ghost";
          retryPromptBtn.textContent = "重新生成";
          retryPromptBtn.addEventListener("click", () => {
            const prevUser = [...history]
              .reverse()
              .find((m) => m.role === "user" && m.timestamp <= msg.timestamp);
            if (prevUser) {
              void sendPrompt(prevUser.text, { attachScreenshot: Boolean(prevUser.attachment) });
            }
          });
          btnBar.append(retryPromptBtn);
        }

        actionsBox.append(btnBar);

        if (msg.applyMessage) {
          const fb = document.createElement("div");
          fb.className = `os-ai-feedback os-ai-feedback-${msg.applyStatus ?? "idle"}`;
          fb.textContent = msg.applyMessage;
          actionsBox.append(fb);
        }

        item.append(actionsBox);
      }

      historyEl.append(item);
    }
  }

  async function resolveAttachment(shouldAttach: boolean): Promise<ViewportScreenshotAttachment | undefined> {
    if (!shouldAttach || !options.captureViewportScreenshot) return undefined;
    const raw = await options.captureViewportScreenshot();
    if (!raw) return undefined;
    if (typeof raw === "string") {
      return parseDataUrlAttachment(raw);
    }
    return raw;
  }

  async function syncRevision(): Promise<void> {
    try {
      const info = await mcp.syncRevision();
      statusText = `已同步 r${info.revision ?? "—"}`;
    } catch (err) {
      statusText = `同步失败: ${err instanceof Error ? err.message : String(err)}`;
    }
    renderStatus();
  }

  async function sendPrompt(
    promptText: string,
    sendOpts: { attachScreenshot?: boolean } = {},
  ): Promise<AIChatMessage> {
    const cleanText = promptText.trim();
    if (!cleanText) {
      throw new Error("Prompt cannot be empty");
    }

    busy = true;
    statusText = "正在调用 AI…";
    renderStatus();

    const shouldAttach = sendOpts.attachScreenshot ?? attachScreenshot;
    const attachment = await resolveAttachment(shouldAttach);

    const userMsg: AIChatMessage = {
      id: `msg-${seq++}`,
      role: "user",
      text: cleanText,
      timestamp: Date.now(),
      attachment,
    };
    history.push(userMsg);
    renderHistory();

    try {
      const turns = history
        .filter((m) => m.role === "user" || m.role === "assistant")
        .map((m) => ({ role: m.role, text: m.text, attachment: m.attachment }));
      const parsed = await sendProviderChat(config, turns, { fetchImpl });
      const assistantMsg: AIChatMessage = {
        id: `msg-${seq++}`,
        role: "assistant",
        text: parsed.text || "(无文本输出)",
        timestamp: Date.now(),
        proposedActions: parsed.toolCalls.length > 0 ? parsed.toolCalls : undefined,
        applyStatus: parsed.toolCalls.length > 0 ? "idle" : undefined,
      };
      history.push(assistantMsg);
      statusText = parsed.toolCalls.length > 0 ? `生成 ${parsed.toolCalls.length} 个操作` : "完成";
      renderHistory();
      renderStatus();
      return assistantMsg;
    } catch (err) {
      const errMsg: AIChatMessage = {
        id: `msg-${seq++}`,
        role: "system",
        text: `请求失败: ${err instanceof Error ? err.message : String(err)}`,
        timestamp: Date.now(),
      };
      history.push(errMsg);
      statusText = "请求失败";
      renderHistory();
      renderStatus();
      return errMsg;
    } finally {
      busy = false;
      renderStatus();
    }
  }

  async function applyMessageActions(messageId: string): Promise<void> {
    const msg = history.find((m) => m.id === messageId);
    if (!msg || !msg.proposedActions || msg.proposedActions.length === 0) return;

    msg.applyStatus = "applying";
    msg.applyMessage = "正在应用到 MCP…";
    renderHistory();

    const outcome = await mcp.applyActions(msg.proposedActions, { preflightCheck: true });
    if (outcome.ok) {
      msg.applyStatus = "applied";
      msg.applyMessage = `已应用 ${outcome.results.length} 步操作 (r${outcome.actualRevision ?? "—"})`;
      statusText = msg.applyMessage;
      options.onAfterApply?.(outcome.results);
    } else if (outcome.conflict) {
      msg.applyStatus = "conflict";
      msg.conflictExpectedRevision = outcome.expectedRevision;
      msg.conflictActualRevision = outcome.actualRevision;
      msg.applyMessage = outcome.error ?? "检测到修订冲突，已安全回滚。";
      statusText = "修订冲突";
    } else {
      msg.applyStatus = "error";
      msg.applyMessage = outcome.error ?? "应用失败，已安全回滚。";
      statusText = "应用失败";
    }

    renderHistory();
    renderStatus();
  }

  async function retryMessage(messageId: string): Promise<void> {
    await syncRevision();
    await applyMessageActions(messageId);
  }

  // Event listeners
  const onSettingsToggle = () => {
    settingsOpen = !settingsOpen;
    settingsBox.hidden = !settingsOpen;
  };
  const onProviderChange = () => {
    const nextProvider = providerSelect.value as AIProviderId;
    const prevDefaults = AI_PROVIDER_SPECS[config.provider];
    const nextDefaults = AI_PROVIDER_SPECS[nextProvider];
    config = {
      ...config,
      provider: nextProvider,
      baseUrl:
        !config.baseUrl || config.baseUrl === prevDefaults.defaultBaseUrl
          ? nextDefaults.defaultBaseUrl
          : config.baseUrl,
      model:
        !config.model || config.model === prevDefaults.defaultModel
          ? nextDefaults.defaultModel
          : config.model,
    };
    syncInputsFromConfig();
  };
  const onEndpointInput = () => {
    config.baseUrl = endpointInput.value.trim();
  };
  const onModelInput = () => {
    config.model = modelInput.value.trim();
  };
  const onApiKeyInput = () => {
    config.apiKey = apiKeyInput.value;
  };
  const onTempInput = () => {
    const n = Number(tempInput.value);
    if (Number.isFinite(n)) config.temperature = n;
  };
  const onShotToggle = () => {
    attachScreenshot = shotCheckbox.checked;
  };
  const onSendClick = () => {
    const val = promptInput.value.trim();
    if (!val || busy) return;
    promptInput.value = "";
    void sendPrompt(val);
  };
  const onPromptKeydown = (ev: KeyboardEvent) => {
    if ((ev.metaKey || ev.ctrlKey) && ev.key === "Enter") {
      ev.preventDefault();
      onSendClick();
    }
  };
  const onSyncClick = () => {
    void syncRevision();
  };

  settingsToggleBtn.addEventListener("click", onSettingsToggle);
  providerSelect.addEventListener("change", onProviderChange);
  endpointInput.addEventListener("input", onEndpointInput);
  modelInput.addEventListener("input", onModelInput);
  apiKeyInput.addEventListener("input", onApiKeyInput);
  tempInput.addEventListener("input", onTempInput);
  shotCheckbox.addEventListener("change", onShotToggle);
  sendBtn.addEventListener("click", onSendClick);
  promptInput.addEventListener("keydown", onPromptKeydown);
  syncBtn.addEventListener("click", onSyncClick);

  syncInputsFromConfig();
  renderHistory();
  renderStatus();

  return {
    root,
    getConfig: () => ({ ...config }),
    setConfig: (patch: Partial<AIProviderConfig>) => {
      config = { ...config, ...patch };
      syncInputsFromConfig();
    },
    getHistory: () => history.map((m) => ({ ...m })),
    sendPrompt,
    applyMessageActions,
    retryMessage,
    syncRevision,
    dispose: () => {
      settingsToggleBtn.removeEventListener("click", onSettingsToggle);
      providerSelect.removeEventListener("change", onProviderChange);
      endpointInput.removeEventListener("input", onEndpointInput);
      modelInput.removeEventListener("input", onModelInput);
      apiKeyInput.removeEventListener("input", onApiKeyInput);
      tempInput.removeEventListener("input", onTempInput);
      shotCheckbox.removeEventListener("change", onShotToggle);
      sendBtn.removeEventListener("click", onSendClick);
      promptInput.removeEventListener("keydown", onPromptKeydown);
      syncBtn.removeEventListener("click", onSyncClick);
      root.remove();
    },
  };
}

function makeFieldRow(labelText: string, control: HTMLElement): HTMLElement {
  const row = document.createElement("label");
  row.className = "os-ai-field";
  const span = document.createElement("span");
  span.className = "os-ai-field-label";
  span.textContent = labelText;
  row.append(span, control);
  return row;
}

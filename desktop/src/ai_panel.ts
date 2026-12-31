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

export interface MCPToolDefinition {
  name: string;
  description?: string;
  inputSchema: Record<string, unknown>;
}

export const DEFAULT_PART_MCP_TOOLS: readonly MCPToolDefinition[] = [
  {
    name: "create_primitive",
    description:
      "Create 3D solid primitive (box|cylinder|cone|sphere|prism|tube, op=boss|cut). Prefer attach:\"top\"|\"front\" or world coords (worldCenter+size3, min+max, from+to).",
    inputSchema: {
      type: "object",
      required: ["kind"],
      properties: {
        kind: { type: "string", enum: ["box", "cylinder", "cone", "sphere", "prism", "tube"] },
        op: { type: "string", enum: ["boss", "cut"] },
        plane: { type: "string", enum: ["top", "front", "right", "left"] },
        attach: { type: "string", description: "Semantic face: top|bottom|front|back|left|right" },
        offset: { type: "number" },
        center: { type: "array", items: { type: "number" } },
        worldCenter: { type: "array", items: { type: "number" } },
        size3: { type: "array", items: { type: "number" } },
        min: { type: "array", items: { type: "number" } },
        max: { type: "array", items: { type: "number" } },
        from: { type: "array", items: { type: "number" } },
        to: { type: "array", items: { type: "number" } },
        width: { type: "number" },
        height: { type: "number" },
        depth: { type: "number" },
        cornerRadius: { type: "number" },
        radius: { type: "number" },
        diameter: { type: "number" },
        outerRadius: { type: "number" },
        innerRadius: { type: "number" },
        wall: { type: "number" },
        sides: { type: "integer" },
        merge: { type: "boolean" },
        strict: { type: "boolean" },
      },
    },
  },
  {
    name: "create_feature",
    description:
      "Add parametric feature (extrude|revolve|hole|fillet|chamfer|shell|draft|loft|sweep|pipe|rib|pattern|circularPattern|mirror). Use attach, boltCircle/rectGrid, edgeFilter/faceFilter.",
    inputSchema: {
      type: "object",
      required: ["kind"],
      properties: {
        kind: {
          type: "string",
          enum: [
            "extrude",
            "revolve",
            "sweep",
            "pipe",
            "loft",
            "boundary",
            "hole",
            "fillet",
            "chamfer",
            "shell",
            "draft",
            "rib",
            "pattern",
            "circularPattern",
            "mirror",
            "scale",
            "combine",
          ],
        },
        op: { type: "string", enum: ["boss", "cut", "surface"] },
        plane: { type: "string" },
        attach: { type: "string", description: "Semantic face: top|bottom|front|back|left|right" },
        faceTopoId: { type: "string" },
        offset: { type: "number" },
        profile: {
          type: "object",
          properties: {
            kind: { type: "string", enum: ["rect", "circle", "lens", "crescent", "slot", "polygon", "ellipse", "polyline", "spline", "chain"] },
            center: { type: "array", items: { type: "number" } },
            a: { type: "array", items: { type: "number" }, description: "First disk centre for lens or crescent" },
            b: { type: "array", items: { type: "number" }, description: "Second disk centre. A crescent subtracts this disk." },
            radius2: { type: "number", description: "Radius at b, defaults to radius" },
            width: { type: "number" },
            height: { type: "number" },
            length: { type: "number" },
            cornerRadius: { type: "number" },
            radius: { type: "number" },
            diameter: { type: "number" },
            sides: { type: "integer" },
            points: { type: "array", items: { type: "array", items: { type: "number" } } },
            closed: { type: "boolean" },
          },
        },
        depth: { type: "number" },
        draft: { type: "number", description: "Signed taper in degrees, strictly between -45 and 45" },
        targetDatumId: { type: "string", description: "Persistent point, plane or frame ID for a single-direction stop" },
        endCondition: { type: "string" },
        through: { type: "boolean" },
        diameter: { type: "number" },
        standard: { type: "string" },
        size: { type: "string" },
        holeType: { type: "string", enum: ["hole", "counterbore", "countersink", "tap"] },
        center: { type: "array", items: { type: "number" } },
        points: { type: "array", items: { type: "array", items: { type: "number" } } },
        boltCircle: {
          type: "object",
          properties: {
            center: { type: "array", items: { type: "number" } },
            diameter: { type: "number" },
            radius: { type: "number" },
            count: { type: "integer" },
            startAngleDeg: { type: "number" },
          },
        },
        rectGrid: {
          type: "object",
          properties: {
            center: { type: "array", items: { type: "number" } },
            dx: { type: "number" },
            dy: { type: "number" },
            nx: { type: "integer" },
            ny: { type: "integer" },
          },
        },
        radius: { type: "number" },
        distance: { type: "number" },
        thickness: { type: "number" },
        edgeFilter: {
          type: "string",
          enum: ["all", "convex", "concave", "top", "bottom", "front", "back", "left", "right", "vertical"],
        },
        faceFilter: {
          type: "string",
          enum: ["top", "bottom", "front", "back", "left", "right", "side"],
        },
        edgeTopoIds: { type: "array", items: { type: "string" } },
        faceTopoIds: { type: "array", items: { type: "string" } },
        merge: { type: "boolean" },
        strict: { type: "boolean" },
      },
    },
  },
  {
    name: "inspect",
    description:
      "Read summary, numeric views, section_view, mass, faces or a schema example. Use probes [[u,v]] for thickness in one view.",
    inputSchema: {
      type: "object",
      required: ["what"],
      properties: {
        what: {
          type: "string",
          enum: ["summary", "schema", "views", "section_view", "snapshot", "faces", "edges", "features", "sketches", "mass", "check", "profile", "hole_standards", "runtime"],
        },
        kind: { type: "string" },
        view: { type: "string", description: "front, top, side, right, left, back or bottom. Omit for three views." },
        offset: { type: "number", description: "Plane coordinate along view normal in mm" },
        normal: { type: "array", items: { type: "number" } },
        at: { type: "array", items: { type: "number" } },
        probes: { type: "array", items: { type: "array", items: { type: "number" } } },
        mapWidth: { type: "integer", description: "Use 0 for numeric output only" },
        bodyIndex: { type: "integer" },
        featureId: { type: "string" },
        planarOnly: { type: "boolean" },
        limit: { type: "integer" },
      },
    },
  },
  {
    name: "sketch",
    description: "Edit sketches (begin, add_entities, move, add_relation, add_dimension, finish). Try move with preview:true.",
    inputSchema: {
      type: "object",
      required: ["action"],
      properties: {
        action: { type: "string" },
        plane: { type: "string" },
        attach: { type: "string" },
        sketchId: { type: "string" },
        entityId: { type: "string" },
        pointIndex: { type: "integer" },
        point: { type: "array", items: { type: "number" } },
        delta: { type: "array", items: { type: "number" } },
        radius: { type: "number" },
        preview: { type: "boolean" },
        entities: {
          type: "array",
          items: {
            type: "object",
            properties: {
              kind: { type: "string" },
              center: { type: "array", items: { type: "number" } },
              width: { type: "number" },
              height: { type: "number" },
              radius: { type: "number" },
            },
          },
        },
      },
    },
  },
  {
    name: "manage_feature",
    description: "Inspect, update, suppress, reorder, rename, or delete existing features.",
    inputSchema: {
      type: "object",
      required: ["action"],
      properties: {
        action: { type: "string", enum: ["get", "update", "delete", "suppress", "reorder", "rollback", "rename"] },
        featureId: { type: "string" },
        name: { type: "string" },
        params: {
          type: "object",
          properties: {
            depth: { type: "number" },
            radius: { type: "number" },
            distance: { type: "number" },
            thickness: { type: "number" },
            diameter: { type: "number" },
          },
        },
      },
    },
  },
  {
    name: "build_part",
    description: "Atomic batch. Try dryRun:true with inspect:{what:'views'} before commit.",
    inputSchema: {
      type: "object",
      required: ["ops"],
      properties: {
        newPart: { type: "boolean" },
        title: { type: "string" },
        rollbackOnError: { type: "boolean" },
        dryRun: { type: "boolean" },
        inspect: { type: "object", description: "With dryRun only. Same as numeric views or section_view." },
        strict: { type: "boolean", description: "Reject empty cuts and detached merges in every step" },
        ops: {
          type: "array",
          items: {
            type: "object",
            properties: {
              type: { type: "string", enum: ["primitive", "feature", "ref_geom", "manage_feature", "sketch"] },
              kind: { type: "string" },
              params: {
                type: "object",
                properties: {
                  kind: { type: "string" },
                },
              },
            },
          },
        },
      },
    },
  },
  {
    name: "workspace",
    description: "Workspace actions: status, new, undo, redo, set_units, rebuild.",
    inputSchema: {
      type: "object",
      required: ["action"],
      properties: {
        action: { type: "string", enum: ["status", "new", "undo", "redo", "set_units", "rebuild"] },
        docKind: { type: "string", enum: ["part", "assembly", "drawing"] },
        units: { type: "string", enum: ["mm", "cm", "m", "in"] },
        replace: { type: "boolean" },
      },
    },
  },
];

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
  "You are an openSolid parametric 3D CAD assistant (mm units, Y-up: Front=(+X,+Y)/+Z, Top=(+X,-Z)/+Y, Right=(-Z,+Y)/+X, Left=(+Z,+Y)/-X). " +
  "Use the provided native tools (create_primitive, create_feature, inspect, sketch, manage_feature, build_part, workspace) to modify models; if native tools are unavailable, emit a ```json block with {\"actions\":[{\"name\":\"...\",\"arguments\":{...}}]}. " +
  "Prefer semantic attach:\"top\"|\"front\"|\"right\" (auto-flips cuts inward), world coords (box: worldCenter+size3 or min+max; cylinder/tube/cone: from+to), box.cornerRadius, and hole.boltCircle / hole.rectGrid. " +
  "For numeric checks call inspect what=views, then section_view with a plane offset or views with one view and probes [[u,v]]. Read materialDepth for cuts. For unknown arguments use inspect what=schema with kind. " +
  "If a tool returns an error or warning (e.g. cut removed 0 volume, bodyCount increased, unknown field), immediately fix the parameters using the returned Example/bounds hint.";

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

function sanitizeGeminiSchema(schema: Record<string, unknown>): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(schema)) {
    if (k === "additionalProperties" || k === "$schema" || k === "const") {
      continue;
    }
    if (k === "properties" && v && typeof v === "object" && !Array.isArray(v)) {
      const cleanProps: Record<string, unknown> = {};
      for (const [pk, pv] of Object.entries(v as Record<string, unknown>)) {
        if (pv && typeof pv === "object" && !Array.isArray(pv)) {
          const propRec = sanitizeGeminiSchema(pv as Record<string, unknown>);
          if (propRec.type === undefined) {
            propRec.type = "string";
          }
          cleanProps[pk] = propRec;
        }
      }
      out[k] = cleanProps;
    } else if (k === "items" && v && typeof v === "object" && !Array.isArray(v)) {
      const itemRec = sanitizeGeminiSchema(v as Record<string, unknown>);
      if (itemRec.type === undefined) {
        itemRec.type = "object";
      }
      out[k] = itemRec;
    } else {
      out[k] = v;
    }
  }
  if (out.type === undefined && out.enum !== undefined) {
    out.type = "string";
  }
  if (out.type === "array" && out.items === undefined) {
    out.items = { type: "string" };
  }
  if (out.type === "object") {
    const props = out.properties;
    if (!props || typeof props !== "object" || Array.isArray(props) || Object.keys(props).length === 0) {
      out.properties = {
        value: { type: "string", description: "Free-form parameter value" },
      };
    }
  }
  return out;
}

export function buildProviderRequest(
  config: AIProviderConfig,
  messages: ChatTurnInput[],
  options: { systemPrompt?: string; tools?: readonly MCPToolDefinition[] | false } = {},
): NormalizedProviderRequest {
  const provider = config.provider;
  const spec = AI_PROVIDER_SPECS[provider];
  const model = (config.model || spec.defaultModel).trim();
  const apiKey = (config.apiKey ?? "").trim();
  const systemPrompt = (options.systemPrompt ?? config.systemPrompt ?? "").trim();
  const activeTools: readonly MCPToolDefinition[] =
    options.tools === false ? [] : (options.tools ?? DEFAULT_PART_MCP_TOOLS);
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
      const body: Record<string, unknown> = {
        model,
        messages: apiMessages,
        temperature,
        max_tokens: maxTokens,
      };
      if (activeTools.length > 0) {
        body.tools = activeTools.map((t) => ({
          type: "function",
          function: {
            name: t.name,
            description: t.description ?? "",
            parameters: t.inputSchema,
          },
        }));
        body.tool_choice = "auto";
      }
      return {
        provider,
        url,
        method: "POST",
        headers,
        body,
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
      if (activeTools.length > 0) {
        body.tools = activeTools.map((t) => ({
          name: t.name,
          description: t.description ?? "",
          input_schema: t.inputSchema,
        }));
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
      if (activeTools.length > 0) {
        body.tools = [
          {
            functionDeclarations: activeTools.map((t) => ({
              name: t.name,
              description: t.description ?? "",
              parameters: sanitizeGeminiSchema(t.inputSchema),
            })),
          },
        ];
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
      const body: Record<string, unknown> = {
        model,
        messages: apiMessages,
        stream: false,
        options: {
          temperature,
          num_predict: maxTokens,
        },
      };
      if (activeTools.length > 0) {
        body.tools = activeTools.map((t) => ({
          type: "function",
          function: {
            name: t.name,
            description: t.description ?? "",
            parameters: t.inputSchema,
          },
        }));
      }
      return {
        provider,
        url,
        method: "POST",
        headers,
        body,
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
  options: {
    fetchImpl?: typeof fetch;
    systemPrompt?: string;
    tools?: readonly MCPToolDefinition[] | false;
  } = {},
): Promise<ParsedProviderResponse> {
  const fetchFn = options.fetchImpl ?? globalThis.fetch;
  if (!fetchFn) {
    throw new Error("fetch is not available in this environment");
  }
  const req = buildProviderRequest(config, messages, {
    systemPrompt: options.systemPrompt,
    tools: options.tools,
  });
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
  warnings?: string[];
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
  const summaryRec = asRecord(rec.summary);
  const revision =
    typeof rec.revision === "number"
      ? rec.revision
      : typeof summaryRec?.revision === "number"
        ? summaryRec.revision
        : null;
  const actualRevision =
    typeof rec.actualRevision === "number"
      ? rec.actualRevision
      : typeof rec.currentRevision === "number"
        ? rec.currentRevision
        : revision;
  const docId =
    typeof rec.docId === "string"
      ? rec.docId
      : typeof rec.activeDocId === "string"
        ? rec.activeDocId
        : typeof summaryRec?.docId === "string"
          ? summaryRec.docId
          : null;
  const conflict = rec.conflict === true || rec.error === "revision_conflict";
  const message =
    typeof rec.message === "string"
      ? rec.message
      : typeof rec.error === "string"
        ? rec.error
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
   * Lists available MCP tools from the connected server (e.g. `?profile=part`).
   */
  async listTools(): Promise<MCPToolDefinition[]> {
    const resp = await this.postJsonRpc("tools/list", {});
    if (resp.rpcError || resp.httpStatus >= 400) {
      throw new Error(
        resp.rpcError?.message ?? `MCP tools/list failed with HTTP ${resp.httpStatus}`,
      );
    }
    const rec = asRecord(resp.rpcResult);
    const rawTools = Array.isArray(rec?.tools) ? rec.tools : [];
    const out: MCPToolDefinition[] = [];
    for (const item of rawTools) {
      const t = asRecord(item);
      if (!t || typeof t.name !== "string" || !t.name.trim()) continue;
      out.push({
        name: t.name.trim(),
        description: typeof t.description === "string" ? t.description : undefined,
        inputSchema: asRecord(t.inputSchema) ?? { type: "object" },
      });
    }
    return out;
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
      const dataRec = asRecord(toolOut.data);
      const summaryRec = asRecord(dataRec?.summary);
      const rawWarns = Array.isArray(dataRec?.warnings)
        ? dataRec.warnings
        : Array.isArray(summaryRec?.warnings)
          ? summaryRec.warnings
          : [];
      const warnings = rawWarns.filter((w): w is string => typeof w === "string" && w.length > 0);

      return {
        ok: true,
        conflict: false,
        rolledBack: false,
        expectedRevision,
        actualRevision: this.state.revision,
        docId: this.state.docId,
        toolName: name,
        data: toolOut.data,
        warnings: warnings.length > 0 ? warnings : undefined,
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

export interface AutoRepairOutcome {
  ok: boolean;
  conflict: boolean;
  rolledBack: boolean;
  repaired: boolean;
  roundsUsed: number;
  finalActions: MCPToolActionProposal[];
  results: MCPCallResult[];
  warnings: string[];
  expectedRevision: number | null;
  actualRevision: number | null;
  error?: string;
}

export function extractActionableWarnings(results: MCPCallResult[]): string[] {
  const out: string[] = [];
  for (const r of results) {
    for (const w of r.warnings ?? []) {
      const lower = w.toLowerCase();
      if (
        lower.includes("removed 0 volume") ||
        lower.includes("bodycount increased") ||
        lower.includes("unknown field") ||
        lower.includes("does not intersect") ||
        lower.includes("does not touch")
      ) {
        out.push(`${r.toolName}: ${w}`);
      }
    }
  }
  return out;
}

export function isMutatingMCPTool(toolName: string, args?: Record<string, unknown>): boolean {
  const name = toolName.trim().toLowerCase();
  if (name === "inspect" || name === "export") {
    return false;
  }
  const action = typeof args?.action === "string" ? args.action.trim().toLowerCase() : "";
  if (
    name === "workspace" &&
    (action === "" ||
      action === "status" ||
      action === "list_recovery" ||
      action === "save" ||
      action === "switch" ||
      action === "close" ||
      action === "rebuild" ||
      action === "force_rebuild")
  ) {
    return false;
  }
  if (name === "manage_feature" && action === "get") {
    return false;
  }
  const params = args?.params as Record<string, unknown> | undefined;
  const preview = args?.preview === undefined ? params?.preview : args.preview;
  const dryRun = args?.dryRun === undefined ? params?.dryRun : args.dryRun;
  if (name === "build_part" && (dryRun === true || preview === true)) return false;
  if (
    name === "sketch" &&
    ((action === "move" && preview === true) ||
      action === "diagnose" ||
      action === "check_profile" ||
      action === "cancel" ||
      action === "cancel_3d")
  ) {
    return false;
  }
  if (
    name === "assembly" &&
    (action === "inspect" ||
      action === "toolbox_catalog" ||
      action === "interference" ||
      action === "clearance" ||
      action === "hole_alignment" ||
      action === "mass")
  ) {
    return false;
  }
  if (name === "drawing" && action === "inspect") {
    return false;
  }
  return true;
}

function countCommittedMutations(
  actions: MCPToolActionProposal[],
  results: MCPCallResult[],
): number {
  let count = 0;
  for (let i = 0; i < results.length; i++) {
    const r = results[i];
    const act = actions[i];
    if (r?.ok && isMutatingMCPTool(act?.name ?? r.toolName, act?.arguments)) {
      count += 1;
    }
  }
  return count;
}

/**
 * Executes proposed MCP tool actions and, on non-conflict tool errors or geometric
 * anomaly warnings (empty cut / detached merge body / unknown field), feeds the
 * diagnostic back to the AI provider with native tool definitions for up to
 * `maxRepairRounds` (default 2) automatic correction rounds.
 */
export async function executeWithAutoRepair(params: {
  config: AIProviderConfig;
  mcp: MCPBridgeClient;
  turns: ChatTurnInput[];
  actions: MCPToolActionProposal[];
  maxRepairRounds?: number;
  tools?: readonly MCPToolDefinition[] | false;
  fetchImpl?: typeof fetch;
  preflightCheck?: boolean;
}): Promise<AutoRepairOutcome> {
  const maxRounds = Math.min(3, Math.max(0, params.maxRepairRounds ?? 2));
  let currentActions = params.actions;
  const repairTurns: ChatTurnInput[] = [...params.turns];

  let outcome = await params.mcp.applyActions(currentActions, {
    preflightCheck: params.preflightCheck,
  });
  let warnings = extractActionableWarnings(outcome.results);

  if (outcome.conflict) {
    return {
      ok: false,
      conflict: true,
      rolledBack: outcome.rolledBack,
      repaired: false,
      roundsUsed: 0,
      finalActions: currentActions,
      results: outcome.results,
      warnings,
      expectedRevision: outcome.expectedRevision,
      actualRevision: outcome.actualRevision,
      error: outcome.error,
    };
  }

  const undoCommitted = async (
    count: number,
  ): Promise<{ allUndone: boolean; undone: number; lastRevision: number | null; error?: string }> => {
    // applyActions restores its client snapshot on failure. Anchor cleanup to
    // the last confirmed mutation, never to a subsequently edited document.
    const committed = outcome.results.filter((r, i) =>
      r.ok && isMutatingMCPTool(r.toolName, currentActions[i]?.arguments),
    );
    const last = committed.at(-1);
    let lastRevision: number | null = null;
    let undone = 0;
    if (committed.some((r) => r.docId !== last?.docId) ||
        currentActions.slice(0, outcome.results.length).some((a) =>
          (a.name === "build_part" && a.arguments?.newPart === true && isMutatingMCPTool(a.name,a.arguments)) ||
          (a.name === "workspace" && ["new", "open", "switch", "close", "undo", "redo"].includes(String(a.arguments?.action))),
        )) {
      return { allUndone: false, undone, lastRevision, error: "Cannot automatically undo across document or history changes" };
    }
    for (let i = 0; i < count; i++) {
      const undoRes = await params.mcp.callTool(
        "workspace",
        {
          action: "undo",
          ...(last?.docId ? { docId: last.docId } : {}),
          ifRevision: lastRevision ?? last?.actualRevision ?? undefined,
        },
        { guardRevision: false },
      );
      if (!undoRes.ok) {
        return {
          allUndone: false,
          undone,
          lastRevision,
          error: undoRes.error ?? "workspace undo failed",
        };
      }
      undone += 1;
      if (undoRes.actualRevision !== null) {
        lastRevision = undoRes.actualRevision;
      }
    }
    return { allUndone: true, undone, lastRevision };
  };

  let roundsUsed = 0;
  let appliedRepair = false;
  let undoCleanupFailed = false;
  let undoCleanupError: string | undefined;
  let lastKnownPostUndoRev: number | null = null;
  while (roundsUsed < maxRounds && (!outcome.ok || warnings.length > 0)) {
    const attemptNum = roundsUsed + 1;
    const committedMutations = countCommittedMutations(currentActions, outcome.results);
    const feedbackLines: string[] = [
      `Tool execution feedback (attempt ${attemptNum}/${maxRounds}):`,
      `Previous actions: ${JSON.stringify(currentActions)}`,
    ];
    if (!outcome.ok && outcome.error) {
      feedbackLines.push(`Error: ${outcome.error}`);
    }
    if (warnings.length > 0) {
      feedbackLines.push(`Geometry/parameter warnings: ${warnings.join(" | ")}`);
    }
    feedbackLines.push(
      "Fix the parameters or positioning (prefer attach, worldCenter/from..to, boltCircle/rectGrid, or the Example hint above) and call the corrected tool(s).",
    );

    repairTurns.push({ role: "user", text: feedbackLines.join("\n") });
    let repairedResp: ParsedProviderResponse;
    try {
      repairedResp = await sendProviderChat(params.config, repairTurns, {
        fetchImpl: params.fetchImpl,
        tools: params.tools,
      });
    } catch {
      break;
    }

    if (repairedResp.toolCalls.length === 0) {
      break;
    }

    // Undo only the mutating steps committed in the prior attempt before applying corrected actions.
    if (committedMutations > 0) {
      const undoRes = await undoCommitted(committedMutations);
      if (!undoRes.allUndone) {
        if (undoRes.lastRevision !== null) {
          lastKnownPostUndoRev = undoRes.lastRevision;
        }
        undoCleanupFailed = true;
        undoCleanupError = `rollback undo failed (${undoRes.undone}/${committedMutations} undone): ${undoRes.error ?? "unknown error"}`;
        break;
      }
    }

    roundsUsed = attemptNum;
    appliedRepair = true;
    repairTurns.push({
      role: "assistant",
      text: repairedResp.text || JSON.stringify(repairedResp.toolCalls),
    });
    currentActions = repairedResp.toolCalls;
    outcome = await params.mcp.applyActions(currentActions, { preflightCheck: false });
    warnings = extractActionableWarnings(outcome.results);

    if (outcome.conflict) {
      return {
        ok: false,
        conflict: true,
        rolledBack: outcome.rolledBack,
        repaired: false,
        roundsUsed,
        finalActions: currentActions,
        results: outcome.results,
        warnings,
        expectedRevision: outcome.expectedRevision,
        actualRevision: outcome.actualRevision,
        error: outcome.error,
      };
    }
  }

  let finalActualRevision = lastKnownPostUndoRev ?? outcome.actualRevision;
  let finalRolledBack = outcome.rolledBack;
  let finalError = outcome.error;
  if (!outcome.ok && !undoCleanupFailed) {
    const remainingCommitted = countCommittedMutations(currentActions, outcome.results);
    if (remainingCommitted > 0) {
      const undoRes = await undoCommitted(remainingCommitted);
      if (undoRes.lastRevision !== null) {
        finalActualRevision = undoRes.lastRevision;
      }
      if (!undoRes.allUndone) {
        undoCleanupFailed = true;
        undoCleanupError = `rollback undo failed (${undoRes.undone}/${remainingCommitted} undone): ${undoRes.error ?? "unknown error"}`;
      }
    }
  }
  if (undoCleanupFailed) {
    finalRolledBack = false;
    if (finalActualRevision !== null) {
      params.mcp.setRevision(finalActualRevision);
    }
    finalError = finalError ? `${finalError} (${undoCleanupError})` : undoCleanupError;
  }

  return {
    ok: outcome.ok && !undoCleanupFailed,
    conflict: false,
    rolledBack: finalRolledBack,
    repaired: outcome.ok && !undoCleanupFailed && appliedRepair,
    roundsUsed,
    finalActions: currentActions,
    results: outcome.results,
    warnings,
    expectedRevision: outcome.expectedRevision,
    actualRevision: finalActualRevision,
    error: finalError,
  };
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
  tools?: readonly MCPToolDefinition[] | false;
  maxRepairRounds?: number;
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
      const parsed = await sendProviderChat(config, turns, {
        fetchImpl,
        tools: options.tools,
      });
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

    const turns = history
      .filter((m) => m.role === "user" || m.role === "assistant")
      .map((m) => ({ role: m.role, text: m.text, attachment: m.attachment }));

    const outcome = await executeWithAutoRepair({
      config,
      mcp,
      turns,
      actions: msg.proposedActions,
      maxRepairRounds: options.maxRepairRounds ?? 2,
      tools: options.tools,
      fetchImpl,
      preflightCheck: true,
    });
    if (outcome.repaired) {
      msg.proposedActions = outcome.finalActions;
    }
    if (outcome.ok) {
      msg.applyStatus = "applied";
      const repairTag = outcome.repaired ? `（自动纠错 ${outcome.roundsUsed} 轮）` : "";
      const warnTag = outcome.warnings.length > 0 ? ` · 警告: ${outcome.warnings[0]}` : "";
      msg.applyMessage = `已应用 ${outcome.results.length} 步操作${repairTag} (r${outcome.actualRevision ?? "—"})${warnTag}`;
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

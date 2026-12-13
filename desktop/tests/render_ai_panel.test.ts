import { describe, expect, test } from "bun:test";
import * as THREE from "three";
import {
  computeDOFCircleOfConfusion,
  computeExportPixelRatio,
  createDefaultDOFParameters,
  createGroundShadowPlane,
  createPBRMaterial,
  createProceduralStudioGradientTexture,
  createStudioLightRig,
  findPBRMaterialPreset,
  getPBRMaterialPreset,
  listPBRMaterialPresets,
  normalizeDOFParameters,
  PBR_MATERIAL_PRESETS,
  RENDER_EXPORT_PRESETS,
  RenderWorkspaceController,
  resolveExportRenderPlan,
} from "../src/render_workspace";
import {
  buildProviderRequest,
  createAIPanel,
  DEFAULT_MCP_ENDPOINT,
  extractMCPActionsFromText,
  getDefaultProviderConfig,
  MCPBridgeClient,
  normalizeProviderEndpoint,
  parseDataUrlAttachment,
  parseProviderResponse,
  type AIProviderId,
} from "../src/ai_panel";

const SAMPLE_PNG_DATA_URL =
  "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+X2eoAAAAASUVORK5CYII=";

function jsonResponse(body: unknown, status = 200, headers: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json", ...headers },
  });
}

describe("Phase 4.2: Standalone Render Workspace", () => {
  test("PBR material presets cover all 6 required materials and lookup helpers", () => {
    const presets = listPBRMaterialPresets();
    expect(presets.length).toBe(6);
    expect(Object.keys(PBR_MATERIAL_PRESETS).sort()).toEqual([
      "abs_plastic",
      "aluminum",
      "brass",
      "brushed_steel",
      "clear_glass",
      "matte_ceramic",
    ]);

    const brass = getPBRMaterialPreset("brass");
    expect(brass.metalness).toBeGreaterThan(0.9);
    expect(brass.roughness).toBeLessThan(0.3);

    const glass = findPBRMaterialPreset("clear_glass");
    expect(glass).toBeDefined();
    expect(glass!.transmission).toBeGreaterThan(0.8);
    expect(glass!.clearcoat).toBe(1);

    expect(findPBRMaterialPreset("nonexistent")).toBeUndefined();
    expect(() => getPBRMaterialPreset("nonexistent")).toThrow("Unknown PBR material preset");
  });

  test("createPBRMaterial instantiates MeshStandardMaterial and MeshPhysicalMaterial accurately", () => {
    const alu = createPBRMaterial("aluminum");
    expect(alu).toBeInstanceOf(THREE.MeshStandardMaterial);
    expect(alu).not.toBeInstanceOf(THREE.MeshPhysicalMaterial);
    expect(alu.metalness).toBeCloseTo(0.92, 4);
    expect(alu.roughness).toBeCloseTo(0.24, 4);
    alu.dispose();

    const ceramic = createPBRMaterial("matte_ceramic", {
      overrides: { roughness: 0.8, color: "#fafafa" },
    });
    expect(ceramic).toBeInstanceOf(THREE.MeshStandardMaterial);
    expect(ceramic.roughness).toBeCloseTo(0.8, 4);
    expect(ceramic.color.getHexString()).toBe("fafafa");
    ceramic.dispose();

    const abs = createPBRMaterial("abs_plastic");
    expect(abs).toBeInstanceOf(THREE.MeshPhysicalMaterial);
    expect((abs as THREE.MeshPhysicalMaterial).clearcoat).toBeCloseTo(0.35, 4);
    abs.dispose();

    const glass = createPBRMaterial("clear_glass");
    expect(glass).toBeInstanceOf(THREE.MeshPhysicalMaterial);
    const physGlass = glass as THREE.MeshPhysicalMaterial;
    expect(physGlass.transmission).toBeCloseTo(0.92, 4);
    expect(physGlass.ior).toBeCloseTo(1.52, 4);
    expect(physGlass.transparent).toBe(true);
    glass.dispose();

    const forcedStd = createPBRMaterial("abs_plastic", { materialType: "standard" });
    expect(forcedStd).toBeInstanceOf(THREE.MeshStandardMaterial);
    expect(forcedStd).not.toBeInstanceOf(THREE.MeshPhysicalMaterial);
    forcedStd.dispose();
  });

  test("studio light rig, procedural gradient texture, ground shadow plane, and DOF math", () => {
    const rig = createStudioLightRig();
    expect(rig.group.children.length).toBe(4);
    expect(rig.keyLight).toBeInstanceOf(THREE.DirectionalLight);
    expect(rig.fillLight).toBeInstanceOf(THREE.DirectionalLight);
    expect(rig.rimLight).toBeInstanceOf(THREE.DirectionalLight);
    expect(rig.hemiLight).toBeInstanceOf(THREE.HemisphereLight);
    expect(rig.keyLight.castShadow).toBe(true);
    expect(rig.fillLight.castShadow).toBe(false);

    rig.update({
      keyLight: { color: "#ffffff", intensity: 3.1, position: [100, 200, 300], castShadow: true },
    });
    expect(rig.keyLight.intensity).toBeCloseTo(3.1, 4);
    expect(rig.keyLight.position.x).toBe(100);
    rig.dispose();

    const tex = createProceduralStudioGradientTexture({ width: 64, height: 32 });
    expect(tex).toBeInstanceOf(THREE.DataTexture);
    expect(tex.mapping).toBe(THREE.EquirectangularReflectionMapping);
    expect((tex.image as { width: number; height: number; data: Uint8Array }).width).toBe(64);
    expect((tex.image as { width: number; height: number; data: Uint8Array }).data.length).toBe(
      64 * 32 * 4,
    );
    tex.dispose();

    const shadowPlane = createGroundShadowPlane({ enabled: true, yOffset: -12, opacity: 0.4 });
    expect(shadowPlane.mesh.receiveShadow).toBe(true);
    expect(shadowPlane.mesh.visible).toBe(true);
    expect(shadowPlane.mesh.position.y).toBe(-12);
    expect(shadowPlane.mesh.material.opacity).toBeCloseTo(0.4, 4);
    shadowPlane.setEnabled(false);
    expect(shadowPlane.mesh.visible).toBe(false);
    shadowPlane.setYOffset(-25);
    expect(shadowPlane.mesh.position.y).toBe(-25);
    shadowPlane.dispose();

    const defaultDof = createDefaultDOFParameters();
    expect(defaultDof.enabled).toBe(false);
    expect(computeDOFCircleOfConfusion(defaultDof, 400)).toBe(0);

    const activeDof = normalizeDOFParameters({
      enabled: true,
      focusDistance: 200,
      aperture: 2.8,
      focalLength: 50,
    });
    expect(computeDOFCircleOfConfusion(activeDof, 200)).toBeCloseTo(0, 6);
    expect(computeDOFCircleOfConfusion(activeDof, 450)).toBeGreaterThan(0);
  });

  test("1080p and 4K PNG/WebP export presets and pixel-ratio calculations", () => {
    expect(RENDER_EXPORT_PRESETS["1080p"].width).toBe(1920);
    expect(RENDER_EXPORT_PRESETS["1080p"].height).toBe(1080);
    expect(RENDER_EXPORT_PRESETS["4k"].width).toBe(3840);
    expect(RENDER_EXPORT_PRESETS["4k"].height).toBe(2160);

    const plan1080 = resolveExportRenderPlan({ preset: "1080p", format: "png" });
    expect(plan1080.physicalWidth).toBe(1920);
    expect(plan1080.physicalHeight).toBe(1080);
    expect(plan1080.mimeType).toBe("image/png");
    expect(plan1080.quality).toBe(1);
    expect(plan1080.pixelRatio).toBe(1);

    const plan4kWebp = resolveExportRenderPlan({
      preset: "4k",
      format: "webp",
      quality: 0.85,
      baseLogicalWidth: 1920,
      baseLogicalHeight: 1080,
    });
    expect(plan4kWebp.physicalWidth).toBe(3840);
    expect(plan4kWebp.physicalHeight).toBe(2160);
    expect(plan4kWebp.logicalWidth).toBe(1920);
    expect(plan4kWebp.logicalHeight).toBe(1080);
    expect(plan4kWebp.pixelRatio).toBe(2);
    expect(plan4kWebp.mimeType).toBe("image/webp");
    expect(plan4kWebp.quality).toBeCloseTo(0.85, 4);

    // Respects GPU maxTextureSize cap while preserving 16:9 aspect ratio
    const capped = computeExportPixelRatio(3840, 2160, { maxTextureSize: 2048 });
    expect(capped.physicalWidth).toBe(2048);
    expect(capped.physicalHeight).toBe(1152);
    expect(capped.aspectRatio).toBeCloseTo(16 / 9, 2);
  });

  test("RenderWorkspaceController attaches to scene/camera, overrides materials, and restores cleanly on detach", () => {
    const scene = new THREE.Scene();
    const camera = new THREE.PerspectiveCamera(45, 16 / 9, 0.1, 2000);
    const originalMat = new THREE.MeshBasicMaterial({ color: "#112233" });
    const geom = new THREE.BoxGeometry(10, 10, 10);
    const mesh = new THREE.Mesh(geom, originalMat);
    scene.add(mesh);

    const controller = new RenderWorkspaceController();
    controller.attach({ scene, camera, targetMeshes: [mesh], groundY: -5 });
    expect(controller.isAttached()).toBe(true);
    expect(scene.children.some((c) => c.name === "render-studio-light-rig")).toBe(true);
    expect(scene.children.some((c) => c.name === "render-ground-shadow-plane")).toBe(true);

    const brassMat = controller.applyMaterialPreset("brass");
    expect(mesh.material).toBe(brassMat);
    expect(controller.getState().preset).toBe("brass");

    controller.setDOF({ enabled: true, focusDistance: 320 });
    expect(camera.focus).toBe(320);

    controller.detach();
    expect(controller.isAttached()).toBe(false);
    expect(mesh.material).toBe(originalMat);
    expect(scene.children.some((c) => c.name === "render-studio-light-rig")).toBe(false);
    expect(scene.children.some((c) => c.name === "render-ground-shadow-plane")).toBe(false);

    geom.dispose();
    originalMat.dispose();
  });
});

describe("Phase 4.3: AI Provider Adapters & Local MCP Bridge", () => {
  test("endpoint normalization handles bare hosts, version prefixes, and full paths for all 4 providers", () => {
    expect(normalizeProviderEndpoint("openai")).toBe("https://api.openai.com/v1/chat/completions");
    expect(normalizeProviderEndpoint("openai", "https://proxy.example.com/")).toBe(
      "https://proxy.example.com/v1/chat/completions",
    );
    expect(normalizeProviderEndpoint("openai", "https://proxy.example.com/v1")).toBe(
      "https://proxy.example.com/v1/chat/completions",
    );
    expect(
      normalizeProviderEndpoint("openai", "https://proxy.example.com/v1/chat/completions"),
    ).toBe("https://proxy.example.com/v1/chat/completions");

    expect(normalizeProviderEndpoint("anthropic")).toBe("https://api.anthropic.com/v1/messages");
    expect(normalizeProviderEndpoint("anthropic", "https://claude-gw.local/v1/")).toBe(
      "https://claude-gw.local/v1/messages",
    );

    expect(normalizeProviderEndpoint("gemini", undefined, "gemini-2.5-pro")).toBe(
      "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-pro:generateContent",
    );
    expect(
      normalizeProviderEndpoint("gemini", "https://generativelanguage.googleapis.com/v1beta", "gemini-2.5-flash"),
    ).toBe(
      "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash:generateContent",
    );

    expect(normalizeProviderEndpoint("ollama")).toBe("http://127.0.0.1:11434/api/chat");
    expect(normalizeProviderEndpoint("ollama", "http://localhost:11434/api")).toBe(
      "http://localhost:11434/api/chat",
    );
  });

  test("request payload builders produce valid payloads & image attachments for all 4 providers", () => {
    const attachment = parseDataUrlAttachment(SAMPLE_PNG_DATA_URL, { width: 1920, height: 1080 });
    const turns = [{ role: "user" as const, text: "Create a 40x20x10 flange", attachment }];

    // OpenAI
    const openaiReq = buildProviderRequest(
      { ...getDefaultProviderConfig("openai"), apiKey: "sk-test" },
      turns,
    );
    expect(openaiReq.headers.Authorization).toBe("Bearer sk-test");
    const openaiMsgs = openaiReq.body.messages as Array<Record<string, unknown>>;
    expect(openaiMsgs[0]?.role).toBe("system");
    expect(Array.isArray(openaiMsgs[1]?.content)).toBe(true);

    // Anthropic
    const anthReq = buildProviderRequest(
      { ...getDefaultProviderConfig("anthropic"), apiKey: "ant-key" },
      turns,
    );
    expect(anthReq.headers["x-api-key"]).toBe("ant-key");
    expect(anthReq.headers["anthropic-version"]).toBe("2023-06-01");
    expect(typeof anthReq.body.system).toBe("string");
    const anthMsgs = anthReq.body.messages as Array<{ content: Array<Record<string, unknown>> }>;
    expect(anthMsgs[0]?.content[0]?.type).toBe("image");

    // Gemini
    const gemReq = buildProviderRequest(
      { ...getDefaultProviderConfig("gemini"), apiKey: "gem-key" },
      turns,
    );
    expect(gemReq.headers["x-goog-api-key"]).toBe("gem-key");
    const contents = gemReq.body.contents as Array<{ parts: Array<Record<string, unknown>> }>;
    expect(contents[0]?.parts[1]?.inlineData).toEqual({
      mimeType: "image/png",
      data: attachment.base64,
    });

    // Ollama
    const ollamaReq = buildProviderRequest(getDefaultProviderConfig("ollama"), turns);
    expect(ollamaReq.body.stream).toBe(false);
    const ollamaMsgs = ollamaReq.body.messages as Array<Record<string, unknown>>;
    expect(ollamaMsgs[1]?.images).toEqual([attachment.base64]);
  });

  test("response parsers extract text, usage, and MCP actions across all 4 providers", () => {
    const openaiParsed = parseProviderResponse("openai", {
      model: "gpt-4.1-mini",
      choices: [
        {
          finish_reason: "stop",
          message: {
            content:
              'Creating base box.\n```json\n{"actions":[{"name":"create_primitive","arguments":{"kind":"box","width":50,"height":30,"depth":10}}]}\n```',
          },
        },
      ],
      usage: { prompt_tokens: 120, completion_tokens: 45, total_tokens: 165 },
    });
    expect(openaiParsed.text).toContain("Creating base box");
    expect(openaiParsed.toolCalls.length).toBe(1);
    expect(openaiParsed.toolCalls[0]?.name).toBe("create_primitive");
    expect(openaiParsed.usage?.totalTokens).toBe(165);

    const anthParsed = parseProviderResponse("anthropic", {
      model: "claude-sonnet-4-20250514",
      stop_reason: "tool_use",
      content: [
        { type: "text", text: "Adding fillet." },
        { type: "tool_use", name: "create_feature", input: { kind: "fillet", radius: 2 } },
      ],
      usage: { input_tokens: 80, output_tokens: 30 },
    });
    expect(anthParsed.text).toBe("Adding fillet.");
    expect(anthParsed.toolCalls[0]).toEqual({
      name: "create_feature",
      arguments: { kind: "fillet", radius: 2 },
    });
    expect(anthParsed.usage?.totalTokens).toBe(110);

    const gemParsed = parseProviderResponse("gemini", {
      modelVersion: "gemini-2.5-flash",
      candidates: [
        {
          finishReason: "STOP",
          content: {
            parts: [
              { text: "Sketching circle." },
              { functionCall: { name: "sketch", args: { kind: "circle", radius: 15 } } },
            ],
          },
        },
      ],
      usageMetadata: { promptTokenCount: 50, candidatesTokenCount: 20, totalTokenCount: 70 },
    });
    expect(gemParsed.text).toBe("Sketching circle.");
    expect(gemParsed.toolCalls[0]?.name).toBe("sketch");
    expect(gemParsed.usage?.totalTokens).toBe(70);

    const ollamaParsed = parseProviderResponse("ollama", {
      model: "qwen2.5-coder:14b",
      done_reason: "stop",
      message: {
        role: "assistant",
        content: '```json\n{"name":"inspect","arguments":{"what":"mass"}}\n```',
      },
      prompt_eval_count: 40,
      eval_count: 25,
    });
    expect(ollamaParsed.toolCalls[0]?.name).toBe("inspect");
    expect(ollamaParsed.usage?.totalTokens).toBe(65);

    const providers: AIProviderId[] = ["openai", "anthropic", "gemini", "ollama"];
    for (const p of providers) {
      expect(() => parseProviderResponse(p, { error: { message: "boom" } })).toThrow(
        `${p} API error: boom`,
      );
    }

    expect(extractMCPActionsFromText("no json here")).toEqual([]);
  });

  test("MCPBridgeClient tracks ifRevision, detects stale-revision conflicts, and safely rolls back", async () => {
    const calls: Array<{ url: string; method: string; args: Record<string, unknown> }> = [];
    let serverRev = 3;
    let mode: "ok" | "preflight_stale" | "server_409" | "step2_conflict" = "ok";

    const mockFetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      const body = JSON.parse(String(init?.body ?? "{}")) as {
        params: { name: string; arguments: Record<string, unknown> };
      };
      calls.push({ url, method: body.params.name, args: body.params.arguments });

      if (body.params.name === "inspect") {
        const reportedRev = mode === "preflight_stale" ? 7 : serverRev;
        return jsonResponse({
          jsonrpc: "2.0",
          id: 1,
          result: {
            structuredContent: { docId: "doc-part-1", revision: reportedRev },
          },
        });
      }

      if (mode === "server_409") {
        return jsonResponse(
          {
            jsonrpc: "2.0",
            id: 2,
            error: {
              code: -32009,
              message: "stale revision: expected 4, got 9",
              data: { conflict: true, actualRevision: 9, docId: "doc-part-1" },
            },
          },
          409,
        );
      }

      if (mode === "step2_conflict" && body.params.name === "create_feature") {
        return jsonResponse({
          jsonrpc: "2.0",
          id: 3,
          result: {
            isError: true,
            structuredContent: {
              conflict: true,
              actualRevision: 12,
              error: "revision mismatch during feature build",
            },
          },
        });
      }

      serverRev += 1;
      return jsonResponse(
        {
          jsonrpc: "2.0",
          id: 4,
          result: {
            structuredContent: {
              docId: "doc-part-1",
              revision: serverRev,
              createdId: "feat-1",
            },
          },
        },
        200,
        { "Mcp-Session-Id": "sess-123" },
      );
    }) as unknown as typeof fetch;

    const rollbacks: number[] = [];
    const client = new MCPBridgeClient({
      fetchImpl: mockFetch,
      onConflictRollback: (s) => {
        if (s.revision !== null) rollbacks.push(s.revision);
      },
    });

    expect(client.getState().endpoint).toBe(DEFAULT_MCP_ENDPOINT);

    // 1. Sync initial revision r3
    const synced = await client.syncRevision();
    expect(synced).toEqual({ docId: "doc-part-1", revision: 3 });

    // 2. Normal mutation passes ifRevision=3 and advances to r4
    const resOk = await client.callTool("create_primitive", { kind: "box", width: 20 });
    expect(resOk.ok).toBe(true);
    expect(resOk.conflict).toBe(false);
    expect(resOk.actualRevision).toBe(4);
    expect(calls.at(-1)?.url).toBe(DEFAULT_MCP_ENDPOINT);
    expect(calls.at(-1)?.args.ifRevision).toBe(3);
    expect(client.getState().revision).toBe(4);
    expect(client.getState().sessionId).toBe("sess-123");

    // 3. Preflight stale-revision conflict skips mutation & rolls back safely to r4
    mode = "preflight_stale";
    const callCountBefore = calls.length;
    const resPreflight = await client.callTool(
      "create_feature",
      { kind: "fillet", radius: 2 },
      { preflightCheck: true },
    );
    expect(resPreflight.ok).toBe(false);
    expect(resPreflight.conflict).toBe(true);
    expect(resPreflight.rolledBack).toBe(true);
    expect(resPreflight.expectedRevision).toBe(4);
    expect(resPreflight.actualRevision).toBe(7);
    expect(resPreflight.error).toContain("r4");
    expect(resPreflight.error).toContain("r7");
    // Only inspect was sent, no mutation call
    expect(calls.length).toBe(callCountBefore + 1);
    expect(calls.at(-1)?.method).toBe("inspect");
    expect(client.getState().revision).toBe(4);

    // 4. Server 409 conflict rolls back safely to r4
    mode = "server_409";
    const res409 = await client.callTool("create_feature", { kind: "chamfer", distance: 1 });
    expect(res409.ok).toBe(false);
    expect(res409.conflict).toBe(true);
    expect(res409.rolledBack).toBe(true);
    expect(res409.actualRevision).toBe(9);
    expect(client.getState().revision).toBe(4);

    // 5. Batch applyActions rolls back client tracked state to r4 if step 2 conflicts
    mode = "step2_conflict";
    const batch = await client.applyActions([
      { name: "create_primitive", arguments: { kind: "cylinder", radius: 5 } },
      { name: "create_feature", arguments: { kind: "fillet", radius: 1 } },
    ]);
    expect(batch.ok).toBe(false);
    expect(batch.conflict).toBe(true);
    expect(batch.rolledBack).toBe(true);
    expect(batch.results.length).toBe(2);
    expect(client.getState().revision).toBe(4);
    expect(rollbacks.length).toBeGreaterThanOrEqual(3);
  });

  test("createAIPanel attaches screenshot hook, renders history, and handles sync-and-retry recovery", async () => {
    const restoreDom = installMinimalDomStub();
    try {
      let mcpRev = 1;
      let forceConflict = true;

      const fetchStub = (async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = typeof input === "string" ? input : input.toString();
        if (url === DEFAULT_MCP_ENDPOINT) {
          const body = JSON.parse(String(init?.body ?? "{}")) as {
            params: { name: string; arguments: Record<string, unknown> };
          };
          if (body.params.name === "inspect") {
            return jsonResponse({
              jsonrpc: "2.0",
              id: 1,
              result: { structuredContent: { docId: "doc-ui", revision: mcpRev } },
            });
          }
          if (forceConflict) {
            forceConflict = false;
            mcpRev = 2; // Simulate concurrent external edit before apply
            return jsonResponse(
              {
                jsonrpc: "2.0",
                id: 2,
                error: { code: -32009, message: "stale revision", data: { actualRevision: 2 } },
              },
              409,
            );
          }
          mcpRev += 1;
          return jsonResponse({
            jsonrpc: "2.0",
            id: 3,
            result: { structuredContent: { docId: "doc-ui", revision: mcpRev } },
          });
        }

        // OpenAI provider mock
        return jsonResponse({
          model: "gpt-4.1-mini",
          choices: [
            {
              finish_reason: "stop",
              message: {
                content:
                  '```json\n{"actions":[{"name":"create_primitive","arguments":{"kind":"box"}}]}\n```',
              },
            },
          ],
        });
      }) as unknown as typeof fetch;

      const container = document.createElement("div");
      const panel = createAIPanel({
        container,
        initialConfig: { provider: "openai", apiKey: "sk-ui" },
        fetchImpl: fetchStub,
        captureViewportScreenshot: () => SAMPLE_PNG_DATA_URL,
      });

      await panel.syncRevision();
      const assistantMsg = await panel.sendPrompt("Make a box", { attachScreenshot: true });
      expect(assistantMsg.proposedActions?.length).toBe(1);
      expect(panel.getHistory()[0]?.attachment?.mimeType).toBe("image/png");

      // First apply hits 409 conflict
      await panel.applyMessageActions(assistantMsg.id);
      const afterConflict = panel.getHistory().find((m) => m.id === assistantMsg.id);
      expect(afterConflict?.applyStatus).toBe("conflict");
      expect(afterConflict?.applyMessage).toContain("修订冲突");

      // Sync & retry succeeds and advances revision to 3
      await panel.retryMessage(assistantMsg.id);
      const afterRetry = panel.getHistory().find((m) => m.id === assistantMsg.id);
      expect(afterRetry?.applyStatus).toBe("applied");
      expect(afterRetry?.applyMessage).toContain("r3");

      panel.dispose();
    } finally {
      restoreDom();
    }
  });
});

/**
 * Minimal DOM stub so `createAIPanel` can be exercised directly under Bun without browser/jsdom.
 */
function installMinimalDomStub(): () => void {
  const prevDoc = (globalThis as { document?: unknown }).document;

  class StubElement {
    tagName: string;
    className = "";
    textContent = "";
    value = "";
    type = "";
    placeholder = "";
    title = "";
    rows = 2;
    step = "";
    min = "";
    max = "";
    disabled = false;
    checked = false;
    hidden = false;
    dataset: Record<string, string> = {};
    attributes = new Map<string, string>();
    children: StubElement[] = [];
    parent: StubElement | null = null;
    listeners = new Map<string, Array<(ev: unknown) => void>>();

    constructor(tag: string) {
      this.tagName = tag.toUpperCase();
    }
    setAttribute(k: string, v: string) {
      this.attributes.set(k, v);
    }
    append(...nodes: StubElement[]) {
      for (const n of nodes) {
        n.parent = this;
        this.children.push(n);
      }
    }
    replaceChildren(...nodes: StubElement[]) {
      this.children = [];
      this.append(...nodes);
    }
    remove() {
      if (!this.parent) return;
      this.parent.children = this.parent.children.filter((c) => c !== this);
      this.parent = null;
    }
    addEventListener(ev: string, fn: (e: unknown) => void) {
      const list = this.listeners.get(ev) ?? [];
      list.push(fn);
      this.listeners.set(ev, list);
    }
    removeEventListener(ev: string, fn: (e: unknown) => void) {
      const list = this.listeners.get(ev) ?? [];
      this.listeners.set(
        ev,
        list.filter((f) => f !== fn),
      );
    }
  }

  (globalThis as { document: unknown }).document = {
    createElement: (tag: string) => new StubElement(tag),
  };

  return () => {
    if (prevDoc === undefined) {
      delete (globalThis as { document?: unknown }).document;
    } else {
      (globalThis as { document?: unknown }).document = prevDoc;
    }
  };
}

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
  DEFAULT_PART_MCP_TOOLS,
  executeWithAutoRepair,
  extractActionableWarnings,
  extractMCPActionsFromText,
  getDefaultProviderConfig,
  isMutatingMCPTool,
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

  test("native function-calling tool schemas are emitted for all 4 providers and can be opted out", () => {
    const turns = [{ role: "user" as const, text: "Create a flange with 6 bolt holes" }];

    const openaiReq = buildProviderRequest(getDefaultProviderConfig("openai"), turns);
    expect(Array.isArray(openaiReq.body.tools)).toBe(true);
    expect((openaiReq.body.tools as unknown[]).length).toBe(DEFAULT_PART_MCP_TOOLS.length);
    expect(openaiReq.body.tool_choice).toBe("auto");

    const anthReq = buildProviderRequest(getDefaultProviderConfig("anthropic"), turns);
    const anthTools = anthReq.body.tools as Array<Record<string, unknown>>;
    expect(anthTools.length).toBe(DEFAULT_PART_MCP_TOOLS.length);
    expect(anthTools[0]?.input_schema).toBeDefined();

    const gemReq = buildProviderRequest(getDefaultProviderConfig("gemini"), turns);
    const gemTools = gemReq.body.tools as Array<{ functionDeclarations: Array<Record<string, unknown>> }>;
    expect(gemTools[0]?.functionDeclarations.length).toBe(DEFAULT_PART_MCP_TOOLS.length);

    const ollamaReq = buildProviderRequest(getDefaultProviderConfig("ollama"), turns);
    expect((ollamaReq.body.tools as unknown[]).length).toBe(DEFAULT_PART_MCP_TOOLS.length);

    const noToolsReq = buildProviderRequest(getDefaultProviderConfig("openai"), turns, { tools: false });
    expect(noToolsReq.body.tools).toBeUndefined();
  });

  test("MCPBridgeClient.listTools and executeWithAutoRepair self-correct tool errors and empty-cut warnings", async () => {
    let rev = 1;
    const mcpCalls: Array<{ method: string; name?: string; args?: Record<string, unknown> }> = [];
    const providerPayloads: Array<Record<string, unknown>> = [];
    let providerRound = 0;

    const mockFetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      const body = JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>;

      if (url === DEFAULT_MCP_ENDPOINT) {
        const rpcMethod = String(body.method ?? "");
        const params = (body.params ?? {}) as { name?: string; arguments?: Record<string, unknown> };
        mcpCalls.push({ method: rpcMethod, name: params.name, args: params.arguments });

        if (rpcMethod === "tools/list") {
          return jsonResponse({
            jsonrpc: "2.0",
            id: body.id,
            result: {
              tools: [
                {
                  name: "create_primitive",
                  description: "3D solid primitive",
                  inputSchema: { type: "object", required: ["kind"] },
                },
              ],
            },
          });
        }

        // Round 1 error: missing height/depth triggers JIT Example
        if (params.name === "create_primitive" && params.arguments?.width === 50 && !params.arguments?.depth) {
          return jsonResponse({
            jsonrpc: "2.0",
            id: body.id,
            result: {
              isError: true,
              content: [
                {
                  type: "text",
                  text: 'box requires width>0, height>0, depth>0\nExample: {"kind":"box","plane":"top","width":100,"height":60,"depth":12}',
                },
              ],
            },
          });
        }

        // Round 1 warning: empty cut triggers undo + provider repair
        if (params.name === "create_feature" && params.arguments?.offset === 99) {
          rev += 1;
          return jsonResponse({
            jsonrpc: "2.0",
            id: body.id,
            result: {
              content: [
                {
                  type: "text",
                  text: JSON.stringify({
                    docId: "doc-1",
                    revision: rev,
                    volume: 12000,
                    deltaVolume: 0,
                    warnings: ["cut removed 0 volume: profile does not intersect solid"],
                  }),
                },
              ],
            },
          });
        }

        // Undo or repaired call succeeds cleanly
        rev += 1;
        return jsonResponse({
          jsonrpc: "2.0",
          id: body.id,
          result: {
            content: [
              {
                type: "text",
                text: JSON.stringify({
                  docId: "doc-1",
                  revision: rev,
                  volume: 10000,
                  deltaVolume: -2000,
                }),
              },
            ],
          },
        });
      }

      // OpenAI provider mock returning native tool_calls
      providerPayloads.push(body);
      providerRound += 1;
      if (providerRound === 1) {
        return jsonResponse({
          model: "gpt-4.1-mini",
          choices: [
            {
              finish_reason: "tool_calls",
              message: {
                content: "",
                tool_calls: [
                  {
                    type: "function",
                    function: {
                      name: "create_primitive",
                      arguments: JSON.stringify({ kind: "box", width: 50, height: 30, depth: 10 }),
                    },
                  },
                ],
              },
            },
          ],
        });
      }
      return jsonResponse({
        model: "gpt-4.1-mini",
        choices: [
          {
            finish_reason: "tool_calls",
            message: {
              content: "",
              tool_calls: [
                {
                  type: "function",
                  function: {
                    name: "create_feature",
                    arguments: JSON.stringify({ kind: "hole", attach: "top", diameter: 8, through: true }),
                  },
                },
              ],
            },
          },
        ],
      });
    }) as unknown as typeof fetch;

    const client = new MCPBridgeClient({ fetchImpl: mockFetch, initialDocId: "doc-1", initialRevision: 1 });
    const listed = await client.listTools();
    expect(listed.length).toBe(1);
    expect(listed[0]?.name).toBe("create_primitive");

    // 1. Error self-correction round
    const errRepair = await executeWithAutoRepair({
      config: { ...getDefaultProviderConfig("openai"), apiKey: "sk-test" },
      mcp: client,
      turns: [{ role: "user", text: "Make a 50x30x10 box" }],
      actions: [{ name: "create_primitive", arguments: { kind: "box", width: 50 } }],
      fetchImpl: mockFetch,
    });
    expect(errRepair.ok).toBe(true);
    expect(errRepair.repaired).toBe(true);
    expect(errRepair.roundsUsed).toBe(1);
    expect(errRepair.finalActions[0]?.arguments.depth).toBe(10);
    // Provider received native tools in the repair request
    expect(Array.isArray(providerPayloads[0]?.tools)).toBe(true);

    // 2. Geometric empty-cut warning triggers undo + repair
    const warnRepair = await executeWithAutoRepair({
      config: { ...getDefaultProviderConfig("openai"), apiKey: "sk-test" },
      mcp: client,
      turns: [{ role: "user", text: "Drill an 8mm through hole on top" }],
      actions: [{ name: "create_feature", arguments: { kind: "hole", offset: 99, diameter: 8 } }],
      fetchImpl: mockFetch,
    });
    expect(warnRepair.ok).toBe(true);
    expect(warnRepair.repaired).toBe(true);
    expect(warnRepair.roundsUsed).toBe(1);
    expect(warnRepair.warnings).toEqual([]);
    expect(mcpCalls.some((c) => c.name === "workspace" && c.args?.action === "undo")).toBe(true);
    expect(warnRepair.finalActions[0]?.arguments.attach).toBe("top");

    expect(
      extractActionableWarnings([
        {
          ok: true,
          conflict: false,
          rolledBack: false,
          expectedRevision: 1,
          actualRevision: 2,
          docId: "doc-1",
          toolName: "create_primitive",
          warnings: ["merge=true but bodyCount increased (1->2): new geometry does not touch existing solid"],
        },
      ]).length,
    ).toBe(1);
  });

  test("executeWithAutoRepair undoes only mutating calls, handles partial batch failures, and does not undo if repair aborts", async () => {
    expect(isMutatingMCPTool("inspect", { what: "summary" })).toBe(false);
    expect(isMutatingMCPTool("workspace", { action: "status" })).toBe(false);
    expect(isMutatingMCPTool("workspace", { action: "undo" })).toBe(true);
    expect(isMutatingMCPTool("create_primitive", { kind: "box" })).toBe(true);

    // Case A: Mixed batch [inspect, create_feature(empty cut)] -> undo called ONLY ONCE (not twice!)
    let rev = 10;
    const undoCallsA: Array<Record<string, unknown>> = [];
    const mockFetchA = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      const body = JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>;
      if (url === DEFAULT_MCP_ENDPOINT) {
        const params = (body.params ?? {}) as { name?: string; arguments?: Record<string, unknown> };
        if (params.name === "inspect") {
          return jsonResponse({
            jsonrpc: "2.0",
            id: body.id,
            result: { content: [{ type: "text", text: JSON.stringify({ docId: "doc-a", revision: rev }) }] },
          });
        }
        if (params.name === "workspace" && params.arguments?.action === "undo") {
          undoCallsA.push(params.arguments);
          rev -= 1;
          return jsonResponse({
            jsonrpc: "2.0",
            id: body.id,
            result: { content: [{ type: "text", text: JSON.stringify({ docId: "doc-a", revision: rev }) }] },
          });
        }
        if (params.name === "create_feature" && params.arguments?.offset === 99) {
          rev += 1;
          return jsonResponse({
            jsonrpc: "2.0",
            id: body.id,
            result: {
              content: [
                {
                  type: "text",
                  text: JSON.stringify({
                    docId: "doc-a",
                    revision: rev,
                    warnings: ["cut removed 0 volume: profile does not intersect solid"],
                  }),
                },
              ],
            },
          });
        }
        rev += 1;
        return jsonResponse({
          jsonrpc: "2.0",
          id: body.id,
          result: { content: [{ type: "text", text: JSON.stringify({ docId: "doc-a", revision: rev }) }] },
        });
      }
      return jsonResponse({
        model: "gpt-4.1-mini",
        choices: [
          {
            finish_reason: "tool_calls",
            message: {
              content: "",
              tool_calls: [
                {
                  type: "function",
                  function: {
                    name: "create_feature",
                    arguments: JSON.stringify({ kind: "hole", attach: "top", diameter: 8, through: true }),
                  },
                },
              ],
            },
          },
        ],
      });
    }) as unknown as typeof fetch;

    const clientA = new MCPBridgeClient({ fetchImpl: mockFetchA, initialDocId: "doc-a", initialRevision: 10 });
    const mixedRes = await executeWithAutoRepair({
      config: { ...getDefaultProviderConfig("openai"), apiKey: "sk-test" },
      mcp: clientA,
      turns: [{ role: "user", text: "Inspect then drill hole" }],
      actions: [
        { name: "inspect", arguments: { what: "summary" } },
        { name: "create_feature", arguments: { kind: "hole", offset: 99, diameter: 8 } },
      ],
      fetchImpl: mockFetchA,
    });
    expect(mixedRes.ok).toBe(true);
    expect(mixedRes.repaired).toBe(true);
    expect(undoCallsA.length).toBe(1);
    expect(undoCallsA[0]?.ifRevision).toBe(11);
    expect(undoCallsA[0]?.docId).toBe("doc-a");

    // Case B: Partial batch failure [create_primitive(ok), create_feature(fail)] -> undoes committed step 0 before re-applying
    let revB = 1;
    let undoCountB = 0;
    const mockFetchB = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      const body = JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>;
      if (url === DEFAULT_MCP_ENDPOINT) {
        const params = (body.params ?? {}) as { name?: string; arguments?: Record<string, unknown> };
        if (params.name === "workspace" && params.arguments?.action === "undo") {
          undoCountB += 1;
          revB -= 1;
          return jsonResponse({
            jsonrpc: "2.0",
            id: body.id,
            result: { content: [{ type: "text", text: JSON.stringify({ docId: "doc-b", revision: revB }) }] },
          });
        }
        if (params.name === "create_feature" && params.arguments?.edgeFilter === "bad") {
          return jsonResponse({
            jsonrpc: "2.0",
            id: body.id,
            result: { isError: true, content: [{ type: "text", text: "no edges matched" }] },
          });
        }
        revB += 1;
        return jsonResponse({
          jsonrpc: "2.0",
          id: body.id,
          result: { content: [{ type: "text", text: JSON.stringify({ docId: "doc-b", revision: revB }) }] },
        });
      }
      return jsonResponse({
        model: "gpt-4.1-mini",
        choices: [
          {
            finish_reason: "tool_calls",
            message: {
              content: "",
              tool_calls: [
                {
                  type: "function",
                  function: {
                    name: "create_primitive",
                    arguments: JSON.stringify({ kind: "box", width: 50, height: 30, depth: 10 }),
                  },
                },
                {
                  type: "function",
                  function: {
                    name: "create_feature",
                    arguments: JSON.stringify({ kind: "fillet", radius: 2, edgeFilter: "top" }),
                  },
                },
              ],
            },
          },
        ],
      });
    }) as unknown as typeof fetch;

    const clientB = new MCPBridgeClient({ fetchImpl: mockFetchB, initialDocId: "doc-b", initialRevision: 1 });
    const partialRes = await executeWithAutoRepair({
      config: { ...getDefaultProviderConfig("openai"), apiKey: "sk-test" },
      mcp: clientB,
      turns: [{ role: "user", text: "Box + fillet" }],
      actions: [
        { name: "create_primitive", arguments: { kind: "box", width: 50, height: 30, depth: 10 } },
        { name: "create_feature", arguments: { kind: "fillet", radius: 2, edgeFilter: "bad" } },
      ],
      fetchImpl: mockFetchB,
    });
    expect(partialRes.ok).toBe(true);
    expect(partialRes.repaired).toBe(true);
    expect(undoCountB).toBe(1);

    // Case C: Geometric warning + provider returns no toolCalls -> must NOT undo applied action
    let undoCountC = 0;
    const mockFetchC = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      const body = JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>;
      if (url === DEFAULT_MCP_ENDPOINT) {
        const params = (body.params ?? {}) as { name?: string; arguments?: Record<string, unknown> };
        if (params.name === "workspace" && params.arguments?.action === "undo") {
          undoCountC += 1;
        }
        return jsonResponse({
          jsonrpc: "2.0",
          id: body.id,
          result: {
            content: [
              {
                type: "text",
                text: JSON.stringify({
                  docId: "doc-c",
                  revision: 2,
                  warnings: ["cut removed 0 volume: profile does not intersect solid"],
                }),
              },
            ],
          },
        });
      }
      return jsonResponse({
        model: "gpt-4.1-mini",
        choices: [{ finish_reason: "stop", message: { content: "Cannot repair" } }],
      });
    }) as unknown as typeof fetch;

    const clientC = new MCPBridgeClient({ fetchImpl: mockFetchC, initialDocId: "doc-c", initialRevision: 1 });
    const abortRes = await executeWithAutoRepair({
      config: { ...getDefaultProviderConfig("openai"), apiKey: "sk-test" },
      mcp: clientC,
      turns: [{ role: "user", text: "Drill" }],
      actions: [{ name: "create_feature", arguments: { kind: "hole", offset: 99, diameter: 8 } }],
      fetchImpl: mockFetchC,
    });
    expect(undoCountC).toBe(0);
    expect(abortRes.ok).toBe(true);
    expect(abortRes.repaired).toBe(false);
    expect(abortRes.warnings.length).toBe(1);
  });

  test("executeWithAutoRepair undoes partial server commits on maxRepairRounds=0, final repair round failure, and provider abort without double-undo", async () => {
    const makePartialFailHarness = (providerMode: "fail_again" | "throw" | "no_tools") => {
      let serverRev = 5;
      let activeBodies = 0;
      let undoCount = 0;

      const mockFetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = typeof input === "string" ? input : input.toString();
        const body = JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>;
        if (url === DEFAULT_MCP_ENDPOINT) {
          const params = (body.params ?? {}) as { name?: string; arguments?: Record<string, unknown> };
          if (params.name === "workspace" && params.arguments?.action === "undo") {
            undoCount += 1;
            activeBodies -= 1;
            // Real Go server increments t.rev on Undo(); verify actualRevision tracks post-undo rev.
            serverRev += 1;
            return jsonResponse({
              jsonrpc: "2.0",
              id: body.id,
              result: {
                content: [
                  {
                    type: "text",
                    text: JSON.stringify({ docId: "doc-u", revision: serverRev, bodyCount: activeBodies }),
                  },
                ],
              },
            });
          }
          if (params.name === "create_feature") {
            return jsonResponse({
              jsonrpc: "2.0",
              id: body.id,
              result: { isError: true, content: [{ type: "text", text: "no edges matched" }] },
            });
          }
          activeBodies += 1;
          serverRev += 1;
          return jsonResponse({
            jsonrpc: "2.0",
            id: body.id,
            result: {
              content: [
                {
                  type: "text",
                  text: JSON.stringify({ docId: "doc-u", revision: serverRev, bodyCount: activeBodies }),
                },
              ],
            },
          });
        }

        if (providerMode === "throw") {
          return jsonResponse({ error: { message: "provider down" } }, 500);
        }
        if (providerMode === "no_tools") {
          return jsonResponse({
            model: "gpt-4.1-mini",
            choices: [{ finish_reason: "stop", message: { content: "Unable to fix" } }],
          });
        }
        return jsonResponse({
          model: "gpt-4.1-mini",
          choices: [
            {
              finish_reason: "tool_calls",
              message: {
                content: "",
                tool_calls: [
                  {
                    type: "function",
                    function: {
                      name: "create_primitive",
                      arguments: JSON.stringify({ kind: "box", width: 40, height: 20, depth: 10 }),
                    },
                  },
                  {
                    type: "function",
                    function: {
                      name: "create_feature",
                      arguments: JSON.stringify({ kind: "fillet", radius: 2, edgeFilter: "still_bad" }),
                    },
                  },
                ],
              },
            },
          ],
        });
      }) as unknown as typeof fetch;

      const client = new MCPBridgeClient({
        fetchImpl: mockFetch,
        initialDocId: "doc-u",
        initialRevision: serverRev,
      });
      return {
        mockFetch,
        client,
        getServerRev: () => serverRev,
        getActiveBodies: () => activeBodies,
        getUndoCount: () => undoCount,
      };
    };

    const failingBatch = [
      { name: "create_primitive", arguments: { kind: "box", width: 50, height: 30, depth: 10 } },
      { name: "create_feature", arguments: { kind: "fillet", radius: 2, edgeFilter: "bad" } },
    ];

    // 1. maxRepairRounds === 0: initial partial batch commits step 0 then fails step 1 -> must undo step 0
    const h0 = makePartialFailHarness("fail_again");
    const res0 = await executeWithAutoRepair({
      config: { ...getDefaultProviderConfig("openai"), apiKey: "sk-test" },
      mcp: h0.client,
      turns: [{ role: "user", text: "Box + fillet" }],
      actions: failingBatch,
      maxRepairRounds: 0,
      fetchImpl: h0.mockFetch,
    });
    expect(res0.ok).toBe(false);
    expect(res0.conflict).toBe(false);
    expect(res0.roundsUsed).toBe(0);
    expect(h0.getUndoCount()).toBe(1);
    expect(h0.getActiveBodies()).toBe(0);
    expect(res0.actualRevision).toBe(h0.getServerRev());
    expect(h0.client.getState().revision).toBe(h0.getServerRev());

    // 2. Final repair round (roundsUsed === maxRounds === 1) ends with partial failure -> undoes both round 0 and round 1
    const h1 = makePartialFailHarness("fail_again");
    const res1 = await executeWithAutoRepair({
      config: { ...getDefaultProviderConfig("openai"), apiKey: "sk-test" },
      mcp: h1.client,
      turns: [{ role: "user", text: "Box + fillet" }],
      actions: failingBatch,
      maxRepairRounds: 1,
      fetchImpl: h1.mockFetch,
    });
    expect(res1.ok).toBe(false);
    expect(res1.conflict).toBe(false);
    expect(res1.repaired).toBe(false);
    expect(res1.roundsUsed).toBe(1);
    expect(h1.getUndoCount()).toBe(2);
    expect(h1.getActiveBodies()).toBe(0);
    expect(res1.actualRevision).toBe(h1.getServerRev());
    expect(h1.client.getState().revision).toBe(h1.getServerRev());

    // 3. Provider throws after partial batch failure -> undo called ONCE (no double-undo)
    const hThrow = makePartialFailHarness("throw");
    const resThrow = await executeWithAutoRepair({
      config: { ...getDefaultProviderConfig("openai"), apiKey: "sk-test" },
      mcp: hThrow.client,
      turns: [{ role: "user", text: "Box + fillet" }],
      actions: failingBatch,
      maxRepairRounds: 2,
      fetchImpl: hThrow.mockFetch,
    });
    expect(resThrow.ok).toBe(false);
    expect(hThrow.getUndoCount()).toBe(1);
    expect(hThrow.getActiveBodies()).toBe(0);
    expect(resThrow.actualRevision).toBe(hThrow.getServerRev());
    expect(hThrow.client.getState().revision).toBe(hThrow.getServerRev());

    // 4. Provider returns 0 tool calls after partial batch failure -> undo called ONCE (no double-undo)
    const hNoTools = makePartialFailHarness("no_tools");
    const resNoTools = await executeWithAutoRepair({
      config: { ...getDefaultProviderConfig("openai"), apiKey: "sk-test" },
      mcp: hNoTools.client,
      turns: [{ role: "user", text: "Box + fillet" }],
      actions: failingBatch,
      maxRepairRounds: 2,
      fetchImpl: hNoTools.mockFetch,
    });
    expect(resNoTools.ok).toBe(false);
    expect(hNoTools.getUndoCount()).toBe(1);
    expect(hNoTools.getActiveBodies()).toBe(0);
    expect(resNoTools.actualRevision).toBe(hNoTools.getServerRev());
    expect(hNoTools.client.getState().revision).toBe(hNoTools.getServerRev());
  });

  test("MCPBridgeClient tracks nested summary.revision/docId, excludes non-undoable actions, and reports rollback undo failures", async () => {
    // 1. Nested summary.revision/docId (build_part / sketch add_entities) & workspace.status activeDocId
    const sentIfRevisions: Array<number | undefined> = [];
    const mockNestedFetch = (async (_input: RequestInfo | URL, init?: RequestInit) => {
      const body = JSON.parse(String(init?.body ?? "{}")) as {
        id: number;
        params?: { name?: string; arguments?: Record<string, unknown> };
      };
      const toolName = body.params?.name;
      const args = body.params?.arguments ?? {};
      sentIfRevisions.push(typeof args.ifRevision === "number" ? args.ifRevision : undefined);
      if (toolName === "workspace" && args.action === "status") {
        return jsonResponse({
          jsonrpc: "2.0",
          id: body.id,
          result: {
            content: [{ type: "text", text: JSON.stringify({ activeDocId: "doc-nested", revision: 4 }) }],
          },
        });
      }
      if (toolName === "build_part") {
        return jsonResponse({
          jsonrpc: "2.0",
          id: body.id,
          result: {
            content: [
              {
                type: "text",
                text: JSON.stringify({
                  ok: true,
                  executed: 2,
                  summary: { docId: "doc-nested", revision: 5, bodyCount: 1 },
                }),
              },
            ],
          },
        });
      }
      return jsonResponse({
        jsonrpc: "2.0",
        id: body.id,
        result: {
          content: [{ type: "text", text: JSON.stringify({ docId: "doc-nested", revision: 6 }) }],
        },
      });
    }) as unknown as typeof fetch;

    const nestedClient = new MCPBridgeClient({ fetchImpl: mockNestedFetch });
    const statusRes = await nestedClient.callTool("workspace", { action: "status" });
    expect(statusRes.ok).toBe(true);
    expect(nestedClient.getState().docId).toBe("doc-nested");
    expect(nestedClient.getState().revision).toBe(4);

    const batchApply = await nestedClient.applyActions([
      { name: "build_part", arguments: { ops: [] } },
      { name: "create_feature", arguments: { kind: "fillet", radius: 2, edgeFilter: "top" } },
    ]);
    expect(batchApply.ok).toBe(true);
    expect(sentIfRevisions).toEqual([undefined, 4, 5]);
    expect(nestedClient.getState().revision).toBe(6);

    // 2. Non-undoable / read-only actions must not be counted as mutating undo-stack entries
    expect(isMutatingMCPTool("workspace", { action: "save" })).toBe(false);
    expect(isMutatingMCPTool("workspace", { action: "rebuild" })).toBe(false);
    expect(isMutatingMCPTool("workspace", { action: "force_rebuild" })).toBe(false);
    expect(isMutatingMCPTool("sketch", { action: "cancel" })).toBe(false);
    expect(isMutatingMCPTool("sketch", { action: "cancel_3d" })).toBe(false);
    expect(isMutatingMCPTool("assembly", { action: "inspect" })).toBe(false);
    expect(isMutatingMCPTool("assembly", { action: "interference" })).toBe(false);
    expect(isMutatingMCPTool("drawing", { action: "inspect" })).toBe(false);

    // 3. If workspace(action="undo") fails during final rollback, rolledBack=false, revision stays synced, and error mentions rollback failure
    let serverRevF = 10;
    const mockUndoFailFetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      const body = JSON.parse(String(init?.body ?? "{}")) as {
        id: number;
        params?: { name?: string; arguments?: Record<string, unknown> };
      };
      if (url === DEFAULT_MCP_ENDPOINT) {
        const name = body.params?.name;
        const args = body.params?.arguments ?? {};
        if (name === "workspace" && args.action === "undo") {
          return jsonResponse({
            jsonrpc: "2.0",
            id: body.id,
            result: { isError: true, content: [{ type: "text", text: "undo stack locked" }] },
          });
        }
        if (name === "create_feature") {
          return jsonResponse({
            jsonrpc: "2.0",
            id: body.id,
            result: { isError: true, content: [{ type: "text", text: "no edges matched" }] },
          });
        }
        serverRevF += 1;
        return jsonResponse({
          jsonrpc: "2.0",
          id: body.id,
          result: { content: [{ type: "text", text: JSON.stringify({ docId: "doc-f", revision: serverRevF }) }] },
        });
      }
      return jsonResponse({
        model: "gpt-4.1-mini",
        choices: [
          {
            finish_reason: "tool_calls",
            message: {
              content: "",
              tool_calls: [
                {
                  type: "function",
                  function: {
                    name: "create_primitive",
                    arguments: JSON.stringify({ kind: "box", width: 20, height: 20, depth: 10 }),
                  },
                },
              ],
            },
          },
        ],
      });
    }) as unknown as typeof fetch;

    const failClient = new MCPBridgeClient({
      fetchImpl: mockUndoFailFetch,
      initialDocId: "doc-f",
      initialRevision: serverRevF,
    });
    const undoFailRes = await executeWithAutoRepair({
      config: { ...getDefaultProviderConfig("openai"), apiKey: "sk-test" },
      mcp: failClient,
      turns: [{ role: "user", text: "Box + fillet" }],
      actions: [
        { name: "create_primitive", arguments: { kind: "box", width: 50, height: 30, depth: 10 } },
        { name: "create_feature", arguments: { kind: "fillet", radius: 2, edgeFilter: "bad" } },
      ],
      maxRepairRounds: 1,
      fetchImpl: mockUndoFailFetch,
    });
    expect(undoFailRes.ok).toBe(false);
    expect(undoFailRes.rolledBack).toBe(false);
    expect(undoFailRes.roundsUsed).toBe(0);
    expect(undoFailRes.error).toContain("rollback undo failed");
    expect(undoFailRes.actualRevision).toBe(serverRevF);
    expect(failClient.getState().revision).toBe(serverRevF);
  });

  test("Gemini tool schema sanitizer enforces non-empty object properties, array items, and strips unsupported keys", () => {
    const assertValidGeminiNode = (node: Record<string, unknown>, path: string) => {
      expect(node.additionalProperties).toBeUndefined();
      expect(node.$schema).toBeUndefined();
      expect(node.const).toBeUndefined();
      expect(typeof node.type).toBe("string");
      if (node.type === "array") {
        expect(node.items).toBeDefined();
        assertValidGeminiNode(node.items as Record<string, unknown>, `${path}[]`);
      }
      if (node.type === "object") {
        const props = node.properties as Record<string, Record<string, unknown>> | undefined;
        expect(props && Object.keys(props).length > 0).toBe(true);
        for (const [k, v] of Object.entries(props ?? {})) {
          assertValidGeminiNode(v, `${path}.${k}`);
        }
      }
    };

    const gemDefault = buildProviderRequest(getDefaultProviderConfig("gemini"), [{ role: "user", text: "Hi" }]);
    const decls = (gemDefault.body.tools as Array<{ functionDeclarations: Array<Record<string, unknown>> }>)[0]
      ?.functionDeclarations ?? [];
    for (const d of decls) {
      assertValidGeminiNode(d.parameters as Record<string, unknown>, String(d.name));
    }

    const gemRaw = buildProviderRequest(getDefaultProviderConfig("gemini"), [{ role: "user", text: "Hi" }], {
      tools: [
        {
          name: "raw_tool",
          inputSchema: {
            $schema: "https://json-schema.org/draft/2020-12/schema",
            type: "object",
            additionalProperties: false,
            properties: {
              freeObj: { type: "object" },
              rawArr: { type: "array" },
              enumOnly: { enum: ["a", "b"] },
            },
          },
        },
      ],
    });
    const rawDecls = (gemRaw.body.tools as Array<{ functionDeclarations: Array<Record<string, unknown>> }>)[0]
      ?.functionDeclarations ?? [];
    assertValidGeminiNode(rawDecls[0]?.parameters as Record<string, unknown>, "raw_tool");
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

test("provider schemas include numeric CAD checks and support read-only move trials", () => {
  const inspect = DEFAULT_PART_MCP_TOOLS.find(t => t.name === "inspect")!;
  const props = inspect.inputSchema.properties as Record<string, { enum?: string[] }>;
  expect(props.what?.enum).toContain("views");
  expect(props.what?.enum).toContain("section_view");
  expect(Object.keys(props)).toEqual(expect.arrayContaining(["at", "probes", "mapWidth", "offset", "view"]));
  expect(isMutatingMCPTool("sketch", { action: "move", params: { preview: true } })).toBeFalse();
  expect(isMutatingMCPTool("sketch", { action: "move" })).toBeTrue();
  expect(isMutatingMCPTool("sketch", { action: "move", preview: false, params: { preview: true } })).toBeTrue();
});

test("a build_part trial is excluded from automatic undo accounting", () => {
  expect(isMutatingMCPTool("build_part", { dryRun:true, newPart:true })).toBeFalse();
  expect(isMutatingMCPTool("build_part", { params:{dryRun:true} })).toBeFalse();
  expect(isMutatingMCPTool("build_part", { preview:true })).toBeFalse();
  expect(isMutatingMCPTool("build_part", { dryRun:false, params:{dryRun:true} })).toBeTrue();
  expect(isMutatingMCPTool("build_part", {})).toBeTrue();
});

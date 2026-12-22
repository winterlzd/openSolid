import * as THREE from "three";
import type { MaterialSpec } from "./mygo";

// One immutable studio environment per WebGL context. Plain CAD views
// should never pay for reflection filtering during startup or navigation.
export type ReflectionMap = () => THREE.Texture | null;

export function bodyMaterial(finish?: MaterialSpec): THREE.MeshStandardMaterial {
  const Material = finish?.transmission || finish?.clearcoat ? THREE.MeshPhysicalMaterial : THREE.MeshStandardMaterial;
  const mat = new Material({ side: THREE.DoubleSide, polygonOffset: true, polygonOffsetFactor: 1, polygonOffsetUnits: 1 });
  mat.shadowSide = THREE.BackSide;
  return mat;
}

// Switch shader families only when needed. Always reset optical properties
// for hidden-line styles, even if a previous frame used transmissive glass.
export function applyFinish(current: THREE.MeshStandardMaterial, finish: MaterialSpec | undefined,
  reflection: ReflectionMap, shaded: boolean, opacity?: number): THREE.MeshStandardMaterial {
  let mat = current;
  if (!!(finish?.transmission || finish?.clearcoat) !== (mat instanceof THREE.MeshPhysicalMaterial)) {
    mat = bodyMaterial(finish);
    current.dispose();
  }
  const spec = shaded ? finish : undefined;
  const env = spec ? reflection() : null;
  const alpha = opacity ?? spec?.opacity ?? 1;
  const transparent = alpha < 1;
  if (env !== mat.envMap || transparent !== mat.transparent) mat.needsUpdate = true;
  mat.name = spec?.id ?? "";
  mat.envMap = env;
  // The hemisphere light already fills opaque plastics. A second full
  // diffuse contribution from the studio clips pale ABS, nylon and POM.
  const opaquePlastic = spec?.family === "plastic" && !spec.transmission;
  mat.envMapIntensity = spec?.family === "metal" ? 1.15 : opaquePlastic ? 0.08 : 0.65;
  mat.metalness = spec?.metalness ?? (shaded ? 0.22 : 0);
  mat.roughness = spec?.roughness ?? (shaded ? 0.42 : 1);
  mat.transparent = transparent;
  mat.opacity = alpha;
  mat.depthWrite = !transparent;
  if (mat instanceof THREE.MeshPhysicalMaterial) {
    mat.clearcoat = spec?.clearcoat ?? 0;
    mat.clearcoatRoughness = mat.roughness * 0.6;
    // Older snapshots can encode an unspecified IOR as 0 (100% reflection).
    mat.ior = spec?.ior && spec.ior >= 1 ? spec.ior : 1.5;
    mat.transmission = spec?.transmission ?? 0;
    // Nominal optical path in model mm. This preview does not trace
    // successive refractive interfaces through nested solids.
    mat.thickness = mat.transmission ? 1.5 : 0;
  }
  return mat;
}

export type PBRPresetId =
  | "aluminum"
  | "brushed_steel"
  | "brass"
  | "abs_plastic"
  | "matte_ceramic"
  | "clear_glass";

export type PBRMaterialCategory = "metal" | "polymer" | "ceramic" | "glass";

export interface PBRMaterialPreset {
  id: PBRPresetId;
  label: string;
  category: PBRMaterialCategory;
  color: string;
  roughness: number;
  metalness: number;
  clearcoat: number;
  clearcoatRoughness: number;
  envMapIntensity: number;
  transmission?: number;
  ior?: number;
  thickness?: number;
  opacity?: number;
  transparent?: boolean;
}

export const PBR_MATERIAL_PRESETS: Readonly<Record<PBRPresetId, PBRMaterialPreset>> = {
  aluminum: {
    id: "aluminum",
    label: "阳极氧化铝 (Aluminum)",
    category: "metal",
    color: "#d2d7de",
    roughness: 0.24,
    metalness: 0.92,
    clearcoat: 0,
    clearcoatRoughness: 0.1,
    envMapIntensity: 1.15,
  },
  brushed_steel: {
    id: "brushed_steel",
    label: "拉丝不锈钢 (Brushed Steel)",
    category: "metal",
    color: "#aeb6bf",
    roughness: 0.36,
    metalness: 0.9,
    clearcoat: 0,
    clearcoatRoughness: 0.2,
    envMapIntensity: 1.1,
  },
  brass: {
    id: "brass",
    label: "黄铜 (Brass)",
    category: "metal",
    color: "#d4af53",
    roughness: 0.22,
    metalness: 0.94,
    clearcoat: 0.08,
    clearcoatRoughness: 0.12,
    envMapIntensity: 1.2,
  },
  abs_plastic: {
    id: "abs_plastic",
    label: "ABS 工程塑料 (ABS Plastic)",
    category: "polymer",
    color: "#2c3440",
    roughness: 0.38,
    metalness: 0.02,
    clearcoat: 0.35,
    clearcoatRoughness: 0.22,
    envMapIntensity: 0.95,
  },
  matte_ceramic: {
    id: "matte_ceramic",
    label: "哑光陶瓷 (Matte Ceramic)",
    category: "ceramic",
    color: "#ece9e2",
    roughness: 0.68,
    metalness: 0,
    clearcoat: 0,
    clearcoatRoughness: 0.35,
    envMapIntensity: 0.75,
  },
  clear_glass: {
    id: "clear_glass",
    label: "透明玻璃 (Clear Glass)",
    category: "glass",
    color: "#eef7ff",
    roughness: 0.04,
    metalness: 0,
    clearcoat: 1,
    clearcoatRoughness: 0.03,
    envMapIntensity: 1.4,
    transmission: 0.92,
    ior: 1.52,
    thickness: 1.5,
    opacity: 0.36,
    transparent: true,
  },
};

export function listPBRMaterialPresets(): PBRMaterialPreset[] {
  return Object.values(PBR_MATERIAL_PRESETS);
}

export function findPBRMaterialPreset(id: string): PBRMaterialPreset | undefined {
  if (id in PBR_MATERIAL_PRESETS) {
    return PBR_MATERIAL_PRESETS[id as PBRPresetId];
  }
  return undefined;
}

export function getPBRMaterialPreset(id: PBRPresetId | string): PBRMaterialPreset {
  const preset = findPBRMaterialPreset(id);
  if (!preset) {
    throw new Error(`Unknown PBR material preset: ${id}`);
  }
  return preset;
}

export interface CreatePBRMaterialOptions {
  overrides?: Partial<Omit<PBRMaterialPreset, "id" | "label" | "category">>;
  materialType?: "auto" | "standard" | "physical";
  side?: THREE.Side;
  name?: string;
}

/**
 * Creates a Three.js PBR material (`MeshPhysicalMaterial` when clearcoat/transmission
 * is active or requested, otherwise `MeshStandardMaterial`) from a named preset.
 */
export function createPBRMaterial(
  presetId: PBRPresetId,
  options: CreatePBRMaterialOptions = {},
): THREE.MeshStandardMaterial | THREE.MeshPhysicalMaterial {
  const base = getPBRMaterialPreset(presetId);
  const o = options.overrides ?? {};

  const color = o.color ?? base.color;
  const roughness = clamp01(o.roughness ?? base.roughness);
  const metalness = clamp01(o.metalness ?? base.metalness);
  const clearcoat = clamp01(o.clearcoat ?? base.clearcoat);
  const clearcoatRoughness = clamp01(o.clearcoatRoughness ?? base.clearcoatRoughness);
  const envMapIntensity = Math.max(0, o.envMapIntensity ?? base.envMapIntensity);
  const transmission = clamp01(o.transmission ?? base.transmission ?? 0);
  const ior = clampRange(o.ior ?? base.ior ?? 1.5, 1.0, 2.333);
  const thickness = Math.max(0, o.thickness ?? base.thickness ?? 0);
  const opacity = clamp01(o.opacity ?? base.opacity ?? 1);
  const transparent = o.transparent ?? base.transparent ?? (opacity < 1 || transmission > 0);
  const side = options.side ?? THREE.FrontSide;
  const name = options.name ?? `pbr:${base.id}`;

  const needsPhysical =
    options.materialType === "physical" ||
    (options.materialType !== "standard" && (clearcoat > 0 || transmission > 0));

  if (needsPhysical) {
    const mat = new THREE.MeshPhysicalMaterial({
      name,
      color: new THREE.Color(color),
      roughness,
      metalness,
      clearcoat,
      clearcoatRoughness,
      envMapIntensity,
      transmission,
      ior,
      thickness,
      opacity,
      transparent,
      side,
    });
    return mat;
  }

  return new THREE.MeshStandardMaterial({
    name,
    color: new THREE.Color(color),
    roughness,
    metalness,
    envMapIntensity,
    opacity,
    transparent,
    side,
  });
}

export interface StudioLightSpec {
  color: string;
  intensity: number;
  position: [number, number, number];
  castShadow?: boolean;
}

export interface StudioLightingConfig {
  keyLight: StudioLightSpec;
  fillLight: StudioLightSpec;
  rimLight: StudioLightSpec;
  hemiLight: {
    skyColor: string;
    groundColor: string;
    intensity: number;
  };
  environmentIntensity: number;
  exposure: number;
  toneMapping: THREE.ToneMapping;
  backdropTop: string;
  backdropHorizon: string;
  backdropBottom: string;
}

export function createDefaultStudioLightingConfig(): StudioLightingConfig {
  return {
    keyLight: {
      color: "#fff8f0",
      intensity: 2.2,
      position: [160, 240, 210],
      castShadow: true,
    },
    fillLight: {
      color: "#dce8fb",
      intensity: 0.95,
      position: [-200, 110, 140],
      castShadow: false,
    },
    rimLight: {
      color: "#eef5ff",
      intensity: 1.15,
      position: [40, 150, -230],
      castShadow: false,
    },
    hemiLight: {
      skyColor: "#f7faff",
      groundColor: "#5e6875",
      intensity: 0.85,
    },
    environmentIntensity: 1.0,
    exposure: 1.05,
    toneMapping: THREE.ACESFilmicToneMapping,
    backdropTop: "#f1f5f9",
    backdropHorizon: "#d7e0ea",
    backdropBottom: "#7c8896",
  };
}

export interface StudioLightRig {
  group: THREE.Group;
  keyLight: THREE.DirectionalLight;
  fillLight: THREE.DirectionalLight;
  rimLight: THREE.DirectionalLight;
  hemiLight: THREE.HemisphereLight;
  update(patch: Partial<StudioLightingConfig>): void;
  dispose(): void;
}

function configureDirectionalLight(
  light: THREE.DirectionalLight,
  spec: StudioLightSpec,
  shadowMapSize = 2048,
): void {
  light.color.set(spec.color);
  light.intensity = Math.max(0, spec.intensity);
  light.position.set(spec.position[0], spec.position[1], spec.position[2]);
  light.castShadow = Boolean(spec.castShadow);
  if (light.castShadow) {
    light.shadow.mapSize.set(shadowMapSize, shadowMapSize);
    light.shadow.bias = -0.0004;
    light.shadow.normalBias = 0.02;
    const d = 180;
    light.shadow.camera.left = -d;
    light.shadow.camera.right = d;
    light.shadow.camera.top = d;
    light.shadow.camera.bottom = -d;
    light.shadow.camera.near = 1;
    light.shadow.camera.far = 900;
  }
}

export function createStudioLightRig(
  initialConfig: Partial<StudioLightingConfig> = {},
): StudioLightRig {
  const cfg = mergeStudioLightingConfig(createDefaultStudioLightingConfig(), initialConfig);
  const group = new THREE.Group();
  group.name = "render-studio-light-rig";

  const hemiLight = new THREE.HemisphereLight(
    cfg.hemiLight.skyColor,
    cfg.hemiLight.groundColor,
    cfg.hemiLight.intensity,
  );
  hemiLight.name = "studio-hemi-light";

  const keyLight = new THREE.DirectionalLight();
  keyLight.name = "studio-key-light";
  configureDirectionalLight(keyLight, cfg.keyLight);

  const fillLight = new THREE.DirectionalLight();
  fillLight.name = "studio-fill-light";
  configureDirectionalLight(fillLight, cfg.fillLight);

  const rimLight = new THREE.DirectionalLight();
  rimLight.name = "studio-rim-light";
  configureDirectionalLight(rimLight, cfg.rimLight);

  group.add(hemiLight, keyLight, fillLight, rimLight);

  return {
    group,
    keyLight,
    fillLight,
    rimLight,
    hemiLight,
    update(patch: Partial<StudioLightingConfig>) {
      if (patch.hemiLight) {
        hemiLight.color.set(patch.hemiLight.skyColor);
        hemiLight.groundColor.set(patch.hemiLight.groundColor);
        hemiLight.intensity = Math.max(0, patch.hemiLight.intensity);
      }
      if (patch.keyLight) configureDirectionalLight(keyLight, patch.keyLight);
      if (patch.fillLight) configureDirectionalLight(fillLight, patch.fillLight);
      if (patch.rimLight) configureDirectionalLight(rimLight, patch.rimLight);
    },
    dispose() {
      group.clear();
      keyLight.shadow.map?.dispose();
      fillLight.shadow.map?.dispose();
      rimLight.shadow.map?.dispose();
      hemiLight.dispose();
      keyLight.dispose();
      fillLight.dispose();
      rimLight.dispose();
    },
  };
}

export interface ProceduralStudioGradientOptions {
  width?: number;
  height?: number;
  topColor?: string;
  horizonColor?: string;
  bottomColor?: string;
  softboxColor?: string;
}

/**
 * Generates an equirectangular studio gradient texture with dual softbox highlights.
 * Pure CPU buffer generation so it operates cleanly in both browser WebGL and headless tests.
 */
export function createProceduralStudioGradientTexture(
  options: ProceduralStudioGradientOptions = {},
): THREE.DataTexture {
  const width = Math.max(16, Math.round(options.width ?? 128));
  const height = Math.max(8, Math.round(options.height ?? 64));

  const top = new THREE.Color(options.topColor ?? "#f4f7fb");
  const horizon = new THREE.Color(options.horizonColor ?? "#cfd9e6");
  const bottom = new THREE.Color(options.bottomColor ?? "#55606e");
  const rgb = new THREE.Color();
  const softbox = new THREE.Color(options.softboxColor ?? "#ffffff");

  const data = new Uint8Array(width * height * 4);
  const pixel = new THREE.Color();

  for (let y = 0; y < height; y++) {
    const v = y / (height - 1); // 0 = bottom in DataTexture, 1 = top
    if (v >= 0.5) {
      pixel.copy(horizon).lerp(top, (v - 0.5) * 2);
    } else {
      pixel.copy(bottom).lerp(horizon, v * 2);
    }

    for (let x = 0; x < width; x++) {
      const u = x / (width - 1);
      // Key softbox lobe (upper front-right) + rim softbox lobe (upper rear-left)
      const keyDist = Math.hypot((u - 0.28) * 3.0, (v - 0.78) * 3.5);
      const rimDist = Math.hypot((u - 0.78) * 3.6, (v - 0.72) * 3.8);
      const keyFactor = Math.exp(-keyDist * keyDist * 4.5) * 0.65;
      const rimFactor = Math.exp(-rimDist * rimDist * 5.0) * 0.45;
      const boost = Math.min(1, keyFactor + rimFactor);

      const r = THREE.MathUtils.lerp(pixel.r, softbox.r, boost);
      const g = THREE.MathUtils.lerp(pixel.g, softbox.g, boost);
      const b = THREE.MathUtils.lerp(pixel.b, softbox.b, boost);

      const idx = (y * width + x) * 4;
      // THREE.Color stores linear components, while this RGBA8 texture
      // is tagged sRGB and will be decoded by the sampler.
      rgb.setRGB(r,g,b).convertLinearToSRGB();
      data[idx] = Math.round(rgb.r * 255);
      data[idx + 1] = Math.round(rgb.g * 255);
      data[idx + 2] = Math.round(rgb.b * 255);
      data[idx + 3] = 255;
    }
  }

  const tex = new THREE.DataTexture(data, width, height, THREE.RGBAFormat);
  tex.mapping = THREE.EquirectangularReflectionMapping;
  tex.colorSpace = THREE.SRGBColorSpace;
  tex.magFilter = THREE.LinearFilter;
  tex.minFilter = THREE.LinearFilter;
  tex.needsUpdate = true;
  return tex;
}

export interface ProceduralStudioEnvironmentHandle {
  renderTarget: THREE.WebGLRenderTarget;
  texture: THREE.Texture;
  dispose: () => void;
}

/**
 * Generates a prefiltered PMREM studio environment map from the procedural gradient.
 */
export function createProceduralStudioEnvironment(
  renderer: THREE.WebGLRenderer,
  options: ProceduralStudioGradientOptions = {},
): ProceduralStudioEnvironmentHandle {
  const equirect = createProceduralStudioGradientTexture(options);
  const pmrem = new THREE.PMREMGenerator(renderer);
  pmrem.compileEquirectangularShader();
  const renderTarget = pmrem.fromEquirectangular(equirect);
  equirect.dispose();
  pmrem.dispose();

  return {
    renderTarget,
    texture: renderTarget.texture,
    dispose: () => {
      renderTarget.dispose();
    },
  };
}

export interface GroundShadowOptions {
  enabled?: boolean;
  size?: number;
  yOffset?: number;
  opacity?: number;
  color?: string;
}

export interface GroundShadowPlane {
  mesh: THREE.Mesh<THREE.PlaneGeometry, THREE.ShadowMaterial>;
  setEnabled(enabled: boolean): void;
  setYOffset(y: number): void;
  setOpacity(opacity: number): void;
  dispose(): void;
}

export function createGroundShadowPlane(options: GroundShadowOptions = {}): GroundShadowPlane {
  const size = Math.max(10, options.size ?? 800);
  const geometry = new THREE.PlaneGeometry(size, size);
  geometry.rotateX(-Math.PI / 2);

  const material = new THREE.ShadowMaterial({
    color: new THREE.Color(options.color ?? "#0f172a"),
    opacity: clamp01(options.opacity ?? 0.28),
    transparent: true,
    depthWrite: false,
  });

  const mesh = new THREE.Mesh(geometry, material);
  mesh.name = "render-ground-shadow-plane";
  mesh.position.y = options.yOffset ?? 0;
  mesh.receiveShadow = true;
  mesh.castShadow = false;
  mesh.visible = options.enabled ?? true;

  return {
    mesh,
    setEnabled(enabled: boolean) {
      mesh.visible = enabled;
    },
    setYOffset(y: number) {
      if (Number.isFinite(y)) {
        mesh.position.y = y;
      }
    },
    setOpacity(opacity: number) {
      material.opacity = clamp01(opacity);
    },
    dispose() {
      geometry.dispose();
      material.dispose();
    },
  };
}

export interface DOFParameters {
  enabled: boolean;
  /** Focus distance in scene units (must be > 0). */
  focusDistance: number;
  /** F-stop aperture (e.g. f/4.0, range 1.2..22). */
  aperture: number;
  /** Lens focal length in mm (range 12..200). */
  focalLength: number;
  /** Normalized max blur radius (range 0..0.05). */
  maxBlur: number;
  /** Bokeh highlight scale factor (range 0..10). */
  bokehScale: number;
}

export function createDefaultDOFParameters(): DOFParameters {
  return {
    enabled: false,
    focusDistance: 250,
    aperture: 4.0,
    focalLength: 50,
    maxBlur: 0.012,
    bokehScale: 2.5,
  };
}

export function normalizeDOFParameters(
  patch: Partial<DOFParameters>,
  base: DOFParameters = createDefaultDOFParameters(),
): DOFParameters {
  return {
    enabled: patch.enabled ?? base.enabled,
    focusDistance: Math.max(1, finiteOr(patch.focusDistance, base.focusDistance)),
    aperture: clampRange(finiteOr(patch.aperture, base.aperture), 1.2, 22),
    focalLength: clampRange(finiteOr(patch.focalLength, base.focalLength), 12, 200),
    maxBlur: clampRange(finiteOr(patch.maxBlur, base.maxBlur), 0, 0.05),
    bokehScale: clampRange(finiteOr(patch.bokehScale, base.bokehScale), 0, 10),
  };
}

/**
 * Estimates thin-lens Circle of Confusion (mm) for a subject at `subjectDistance`.
 */
export function computeDOFCircleOfConfusion(
  dof: DOFParameters,
  subjectDistance: number,
): number {
  if (!dof.enabled || !Number.isFinite(subjectDistance) || subjectDistance <= 0) {
    return 0;
  }
  const f = dof.focalLength;
  const s = Math.max(f + 1, dof.focusDistance);
  const d = Math.max(1, subjectDistance);
  const coc = (Math.abs(d - s) / d) * ((f * f) / (dof.aperture * Math.max(1, s - f)));
  return Math.min(dof.maxBlur * 100, Math.max(0, coc));
}

export type RenderExportPresetId = "1080p" | "4k" | "custom";
export type RenderExportFormat = "png" | "webp";

export interface RenderExportPreset {
  id: RenderExportPresetId;
  label: string;
  width: number;
  height: number;
}

export const RENDER_EXPORT_PRESETS: Readonly<Record<RenderExportPresetId, RenderExportPreset>> = {
  "1080p": {
    id: "1080p",
    label: "1080p Full HD (1920×1080)",
    width: 1920,
    height: 1080,
  },
  "4k": {
    id: "4k",
    label: "4K UHD (3840×2160)",
    width: 3840,
    height: 2160,
  },
  custom: {
    id: "custom",
    label: "自定义尺寸",
    width: 1920,
    height: 1080,
  },
};

export interface PixelRatioCalcOptions {
  baseLogicalWidth?: number;
  baseLogicalHeight?: number;
  maxPixelRatio?: number;
  maxTextureSize?: number;
}

export interface ExportPixelRatioResult {
  logicalWidth: number;
  logicalHeight: number;
  pixelRatio: number;
  physicalWidth: number;
  physicalHeight: number;
  aspectRatio: number;
}

/**
 * Computes exact logical dimensions and `pixelRatio` to achieve the desired
 * physical render resolution while honoring `maxTextureSize` and `maxPixelRatio`.
 */
export function computeExportPixelRatio(
  targetWidth: number,
  targetHeight: number,
  options: PixelRatioCalcOptions = {},
): ExportPixelRatioResult {
  let physicalWidth = Math.max(1, Math.round(finiteOr(targetWidth, 1920)));
  let physicalHeight = Math.max(1, Math.round(finiteOr(targetHeight, 1080)));

  if (options.maxTextureSize && options.maxTextureSize > 0) {
    const cap = Math.max(1, Math.floor(options.maxTextureSize));
    const maxDim = Math.max(physicalWidth, physicalHeight);
    if (maxDim > cap) {
      const scale = cap / maxDim;
      physicalWidth = Math.max(1, Math.round(physicalWidth * scale));
      physicalHeight = Math.max(1, Math.round(physicalHeight * scale));
    }
  }

  const maxPR = Math.max(1, finiteOr(options.maxPixelRatio, 4));
  let logicalWidth = physicalWidth;
  let logicalHeight = physicalHeight;
  let pixelRatio = 1;

  if (
    options.baseLogicalWidth &&
    options.baseLogicalWidth > 0 &&
    options.baseLogicalHeight &&
    options.baseLogicalHeight > 0
  ) {
    const ratioW = physicalWidth / options.baseLogicalWidth;
    const ratioH = physicalHeight / options.baseLogicalHeight;
    const desiredRatio = Math.max(1, Math.min(maxPR, Math.max(ratioW, ratioH)));
    pixelRatio = Number(desiredRatio.toFixed(4));
    logicalWidth = Math.max(1, Math.round(physicalWidth / pixelRatio));
    logicalHeight = Math.max(1, Math.round(physicalHeight / pixelRatio));
    // Re-sync exact pixelRatio so logical * pixelRatio matches physical pixels cleanly
    pixelRatio = Number((physicalWidth / logicalWidth).toFixed(6));
  }

  return {
    logicalWidth,
    logicalHeight,
    pixelRatio,
    physicalWidth,
    physicalHeight,
    aspectRatio: physicalWidth / physicalHeight,
  };
}

export interface ExportDimensionOptions extends PixelRatioCalcOptions {
  preset?: RenderExportPresetId;
  width?: number;
  height?: number;
  format?: RenderExportFormat;
  quality?: number;
}

export interface ExportRenderPlan extends ExportPixelRatioResult {
  preset: RenderExportPresetId;
  format: RenderExportFormat;
  mimeType: "image/png" | "image/webp";
  quality: number;
}

export function resolveExportRenderPlan(
  options: ExportDimensionOptions = {},
): ExportRenderPlan {
  const preset: RenderExportPresetId = options.preset ?? "1080p";
  const spec = RENDER_EXPORT_PRESETS[preset];
  const rawW = preset === "custom" ? (options.width ?? spec.width) : spec.width;
  const rawH = preset === "custom" ? (options.height ?? spec.height) : spec.height;
  const format: RenderExportFormat = options.format === "webp" ? "webp" : "png";
  const mimeType: "image/png" | "image/webp" = format === "webp" ? "image/webp" : "image/png";
  const quality = format === "png" ? 1 : clampRange(finiteOr(options.quality, 0.92), 0.1, 1);

  const dims = computeExportPixelRatio(rawW, rawH, options);
  return {
    preset,
    format,
    mimeType,
    quality,
    ...dims,
  };
}

export interface RenderWorkspaceAttachTarget {
  scene: THREE.Scene;
  renderer?: THREE.WebGLRenderer;
  camera?: THREE.Camera;
  targetMeshes?: THREE.Mesh[];
  groundY?: number;
}

export interface RenderWorkspaceState {
  attached: boolean;
  preset: PBRPresetId;
  lighting: StudioLightingConfig;
  groundShadowEnabled: boolean;
  groundShadowY: number;
  groundShadowOpacity: number;
  dof: DOFParameters;
  exportPreset: RenderExportPresetId;
  exportFormat: RenderExportFormat;
  hasPMREMEnvironment: boolean;
}

interface SavedSceneState {
  environment: THREE.Texture | null;
  environmentIntensity: number;
  background: THREE.Color | THREE.Texture | THREE.CubeTexture | null;
  toneMapping?: THREE.ToneMapping;
  toneMappingExposure?: number;
  shadowMapEnabled?: boolean;
}

/**
 * Standalone Render Workspace controller (Phase 4.2).
 * Attaches cleanly to an existing Three.js scene/renderer/camera without altering `viewport.ts`
 * or manages an offscreen studio configuration when running headless.
 */
export class RenderWorkspaceController {
  private target: RenderWorkspaceAttachTarget | null = null;
  private savedState: SavedSceneState | null = null;
  private originalMaterials = new Map<THREE.Mesh, THREE.Material | THREE.Material[]>();
  private createdMaterials: THREE.Material[] = [];

  private activePreset: PBRPresetId = "aluminum";
  private lightingConfig: StudioLightingConfig = createDefaultStudioLightingConfig();
  private lightRig: StudioLightRig | null = null;
  private groundShadow: GroundShadowPlane | null = null;
  private groundShadowEnabled = true;
  private groundShadowY = 0;
  private groundShadowOpacity = 0.28;
  private dof: DOFParameters = createDefaultDOFParameters();
  private exportPreset: RenderExportPresetId = "1080p";
  private exportFormat: RenderExportFormat = "png";
  private envHandle: ProceduralStudioEnvironmentHandle | null = null;

  attach(target: RenderWorkspaceAttachTarget): void {
    if (this.target) {
      this.detach();
    }
    this.target = target;
    const { scene, renderer } = target;

    this.savedState = {
      environment: scene.environment,
      environmentIntensity: scene.environmentIntensity,
      background: scene.background,
      toneMapping: renderer?.toneMapping,
      toneMappingExposure: renderer?.toneMappingExposure,
      shadowMapEnabled: renderer?.shadowMap.enabled,
    };

    this.lightRig = createStudioLightRig(this.lightingConfig);
    scene.add(this.lightRig.group);

    this.groundShadowY = target.groundY ?? this.groundShadowY;
    this.groundShadow = createGroundShadowPlane({
      enabled: this.groundShadowEnabled,
      yOffset: this.groundShadowY,
      opacity: this.groundShadowOpacity,
    });
    scene.add(this.groundShadow.mesh);

    if (renderer) {
      renderer.toneMapping = this.lightingConfig.toneMapping;
      renderer.toneMappingExposure = this.lightingConfig.exposure;
      renderer.shadowMap.enabled = true;
      renderer.shadowMap.type = THREE.PCFSoftShadowMap;
      try {
        this.envHandle = createProceduralStudioEnvironment(renderer, {
          topColor: this.lightingConfig.backdropTop,
          horizonColor: this.lightingConfig.backdropHorizon,
          bottomColor: this.lightingConfig.backdropBottom,
        });
        scene.environment = this.envHandle.texture;
        scene.environmentIntensity = this.lightingConfig.environmentIntensity;
      } catch {
        // Headless/mocked renderers without GL capabilities still keep light rig & ground shadow.
        this.envHandle = null;
      }
    }

    if (target.camera && target.camera instanceof THREE.PerspectiveCamera) {
      target.camera.focus = this.dof.focusDistance;
    }
  }

  detach(): void {
    if (!this.target) return;
    const { scene, renderer } = this.target;

    this.restoreMaterials();

    if (this.lightRig) {
      scene.remove(this.lightRig.group);
      this.lightRig.dispose();
      this.lightRig = null;
    }
    if (this.groundShadow) {
      scene.remove(this.groundShadow.mesh);
      this.groundShadow.dispose();
      this.groundShadow = null;
    }
    if (this.envHandle) {
      this.envHandle.dispose();
      this.envHandle = null;
    }

    if (this.savedState) {
      scene.environment = this.savedState.environment;
      scene.environmentIntensity = this.savedState.environmentIntensity;
      scene.background = this.savedState.background;
      if (renderer) {
        if (this.savedState.toneMapping !== undefined) {
          renderer.toneMapping = this.savedState.toneMapping;
        }
        if (this.savedState.toneMappingExposure !== undefined) {
          renderer.toneMappingExposure = this.savedState.toneMappingExposure;
        }
        if (this.savedState.shadowMapEnabled !== undefined) {
          renderer.shadowMap.enabled = this.savedState.shadowMapEnabled;
        }
      }
      this.savedState = null;
    }

    this.target = null;
  }

  isAttached(): boolean {
    return this.target !== null;
  }

  applyMaterialPreset(
    presetId: PBRPresetId,
    meshes?: THREE.Mesh[],
    options: CreatePBRMaterialOptions = {},
  ): THREE.MeshStandardMaterial | THREE.MeshPhysicalMaterial {
    this.activePreset = getPBRMaterialPreset(presetId).id;
    const mat = createPBRMaterial(presetId, options);
    this.createdMaterials.push(mat);

    const targets = meshes ?? this.target?.targetMeshes ?? [];
    for (const mesh of targets) {
      if (!this.originalMaterials.has(mesh)) {
        this.originalMaterials.set(mesh, mesh.material);
      }
      mesh.material = mat;
      mesh.castShadow = true;
      mesh.receiveShadow = true;
    }
    return mat;
  }

  restoreMaterials(): void {
    for (const [mesh, mat] of this.originalMaterials.entries()) {
      mesh.material = mat;
    }
    this.originalMaterials.clear();
    for (const mat of this.createdMaterials) {
      mat.dispose();
    }
    this.createdMaterials = [];
  }

  setStudioLighting(patch: Partial<StudioLightingConfig>): StudioLightingConfig {
    this.lightingConfig = mergeStudioLightingConfig(this.lightingConfig, patch);
    this.lightRig?.update(patch);
    if (this.target?.renderer) {
      this.target.renderer.toneMapping = this.lightingConfig.toneMapping;
      this.target.renderer.toneMappingExposure = this.lightingConfig.exposure;
    }
    if (this.target?.scene) {
      this.target.scene.environmentIntensity = this.lightingConfig.environmentIntensity;
    }
    return this.getLightingConfig();
  }

  getLightingConfig(): StudioLightingConfig {
    return {
      ...this.lightingConfig,
      keyLight: { ...this.lightingConfig.keyLight, position: [...this.lightingConfig.keyLight.position] },
      fillLight: { ...this.lightingConfig.fillLight, position: [...this.lightingConfig.fillLight.position] },
      rimLight: { ...this.lightingConfig.rimLight, position: [...this.lightingConfig.rimLight.position] },
      hemiLight: { ...this.lightingConfig.hemiLight },
    };
  }

  setGroundShadowEnabled(enabled: boolean): void {
    this.groundShadowEnabled = enabled;
    this.groundShadow?.setEnabled(enabled);
  }

  setGroundShadowY(y: number): void {
    if (!Number.isFinite(y)) return;
    this.groundShadowY = y;
    this.groundShadow?.setYOffset(y);
  }

  setGroundShadowOpacity(opacity: number): void {
    this.groundShadowOpacity = clamp01(opacity);
    this.groundShadow?.setOpacity(this.groundShadowOpacity);
  }

  setDOF(patch: Partial<DOFParameters>): DOFParameters {
    this.dof = normalizeDOFParameters(patch, this.dof);
    if (this.target?.camera && this.target.camera instanceof THREE.PerspectiveCamera) {
      this.target.camera.focus = this.dof.focusDistance;
      this.target.camera.updateProjectionMatrix();
    }
    return { ...this.dof };
  }

  setExportConfig(preset: RenderExportPresetId, format: RenderExportFormat): void {
    this.exportPreset = preset;
    this.exportFormat = format;
  }

  getExportPlan(overrides: ExportDimensionOptions = {}): ExportRenderPlan {
    return resolveExportRenderPlan({
      preset: overrides.preset ?? this.exportPreset,
      format: overrides.format ?? this.exportFormat,
      ...overrides,
    });
  }

  exportImage(options: ExportDimensionOptions = {}): {
    plan: ExportRenderPlan;
    dataUrl: string;
  } {
    if (!this.target?.renderer || !this.target.camera) {
      throw new Error("RenderWorkspaceController requires an attached renderer and camera to export.");
    }
    const { renderer, scene, camera } = this.target;
    const maxTex = renderer.capabilities?.maxTextureSize || undefined;
    const size = renderer.getSize(new THREE.Vector2());
    const prevPixelRatio = renderer.getPixelRatio();
    const prevAspect =
      camera instanceof THREE.PerspectiveCamera ? camera.aspect : undefined;

    const plan = this.getExportPlan({
      maxTextureSize: maxTex,
      baseLogicalWidth: options.baseLogicalWidth,
      baseLogicalHeight: options.baseLogicalHeight,
      ...options,
    });

    try {
      renderer.setPixelRatio(plan.pixelRatio);
      renderer.setSize(plan.logicalWidth, plan.logicalHeight, false);
      if (camera instanceof THREE.PerspectiveCamera) {
        camera.aspect = plan.aspectRatio;
        camera.updateProjectionMatrix();
      }
      renderer.render(scene, camera);
      const dataUrl = renderer.domElement.toDataURL(plan.mimeType, plan.quality);
      return { plan, dataUrl };
    } finally {
      renderer.setPixelRatio(prevPixelRatio);
      renderer.setSize(size.x, size.y, false);
      if (camera instanceof THREE.PerspectiveCamera && prevAspect !== undefined) {
        camera.aspect = prevAspect;
        camera.updateProjectionMatrix();
      }
    }
  }

  getState(): RenderWorkspaceState {
    return {
      attached: this.isAttached(),
      preset: this.activePreset,
      lighting: this.getLightingConfig(),
      groundShadowEnabled: this.groundShadowEnabled,
      groundShadowY: this.groundShadowY,
      groundShadowOpacity: this.groundShadowOpacity,
      dof: { ...this.dof },
      exportPreset: this.exportPreset,
      exportFormat: this.exportFormat,
      hasPMREMEnvironment: this.envHandle !== null,
    };
  }

  dispose(): void {
    this.detach();
  }
}

function mergeStudioLightingConfig(
  base: StudioLightingConfig,
  patch: Partial<StudioLightingConfig>,
): StudioLightingConfig {
  return {
    ...base,
    ...patch,
    keyLight: patch.keyLight ? { ...base.keyLight, ...patch.keyLight } : { ...base.keyLight },
    fillLight: patch.fillLight ? { ...base.fillLight, ...patch.fillLight } : { ...base.fillLight },
    rimLight: patch.rimLight ? { ...base.rimLight, ...patch.rimLight } : { ...base.rimLight },
    hemiLight: patch.hemiLight ? { ...base.hemiLight, ...patch.hemiLight } : { ...base.hemiLight },
  };
}

function clamp01(v: number): number {
  if (!Number.isFinite(v)) return 0;
  return Math.min(1, Math.max(0, v));
}

function clampRange(v: number, min: number, max: number): number {
  if (!Number.isFinite(v)) return min;
  return Math.min(max, Math.max(min, v));
}

function finiteOr(v: number | undefined, fallback: number): number {
  return v !== undefined && Number.isFinite(v) ? v : fallback;
}

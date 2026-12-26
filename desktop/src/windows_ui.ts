import { onAppSettingsChange, windowBlurEnabled } from "./settings";
import { isMyGo, onPreferences, preferences, runtime, type ThemePreferences } from "mygo-runtime";
import { isUserScenePresetOverridden } from "./macos_ui";

export interface WindowsUIOptions {
  /**
   * Called on Windows when the system appearance determines the default 3D
   * viewport scene preset ("dark" in Dark Mode, "studio" in Light Mode),
   * unless the user has manually picked a scene preset in this session.
   */
  onAutoScenePreset?: (preset: "dark" | "studio") => void;
  /**
   * Called on Windows whenever the system appearance initializes or switches
   * between Light and Dark Mode, so the 3D canvas can adapt its lighting,
   * plane/grid tints, edges, and sketch colors live.
   */
  onThemeChange?: (theme: "dark" | "light") => void;
  /**
   * Called on Windows whenever translucent Acrylic backdrop availability changes
   * (Windows 11 22H2+ with transparency enabled vs Windows 10 or Reduce Transparency).
   */
  onBackdropChange?: (enabled: boolean) => void;
}

export interface WindowsVersionInfo {
  /** "11" for Windows 11 (21H2+), "10" for Windows 10. */
  generation: "11" | "10";
  /** True on Windows 11 22H2+ (platformVersion major >= 15, build >= 22621) where Acrylic is supported. */
  supportsBackdrop: boolean;
}

let initialized = false;
let workspaceDark: boolean | undefined;
let applyWorkspaceAppearance: ((dark: boolean) => void) | undefined;

// The host may reply to the catalog handshake before or after initWindowsUI.
// Browser-only sessions continue to follow their own color-scheme query.
export function setWindowsWorkspaceTheme(dark: boolean) {
  if (workspaceDark === dark) return;
  workspaceDark = dark;
  applyWorkspaceAppearance?.(dark);
}

/**
 * Parses Chromium/WebView2 `navigator.userAgentData.getHighEntropyValues(["platformVersion"])`.
 * Per Microsoft Edge / WebView2 docs:
 * - Windows 10: major 1..10
 * - Windows 11 21H2 (build 22000): major 13
 * - Windows 11 22H2+ (build 22621+): major >= 15
 */
export function parseWindowsPlatformVersion(version: string | undefined | null): WindowsVersionInfo {
  const raw = (version || "").trim();
  const major = Number.parseInt(raw.split(".")[0] || "", 10);
  if (!Number.isFinite(major) || major <= 0) {
    // Default safely to Windows 11 without forcing broken transparency if version is unknown.
    return { generation: "11", supportsBackdrop: true };
  }
  if (major < 13) {
    return { generation: "10", supportsBackdrop: false };
  }
  return { generation: "11", supportsBackdrop: major >= 15 };
}

/** Reports whether the page is running inside a MyGo window on Windows. */
export function isWindowsPlatform(): boolean {
  if (document.documentElement.dataset.platform === "win32") {
    return true;
  }
  if (isMyGo()) {
    try {
      return runtime().platform === "win32";
    } catch {
      return /win/i.test(`${navigator.platform || ""} ${navigator.userAgent || ""}`);
    }
  }
  return false;
}

interface NavigatorUAData {
  getHighEntropyValues?: (hints: string[]) => Promise<{ platformVersion?: string }>;
}

/**
 * Initializes Windows 10 & Windows 11 Fluent UI integration:
 * - Ensures `[data-platform="win32"]`, `[data-win-version="11"|"10"]`, `[data-win-backdrop="acrylic"|"none"]`
 * - Syncs live `[data-theme="dark"|"light"]` and default 3D viewport scenePreset with Windows Dark/Light Mode
 * - Subscribes to `mygo` desktop preferences (`reduceTransparency`, `highContrast`)
 * - Enables translucent Acrylic styling + translucent 3D canvas on Windows 11 22H2+,
 *   and cleanly falls back to opaque Fluent surfaces on Windows 10 or Reduce Transparency
 */
export function initWindowsUI(options: WindowsUIOptions = {}): void {
  if (initialized) return;
  initialized = true;

  if (!isWindowsPlatform()) {
    return;
  }

  const root = document.documentElement;
  root.dataset.platform = "win32";

  let generation: "11" | "10" = root.dataset.winVersion === "10" ? "10" : "11";
  let osSupportsBackdrop = root.dataset.winBackdrop !== "none";

  // 1. Live Dark / Light appearance sync + default viewport scenePreset
  const darkMQ = window.matchMedia("(prefers-color-scheme: dark)");
  const applyTheme = (isDark: boolean) => {
    const theme: "dark" | "light" = isDark ? "dark" : "light";
    root.dataset.theme = theme;
    options.onThemeChange?.(theme);
    if (!isUserScenePresetOverridden()) {
      options.onAutoScenePreset?.(isDark ? "dark" : "studio");
    }
  };
  applyWorkspaceAppearance = applyTheme;
  applyTheme(workspaceDark ?? darkMQ.matches);
  darkMQ.addEventListener("change", (ev) => {
    if (workspaceDark === undefined) applyTheme(ev.matches);
  });

  // 2. Reduce Transparency & High Contrast preferences (mygo + CSS media queries)
  const reduceTransparencyMQ = window.matchMedia("(prefers-reduced-transparency: reduce)");
  const highContrastMQ = window.matchMedia("(prefers-contrast: more)");
  const forcedColorsMQ = window.matchMedia("(forced-colors: active)");

  let mygoReduceTransparency = false;
  let mygoHighContrast = false;
  let lastBackdropState: boolean | null = null;

  const syncSurfaceState = () => {
    const reduceTransparency = !windowBlurEnabled() || mygoReduceTransparency || reduceTransparencyMQ.matches;
    const highContrast = mygoHighContrast || highContrastMQ.matches || forcedColorsMQ.matches;
    const hasBackdrop = osSupportsBackdrop && !reduceTransparency && !highContrast;

    root.dataset.winVersion = generation;
    root.dataset.winBackdrop = hasBackdrop ? "acrylic" : "none";
    root.classList.toggle("win-reduce-transparency", reduceTransparency || !osSupportsBackdrop);
    root.classList.toggle("win-high-contrast", highContrast);

    if (lastBackdropState !== hasBackdrop) {
      lastBackdropState = hasBackdrop;
      options.onBackdropChange?.(hasBackdrop);
    }
  };

  const applyMyGoPrefs = (prefs: ThemePreferences | undefined) => {
    if (!prefs) return;
    mygoReduceTransparency = !!prefs.reduceTransparency;
    mygoHighContrast = !!prefs.highContrast;
    syncSurfaceState();
  };

  if (isMyGo()) {
    try {
      applyMyGoPrefs(preferences());
    } catch {
      // ignore if preferences unavailable
    }
    try {
      onPreferences(applyMyGoPrefs);
    } catch {
      // ignore if subscription unavailable
    }
  }

  reduceTransparencyMQ.addEventListener("change", syncSurfaceState);
  onAppSettingsChange(syncSurfaceState);
  highContrastMQ.addEventListener("change", syncSurfaceState);
  forcedColorsMQ.addEventListener("change", syncSurfaceState);
  syncSurfaceState();

  // 3. Detect Windows 10 vs Windows 11 21H2 vs Windows 11 22H2+ via WebView2 User-Agent Client Hints
  const uaData = (navigator as Navigator & { userAgentData?: NavigatorUAData }).userAgentData;
  if (uaData && typeof uaData.getHighEntropyValues === "function") {
    uaData
      .getHighEntropyValues(["platformVersion"])
      .then((values) => {
        const info = parseWindowsPlatformVersion(values?.platformVersion);
        generation = info.generation;
        osSupportsBackdrop = info.supportsBackdrop;
        syncSurfaceState();
      })
      .catch(() => {
        // Keep default state if high-entropy client hints are unavailable.
      });
  }
}

import { onAppSettingsChange, windowBlurEnabled } from "./settings";
import { isMyGo, onPreferences, preferences, runtime, type ThemePreferences } from "mygo-runtime";

export interface MacOSUIOptions {
  /**
   * Called on macOS when the system appearance determines the default 3D
   * viewport scene preset ("dark" in Dark Mode, "studio" in Light Mode),
   * unless the user has manually picked a scene preset in this session.
   */
  onAutoScenePreset?: (preset: "dark" | "studio") => void;
  /**
   * Called on macOS whenever the system appearance initializes or switches
   * between Light and Dark Mode, so the translucent 3D canvas can adapt its
   * lighting, plane/grid tints, edges, and sketch colors live.
   */
  onThemeChange?: (theme: "dark" | "light") => void;
  /**
   * Called on macOS whenever translucent vibrancy availability changes
   * (enabled by default, disabled when Reduce Transparency or High Contrast is active).
   */
  onBackdropChange?: (enabled: boolean) => void;
}

let initialized = false;
let userOverrodeScenePreset = false;
let splashDismissed = false;
let splashFallbackTimer: number | null = null;

/** Reports whether the page is running inside a MyGo window on macOS. */
export function isMacOSPlatform(): boolean {
  if (document.documentElement.dataset.platform === "darwin") {
    return true;
  }
  if (isMyGo()) {
    try {
      return runtime().platform === "darwin";
    } catch {
      return /mac/i.test(`${navigator.platform || ""} ${navigator.userAgent || ""}`);
    }
  }
  return false;
}

/** Prevents automatic Dark/Light changes from overriding a user's manual scene preset. */
export function markUserScenePresetOverride(): void {
  userOverrodeScenePreset = true;
}

/** Reports whether the user has manually chosen a scene preset in this session. */
export function isUserScenePresetOverridden(): boolean {
  return userOverrodeScenePreset;
}

function dismissSplashNow(): void {
  if (splashDismissed) return;
  splashDismissed = true;
  if (splashFallbackTimer !== null) {
    window.clearTimeout(splashFallbackTimer);
    splashFallbackTimer = null;
  }

  const splash = document.getElementById("launch-splash");
  if (!splash) return;

  let removed = false;
  const cleanup = () => {
    if (removed) return;
    removed = true;
    splash.remove();
  };

  splash.addEventListener("transitionend", cleanup, { once: true });
  splash.classList.add("is-dismissing");
  window.setTimeout(cleanup, 360);
}

/**
 * Dismisses the inline `#launch-splash` overlay smoothly after 2 animation
 * frames (ensuring the WebGL canvas has presented its first frame).
 * Safe to call multiple times or on any platform.
 */
export function dismissLaunchSplash(): void {
  if (splashDismissed) return;
  const splash = document.getElementById("launch-splash");
  if (!splash) {
    splashDismissed = true;
    return;
  }
  requestAnimationFrame(() => {
    requestAnimationFrame(() => {
      dismissSplashNow();
    });
  });
}

/**
 * Initializes macOS AppKit UI integration:
 * - Ensures `[data-platform="darwin"]` and live `[data-theme="dark" | "light"]`
 * - Syncs default 3D viewport scenePreset with macOS Dark/Light mode
 * - Subscribes to `mygo` desktop accessibility preferences (`reduceTransparency`, `highContrast`)
 * - Arms a safety timeout so `#launch-splash` can never get stuck on startup
 */
export function initMacOSUI(options: MacOSUIOptions = {}): void {
  if (initialized) return;
  initialized = true;

  // Safety fallback so #launch-splash can never remain stuck even if IPC fails.
  if (!splashDismissed && document.getElementById("launch-splash")) {
    splashFallbackTimer = window.setTimeout(() => {
      dismissSplashNow();
    }, 5000);
  }

  if (!isMacOSPlatform()) {
    return;
  }

  const root = document.documentElement;
  root.dataset.platform = "darwin";

  // 1. Live Dark / Light appearance sync + default viewport scenePreset
  const darkMQ = window.matchMedia("(prefers-color-scheme: dark)");
  const applyTheme = (isDark: boolean) => {
    const theme: "dark" | "light" = isDark ? "dark" : "light";
    root.dataset.theme = theme;
    options.onThemeChange?.(theme);
    if (!userOverrodeScenePreset) {
      options.onAutoScenePreset?.(isDark ? "dark" : "studio");
    }
  };
  applyTheme(darkMQ.matches);
  darkMQ.addEventListener("change", (ev) => {
    applyTheme(ev.matches);
  });

  // 2. Reduce Transparency & High Contrast preferences (mygo + CSS media queries)
  const reduceTransparencyMQ = window.matchMedia("(prefers-reduced-transparency: reduce)");
  const highContrastMQ = window.matchMedia("(prefers-contrast: more)");

  let mygoReduceTransparency = false;
  let mygoHighContrast = false;
  let lastVibrancyState: boolean | null = null;

  const syncAccessibilityClasses = () => {
    const reduceTransparency = !windowBlurEnabled() || mygoReduceTransparency || reduceTransparencyMQ.matches;
    const highContrast = mygoHighContrast || highContrastMQ.matches;
    const hasVibrancy = !reduceTransparency && !highContrast;

    root.dataset.macVibrancy = hasVibrancy ? "sidebar" : "none";
    root.classList.toggle("mac-reduce-transparency", reduceTransparency);
    root.classList.toggle("mac-high-contrast", highContrast);

    if (lastVibrancyState !== hasVibrancy) {
      lastVibrancyState = hasVibrancy;
      options.onBackdropChange?.(hasVibrancy);
    }
  };

  const applyMyGoPrefs = (prefs: ThemePreferences | undefined) => {
    if (!prefs) return;
    mygoReduceTransparency = !!prefs.reduceTransparency;
    mygoHighContrast = !!prefs.highContrast;
    syncAccessibilityClasses();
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

  reduceTransparencyMQ.addEventListener("change", syncAccessibilityClasses);
  onAppSettingsChange(syncAccessibilityClasses);
  highContrastMQ.addEventListener("change", syncAccessibilityClasses);
  syncAccessibilityClasses();
}

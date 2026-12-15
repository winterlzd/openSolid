// Coalesce camera, hover and scene changes. WebViews may pause animation
// callbacks behind another window. A document edit still needs one real frame
// before the UI can report the new revision as displayed.
export class FrameQueue {
  private frame?: number;
  private deadline?: number;
  private disposed = false;
  private dirty = false;
  private preparing = false;
  private native = false;
  private watchdog?: number;
  private nativePending = false;
  private readonly displayFrame = () => {
    if (!this.nativePending) return;
    this.cancelNative();
    this.native = true;
    this.flush(performance.now());
  };

  get displayLinked() { return this.native; }

  private cancelNative() {
    if (!this.nativePending) return;
    this.nativePending = false;
    window.removeEventListener("opensolid-display-frame", this.displayFrame);
    window.clearTimeout(this.watchdog);
  }

  private schedule() {
    const bridge = (window as Window & { webkit?: { messageHandlers?: {
      openSolidDisplay?: { postMessage: (s: string) => void }
    } } }).webkit?.messageHandlers?.openSolidDisplay;
    if (bridge && !document.hidden) {
      this.nativePending = true;
      window.addEventListener("opensolid-display-frame", this.displayFrame);
      // If AppKit stops delivering ticks (e.g. a screen is detached), go
      // back to the browser clock. Never race two clocks during a gesture.
      this.watchdog = window.setTimeout(() => {
        this.cancelNative();
        this.native = false;
        this.frame = window.requestAnimationFrame(this.flush);
      }, 64);
      try { bridge.postMessage("frame"); return; }
      catch { this.cancelNative(); }
    }
    this.native = false;
    this.frame = window.requestAnimationFrame(this.flush);
  }

  constructor(
    private readonly paint: (now: number) => void,
    private readonly prepare?: () => void,
  ) {}

  // Process pointer input before deciding to draw. A hover that changes
  // nothing costs no render. A preview that changes appears in this same RAF.
  requestInput() {
    if (!this.disposed && !this.preparing && !this.nativePending && this.frame === undefined) {
      this.schedule();
    }
  }

  request(documentChanged = false) {
    if (this.disposed) return;
    this.dirty = true;
    if (this.preparing) return;
    this.requestInput();
    if (documentChanged && this.deadline === undefined) {
      this.deadline = window.setTimeout(() => {
        if (!this.nativePending && this.frame === undefined) return;
        this.cancelNative();
        if (this.frame !== undefined) window.cancelAnimationFrame(this.frame);
        this.flush(performance.now());
      }, 250);
    }
  }

  private readonly flush = (now: number) => {
    this.frame = undefined;
    window.clearTimeout(this.deadline);
    this.deadline = undefined;
    if (this.disposed) return;
    this.preparing = true;
    try {
      this.prepare?.();
    } finally {
      this.preparing = false;
      if (this.dirty && !this.disposed) {
        this.dirty = false;
        this.paint(now);
      }
    }
  };

  dispose() {
    this.disposed = true;
    this.cancelNative();
    if (this.frame !== undefined) window.cancelAnimationFrame(this.frame);
    window.clearTimeout(this.deadline);
    this.frame = undefined;
    this.deadline = undefined;
  }
}

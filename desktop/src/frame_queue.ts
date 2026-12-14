// Coalesce camera, hover and scene changes. WebViews may pause animation
// callbacks behind another window. A document edit still needs one real frame
// before the UI can report the new revision as displayed.
export class FrameQueue {
  private frame?: number;
  private deadline?: number;
  private disposed = false;

  private dirty = false;
  private preparing = false;

  constructor(
    private readonly paint: (now: number) => void,
    private readonly prepare?: () => void,
  ) {}

  // Process pointer input before deciding to draw. A hover that changes
  // nothing costs no render. A preview that changes appears in this same RAF.
  requestInput() {
    if (!this.disposed && !this.preparing && this.frame === undefined) {
      this.frame = window.requestAnimationFrame(this.flush);
    }
  }

  request(documentChanged = false) {
    if (this.disposed) return;
    this.dirty = true;
    if (this.preparing) return;
    this.requestInput();
    if (documentChanged && this.deadline === undefined) {
      this.deadline = window.setTimeout(() => {
        if (this.frame === undefined) return;
        window.cancelAnimationFrame(this.frame);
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
    if (this.frame !== undefined) window.cancelAnimationFrame(this.frame);
    window.clearTimeout(this.deadline);
    this.frame = undefined;
    this.deadline = undefined;
  }
}

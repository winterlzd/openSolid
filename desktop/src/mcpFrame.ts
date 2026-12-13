// Called by the native bridge on demand. Read only the 3D canvas, on the
// same animation frame as the draw (WebGL may discard its buffer afterwards).
export function installMCPFrame(canvas: HTMLCanvasElement, invalidate: () => void) {
  const read = (doc: string, revision: number, image: boolean) =>
    new Promise<string>(resolve => {
      let frame = 0;
      const finish = (result: string) => {
        clearTimeout(timeout);
        cancelAnimationFrame(frame);
        resolve(result);
      };
      const timeout = window.setTimeout(() => finish("pending"), 2500);
      const check = () => {
        const info = canvas.dataset;
        const current = Number(info.revision || 0);
        if (current > revision || (current === revision && info.doc !== doc)) return finish("stale");
        if (info.renderer === "lost" || info.renderer === "unavailable") return finish(info.renderer);
        if (current !== revision || info.renderer !== "webgl2" || canvas.hidden) {
          frame = requestAnimationFrame(check);
          return;
        }
        if (!image) return finish("ready");
        try {
          const preview = document.createElement("canvas");
          const scale = Math.min(1, 640 / Math.max(canvas.width, canvas.height));
          preview.width = Math.max(1, Math.round(canvas.width * scale));
          preview.height = Math.max(1, Math.round(canvas.height * scale));
          const ctx = preview.getContext("2d");
          if (!ctx) return finish("unavailable");
          ctx.drawImage(canvas, 0, 0, preview.width, preview.height);
          finish(preview.toDataURL("image/jpeg", 0.84));
        } catch {
          finish("unavailable");
        }
      };
      // Schedule the draw first so check runs after it, before compositing.
      if (image) invalidate();
      frame = requestAnimationFrame(check);
    });
  Object.assign(canvas, { openSolidReadFrame: read });
}

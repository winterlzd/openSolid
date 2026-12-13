// Run with Playwright Core and its Chromium installed, against bun run dev:web.
const { chromium } = require("playwright-core");
const assert = require("node:assert/strict");

(async () => {
  const browser = await chromium.launch({ args: ["--enable-unsafe-swiftshader"] });
  try {
    const dpr = Number(process.env.DPR || 1);
    const page = await browser.newPage({ deviceScaleFactor: dpr, viewport: { width: 1000, height: 700 } });
    const errors = [];
    page.on("pageerror", e => errors.push(e.message));
    await page.route("**/viewport-test", route => route.fulfill({
      contentType: "text/html",
      body: '<body style="margin:0"><div style="width:960px;height:640px;position:relative"><canvas style="width:100%;height:100%"></canvas><div></div></div>',
    }));
    await page.goto((process.argv[2] || "http://127.0.0.1:5173") + "/viewport-test");
    const result = await page.evaluate(async () => {
      const { Viewport } = await import("/src/viewport.ts");
      const { SphereGeometry, BoxGeometry } = await import("/node_modules/three/build/three.module.js");
      const canvas = document.querySelector("canvas");
      const frame = () => new Promise(resolve => requestAnimationFrame(resolve));
      let updates = 0, commits = 0, depth = 0, picks = 0, frames = 0;
      const vp = new Viewport(canvas, canvas.nextElementSibling, {
        onCanvasMove() {}, onCursor() {},
        onFeatureHandleDrag(_, value, done) {
          depth = value;
          if (done) commits++; else updates++;
        },
      });
      const pick = vp.pick.bind(vp);
      vp.pick = (...args) => { picks++; return pick(...args); };
      const render = vp.render.bind(vp);
      vp.render = () => { frames++; render(); };
      const sphere = new SphereGeometry(40, 128, 64).toNonIndexed();
      const body = { id: "sphere", positions: sphere.attributes.position.array, normals: sphere.attributes.normal.array };
      vp.setSnapshot({ docType: "part", docId: "smoke", revision: 1, bodies: [body], sketches: [] });
      vp.setVisibility({ planes: false });
      vp.setStandardView("front", false);
      vp.fit("all", false);
      await frame();
      await frame();
      const times = [];
      for (let i = 0; i < 20; i++) {
        const start = performance.now();
        vp.pickAt(475 + i, 312);
        times.push(performance.now() - start);
      }
      const box = new BoxGeometry(20, 10, 10).translate(10, 0, 0).toNonIndexed();
      const preview = { positions: box.attributes.position.array, normals: box.attributes.normal.array };
      vp.setGhostPreview({ op: "cut", bodies: [preview], handle: {
        id: "extrude-depth", value: 20, origin: {x:0,y:0,z:0}, dir: {x:1,y:0,z:0}, fixedDepth: 0,
      } });
      await frame();
      const tip = vp.project(vp.handleGroup.children[1].position);
      // Synthetic events lack a browser-owned pointer ID.
      canvas.setPointerCapture = () => {};
      const send = (type, x) => canvas.dispatchEvent(new PointerEvent(type, { clientX:x, clientY:tip.y, button:0 }));
      const shaft = vp.handleGroup.children[0].geometry;
      picks = 0;
      send("pointerdown", tip.x);
      const start = performance.now();
      for (let i = 0; i < 100; i++) send("pointermove", tip.x + i * 0.6);
      const burstMs = performance.now() - start;
      await frame();
      const liveDepth = depth;
      const liveScale = vp.previewGroup.matrix.elements[0];
      send("pointerup", tip.x + 75);
      await frame();
      const drag = { picks, commits, updates, liveDepth, depth, liveScale, burstMs, reused: shaft === vp.handleGroup.children[0].geometry };
      const check = (ok, message) => { if (!ok) throw Error(message); };
      const second = vp.project(vp.handleCone.position);
      send("pointerdown", second.x);
      send("pointermove", second.x + 90);
      send("pointerup", second.x + 10);
      await frame();
      check(depth > drag.depth && depth < drag.depth + 5 && commits === 2 && updates === 1, "release before RAF");
      const last = depth;
      const third = vp.project(vp.handleCone.position);
      send("pointerdown", third.x);
      send("pointermove", third.x + 45);
      await frame();
      check(depth > last, "repeat drag");
      send("pointercancel", third.x + 45);
      await frame();
      check(depth === last && Math.abs(vp.previewGroup.matrix.elements[0] * 20 - last) < 1e-6, "cancel restores original depth");

      // A reverse extrusion from x=12 with the second cap fixed at x=19.
      const spec = { id: "extrude-depth", value: 20, origin: {x:12,y:0,z:0}, dir: {x:-1,y:0,z:0}, fixedDepth: 7 };
      vp.setGhostPreview({ op: "boss", bodies: [preview], handle: spec });
      await frame();
      const reverse = vp.project(vp.handleCone.position);
      send("pointerdown", reverse.x);
      send("pointermove", reverse.x - 40);
      await frame();
      const transform = x => vp.target.clone().set(x, 0, 0).applyMatrix4(vp.previewGroup.matrixWorld).x;
      check(Math.abs(transform(19) - 19) < 1e-6 && Math.abs(transform(-8) - (12 - depth)) < 1e-6, "reverse and second cap");
      send("pointerup", reverse.x - 40);
      vp.clearGhostPreview();
      check(vp.previewGroup.matrix.elements[0] === 1 && !vp.handleGroup.visible, "cleanup");
      const silhouette = vp.bodyCache[0].silhouetteLines;
      const buffer = silhouette.geometry;
      vp.setStandardView("iso");
      for (let i = 0; i < 120 && vp.anim; i++) await frame();
      check(!vp.anim && vp.frameId === null, "animation did not settle");
      await frame();
      const before = frames;
      for (let i = 0; i < 100; i++) vp.invalidate();
      await frame();
      await frame();
      const mergedFrames = frames - before;
      canvas.parentElement.style.width = "720px";
      await frame();
      await frame();
      const center = vp.project(vp.target);
      check(canvas.openSolidFrame.frames === frames && canvas.openSolidFrame.drawCalls > 0, "frame statistics");
      check(silhouette.geometry.drawRange.count > 0, "silhouette missing");
      check(vp.pickAt(center.x, center.y, "face")?.bodyId === "sphere", "resized picking");
      const output = { drag, mergedFrames, center, width:canvas.width, silhouetteReused: buffer === silhouette.geometry,
        pickMedianMs: times.sort((a,b) => a-b)[10], renderer: canvas.dataset.renderer };
      vp.dispose();
      return output;
    });
    console.log(result);
    assert.deepEqual(errors, []);
    assert.equal(result.renderer, "webgl2");
    assert.equal(result.width, 720 * Math.min(2, dpr));
    assert.ok(Math.abs(result.center.x - 360) < 0.01);
    assert.equal(result.mergedFrames, 1);
    assert.equal(result.drag.commits, 1);
    assert.equal(result.drag.updates, 1);
    assert.equal(result.drag.picks, 0);
    assert.ok(result.drag.depth > result.drag.liveDepth && result.drag.liveDepth > 20);
    assert.ok(Math.abs(result.drag.liveScale * 20 - result.drag.liveDepth) < 1e-6);
    assert.ok(result.drag.reused && result.silhouetteReused);
  } finally {
    await browser.close();
  }
})();

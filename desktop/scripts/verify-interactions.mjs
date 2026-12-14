// Run via bun run test:interactions. TestBrowserInteractions supplies a
// loopback-only in-memory Go workspace, distinct from the running application.
import assert from "node:assert/strict";
import { existsSync } from "node:fs";
import { chromium } from "playwright-core";

const url = process.argv[2];
assert.match(url, /^http:\/\/127\.0\.0\.1:\d+$/);
const chrome = process.env.OPEN_SOLID_CHROME || [
  "/usr/bin/google-chrome", "/usr/bin/chromium", "/usr/bin/chromium-browser",
  "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe",
].find(path => existsSync(path));
const browser = await chromium.launch({
  executablePath: chrome,
  headless: true,
  args: ["--use-angle=swiftshader", "--enable-unsafe-swiftshader", "--disable-dev-shm-usage"],
});
const errors = [];
const state = async () => (await (await fetch(url + "/__e2e/state")).json()).result;
const rpc = async (name, ...args) => {
  const res = await fetch(url + "/rpc/Solid." + name, { method: "POST", body: JSON.stringify(args) });
  const data = await res.json();
  assert.ok(!data.error, data.error);
  return data.result;
};
const ready = async page => {
  await page.waitForSelector('html[data-boot=ready] #canvas[data-renderer=webgl2]');
  await page.waitForTimeout(380); // allow the 260ms Normal To / Fit transition to settle
};
async function open(platform = "linux", dpr = 1) {
  const page = await browser.newPage({ viewport: { width: 1520, height: 988 }, deviceScaleFactor: dpr });
  page.setDefaultTimeout(10000);
  page.on("pageerror", error => errors.push(error.message));
  await page.addInitScript(platform => {
    const events = {};
    window.trigger = (name, data) => (events[name] ?? []).forEach(fn => fn(data));
    window.mygo = {
      platform, locale: "zh-CN",
      on(name, fn) { (events[name] ??= []).push(fn); return () => {}; },
      call: (method, ...args) => window.mygo.callWith(method, args),
      callWith: async (method, args) => {
        const response = await fetch("/rpc/" + method, { method: "POST", body: JSON.stringify(args) });
        const json = await response.json();
        if (!response.ok || json.error) throw Error(json.error || response.status);
        return json.result;
      },
    };
  }, platform);
  await page.goto(url);
  await ready(page);
  return page;
}
async function waitForDocument(page, check) {
  const end = Date.now() + 8000;
  let doc;
  do {
    doc = await state();
    if (check(doc)) {
      await page.waitForFunction(rev => document.getElementById("canvas").dataset.revision === String(rev), doc.revision);
      return doc;
    }
    await page.waitForTimeout(32);
  } while (Date.now() < end);
  throw Error("Missing document update. " + JSON.stringify(doc.sketch).slice(0, 1000) + " " + await page.locator("#toast").innerText());
}
const reset = () => fetch(url + "/__e2e/reset", { method: "POST" });

async function settings() {
  await reset();
  const page = await open();
  const has = key => page.locator('[data-key="plane:' + key + '"]').first().isVisible();
  const side = async label => {
    await page.keyboard.press("Control+4");
    await page.waitForFunction(s => document.getElementById("view-name").innerText.includes(s), label);
  };
  assert.ok(await has("Right"));
  await side("右视");
  await page.keyboard.press("Control+1");
  await page.keyboard.press("Shift+ArrowLeft");
  await page.waitForFunction(() => document.getElementById("view-name").innerText.includes("右视"));
  await page.evaluate(() => window.trigger("command","view:prev"));
  await page.waitForFunction(() => document.getElementById("view-name").innerText.includes("前视"));
  await page.locator("#tb-settings").click();
  assert.equal(await page.locator("#set-gb-views").isChecked(), false);
  assert.equal(await page.locator("#set-sketch-grid").isChecked(), false);
  await page.locator("#set-gb-views").check();
  await page.locator("#set-sketch-grid").check();
  await page.locator("#set-reverse-wheel").check();
  await page.locator("#set-arrow-degrees").selectOption("30");
  await page.locator(".settings-footer [data-settings-close]").click();
  assert.ok(await has("Left") && !(await has("Right")));
  await page.keyboard.press("Control+1");
  await side("左视");
  await page.reload();
  await ready(page);
  assert.ok(await has("Left"));
  await page.keyboard.press("Space");
  const choices = await page.locator(".orient-popover").innerText();
  assert.equal(choices.split("左视").length, 2);
  assert.ok(!choices.includes("右视"));
  await page.keyboard.press("Escape");
  await page.locator('[data-key="plane:Left"]').first().dblclick();
  const doc = await waitForDocument(page, d => d.sketch);
  assert.equal(doc.sketch.supportRef.id, "Left");
  assert.equal(doc.sketch.plane.xdir.z, 1);
  await page.locator("#tb-settings").click();
  assert.ok(await page.locator("#set-sketch-grid").isChecked());
  assert.equal(await page.locator("#set-arrow-degrees").inputValue(), "30");
  assert.ok(await page.locator("#set-reverse-wheel").isChecked());
  await page.locator("#set-reset-btn").click();
  assert.equal(await page.locator("#set-arrow-degrees").inputValue(), "15");
  assert.ok(!(await page.locator("#set-reverse-wheel").isChecked()));
  await page.keyboard.press("Escape");
  await page.reload();
  await ready(page);
  await page.locator('.mtab[data-panel="tree"]').click();
  assert.ok(await has("Right"));
  assert.equal((await state()).sketch.supportRef.id, "Left");
  await page.close();
  console.log("PASS side-view settings, persistence, shortcuts and saved plane");
}

async function sketch() {
  await reset();
  const page = await open();
  await page.locator('[data-key="plane:Front"]').first().dblclick();
  await waitForDocument(page, d => d.sketch);
  await page.waitForTimeout(350);
  const bb = await page.locator("#canvas").boundingBox();
  const x = bb.x + bb.width / 2, y = bb.y + bb.height / 2;
  const click = (a, b) => page.mouse.click(x + a, y - b);
  const move = (a, b, steps = 1) => page.mouse.move(x + a, y - b, { steps });
  const count = n => waitForDocument(page, d => d.sketch.entities.length === n);
  await page.keyboard.press("l");
  await click(0, 0);
  await click(150, 0);
  await count(1);
  await move(150, 3);
  await page.waitForTimeout(80);
  await move(150, 100, 8);
  await click(150, 100);
  const corner = await count(2);
  assert.deepEqual(corner.sketch.entities.map(e => e.kind), ["line", "line"]);
  assert.deepEqual(corner.sketch.constraints.map(c => c.kind).sort(), ["coincident", "fixed", "horizontal", "vertical"]);
  await page.keyboard.press("a");
  await move(195, 145);
  await click(195, 145);
  const arc = await count(3);
  assert.equal(arc.sketch.entities[2].kind, "arc");
  assert.ok(arc.sketch.constraints.some(c => c.kind === "tangent"));
  await page.keyboard.press("Escape");
  await page.keyboard.press("Control+z");
  await count(2);

  // A live drag is visible but has no intermediate history or revision.
  await move(150, 100);
  await page.mouse.down();
  const preview = page.waitForResponse(res => res.url().endsWith("/Solid.PreviewSketchMove"));
  await move(150, 160, 4);
  assert.ok((await preview).ok());
  assert.deepEqual((await state()).sketch.entities, corner.sketch.entities);
  await page.mouse.up();
  const moved = await waitForDocument(page, d => d.sketch.entities[1].pts[1].y > corner.sketch.entities[1].pts[1].y * 1.4);
  assert.equal(moved.sketch.entities.length, 2);
  await page.keyboard.press("Control+z");
  const undone = await waitForDocument(page, d => d.revision !== moved.revision);
  assert.deepEqual(undone.sketch.entities, corner.sketch.entities);

  await page.keyboard.press("r");
  await page.keyboard.down("Shift");
  await move(-240, -90);
  await page.mouse.down();
  await move(-135, -145, 5);
  await page.mouse.up();
  await page.keyboard.up("Shift");
  const rect = await count(6);
  const points = rect.sketch.entities.slice(2).flatMap(e => e.pts);
  const span = axis => Math.max(...points.map(p => p[axis])) - Math.min(...points.map(p => p[axis]));
  assert.ok(Math.abs(span("x") - span("y")) < 1e-6);
  await page.keyboard.press("Control+z");
  await count(2);
  await page.locator('[data-sketch-mode="threePtCenterRect"]').click();
  await click(-145, 70);
  await click(-90, 110);
  await click(-110, 150);
  const rotated = await count(8); // four sides and two construction diagonals
  assert.equal(rotated.sketch.entities.slice(-2).filter(e => e.construction).length, 2);
  await page.keyboard.press("Control+z");
  await count(2);

  await page.evaluate(() => window.trigger("command", "sketch:slot"));
  await page.locator('[data-sketch-mode="slotCenterArc"]').click();
  await click(-210, -80);
  await click(-120, -80);
  await move(-210, 10, 5);
  await click(-210, 10);
  assert.equal((await state()).sketch.entities.length, 2);
  await move(-210, 32);
  await click(-210, 32);
  const slot = await count(7);
  assert.ok(slot.sketch.solved);
  assert.equal(slot.sketch.entities.slice(-5).filter(e => e.kind === "arc").length, 5);
  assert.equal(slot.sketch.constraints.filter(c => c.kind === "tangent").length, 4);
  await page.keyboard.press("Control+z");
  await count(2);
  await page.locator('[data-sketch-mode="slot"]').click();
  const input = page.locator("#tool-slot-w");
  await input.fill("8");
  await input.press("Tab");
  await page.locator("#tool-slot-fixed:checked").waitFor();
  await click(-160, -120);
  await click(-30, -120);
  const straight = await count(7);
  const cap = straight.sketch.entities.slice(-5).find(e => e.kind === "arc");
  assert.ok(Math.abs(Math.hypot(cap.pts[1].x-cap.pts[0].x,cap.pts[1].y-cap.pts[0].y) - 4) < 1e-5);
  await page.keyboard.press("Control+z");
  await count(2);
  await page.keyboard.press("l");
  const quick = page.locator(".sk-quick-snaps");
  await quick.locator("summary").click();
  await quick.locator('[data-snap="midpoint"]').click();
  await click(78,2); await click(151,49);
  const mid = await count(3);
  assert.equal(mid.sketch.constraints.filter(c => c.kind === "midpoint").length, 2);
  await quick.locator("summary", { hasText:"自动" }).waitFor();
  await page.keyboard.press("Escape");
  await page.keyboard.press("Control+z");
  await count(2);
  await page.keyboard.press("Enter");
  await quick.locator("summary").click();
  await quick.locator('[data-snap="off"]').dblclick();
  await click(4,4); await click(-120,6);
  const free = await count(3);
  assert.ok(Math.abs(free.sketch.entities.at(-1).pts[0].x) > 0.01);
  await quick.locator("summary", { hasText:"连续" }).waitFor();
  await page.mouse.click(x-180,y-80,{button:"right"});
  await page.locator(".ctx-item", { hasText:"快速捕捉" }).click();
  await page.locator(".ctx-item", { hasText:"自动捕捉" }).click();
  await quick.locator("summary", { hasText:"自动" }).waitFor();
  await page.keyboard.press("Escape");
  await page.keyboard.press("Control+z");
  await count(2);
  await page.keyboard.press("z");
  await page.keyboard.press("Shift+z");
  // Emulate WebKit's cumulative scale across two events. Duplicate ctrl+wheel
  // input inside the same native pinch must not add another zoom.
  await page.evaluate(async ({x,y})=>{
    const c = document.getElementById("canvas");
    function gesture(type, scale) {
      const e = new MouseEvent(type,{clientX:x,clientY:y,cancelable:true});
      Object.defineProperty(e,"scale",{value:scale});
      if (c.dispatchEvent(e)) throw Error("native zoom was not prevented");
    }
    gesture("gesturestart",1);
    gesture("gesturechange",1.5);
    c.dispatchEvent(new WheelEvent("wheel",{clientX:x,clientY:y,ctrlKey:true,deltaY:50,cancelable:true}));
    gesture("gesturechange",2);
    gesture("gestureend",2);
    await new Promise(requestAnimationFrame);
  },{x,y});
  await page.keyboard.press("l");
  await click(0,0); await click(-150,0);
  const zoomed = (await count(3)).sketch.entities.at(-1);
  assert.ok(Math.abs(zoomed.pts[1].x*2+corner.sketch.entities[0].pts[1].x)<.1);
  await page.close();
  console.log("PASS WebKit pinch, keyboard zoom and repeat tool");
  console.log("PASS line jitter, tangent arc, undo, drag preview, final drop, Shift-square, rotated rectangle, arc/straight slots, quick snap filter and lock");
}

async function numericSketch() {
  await reset();
  const page = await open();
  await page.setViewportSize({width:1100,height:695});
  await page.locator('[data-key="plane:Front"]').first().dblclick();
  await waitForDocument(page,d=>d.sketch);
  await page.waitForTimeout(350);
  const bb = await page.locator("#canvas").boundingBox();
  const x = bb.x + bb.width/2, y=bb.y+bb.height/2;
  await page.mouse.click(x-80,y-100,{button:"right"});
  await page.locator(".ctx-item",{hasText:"草图数字输入"}).click();
  await page.keyboard.press("r");
  await page.mouse.click(x,y);
  await page.mouse.move(x+200,y-124);
  await page.keyboard.type("48");
  await page.keyboard.press("Tab");
  await page.locator(".sk-size.locked",{hasText:"48 mm"}).waitFor();
  await page.mouse.move(x+135,y-87);
  await page.keyboard.type("22.5");
  await page.keyboard.press("Enter");
  const rect=await waitForDocument(page,d=>d.sketch.entities.length===4);
  assert.equal(rect.sketch.dof,0);
  assert.deepEqual(rect.sketch.constraints.filter(c=>c.kind==="distance").map(c=>c.value),[48,22.5]);
  await page.keyboard.press("Control+z");
  const undone=await waitForDocument(page,d=>!d.sketch.entities.length);
  assert.equal(undone.sketch.constraints.length,0);
  await page.keyboard.press("c");
  await page.mouse.click(x,y);
  await page.mouse.move(x+80,y);
  await page.keyboard.type("16");
  await page.keyboard.press("Enter");
  const circle=await waitForDocument(page,d=>d.sketch.entities.length===1);
  assert.equal(circle.sketch.entities[0].radius,8);
  assert.equal(circle.sketch.constraints.find(c=>c.kind==="diameter").value,16);
  await page.keyboard.press("Control+z");
  await waitForDocument(page,d=>!d.sketch.entities.length);
  await page.evaluate(()=>window.trigger("command","sketch:circle3pt"));
  await page.mouse.click(x-70,y); await page.mouse.click(x+70,y);
  await page.mouse.click(x,y-70,{button:"right"});
  const tri=await waitForDocument(page,d=>d.sketch.entities.length===1);
  assert.equal(tri.sketch.entities[0].kind,"circle");
  await page.keyboard.press("Escape");
  await page.locator('button.cmd[data-command="sketch:circle3pt"]:not(.active)').first().waitFor();
  await page.keyboard.press("Control+z");
  await waitForDocument(page,d=>!d.sketch.entities.length);
  await page.keyboard.press("l");
  await page.mouse.click(x,y);
  await page.mouse.move(x+100,y);
  await page.keyboard.type("32");
  await page.keyboard.press("Tab");
  await page.keyboard.type("30");
  await page.keyboard.press("Enter");
  const line=await waitForDocument(page,d=>d.sketch.entities.length===1);
  assert.equal(line.sketch.dof,0);
  const angle=line.sketch.constraints.find(c=>c.kind==="angle");
  assert.equal(angle.dir,"xAxis");
  assert.ok(Math.abs(angle.value-30)<1e-6);
  assert.ok(Math.abs(line.sketch.entities[0].pts[1].y-16)<1e-6);
  await page.waitForFunction(() => {
    const marker = document.querySelector(".rel-glyph");
    const dims = [...document.querySelectorAll(".lbl.dim")].filter(el=>el.offsetWidth);
    if (!marker || !marker.offsetWidth || dims.length!==2) return false;
    const a = marker.getBoundingClientRect();
    return dims.every(el => {
      const b = el.getBoundingClientRect();
      return a.bottom<=b.top || a.top>=b.bottom || a.left>=b.right || a.right<=b.left;
    });
  });
  const fits = () => page.evaluate(() =>
    ["#workspace","#canvas","#tb-settings","#statusbar"].every(selector=>{
      const r=document.querySelector(selector).getBoundingClientRect();
      return r.x>=0 && r.y>=0 && r.right<=innerWidth+1 && r.bottom<=innerHeight+1;
    }));
  assert.ok(await fits(), "sketch toolbar must not expand the workspace at 1100px");
  await page.keyboard.press("Control+z");
  await waitForDocument(page,d=>!d.sketch.entities.length);
  await page.locator("#tool-line-mode").selectOption("vertical");
  await page.mouse.click(x,y);
  await page.keyboard.type("18");
  await page.keyboard.press("Enter");
  const vertical=await waitForDocument(page,d=>d.sketch.entities.length===1);
  assert.equal(vertical.sketch.dof,0);
  assert.ok(vertical.sketch.constraints.some(c=>c.kind==="vertical"));
  assert.ok(Math.abs(vertical.sketch.entities[0].pts[1].y-18)<1e-6);
  await page.setViewportSize({width:1920,height:1160});
  assert.ok(await fits());
  console.log("PASS numeric inputs, dimension hit areas, one undo, perimeter circle, split button and layout");
  await page.close();
}

async function navigate() {
  await reset();
  const { sketchId } = await rpc("BeginSketch", "Front");
  for (const radius of [42, 16]) await rpc("AddEntity", { kind: "circle", pts: [{ x: 0, y: 0 }], radius });
  await rpc("FinishSketch");
  const doc = await rpc("AddFeature", { kind: "extrude", sketchId, op: "boss", depth: 40 });
  const page = await open("darwin", 2);
  const canvas = page.locator("#canvas");
  const bb = await canvas.boundingBox();
  const x = bb.x + bb.width / 2, y = bb.y + bb.height / 2;
  const run = async accelerated => {
    await page.mouse.move(x, y);
    const [width, height] = await canvas.evaluate(c => {
      delete c.dataset.navigation;
      return [c.width, c.height];
    });
    await page.mouse.down({ button: "middle" });
    await page.evaluate(async ({ x, y }) => {
      const c = document.getElementById("canvas");
      for (let i = 1; i <= 36; i++) {
        c.dispatchEvent(new PointerEvent("pointermove", {
          isPrimary: true, pointerType: "mouse", pointerId: 1, buttons: 4,
          clientX: x + 3 * i, clientY: y + Math.sin(i / 8) * 36, bubbles: true,
        }));
        await new Promise(requestAnimationFrame);
      }
    }, { x, y });
    await page.mouse.up({ button: "middle" });
    await page.waitForFunction(([w, h]) => {
      const c = document.getElementById("canvas");
      return c.dataset.navigation && c.width === w && c.height === h;
    }, [width, height]);
    const stats = await canvas.evaluate(c => JSON.parse(c.dataset.navigation));
    assert.equal(stats.width * stats.height < width * height, accelerated);
    assert.deepEqual(await canvas.boundingBox(), bb);
    assert.equal((await state()).revision, doc.revision);
    console.log("Navigation", { accelerated, width, height, stats });
    await page.waitForTimeout(400);
  };
  await run(true);
  await page.locator("#tb-settings").click();
  await page.locator("#set-adaptive-navigation").uncheck();
  await page.keyboard.press("Escape");
  await run(false);
  await page.close();
  console.log("PASS adaptive navigation at 2x, restore, CSS bounds and opt-out");
}

try {
  await settings();
  await sketch();
  await numericSketch();
  await navigate();
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
}

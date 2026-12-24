// Run via bun run test:interactions. TestBrowserInteractions supplies a
// loopback-only in-memory Go workspace, distinct from the running application.
import assert from "node:assert/strict";
import { existsSync } from "node:fs";
import { execFileSync } from "node:child_process";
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
  args: process.env.OPEN_SOLID_E2E_GPU === "1" ? ["--enable-gpu", ...(process.platform==="darwin"?["--use-angle=metal"]:[])]
    : ["--use-angle=swiftshader", "--enable-unsafe-swiftshader", "--disable-dev-shm-usage"],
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
async function open(platform = "linux", dpr = 1, entry = "", graphicsFailure = "") {
  const page = await browser.newPage({ viewport: { width: 1520, height: 988 }, deviceScaleFactor: dpr });
  page.setDefaultTimeout(10000);
  page.on("pageerror", error => errors.push(error.message));
  await page.addInitScript(({platform, graphicsFailure}) => {
    if (graphicsFailure) {
      const getContext = HTMLCanvasElement.prototype.getContext;
      HTMLCanvasElement.prototype.getContext = function (kind, options) {
        if (kind === "webgl2" && (graphicsFailure === "all" || options?.antialias)) return null;
        return getContext.call(this, kind, options);
      };
    }
    const events = {};
    window.trigger = (name, data) => (events[name] ?? []).forEach(fn => fn(data));
    window.triggerAsync = (name, data) => Promise.all((events[name] ?? []).map(fn => fn(data)));
    window.mygo = {
      platform, locale: "zh-CN",
      on(name, fn) { (events[name] ??= []).push(fn); return () => {}; },
      call: (method, ...args) => window.mygo.callWith(method, args),
      callWith: async (method, args, options) => {
        // The canvas sends semantic commands to its host window. Capture the
        // outbound panel model here. Geometry and edits still use the Go RPC.
        if (method === "Solid.WorkspaceSync" && location.pathname === "/canvas.html") {
          if (args[0] === "state") window.nativeState = JSON.parse(args[1]);
          if (args[0] === "catalog") window.nativeCatalog = JSON.parse(args[1]);
          if (args[0] === "restartSoftwareRendering") window.softwareRestartRequested = true;
          return;
        }
        const response = await fetch("/rpc/" + method, { method: "POST", body: JSON.stringify(args), signal: options?.signal });
        const json = await response.json();
        if (!response.ok || json.error) throw Error(json.error || response.status);
        return json.result;
      },
    };
  }, {platform, graphicsFailure});
  await page.goto(url + entry);
  if (graphicsFailure === "all") {
    await page.waitForSelector('html[data-boot=ready] #canvas[data-renderer=unavailable]');
  } else {
    await ready(page);
  }
  return page;
}

async function windowsGraphicsStartup() {
  await reset();
  const compatible = await open("win32", 1, "/canvas.html", "antialias");
  assert.equal(await compatible.locator("#canvas").getAttribute("data-webgl-profile"), "compatibility");
  await compatible.close();

  const unavailable = await open("win32", 1, "/canvas.html", "all");
  await unavailable.waitForFunction(() => window.nativeCatalog?.icons.rebuild && window.nativeState?.tree?.length);
  await unavailable.getByRole("button", { name: "使用软件渲染重启" }).click();
  assert.equal(await unavailable.evaluate(() => window.softwareRestartRequested), true);
  await unavailable.evaluate(() => window.trigger("workspace:input", JSON.stringify({ kind: "new", id: "drawing" })));
  await unavailable.waitForSelector("#drawing-stage svg .drw-sheet-bg");
  assert.equal(await unavailable.locator(".viewport-failure").isVisible(), false);
  await unavailable.close();
  await reset();

  const software = await open("win32", 1, "/canvas.html?graphics=software", "all");
  assert.equal(await software.getByRole("button", { name: "使用软件渲染重启" }).count(), 0);
  await software.close();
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

const settingsButton = (page, name) => page.getByRole("dialog", {name:"设置", exact:true}).getByRole("button", {name, exact:true});
async function openSettings(page, category) {
  await page.locator("#tb-settings").click();
  await settingsButton(page, category).click();
}
async function confirmSettings(page) {
  await settingsButton(page, "确定").click();
  await page.locator("#settings-modal").waitFor({state:"detached"});
}

async function settings() {
  await reset();
  const page = await open("darwin");
  const button = name => settingsButton(page, name);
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
  await button("外观").waitFor();
  assert.equal(await page.locator("#settings-modal nav button").count(),9);
  await page.locator("#set-windowBlur").uncheck();
  await page.locator("#set-controls-triad").uncheck();
  await button("工程图").click();
  assert.equal(await page.locator("#set-gbViews").isChecked(), false);
  await page.locator("#set-gbViews").check();
  await button("关系与捕捉").click();
  assert.equal(await page.locator("#set-sketch-gridSnap").isChecked(), false);
  await page.locator("#set-sketch-gridSnap").check();
  await button("视图").click();
  await page.locator("#set-controls-reverseWheel").check();
  await page.locator("#set-controls-arrowDegrees").selectOption("30");
  await page.locator("#set-controls-fitStandard").check();
  await confirmSettings(page);
  assert.ok(await page.locator("#triad-canvas").isHidden());
  assert.equal(await page.locator("html").getAttribute("data-mac-vibrancy"), "none");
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
  assert.ok(!(await page.locator("#set-windowBlur").isChecked()));
  await button("视图").click();
  assert.equal(await page.locator("#set-controls-arrowDegrees").inputValue(), "30");
  assert.ok(await page.locator("#set-controls-reverseWheel").isChecked());
  await button("重置本页").click();
  assert.equal(await page.locator("#set-controls-arrowDegrees").inputValue(), "15");
  assert.ok(!(await page.locator("#set-controls-reverseWheel").isChecked()));
  await button("关系与捕捉").click();
  assert.ok(await page.locator("#set-sketch-gridSnap").isChecked());
  await page.keyboard.press("Escape");
  await openSettings(page, "视图");
  assert.equal(await page.locator("#set-controls-arrowDegrees").inputValue(), "30");
  await button("全部重置").click();
  await confirmSettings(page);
  assert.equal(await page.locator("html").getAttribute("data-mac-vibrancy"), "sidebar");
  assert.ok(await page.locator("#triad-canvas").isVisible());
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

  // Start rightwards from the vertical line. The initial direction selects
  // a normal arc, even when the final point is closer to the tangent.
  await page.evaluate(() => window.trigger("command", "sketch:arcTangent"));
  await move(150, 100);
  await page.mouse.down();
  await move(180, 100, 2);
  await move(210, 180, 3);
  await page.mouse.up();
  const normal = await count(3);
  assert.equal(normal.sketch.entities[2].kind, "arc");
  assert.equal(normal.sketch.solved, true);
  assert.ok(normal.sketch.constraints.some(c => c.kind === "perpendicular"));
  assert.equal(normal.sketch.constraints.filter(c => c.kind === "coincident").length, 2);
  assert.ok(!normal.sketch.constraints.some(c => c.kind === "tangent"));
  await page.keyboard.press("Escape");
  await page.keyboard.press("Control+z");
  await count(2);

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
  console.log("PASS line jitter, tangent and normal arcs, undo, drag preview, final drop, Shift-square, rotated rectangle, arc/straight slots, quick snap filter and lock");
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
    const marker = [...document.querySelectorAll("#viewport .rel-glyph")].find(el => el.offsetWidth);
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
  await page.keyboard.press("Escape");
  await page.keyboard.press("F5");
  await page.locator('[data-filter="sketchEntity"]').click();
  const hitStyle = selector => page.locator(selector).first().evaluate(el => getComputedStyle(el).pointerEvents);
  assert.equal(await hitStyle(".lbl.dim"),"none");
  assert.equal(await hitStyle("#viewport .rel-glyph"),"none");
  await page.keyboard.press("F6");
  assert.notEqual(await hitStyle(".lbl.dim"),"none");
  await page.setViewportSize({width:1920,height:1160});
  assert.ok(await fits());
  console.log("PASS numeric inputs, dimension hit areas, one undo, perimeter circle, split button and layout");
  await page.close();
}

async function selectOther() {
  await reset();
  const { sketchId } = await rpc("BeginSketch", "Front");
  await rpc("AddRectangle", {x:-40,y:-30}, {x:40,y:30});
  await rpc("FinishSketch");
  const part = await rpc("AddFeature", { kind:"extrude", sketchId, op:"boss", depth:24 });
  const page = await open();
  await page.keyboard.press("Control+1");
  await page.waitForTimeout(420);
  const middle = async () => {
    const bb = await page.locator("#canvas").boundingBox();
    return [bb.x + bb.width/2, bb.y + bb.height/2];
  };
  let [x,y] = await middle();
  const rows = page.locator(".other-list [role=option]");
  const openAt = async (x,y) => {
    await page.mouse.click(x,y,{button:"right"});
    await page.locator(".ctx-item", {hasText:"选择其他"}).click();
    await rows.first().waitFor();
    assert.equal(await rows.count(), 2);
  };
  await openAt(x+45,y-28);
  assert.match(await rows.nth(0).innerText(), /24 mm/);
  assert.match(await rows.nth(1).innerText(), /, 0 mm/);
  const xy = async row => (await row.locator("small").innerText()).split(", ").slice(0,2);
  assert.deepEqual(await xy(rows.nth(0)), await xy(rows.nth(1)), "orthographic depth must preserve XY");
  assert.equal(await page.locator("#canvas").getAttribute("data-projection"), "orthographic");
  await page.mouse.click(x+45,y-28,{button:"right"});
  assert.equal(await rows.nth(0).isDisabled(), true);
  assert.equal(await rows.nth(1).getAttribute("aria-selected"), "true");
  await page.keyboard.press("Escape");
  await rows.first().waitFor({state:"detached"});
  assert.equal((await state()).revision, part.revision);
  await openSettings(page, "视图");
  await page.locator("#set-controls-perspective").check();
  await confirmSettings(page);
  await page.locator('#canvas[data-projection="perspective"]').waitFor();
  await openAt(x+45,y-28);
  assert.notDeepEqual(await xy(rows.nth(0)),await xy(rows.nth(1)), "perspective should converge");
  await page.keyboard.press("Escape");
  await page.evaluate(() => window.trigger("command","view:perspective"));
  await page.locator('#canvas[data-projection="orthographic"]').waitFor();
  await openAt(x+45,y-28);
  assert.equal(await rows.nth(0).isDisabled(),false);
  await page.keyboard.press("Tab");
  assert.equal(await rows.nth(1).getAttribute("aria-selected"), "true");
  await page.mouse.wheel(0,-100);
  await page.locator('.other-list [aria-selected=true]',{hasText:"24 mm"}).waitFor();
  await rows.nth(1).hover();
  await rows.nth(1).click();
  await page.evaluate(() => window.trigger("command", "sketch:new"));
  const rear = await waitForDocument(page, d => !!d.sketch);
  assert.ok(Math.abs(rear.sketch.plane.origin.z) < 1e-9);
  assert.equal(rear.sketch.plane.xdir.x,-1);
  await page.waitForTimeout(380);
  [x,y] = await middle();
  const segment = async (dx,dy,n) => {
    await page.keyboard.press("l");
    await page.mouse.move(x-dx,y-dy);
    await page.mouse.down();
    await page.mouse.move(x+dx,y+dy,{steps:4});
    await page.mouse.up();
    const doc = await waitForDocument(page,d=>d.sketch.entities.length===n);
    await page.keyboard.press("Escape");
    return doc.sketch.entities.at(-1).id;
  };
  const a = await segment(120,30,1);
  const b = await segment(0,100,2);
  await openAt(x,y);
  await page.locator(".other-list [role=option]",{hasText:b}).click();
  await page.keyboard.press("Delete");
  const deleted = await waitForDocument(page,d=>d.sketch.entities.length===1);
  assert.equal(deleted.sketch.entities[0].id, a);
  await page.keyboard.press("Control+z");
  const restored = await waitForDocument(page,d=>d.sketch.entities.length===2);
  assert.equal(restored.sketch.entities[1].id, b);

  // Start an independent two-line chain. The selected earlier diagonal
  // crosses the vertical segment, without sharing its endpoints.
  await page.keyboard.press("l");
  for (const [dx,dy,n] of [[-110,-156,2], [72,-156,3], [72,-92,4]]) {
    await page.mouse.click(x+dx,y+dy);
    await waitForDocument(page,d=>d.sketch.entities.length===n);
  }
  await page.keyboard.press("Escape");
  const chain = async (dx,dy,add,count) => {
    await page.mouse.click(x+dx,y+dy,{button:"right"});
    const menu = page.locator(".ctx-item",{hasText:"选择链"});
    await menu.click({modifiers:add?["Control"]:[]});
    await page.waitForFunction(n=>document.querySelectorAll("#sk-sel-chips .pm-chip").length===n,count);
  };
  await chain(-90,-156,false,2);
  await chain(-80,-20,true,3);
  await page.keyboard.press("Delete");
  const remainder = await waitForDocument(page,d=>d.sketch.entities.length===1);
  assert.equal(remainder.sketch.entities[0].id,b);
  await page.keyboard.press("Control+z");
  await waitForDocument(page,d=>d.sketch.entities.length===4);
  await page.close();
  console.log("PASS Select Other, temporary hide, rear support, crossing, Ctrl + Select Chain and undo");
}

async function loops() {
  await reset();
  const { sketchId } = await rpc("BeginSketch", "Front");
  await rpc("AddRectangle", {x:-40,y:-30}, {x:40,y:30});
  await rpc("AddEntity", {kind:"circle",pts:[{x:0,y:0}],radius:10});
  await rpc("FinishSketch");
  await rpc("AddFeature", {kind:"extrude",sketchId,op:"boss",depth:18});
  const source = await rpc("BeginSketch","Front");
  const page = await open();
  // From isometric, immediately fit and right-click the final front-view
  // edge. This must work without a delay between camera commands.
  await page.keyboard.press("Control+7");
  await page.waitForTimeout(420);
  await page.keyboard.press("Control+1");
  await page.keyboard.press("f");
  const bb = await page.locator("#canvas").boundingBox();
  const x = bb.x+bb.width/2, y = bb.y+bb.height/2;
  const s = Math.min(bb.width/80,bb.height/60)/1.28;
  const convert = n => page.locator(".ct-btn", {hasText:"转换实体引用 ("+n+")"});
  const switchFace = page.locator(".ct-btn", {hasText:"切换相邻面"});
  const context = label => page.locator(".ctx-item",{hasText:label}).first();
  await page.mouse.click(x+40*s,y+8*s,{button:"right"});
  await context("选择环").click();
  await convert(4).waitFor();
  await switchFace.click();
  await switchFace.waitFor();
  await switchFace.click();
  await convert(4).click();
  const outer = await waitForDocument(page,d=>d.sketch.entities.length===4);
  assert.equal(outer.revision,source.revision+1);
  assert.ok(outer.sketch.entities.every(e=>e.kind==="line" && e.projection?.edgeTopoId));
  await page.keyboard.press("Control+z");
  await waitForDocument(page,d=>d.sketch.entities.length===0);
  await page.mouse.click(x+22*s,y-5*s);
  await convert(1).waitFor();
  await page.keyboard.down("Control");
  await page.mouse.click(x+10*s,y);
  await page.keyboard.up("Control");
  await switchFace.waitFor();
  await convert(1).click();
  const inner = await waitForDocument(page,d=>d.sketch.entities.length===1);
  assert.equal(inner.sketch.entities[0].kind,"circle");
  assert.ok(Math.abs(inner.sketch.entities[0].radius-10)<1e-6);
  await page.keyboard.press("Control+z");
  await waitForDocument(page,d=>d.sketch.entities.length===0);
  await page.mouse.click(x-10*s,y,{button:"right"});
  await context("选择相切").click();
  await convert(1).click();
  const single = await waitForDocument(page,d=>d.sketch.entities.length===1);
  assert.equal(single.sketch.entities[0].kind,"circle");
  await page.mouse.move(x+22*s,y-5*s);
  await page.mouse.down();
  await page.mouse.move(x-22*s,y+5*s,{steps:5});
  await page.mouse.up();
  assert.equal(await page.locator(".ct-btn").count(),0);
  assert.equal((await state()).revision,single.revision);
  console.log("PASS Select Loop, opposite face, Ctrl-edge inner rim, tangency, conversion and undo");
  await page.close();
}

async function filters() {
  await reset();
  const page = await open();
  const bar = page.locator("#filter-bar"), canvas = page.locator("#canvas");
  const active = () => canvas.getAttribute("data-filters");
  const press = key => page.keyboard.press(key);
  const filter = kind => bar.locator('[data-filter="'+kind+'"]').click();
  const chips = page.locator("#sk-sel-chips .pm-chip");
  const count = n => page.waitForFunction(n => document.querySelectorAll("#sk-sel-chips .pm-chip").length === n,n);

  await press("x");
  assert.equal(await active(),"face");
  assert.equal(await bar.locator("button").count(),1);
  await press("F5");
  assert.ok(await bar.getByText("顶点 V").isVisible());
  await press("e");
  await press("v");
  assert.equal(await active(),"vertex edge face");
  await press("F6");
  assert.equal(await active(),null);
  assert.equal(await bar.locator("button[aria-pressed=true]").count(),3);
  await press("F6");
  assert.equal(await active(),"vertex edge face");
  await filter("clear");
  assert.equal(await active(),null);
  await filter("plane");
  await page.locator('[data-key="plane:Front"]').first().dblclick();
  await waitForDocument(page,d => !!d.sketch);
  await page.waitForTimeout(360);
  assert.equal(await active(),null);
  const box = await canvas.boundingBox();
  const x = box.x+box.width/2, y = box.y+box.height/2;
  await filter("sketchEntity");
  await press("l");
  assert.equal(await active(),null,"a drawing command uses its own snapping");
  await page.mouse.click(x-108,y);
  await page.mouse.click(x+108,y);
  const line = await waitForDocument(page,d => d.sketch.entities.length === 1);
  await press("Escape");
  assert.equal(await active(),"sketchEntity");
  await page.mouse.click(x-108,y);
  await count(1);
  assert.match(await chips.first().innerText(),/直线/);
  await filter("clear");
  await filter("sketchPoint");
  await page.mouse.click(x+108,y);
  await count(1);
  assert.match(await chips.first().innerText(),/#1/);
  await press("Delete");
  await page.locator("#toast",{hasText:"端点不能单独删除"}).waitFor();
  assert.equal((await state()).revision,line.revision);
  const marquee = async (a,b,add) => {
    if (add) await page.keyboard.down("Control");
    await page.mouse.move(x+a-20,y-25);
    await page.mouse.down();
    await page.mouse.move(x+b+20,y+25,{steps:4});
    await page.mouse.up();
    if (add) await page.keyboard.up("Control");
  };
  await marquee(-108,-108,false);
  await count(1);
  assert.match(await chips.first().innerText(),/#0/);
  await marquee(108,108,true);
  await count(2);
  await filter("clear");
  await filter("dimension");
  await page.mouse.click(x+64,y);
  await count(0);
  await filter("all");
  assert.equal(await active(),"sketchPoint sketchEntity dimension relation");
  await press("F5");
  await press("F6");
  assert.ok(!await bar.isVisible());
  await press("F6");
  assert.ok(await bar.isVisible());
  await filter("show");
  await filter("clear");
  await page.evaluate(() => window.trigger("command","sketch:finish"));
  await waitForDocument(page,d => !d.sketch);
  assert.equal(await active(),"plane");
  await page.close();
  console.log("PASS F5/F6, E/X/V, selection scopes, point-only marquee, Ctrl-append, safe Delete");
}

async function motionDraw() {
  const page = await browser.newPage();
  page.on("pageerror", error => errors.push(error.message));
  const content = execFileSync("bun", ["build","--target=browser","--format=iife","scripts/motion-blur-draw.ts"],
    {encoding:"utf8",maxBuffer:6<<20});
  await page.addScriptTag({content});
  const {left, stopped, right, off} = await page.evaluate(() => window.motionSamples);
  assert.deepEqual(stopped, [255,255,255]);
  assert.deepEqual(off, [0,255,255]);
  assert.ok(left[0] === 255 && left[1] === 255 && left[2] > 0 && left[2] < 255);
  assert.deepEqual(right, left.slice().reverse());
  await page.close();
  console.log("PASS directional blur, stationary and disabled output", left, stopped, right, off);
}

async function assemblyDraw() {
  const page = await browser.newPage();
  page.on("pageerror", error => errors.push(error.message));
  page.on("console", msg => { if (msg.type() === "error") errors.push(msg.text()); });
  const content = execFileSync("bun", ["build","--target=browser","--format=iife","scripts/assembly-draw.ts"],
    {encoding:"utf8",maxBuffer:6<<20});
  await page.addScriptTag({content});
  const frames = Math.min(90, Math.max(0, Number(process.env.OPEN_SOLID_ASSEMBLY_FRAMES) | 0));
  const result = await page.evaluate(n => window.verifyAssemblyDraw(n),frames);
  const [solid,mask,restored,mixed,clipped] = result.stats;
  assert.deepEqual(solid.calls, [242,2]);
  assert.deepEqual(mask.calls, [242,4]);
  assert.deepEqual(restored.calls, solid.calls);
  assert.equal(restored.foreground,solid.foreground);
  assert.ok(mixed.calls[1] < 12 && clipped.calls[1] < 10);
  console.log("PASS assembly instancing, colours, pose, selection, masking and clipping",JSON.stringify(result));
  await page.close();
}

// Separate from the normal throughput measurement. One input per completed
// WebGL fence measures the input-to-completion upper bound, including browser
// scheduling and polling. A signalled fence does not measure screen scanout.
async function completedFrames(page,accelerated,x,y) {
  const canvas=page.locator("#canvas");
  await canvas.evaluate((c,mode)=>c.dispatchEvent(new CustomEvent("opensolid-test-buffer",{detail:mode})),accelerated?"adaptive2x":"fixed2x");
  await page.mouse.move(x,y);
  await page.mouse.down({button:"middle"});
  const sample=await canvas.evaluate(async (c,{x,y})=>{
    const gl=c.getContext("webgl2"), ext=gl.getExtension("WEBGL_debug_renderer_info");
    const renderer=ext?gl.getParameter(ext.UNMASKED_RENDERER_WEBGL):gl.getParameter(gl.RENDERER);
    const times=[];
    for(let i=1;i<=27;i++) {
      const painted=new Promise((resolve,reject)=>{
        const timer=setTimeout(()=>reject(Error("no navigation frame")),4000);
        c.addEventListener("opensolid-test-painted",()=>{clearTimeout(timer);resolve();},{once:true});
      });
      const start=performance.now();
      c.dispatchEvent(new PointerEvent("pointermove",{isPrimary:true,pointerType:"mouse",pointerId:1,buttons:4,
        clientX:x+i*3,clientY:y+Math.sin(i/8)*36,bubbles:true}));
      await painted;
      const sync=gl.fenceSync(gl.SYNC_GPU_COMMANDS_COMPLETE,0);
      if(!sync) throw Error("missing WebGL fence");
      gl.flush();
      try {
        for (;;) {
          const status=gl.clientWaitSync(sync,0,0);
          if(status===gl.ALREADY_SIGNALED || status===gl.CONDITION_SATISFIED) break;
          if(status===gl.WAIT_FAILED || performance.now()-start>4000) throw Error("WebGL fence failed");
          await new Promise(resolve=>setTimeout(resolve,1));
        }
      } finally { gl.deleteSync(sync); }
      if(i>3) times.push(performance.now()-start);
    }
    times.sort((a,b)=>a-b);
    const pct=p=>+times[Math.ceil(times.length*p)-1].toFixed(2);
    return {renderer,dpr:devicePixelRatio,width:c.width,height:c.height,count:times.length,medianMs:pct(.5),p95Ms:pct(.95),error:gl.getError()};
  },{x,y});
  await page.mouse.up({button:"middle"});
  await canvas.evaluate(c=>c.dispatchEvent(new CustomEvent("opensolid-test-buffer",{detail:"reset"})));
  assert.equal(sample.error,0);
  if (process.env.OPEN_SOLID_E2E_GPU === "1") {
    assert.doesNotMatch(sample.renderer,/swiftshader|llvmpipe|software|basic render driver/i);
    if (process.platform === "darwin") assert.match(sample.renderer,/Metal Renderer/i);
  }
  assert.equal(sample.width*sample.height<2400*1500,accelerated);
  console.log("WebGL fence",JSON.stringify({accelerated,...sample}));
}

async function navigate() {
  await reset();
  let doc;
  if (process.env.OPEN_SOLID_NAV_MODEL === "gears") {
    await rpc("NewDoc","assembly");
    const seed=await rpc("InsertComponent",{presetKind:"gear40",fixed:true});
    const source=seed.assembly.components[0];
    doc=await rpc("AddComponentPattern",{kind:"linear",sourceIds:[source.id],
      dir1:{x:1,y:0,z:0},spacing1:90,count1:20,dir2:{x:0,y:1,z:0},spacing2:90,count2:20});
    const instances=doc.assembly.components.length;
    assert.equal(instances,400);
    assert.equal(doc.assembly.components.filter(c=>c.geometryOf===source.id).length,instances-1);
    const triangles=instances*source.bodies.reduce((sum,b)=>sum+b.triangles,0);
    assert.ok(triangles>500000);
    console.log("Navigation model",JSON.stringify({instances,triangles}));
  } else {
    const { sketchId } = await rpc("BeginSketch", "Front");
    for (const radius of [42, 16]) await rpc("AddEntity", { kind: "circle", pts: [{ x: 0, y: 0 }], radius });
    await rpc("FinishSketch");
    doc = await rpc("AddFeature", { kind: "extrude", sketchId, op: "boss", depth: 40 });
  }
  const page = await open("darwin", 2);
  page.on("console", msg => {
    if (/Shader Error|INVALID_FRAMEBUFFER|GL_INVALID|Framebuffer is incomplete/.test(msg.text())) errors.push(msg.text());
  });
  await openSettings(page, "性能");
  const motionBlur = page.locator("#set-controls-motionBlur");
  assert.ok(await motionBlur.isChecked());
  await motionBlur.uncheck();
  await confirmSettings(page);
  await page.reload();
  await ready(page);
  await openSettings(page, "性能");
  assert.ok(!await motionBlur.isChecked());
  await settingsButton(page, "重置本页").click();
  assert.ok(await motionBlur.isChecked());
  await confirmSettings(page);
  const canvas = page.locator("#canvas");
  if (doc.assembly) assert.equal(Number(await canvas.getAttribute("data-instanced-copies")),doc.assembly.components.length);
  const bb = await canvas.boundingBox();
  const x = bb.x + bb.width / 2, y = bb.y + bb.height / 2;
  const run = async accelerated => {
    // Start both trials from the same orientation and framing.
    await page.keyboard.press("Control+7");
    await page.waitForTimeout(400);
    await page.keyboard.press("f");
    await page.waitForTimeout(410);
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
    assert.equal(stats.gesture,"orbit");
    assert.equal(stats.adaptive,accelerated);
    assert.equal(stats.blurredFrames > 0, accelerated);
    assert.equal(stats.displayLink, false);
    assert.equal(await canvas.evaluate(c => c.getContext("webgl2").getError()), 0);
    assert.deepEqual([stats.idleWidth,stats.idleHeight],[width,height]);
    assert.ok(stats.calls>0 && stats.submitP95Ms>=0);
    if (doc.assembly) assert.ok(stats.calls<50,"dense assembly returned to per-copy draw calls");
    assert.ok(stats.intervals >= 32, "one captured gesture should not split on slow frames");
    assert.deepEqual(await canvas.boundingBox(), bb);
    assert.equal((await state()).revision, doc.revision);
    console.log("Navigation", JSON.stringify(stats));
    if (process.env.OPEN_SOLID_NAV_FENCES==="1") await completedFrames(page,accelerated,x,y);
    await page.waitForTimeout(400);
  };
  const trials = Number(process.env.OPEN_SOLID_NAV_TRIALS ?? 1);
  assert.ok(Number.isInteger(trials) && trials >= 1 && trials <= 5);
  for (let i=0; i<trials; i++) {
    // Alternate which mode runs first to reduce warm-up bias.
    for (const accelerated of i%2 ? [false,true] : [true,false]) {
      await openSettings(page, "性能");
      await page.locator("#set-adaptiveNavigation").setChecked(accelerated);
      await motionBlur.setChecked(accelerated);
      await confirmSettings(page);
      await run(accelerated);
    }
  }
  await page.close();
  console.log("PASS adaptive navigation at 2x, restore, CSS bounds and opt-out");
}

async function displayPages() {
  const fixture=await browser.newPage();
  try {
    await fixture.addScriptTag({content:execFileSync("bun",["build","--target=browser","--format=iife","scripts/viewport-pages.ts"],{encoding:"utf8",maxBuffer:6<<20})});
    await fixture.evaluate(()=>window.verifyViewportPages());
    console.log("PASS shared source, hidden owners, pose, same-revision reuse, stale response, CPU/GPU eviction and batching");
  } finally { await fixture.close(); }
  await reset();
  await rpc("NewDoc","assembly");
  for(const [i,presetKind] of ["block","plate"].entries()) await rpc("InsertComponent",{presetKind,hasPos:true,pos:{x:i*70,y:0,z:0},fixed:true});
  const start=await state();
  const page=await open("darwin",2);
  const pages=[];
  page.on("request",r=>{if(r.url().endsWith("/rpc/Solid.ViewportPage")) pages.push(r.postDataJSON());});
  await openSettings(page,"性能");
  await page.locator("#set-lightweight").check();
  await confirmSettings(page);
  const progress=page.locator(".geometry-status");
  await progress.filter({hasText:"轻量化"}).waitFor();
  const next=await state();
  assert.equal(pages.length,0);
  assert.equal(next.revision,start.revision);
  assert.ok(next.assembly.components.every(c=>c.bodies.every(b=>b.deferred && !b.positions.length)));
  const first=await page.locator("#canvas").screenshot();
  for (const [index,c] of next.assembly.components.entries()) {
    const response=page.waitForResponse(r=>r.url().endsWith("/rpc/Solid.ViewportPage"));
    await page.locator(`[data-key="component:${c.id}"]`).first().click();
    const data=await (await response).json();
    assert.ok(data.result[0].positions.length>0);
    assert.equal(pages[index][2][0].component,c.id);
  }
  await progress.waitFor({state:"hidden"});
  assert.ok(!first.equals(await page.locator("#canvas").screenshot()));
  assert.equal((await state()).revision,start.revision);
  const refreshed=page.waitForResponse("**/rpc/Solid.StateFor");
  await page.evaluate(()=>window.trigger("command","refresh"));
  await (await refreshed).finished();
  await page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
  assert.ok(!await progress.isVisible() && pages.length===2,"refresh lost resident geometry");
  await page.reload();
  await ready(page);
  await progress.filter({hasText:"轻量化"}).waitFor();
  let release;
  const held=new Promise(resolve=>{release=resolve;});
  await page.route("**/rpc/Solid.ViewportPage",async route=>{
    await held;
    await route.abort().catch(()=>{});
  },{times:1});
  const started=page.waitForRequest("**/rpc/Solid.ViewportPage");
  await progress.getByRole("button",{name:"加载可见项"}).click();
  await started;
  await page.keyboard.press("Escape");
  await progress.filter({hasText:"已暂停"}).waitFor();
  release();
  await progress.getByRole("button",{name:"继续加载"}).click();
  await progress.waitFor({state:"hidden"});
  assert.equal((await state()).revision,start.revision);
  await page.close();
  console.log("PASS lightweight assembly, selected source fetches, pause, resume and unchanged document");
}

async function cancelRebuild() {
  await reset();
  const sk=await rpc("BeginSketch","Front");
  await rpc("AddRectangle",{x:-30,y:-20},{x:30,y:20});
  await rpc("FinishSketch");
  await rpc("AddFeature",{kind:"extrude",sketchId:sk.sketchId,op:"boss",depth:30});
  await rpc("SetUnits", "cm");
  await rpc("Undo");
  const page=await open();
  const before=await state();
  assert.ok(before.canUndo && before.canRedo);
  for (const [command, method] of [["forceRebuild", "RebuildAll"], ["undo", "Undo"], ["redo", "Redo"]]) {
    const held = await fetch(url + "/__e2e/wait-for-rebuild", {method:"POST"});
    const result = page.waitForResponse("**/rpc/Solid." + method);
    await page.evaluate(id => { window.rebuildCommand = window.triggerAsync("command", id); }, command);
    assert.equal(await held.json(), true, command);
    const cancel = page.waitForResponse("**/rpc/Solid.CancelRebuild");
    await page.keyboard.press("Escape");
    assert.equal((await (await cancel).json()).result, true);
    assert.match((await (await result).json()).result.message, /重建已取消/);
    // A received RPC response can precede the UI clearing its rebuild guard.
    await page.evaluate(() => window.rebuildCommand);
    const after = await state();
    for (const k of ["revision", "bodyRev", "volume", "units", "undoLabel", "redoLabel"]) assert.equal(after[k], before[k], command + " changed " + k);
  }
  await page.evaluate(()=>window.triggerAsync("command","rebuild"));
  await waitForDocument(page,d=>d.revision>before.revision && d.volume===before.volume);
  await page.close();
  console.log("PASS Esc cancels rebuild, undo and redo, preserves both stacks and allows another rebuild");
}

async function ambiguousReferences() {
  await reset();
  const fixture=await (await fetch(url+"/__e2e/split-support",{method:"POST"})).json();
  assert.ok(fixture.problem,"expected a broken support");
  const page=await open();
  const before=await state();
  const canvas=page.locator("#canvas");
  // Compare just the viewport pixels. The changing select text and backdrop
  // must not count as evidence of a successful geometry highlight.
  await page.addStyleTag({content: ".reference-repair, .reference-repair::backdrop { opacity: 0 !important; }"});
  await page.keyboard.press("Control+1");
  await page.waitForTimeout(400);
  const clean=await canvas.screenshot();
  await page.evaluate(()=>window.trigger("command","repairReference"));
  const dialog=page.locator(".reference-repair");
  const to=dialog.getByLabel("替换为");
  await dialog.locator("output").filter({hasText:"已高亮 2 项"}).waitFor();
  assert.match(await dialog.locator("output").innerText(),/2 个候选，请重新选择/);
  assert.equal(await to.inputValue(),"");
  assert.ok(await dialog.getByRole("button",{name:"应用"}).isDisabled());
  const both=await canvas.screenshot();
  assert.ok(!clean.equals(both),"candidate faces not visible");
  await to.selectOption({index:1});
  await dialog.locator("output").filter({hasText:"已高亮 1 项"}).waitFor();
  assert.ok(!both.equals(await canvas.screenshot()),"candidate change did not update highlight");
  await dialog.getByRole("button",{name:"关闭"}).click();
  await dialog.waitFor({state:"detached"});
  assert.ok(clean.equals(await canvas.screenshot()),"candidate highlight was not cleared");
  assert.equal((await state()).revision,before.revision);
  await page.close();
  console.log("PASS split support, explicit selection, candidate highlighting and cancel");
}

async function repairDatumEndpoint() {
  await reset();
  const sk=await rpc("BeginSketch","Front");
  await rpc("AddRectangle",{x:-30,y:-20},{x:30,y:20});
  await rpc("FinishSketch");
  await rpc("AddFeature",{kind:"extrude",sketchId:sk.sketchId,op:"boss",depth:30});
  const part=await state();
  const e=part.bodies[0].edgeGroups.find(e=>e.a.z===e.b.z && e.a.x!==e.b.x);
  await rpc("ApplyDatum",{kind:"edge",edgeId:e.topoId,fraction:0},part.docId,part.revision);
  const before=await state();
  assert.deepEqual(before.datums[0].pos,e.a);
  const page=await open();
  const canvas=page.locator("#canvas");
  await page.addStyleTag({content: ".reference-repair, .reference-repair::backdrop { opacity: 0 !important; }"});
  const clean=await canvas.screenshot();
  await page.evaluate(()=>window.trigger("command","repairReference"));
  const dialog=page.locator(".reference-repair");
  const to=dialog.getByLabel("替换为");
  await dialog.locator("output").filter({hasText:"已高亮 1 项"}).waitFor();
  assert.match(await dialog.getByLabel("原始引用").inputValue(),/^vertex:/);
  assert.equal(await to.inputValue(),"");
  assert.ok(!clean.equals(await canvas.screenshot()),"endpoint not drawn");
  await to.selectOption({index:1});
  await dialog.getByRole("button",{name:"试算"}).click();
  await dialog.locator("output").filter({hasText:"试算通过"}).waitFor();
  assert.equal((await state()).revision,before.revision);
  await dialog.getByRole("button",{name:"应用"}).click();
  await dialog.waitFor({state:"detached"});
  const changed=await waitForDocument(page,d=>d.revision>before.revision);
  assert.deepEqual(changed.datums[0].pos,e.b);
  await page.keyboard.press("Control+z");
  const restored=await waitForDocument(page,d=>d.revision>changed.revision);
  assert.deepEqual(restored.datums[0].pos,e.a);
  await page.close();
  console.log("PASS endpoint highlight, explicit rebind, trial and undo");
}

async function profileRecovery() {
  await reset();
  await rpc("BeginSketch","Front");
  const pts=[[0,0],[20,0],[20,10],[0,10],[0,.03]].map(([x,y])=>({x,y}));
  for(let i=0;i<4;i++) await rpc("AddEntity",{kind:"line",pts:pts.slice(i,i+2)});
  const before=await state();
  const page=await open();
  await page.evaluate(()=>window.trigger("command","sketch:checkProfile"));
  await page.click("#repair-gaps");
  page.once("dialog",d=>{assert.match(d.message(),/1 个重合关系/);void d.accept();});
  await page.click("#m-ok");
  await waitForDocument(page,d=>d.sketch.constraints.length===1);
  await page.evaluate(()=>window.trigger("command","undo"));
  await waitForDocument(page,d=>d.sketch.constraints.length===0);
  assert.deepEqual((await state()).sketch.entities,before.sketch.entities);
  await page.close();
  console.log("PASS profile diagnosis, repair preview, commit and undo");
}

async function componentDrag() {
  await reset();
  await rpc("NewDoc", "assembly");
  const fixed = await rpc("InsertComponent", {presetKind:"block", hasPos:true, pos:{x:0,y:0,z:0}});
  const id = fixed.assembly.components[0].id;
  const base = await rpc("ToggleComponentFixed", id);
  assert.equal(base.assembly.components[0].fixed, false);
  const page = await open("darwin");
  try {
    const canvas = page.locator("#canvas");
    const box = await canvas.boundingBox();
    const x = box.x + box.width/2, y = box.y + box.height/2;
    const reply = method => page.waitForResponse(r => r.url().endsWith(`/rpc/Solid.${method}`)).then(r => r.json());
    // Measure the left silhouette on the rendered canvas. The committed
    // document and its revision must stay unchanged while the block moves.
    const edgeX = async () => page.evaluate(async png => {
      const img = new Image();
      img.src = "data:image/png;base64," + png;
      await img.decode();
      const ctx = new OffscreenCanvas(img.width,1).getContext("2d");
      ctx.drawImage(img, 0, -Math.floor(img.height/2));
      const pixels = ctx.getImageData(0,0,img.width,1).data;
      for (let i=32; i<img.width/2; ++i) {
        if ([0,1,2].some(c => Math.abs(pixels[4*i+c] - pixels[4*24+c]) > 36)) return i;
      }
      throw Error("block silhouette missing");
    }, (await canvas.screenshot()).toString("base64"));
    const startX = await edgeX();
    for (const action of ["blur", "escape", "commit"]) {
      await page.mouse.move(x, y);
      await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
      await page.mouse.down();
      const first = reply("DragComponentFrame");
      await page.mouse.move(x+18, y);
      const frame = await first;
      assert.ok(!frame.error, frame.error);
      assert.equal(frame.result.placements[0].id, id);
      assert.equal(frame.result.snapshot, undefined);
      assert.equal((await state()).revision, base.revision);
      const last = reply("DragComponentFrame");
      await page.mouse.move(x+54, y);
      await last;
      const shifted = await edgeX();
      assert.ok(Math.abs(shifted - startX - 54) < 4, `preview edge ${startX} → ${shifted} for a 54 px drag`);
      const capture = await page.evaluate(() => window.__openSolidCapture({}));
      assert.ok(capture.error, "published a transient pose as a committed capture");
      const finish = reply("FinishComponentDrag");
      if (action === "blur") await page.evaluate(() => window.dispatchEvent(new Event("blur")));
      if (action === "escape") await page.keyboard.press("Escape");
      await page.mouse.up();
      const ended = await finish;
      assert.ok(!ended.error, ended.error);
      if (action !== "commit") {
        assert.equal(ended.result, null);
        assert.deepEqual((await state()).assembly.components[0].pose, base.assembly.components[0].pose);
      } else {
        const moved = await waitForDocument(page, d => d.revision > base.revision);
        assert.notDeepEqual(moved.assembly.components[0].pose, base.assembly.components[0].pose);
        await page.evaluate(() => window.trigger("command", "undo"));
        const restored = await waitForDocument(page, d => d.revision > moved.revision);
        assert.deepEqual(restored.assembly.components[0].pose, base.assembly.components[0].pose);
      }
      const resetX = await edgeX();
      assert.ok(Math.abs(resetX - startX) < 4, `canvas retained placement ${startX} → ${resetX}`);
    }
    await page.mouse.move(x, y);
    await page.mouse.down();
    const preview = reply("DragComponentFrame");
    await page.mouse.move(x+36, y);
    await preview;
    const cancel = reply("FinishComponentDrag");
    await page.keyboard.press("Control+Tab");
    await waitForDocument(page, d => d.docId !== base.docId);
    assert.equal((await cancel).result, null);
    await page.mouse.up();
    await page.keyboard.press("Control+Tab");
    const again = await waitForDocument(page, d => d.docId === base.docId);
    assert.deepEqual(again.assembly.components[0].pose, base.assembly.components[0].pose);
    console.log("PASS component drag pixels, provisional placement, focus loss, Escape, commit, undo and tab switch");
  } finally { await page.close(); }
}

async function linearTravel() {
  await reset();
  await rpc("NewDoc", "assembly");
  for (const z of [0,4]) await rpc("InsertComponent", {presetKind:"plate",fixed:true,hasPos:true,pos:{x:0,y:0,z}});
  const before = await state();
  const page = await open();
  try {
    const planes = page.locator(".lbl.plane:visible");
    assert.equal(await planes.count(), 0);
    await page.evaluate(() => window.trigger("command", "vis:planes"));
    await planes.first().waitFor();
    await page.evaluate(() => window.trigger("command", "vis:planes"));
    await planes.first().waitFor({state:"hidden"});
    await page.evaluate(() => window.trigger("command", "asm:interference"));
    await page.click("#int-travel");
    const dialog = page.locator(".travel-dialog");
    await dialog.locator("[name=hi]").fill("24");
    await dialog.locator("[name=intervals]").fill("4");
    const tolerance = dialog.locator("[name=tolerance]");
    await tolerance.fill("0");
    assert.equal(await tolerance.evaluate(e => e.validity.rangeUnderflow), true);
    await tolerance.fill("0.001");
    const response = page.waitForResponse(r => r.url().endsWith("/rpc/Solid.ScanLinearTravel"), {timeout:30000});
    await dialog.locator("[type=submit]").click();
    const data = await (await response).json();
    assert.ok(!data.error, data.error);
    assert.equal(data.result.ranges.length, 1);
    assert.ok(Math.abs(data.result.ranges[0].span - 16)<0.001);
    await dialog.locator("[data-result]:visible").waitFor();
    assert.match(await dialog.locator("output").textContent(), /干涉边界8 mm.*扫描端点24 mm.*区间长度16 mm/s);
    await dialog.locator("[data-play]").click();
    await page.waitForFunction(() => document.querySelector(".travel-dialog [type=range]").valueAsNumber > 0);
    await dialog.locator("[type=range]").press("End");
    assert.match(await dialog.locator("[data-current]").textContent(), /24 mm/);
    await dialog.locator("[name=lo]").fill("1");
    assert.ok(await dialog.locator("[data-result]").isHidden());
    await dialog.locator("[name=intervals]").fill("64");
    const request = page.waitForRequest(r => r.url().endsWith("/rpc/Solid.ScanLinearTravel"));
    await dialog.locator("[type=submit]").click();
    const pending = await request;
    const cancelled = page.waitForEvent("requestfailed", r => r === pending);
    await page.keyboard.press("Escape");
    await cancelled;
    await dialog.waitFor({state:"detached"});
    const after = await state();
    assert.equal(before.revision, after.revision);
    assert.deepEqual(before.assembly.components.map(c => c.pose), after.assembly.components.map(c => c.pose));
    console.log("PASS sampled linear travel, endpoint mass, playback and restore");
  } finally { await page.close(); }

  const inches = await rpc("SetUnits", "in");
  const canvas = await open("darwin", 1, "/canvas.html");
  try {
    await canvas.setViewportSize({ width: 420, height: 400 });
    const input = (kind, id) => canvas.evaluate(action => window.trigger("workspace:input", JSON.stringify(action)), {kind, id});
    await input("command", "asm:interference");
    await canvas.waitForFunction(() => window.nativeState?.actions?.some(a => a.id === "travel" && a.label.includes("直线行程")));
    await input("action", "travel");
    const dialog = canvas.getByRole("dialog", {name:"直线行程检查"});
    await dialog.getByLabel("结束偏移 (in)").fill("1");
    await dialog.locator("[name=intervals]").fill("3");
    const response = canvas.waitForResponse(r => r.url().endsWith("/rpc/Solid.ScanLinearTravel"), {timeout:30000});
    await dialog.locator("[type=submit]").click();
    const data = await (await response).json();
    assert.ok(!data.error, data.error);
    assert.ok(Math.abs(data.result.ranges[0].end.offset - 25.4)<1e-8);
    await dialog.locator("[data-result]:visible").waitFor();
    assert.match(await dialog.locator("output").textContent(), /扫描端点1 in/s);
    assert.ok(await dialog.evaluate(d => {
      const rect = d.getBoundingClientRect();
      const section = d.querySelector("section");
      return rect.left>=0 && rect.right<=innerWidth && rect.top>=0 && rect.bottom<=innerHeight && section.scrollWidth<=section.clientWidth+1;
    }), "narrow canvas clipped travel fields");
    await dialog.locator("[type=range]").press("End");
    await input("units", "MMGS");
    await dialog.waitFor({state:"detached"});
    const after = await state();
    assert.equal(after.revision, inches.revision+1);
    assert.deepEqual(after.assembly.components.map(c => c.pose), before.assembly.components.map(c => c.pose));
    console.log("PASS native canvas action, inch conversion, narrow layout and revision invalidation");
  } finally { await canvas.close(); }
}

async function materialDisplay() {
  await reset();
  const plate = await rpc("BeginSketch", "Front");
  await rpc("AddRectangle", {x:-30,y:-20}, {x:30,y:20});
  await rpc("FinishSketch");
  const doc = await rpc("AddFeature", {kind:"extrude",sketchId:plate.sketchId,op:"boss",depth:30});
  const page = await open();
  page.on("console", msg => { if (msg.type() === "error") errors.push(msg.text()); });
  try {
    const command = cmd => page.evaluate(cmd => window.trigger("command",cmd),cmd);
    assert.equal(await page.locator(".lbl.plane:visible").count(), 0);
    for (const c of ["vis:origin","view:front","view:fit","evaluate:material"]) await command(c);
    await page.locator("#mat-target").waitFor();
    await page.waitForTimeout(500);
    const sample = async () => {
      const png = await page.locator("#canvas").screenshot();
      return page.evaluate(async data => {
        const img = new Image();
        img.src = "data:image/png;base64," + data;
        await img.decode();
        const ctx = new OffscreenCanvas(img.width,img.height).getContext("2d");
        ctx.drawImage(img,0,0);
        return Array.from(ctx.getImageData(img.width*.56,img.height*.56,1,1).data).slice(0,3);
      },png.toString("base64"));
    };
    const apply = async (id, body) => {
      await page.locator(`[data-mat-id="${id}"]`).click();
      const response = page.waitForResponse(res => res.url().endsWith("/rpc/Solid.EditMaterial"));
      await page.click("#mat-apply");
      const delta = (await (await response).json()).result;
      assert.ok(delta.bodiesOmitted && !delta.bodies?.length && delta.bodyRev === doc.bodyRev);
      await waitForDocument(page,d => (body ? d.bodyMaterials?.[body] : d.material?.id) === id);
      return sample();
    };
    const initial = await sample();
    const metal = await apply("brushed_steel");
    await page.selectOption("#mat-target", "body1");
    const graphite = await apply("abs_plastic", "body1");
    assert.ok(Math.max(...graphite) < 100 && graphite[2] > graphite[0], `graphite ABS ${graphite}`);
    const stale = await page.evaluate(d => window.__openSolidCapture({expectedDocId:d.id, expectedRevision:d.rev}), {id:doc.docId,rev:doc.revision});
    assert.equal(stale.error,"stale", "a newer material cannot be returned as a previous revision");
    const plastic = await apply("polycarbonate", "body1");
    assert.ok(plastic[2] > plastic[0]+95, `blue plastic ${plastic}`);
    const glass = await apply("clear_glass", "body1");
    assert.ok(glass[0] > plastic[0]+20, `transmission ${glass} vs ${plastic}`);
    assert.match(await page.locator("#panel-display").textContent(), /实体 1 · 透明玻璃/);
    assert.notDeepEqual(metal,initial);
    await command("style:hidden");
    const hidden = await sample();
    await command("style:shadedEdges");
    assert.notDeepEqual(hidden,glass);
    assert.deepEqual(await sample(), glass);
    await page.click("#mat-clear-btn");
    await waitForDocument(page,d => !d.bodyMaterials?.body1 && d.material?.id === "brushed_steel");
    assert.deepEqual(await sample(),metal);
    await page.selectOption("#mat-target", "");
    await page.click("#mat-clear-btn");
    await waitForDocument(page,d => !d.material && !d.bodyMaterials?.body1);
    assert.deepEqual(await sample(),initial);
    // The top face gets the most diffuse light. Pale plastics should retain
    // their warm / cool tints instead of both saturating to paper white.
    await command("view:top");
    await page.waitForTimeout(500);
    const nylon = await apply("nylon_66");
    const pom = await apply("pom_delrin");
    assert.ok(nylon[0] > nylon[2]+8 && nylon[0] < 252 && pom[2] > pom[0]+2 && pom[0] < 253, `nylon ${nylon}, POM ${pom}`);
    console.log("PASS metal/plastic/glass, hidden lines, material-only deltas and clearing",{initial,metal,graphite,plastic,glass,hidden,nylon,pom});
  } finally { await page.close(); }
}

async function boreShadow() {
  await reset();
  const backing = await rpc("BeginSketch","Top");
  await rpc("AddRectangle",{x:-60,y:-28},{x:-2,y:28});
  await rpc("FinishSketch");
  await rpc("AddFeature",{kind:"extrude",sketchId:backing.sketchId,op:"boss",reverse:true,depth:5});
  const plate = await rpc("BeginSketch","Top");
  await rpc("AddRectangle",{x:-60,y:-28},{x:60,y:28});
  for (const x of [-30,30]) await rpc("AddEntity",{kind:"circle",pts:[{x,y:0}],radius:16});
  await rpc("FinishSketch");
  const doc = await rpc("AddFeature",{kind:"extrude",sketchId:plate.sketchId,op:"boss",depth:12,merge:false});
  assert.equal(doc.bodies.length,2);
  const page = await open("darwin");
  await page.emulateMedia({colorScheme:"dark"});
  await page.setViewportSize({width:1200,height:820});
  for (const command of ["vis:origin","view:top","view:fit"]) {
    await page.evaluate(command=>window.trigger("command",command),command);
    if (command.startsWith("view:")) await page.waitForTimeout(650);
  }
  // Both bores pass through the plate. Only the left one has a body behind
  // it. Sample inside each aperture, away from the antialiased rim.
  const png = await page.locator("#canvas").screenshot();
  const [lit, shadow, hole, background] = await page.evaluate(async data => {
    const img = new Image();
    img.src = "data:image/png;base64," + data;
    await img.decode();
    const ctx = new OffscreenCanvas(img.width,img.height).getContext("2d");
    ctx.drawImage(img,0,0);
    const sample = (u,v) => ctx.getImageData(img.width*u,img.height*v,1,1).data[1];
    return [sample(.27,.45),sample(.34,.55),sample(.70,.50),sample(.05,.50)];
  },png.toString("base64"));
  assert.ok(lit > shadow + 15 && shadow > background + 20, JSON.stringify({lit,shadow,background}));
  assert.ok(Math.abs(hole - background) <= 2, "empty bore should show the viewport background");
  console.log("PASS top-view bore shadows", {lit,shadow,hole,background});
  await page.close();
}

async function openPart() {
  await reset();
  const page = await open("darwin");
  await page.emulateMedia({colorScheme:"dark"});
  assert.equal(await page.locator("#doc-name").textContent(), "*零件");
  await page.locator("#tb-settings").click();
  const resetButton = settingsButton(page, "全部重置");
  await resetButton.waitFor();
  await page.waitForSelector('html[data-theme="dark"]');
  for (const hover of [false, true]) {
    if (hover) await resetButton.hover();
    const contrast = await resetButton.evaluate(button => {
      // Canvas resolves both rgb() and the color(srgb ...) from color-mix().
      const ctx = new OffscreenCanvas(1,1).getContext("2d");
      const paint = color => {
        ctx.fillStyle = color;
        ctx.fillRect(0,0,1,1);
        return ctx.getImageData(0,0,1,1).data;
      };
      paint(getComputedStyle(button.closest("dialog")).backgroundColor);
      paint(getComputedStyle(button.parentElement).backgroundColor);
      const background = paint(getComputedStyle(button).backgroundColor);
      const foreground = paint(getComputedStyle(button).color);
      const luminance = channels => channels.slice(0,3).reduce((sum,c,i) => {
        const v = c / 255;
        return sum + [0.2126,0.7152,0.0722][i] * (v <= .04045 ? v / 12.92 : ((v + .055) / 1.055)**2.4);
      },0);
      return (luminance(foreground) + .05) / (luminance(background) + .05);
    });
    assert.ok(contrast >= 4.5, "dark mode reset contrast " + contrast);
  }
  await page.keyboard.press("Escape");
  // Emulate only the native path picker and the revision notification that
  // normally races with the IPC result. Use the actual solver and WebGL view.
  await page.evaluate(() => {
    const call = window.mygo.callWith;
    window.fetchCount = 0;
    window.mygo.callWith = async (method,args) => {
      if (method === "Solid.PickDocumentPath") return window.chosenPath;
      if (method === "Solid.StateFor") window.fetchCount++;
      const result = await call(method,args);
      if (method === "Solid.OpenPath") {
        window.trigger("document:changed",result.revision);
        await new Promise(resolve => { window.finishOpen = resolve; });
      }
      return result;
    };
    window.chosenPath = "testdata/r2/countersunk-plate.osd";
    window.trigger("command","open");
  });
  await page.waitForFunction(()=>window.finishOpen !== undefined);
  await page.locator("#document-opening progress").waitFor();
  assert.ok(await page.locator("#app").evaluate(app=>app.inert));
  await page.evaluate(()=>window.finishOpen());
  await page.waitForFunction(()=>document.querySelector("#doc-name").textContent==="countersunk-plate" && !document.querySelector("#app").inert);
  assert.equal(await page.evaluate(()=>window.fetchCount),0);
  await page.evaluate(()=>{
    window.chosenPath = "testdata/missing-document.osd";
    window.trigger("command","open");
  });
  await page.locator("#toast").filter({hasText:"missing-document"}).waitFor();
  assert.equal(await page.locator("#doc-name").textContent(),"countersunk-plate");
  assert.ok(await page.locator("#document-opening").isHidden());
  await page.close();
  console.log("PASS unnamed part, dark reset contrast, open progress, single snapshot and error recovery");
}

// Requires the staged translator and OCCT. Only the native file chooser
// is stubbed. Exercise the actual file, Go import, tree and sketch panel.
async function solidWorksSketches() {
  await reset();
  const page = await open();
  try {
    await page.evaluate(() => {
      const call = window.mygo.callWith;
      window.mygo.callWith = (method, args) => method === "Solid.PickDocumentPath"
        ? Promise.resolve("node_modules/sldprt/samples/sw2022/C04_cube_hole_5mm.SLDPRT")
        : call(method, args);
      window.trigger("command", "open");
    });
    const imported = await waitForDocument(page, d => d.imported?.parasolid?.sketchesRecovered === 2);
    assert.ok(imported.sketches.every(s => !s.visible));
    const row = page.locator('.node[data-kind="sketch"]').filter({hasText: "Sketch2"});
    await row.dblclick();
    await page.locator(".pm-head").filter({hasText: "SOLIDWORKS 独立草图"}).waitFor();
    const editing = await state();
    assert.equal(editing.sketch.entities[0].kind, "circle");
    assert.equal(editing.sketch.solidWorks.id, imported.sketches[1].solidWorks.id);
    await page.locator("#pm-finish").click();
    const done = await waitForDocument(page, d => !d.sketch && d.docId === imported.docId);
    assert.equal(done.imported.metrics.volume, imported.imported.metrics.volume);
    console.log("PASS offline SLDPRT import, independent sketch, tree editing and retained base");
    await page.evaluate(() => {
      const call = window.mygo.callWith;
      window.mygo.callWith = (method, args) => method === "Solid.PickSolidWorksPath"
        ? Promise.resolve("node_modules/sldprt/samples/sw2022/C04_cube_hole_5mm.SLDPRT")
        : call(method, args);
      window.trigger("command", "openSolidWorksHistory");
    });
    const rebuilt = await waitForDocument(page, d => d.reconstruction?.steps.length === 2);
    assert.notEqual(rebuilt.docId, imported.docId);
    assert.equal(rebuilt.imported, undefined);
    assert.equal(rebuilt.kernel.required, true);
    assert.equal(rebuilt.reconstruction.steps[1].rule, "through");
    await page.locator(".reconstruction-record summary").click();
    await page.locator(".reconstruction-record").filter({hasText: "导入时双向差集为空"}).waitFor();
    const cut = page.locator('.node[data-kind="feature"]').filter({hasText: "Cut-Extrude1"});
    await cut.locator(".node-exp").click();
    await row.dblclick();
    await page.locator(".pm-head").filter({hasText: "SOLIDWORKS 草图 · 用于 Cut-Extrude1"}).waitFor();
    await page.locator("#pm-finish").click();
    await waitForDocument(page, d => !d.sketch && d.docId === rebuilt.docId);
    console.log("PASS verified SLDPRT rebuild, conversion evidence and consumed sketch");
    await page.evaluate(() => {
      const call = window.mygo.callWith;
      window.mygo.callWith = (method, args) => method === "Solid.PickSolidWorksPath"
        ? Promise.resolve("node_modules/sldprt/samples/sw2011/C10_cube_shell_1mm.SLDPRT")
        : call(method, args);
      window.trigger("command", "openSolidWorksHistory");
    });
    const shell = await waitForDocument(page, d => d.reconstruction?.source?.sketchLayout === 4700);
    assert.equal(shell.reconstruction.steps[1].rule, "inwardShell");
    assert.equal(shell.sketches[0].dof, 1);
    await page.locator(".reconstruction-record summary").click();
    await page.locator(".reconstruction-record").filter({hasText: "单面向内抽壳"}).waitFor();
    const shellRow = page.locator('.node[data-kind="feature"]').filter({hasText: "Shell1"});
    const startY = (await shellRow.boundingBox()).y;
    await shellRow.click();
    assert.equal(await page.locator(".reconstruction-record").evaluate(e => e.open), true);
    assert.equal((await shellRow.boundingBox()).y, startY);
    await shellRow.dblclick();
    const wall = page.locator("#f-thick");
    assert.equal(Number(await wall.inputValue()), 1);
    await wall.fill("2");
    await wall.press("Tab");
    await page.locator("#pm-ok").click();
    const thickened = await waitForDocument(page, d => d.docId === shell.docId && Math.abs(d.kernel?.metrics?.volume - 712) < 1e-6);
    assert.ok(Math.abs(thickened.reconstruction.initial.volume - 424) < 1e-6);
    await page.evaluate(() => window.trigger("command", "undo"));
    await waitForDocument(page, d => d.docId === shell.docId && Math.abs(d.kernel?.metrics?.volume - 424) < 1e-6);
    console.log("PASS legacy OLE sketch, editable shell thickness, frozen evidence and undo");
  } finally {
    await page.close();
  }
}

async function nurbsControls() {
  await reset();
  const page = await open();
  const command = id => page.evaluate(id => window.trigger("command",id),id);
  const preview = () => page.locator("#sf-result").filter({hasText:"曲面面积"}).waitFor();
  try {
    await command("surface:nurbs");
    await preview();
    assert.equal(await page.locator("[data-pole]").count(),16);
    await page.selectOption("#nf-reset","saddle");
    await page.locator('[data-pole="1,1"]').click();
    await page.selectOption("#nf-axis","1");
    await preview();
    // The middle pole of this saddle is the model origin. Drag it in
    // projection along +Y, then discard the entire draft without a commit.
    const canvas = await page.locator("#canvas").boundingBox();
    const x=canvas.x+canvas.width/2, y=canvas.y+canvas.height/2;
    await page.mouse.move(x,y);
    await page.mouse.down();
    await page.mouse.move(x,y-24,{steps:6});
    await page.mouse.up();
    await page.waitForFunction(()=>Math.abs(Number(document.querySelector("#nf-Y")?.value))>0.01);
    await page.click("#pm-cancel");
    assert.equal((await state()).features.length,0);

    await command("surface:nurbs");
    await page.selectOption("#nf-reset","circle");
    await preview();
    const w=page.locator("#nf-W");
    assert.equal(Number(await w.inputValue()),Math.SQRT1_2);
    await w.fill("-1");
    assert.ok(await page.locator("#pm-ok").isDisabled());
    await w.fill(String(Math.SQRT1_2));
    await preview();
    await page.click('[data-refine="U"]');
    await page.locator('[data-pole="3,1"]').waitFor();
    await preview();
    await page.click("#nf-knots summary");
    assert.equal(await page.inputValue("#nf-knotsU"),"0 0 0 0.5 1 1 1");
    await page.click("#pm-ok");
    const doc=await waitForDocument(page,d=>d.featureDetails?.[0]?.params.kind==="surfaceNurbs");
    assert.equal(doc.surfaces.length,1);
    assert.equal(doc.sketches.length,0);
    const net=doc.featureDetails[0].params.net;
    assert.equal(net.points[0].length,4);
    assert.ok(Math.abs(net.points[0][1][3]-(1+Math.SQRT1_2)/2)<1e-12);
    await page.locator('.node[data-kind="feature"]').first().dblclick();
    await page.locator('[data-pole="1,0"]').click();
    await page.fill("#nf-Z","3.25");
    await page.fill("#nf-W","0.92");
    await page.click("#pm-ok");
    const edited=d=>d.featureDetails?.[0]?.params.net.points[0][1];
    const result=await waitForDocument(page,d=>edited(d)?.[2]===3.25);
    assert.equal(edited(result)[3],.92);
    await command("undo");
    await waitForDocument(page,d=>edited(d)?.[2]===0);
    await command("redo");
    await waitForDocument(page,d=>edited(d)?.[2]===3.25);
    console.log("PASS NURBS pole drag, cancel, weight guard, knot insertion, re-edit and undo/redo");
  } finally {
    await page.close();
  }
}

async function networkControls() {
  await reset();
  const page = await open();
  const command = id => page.evaluate(id => window.trigger("command", id), id);
  const preview = () => page.locator("#sf-result").filter({hasText:"曲面面积"}).waitFor();
  const grid = doc => doc.featureDetails?.[0]?.params.network?.points;
  try {
    await command("surface:network");
    await preview();
    assert.equal(await page.inputValue("#sf-network"), "points");
    assert.ok(await page.locator('#sf-network option[value="curves"]').isDisabled());
    assert.equal(await page.locator("#nf-W").count(), 0);
    await page.selectOption("#nf-reset","flat");
    await page.selectOption("#nf-axis","1");
    await preview();
    const canvas = await page.locator("#canvas").boundingBox();
    const x=canvas.x+canvas.width/2, y=canvas.y+canvas.height/2;
    await page.mouse.move(x,y);
    await page.mouse.down();
    await page.mouse.move(x,y-24,{steps:6});
    await page.mouse.up();
    await page.waitForFunction(()=>Math.abs(Number(document.querySelector("#nf-Y")?.value))>0.01);
    await page.selectOption("#nf-reset","dome");
    await preview();
    await page.fill("#nf-Z","26.75");
    await page.click('[data-grid-size="+U"]');
    await page.click('[data-grid-size="+V"]');
    await preview();
    assert.equal(await page.locator("[data-pole]").count(),16);
    await page.click('[data-pole="2,2"]');
    assert.equal(Number(await page.inputValue("#nf-Z")), 26.75/4);
    await page.click('[data-grid-size="-V"]');
    await page.click('[data-grid-size="-U"]');
    await preview();
    await page.click("#pm-ok");
    const doc = await waitForDocument(page,d=>grid(d)?.[1]?.[1]?.[2]===26.75);
    assert.equal(doc.surfaces.length,1);
    assert.equal(doc.sketches.length,0);
    assert.equal(grid(doc).length,3);
    assert.equal(grid(doc)[0].length,3);
    await page.locator('.node[data-kind="feature"]').first().dblclick();
    await page.click('[data-pole="1,1"]');
    await page.fill("#nf-Z","14");
    await preview();
    await page.click("#pm-ok");
    await waitForDocument(page,d=>grid(d)?.[1]?.[1]?.[2]===14);
    await command("undo");
    await waitForDocument(page,d=>grid(d)?.[1]?.[1]?.[2]===26.75);
    await command("redo");
    await waitForDocument(page,d=>grid(d)?.[1]?.[1]?.[2]===14);
    console.log("PASS interpolated network point drag, resize, re-edit and undo/redo");
  } finally {
    await page.close();
  }
}

// The strict fixture exercises the real OCCT worker. Only the native file
// picker is stubbed by this test. The stored document must not be modified.
async function curveNetworkDefinition() {
  await reset();
  const page = await open();
  try {
    await page.evaluate(() => {
      const call = window.mygo.callWith;
      window.mygo.callWith = (method, args) => method === "Solid.PickDocumentPath"
        ? Promise.resolve("testdata/advanced/curve-network.osd") : call(method, args);
      window.trigger("command", "open");
    });
    const doc = await waitForDocument(page, d => d.sketches.length === 6);
    assert.equal(doc.features.length, 1);
    await page.locator('.node[data-kind="feature"]').first().dblclick();
    const preview = () => page.locator("#sf-result").filter({hasText:"曲面面积"}).waitFor();
    await preview();
    const rows = page.locator("#sf-rows");
    const mode = page.locator("#sf-network");
    assert.equal(await mode.inputValue(), "curves");
    assert.equal(await rows.inputValue(), "3");
    assert.equal(await page.locator("[data-station]").count(), 6);
    await mode.selectOption("points");
    await preview();
    await page.fill("#nf-Z", "17.75");
    await mode.selectOption("curves");
    await preview();
    await mode.selectOption("points");
    assert.equal(Number(await page.inputValue("#nf-Z")), 17.75);
    await mode.selectOption("curves");
    await rows.selectOption("2");
    await page.locator("#sf-result").filter({hasText:"无有效预览"}).waitFor();
    await rows.selectOption("3");
    await preview();
    await page.click("#pm-ok");
    await page.locator("#sf-network").waitFor({state:"hidden"});
    const edited = await state();
    const params = d => d.featureDetails[0].params;
    assert.deepEqual(params(edited).network, params(doc).network);
    assert.deepEqual(params(edited).profileSketchIds, params(doc).profileSketchIds);
    console.log("PASS strict curve network, grid draft, wrong group count and restored profile order");
  } finally {
    await page.close();
  }
}

async function bridgeControls() {
  await reset();
  for (const x of [-20,10]) {
    await rpc("AddFeature", {kind:"surfaceNurbs",op:"surface",net:{
      degreeU:2,degreeV:2,points:[-10,0,10].map((y,j)=>[0,5,10].map((u,i)=>[x+u,y,(j===1?3:0)+(i===1?1:0)]))
    }});
  }
  const page = await open();
  const command = id => page.evaluate(id => window.trigger("command", id), id);
  const valid = () => page.locator("#sf-result").filter({hasText:"末端"}).waitFor();
  const param = d => d.featureDetails?.[2]?.params;
  try {
    await command("surface:blend");
    await valid();
    assert.equal(await page.inputValue("#sf-blend-type"),"sheets");
    assert.equal(await page.inputValue("#sf-side-0"),"u1");
    assert.equal(await page.locator("#sf-seam-0").count(),0);
    assert.equal(await page.inputValue("#sf-side-1"),"u0");
    assert.equal(await page.locator(".sf-seam").count(),2);
    await page.check("#sf-flip-1");
    await page.locator("#sf-result").filter({hasText:"无有效预览"}).waitFor();
    await page.uncheck("#sf-flip-1");
    await valid();
    await page.selectOption("#sf-cont-0","G0");
    assert.equal(await page.locator("#sf-gain-0").count(),0);
    await page.selectOption("#sf-cont-0","G1");
    await page.fill("#sf-gain-0","0.08");
    await page.locator("#sf-result").filter({hasText:"强度须"}).waitFor();
    await page.fill("#sf-gain-0","1.5");
    await valid();
    await page.fill("#sf-gain-1","0.9");
    await valid();
    await page.click("#pm-ok");
    const doc=await waitForDocument(page,d=>param(d)?.kind==="surfaceBlend");
    assert.deepEqual(param(doc).surfaceIds, doc.features.slice(0,2).map(f=>f.id));
    assert.equal(param(doc).blendEnds[0].continuity,"G1");
    assert.equal(param(doc).blendEnds[0].gain,1.5);
    assert.equal(param(doc).blendEnds[1].gain,.9);
    assert.equal(doc.sketches.length,0);
    assert.equal(doc.surfaces.length,3);
    await command("undo");
    await waitForDocument(page,d=>d.features.length===2);
    await command("redo");
    await waitForDocument(page,d=>param(d)?.blendEnds?.[0].gain===1.5);
    console.log("PASS bridge creation, endpoint match, reversal, G0/G1/G2, gain guards, undo/redo");
  } finally {
    await page.close();
  }
}

async function bridgeDefinition() {
  await reset();
  const page = await open();
  try {
    await page.evaluate(() => {
      const call = window.mygo.callWith;
      window.mygo.callWith = (method,args) => method === "Solid.PickDocumentPath"
        ? Promise.resolve("testdata/advanced/surface-bridge.osd") : call(method,args);
      window.trigger("command","open");
    });
    const doc = await waitForDocument(page,d=>d.features.length===4);
    assert.equal(doc.surfaces.length,1);
    const feature = page.locator('.node[data-kind="feature"]').nth(2);
    await feature.dblclick();
    const preview = () => page.locator("#sf-result").filter({hasText:"末端"}).waitFor();
    await preview();
    assert.equal(await page.locator("#sf-sheet-1 option").count(),2);
    assert.equal(await page.inputValue("#sf-side-1"),"v0");
    assert.equal(await page.isChecked("#sf-flip-1"),true);
    assert.equal(await page.inputValue("#sf-gain-0"),"0.92");
    await page.fill("#sf-gain-0","1.13");
    await preview();
    await page.click("#pm-ok");
    const edited = await waitForDocument(page,d=>d.featureDetails?.[2]?.params.blendEnds?.[0].gain===1.13);
    assert.equal(edited.surfaces.length,1);
    assert.equal(edited.kernel.metrics.surfaceFaces,3);
    assert.ok(Math.abs(edited.kernel.metrics.surfaceArea-doc.kernel.metrics.surfaceArea)>.001);
    console.log("PASS re-edit consumed bridge in a sewn exact shell");
  } finally {
    await page.close();
  }
}

async function ringBridgeDefinition() {
  await reset();
  const page = await open();
  try {
    await page.evaluate(() => {
      const call = window.mygo.callWith;
      window.mygo.callWith = (method,args) => method === "Solid.PickDocumentPath"
        ? Promise.resolve("testdata/advanced/flared-nozzle.osd") : call(method,args);
      window.trigger("command","open");
    });
    const doc = await waitForDocument(page,d=>d.features.length===6);
    assert.equal(doc.kernel.metrics.faces,16);
    assert.ok(Math.abs(doc.kernel.metrics.volume-16149.94225401623)<1e-5);
    const feature = page.locator('.node[data-kind="feature"]').nth(2);
    await feature.dblclick();
    const preview = () => page.locator("#sf-result").filter({hasText:"末端"}).waitFor();
    await preview();
    assert.equal(await page.locator("#sf-side-0 option").count(),2);
    assert.equal(await page.locator("#sf-side-1 option").count(),2);
    assert.equal(await page.inputValue("#sf-side-0"),"v1");
    assert.equal(await page.inputValue("#sf-side-1"),"v0");
    assert.equal(await page.inputValue("#sf-gain-0"),"1.2");
    await page.check("#sf-flip-1");
    await page.locator("#sf-result").filter({hasText:"无有效预览"}).waitFor();
    await page.uncheck("#sf-flip-1");
    await preview();
    await page.fill("#sf-gain-0","1.06");
    await preview();
    await page.click("#pm-ok");
    const edited = await waitForDocument(page,d=>d.featureDetails?.[2]?.params.blendEnds?.[0].gain===1.06);
    assert.equal(edited.kernel.metrics.solids,1);
    assert.ok(Math.abs(edited.kernel.metrics.volume-doc.kernel.metrics.volume)>1);
    await page.evaluate(()=>window.trigger("command","undo"));
    const old = await waitForDocument(page,d=>d.featureDetails?.[2]?.params.blendEnds?.[0].gain===1.2);
    assert.ok(Math.abs(old.kernel.metrics.volume-doc.kernel.metrics.volume)<1e-7);
    console.log("PASS re-edit and undo a sewn G2 ring between a natural loft and a cylinder");
  } finally {
    await page.close();
  }
}

async function normalWallControls() {
  await reset();
  const page = await open();
  try {
    await page.evaluate(() => {
      const call = window.mygo.callWith;
      window.mygo.callWith = (method,args) => method === "Solid.PickDocumentPath"
        ? Promise.resolve("testdata/advanced/normal-wall.osd") : call(method,args);
      window.trigger("command","open");
    });
    const doc = await waitForDocument(page,d=>d.features.length===2);
    assert.equal(doc.kernel.metrics.faces,6);
    assert.ok(Math.abs(doc.kernel.metrics.volume-334.307962271)<1e-5);
    await page.locator('.node[data-kind="feature"]').nth(1).dblclick();
    const result = page.locator("#sf-result");
    await result.filter({hasText:"合并前体积"}).waitFor();
    assert.equal(await page.inputValue("#sf-side"),"midplane");
    assert.equal(await page.inputValue("#sf-thickness"),"1");
    await page.fill("#sf-thickness","30");
    await result.filter({hasText:/折叠|曲率/}).waitFor();
    await page.fill("#sf-thickness","1");
    await result.filter({hasText:"334.308"}).waitFor();
    await page.selectOption("#sf-side","normal");
    await result.filter({hasText:"346.0862"}).waitFor();
    await page.click("#pm-ok");
    const edited = await waitForDocument(page,d=>d.kernel?.metrics?.volume>346);
    assert.ok(Math.abs(edited.kernel.metrics.volume-346.086243026)<1e-5);
    await page.evaluate(()=>window.trigger("command","undo"));
    const old = await waitForDocument(page,d=>d.featureDetails?.[1]?.params.midplane);
    assert.ok(Math.abs(old.kernel.metrics.volume-doc.kernel.metrics.volume)<1e-7);
    console.log("PASS edit a NURBS normal wall, reject a local fold, change side and undo");
  } finally {
    await page.close();
  }
}

async function shiftedRingControls() {
  await reset();
  const page = await open();
  try {
    await page.evaluate(() => {
      const call = window.mygo.callWith;
      window.mygo.callWith = (method,args) => method === "Solid.PickDocumentPath"
        ? Promise.resolve("testdata/advanced/shifted-ring.osd") : call(method,args);
      window.trigger("command","open");
    });
    const doc = await waitForDocument(page,d=>d.features.length===6);
    assert.equal(doc.kernel.metrics.faces,10);
    assert.ok(Math.abs(doc.kernel.metrics.volume-10090.34026554532)<1e-5);
    await page.locator('.node[data-kind="feature"]').nth(2).dblclick();
    const preview = () => page.locator("#sf-result").filter({hasText:"末端"}).waitFor();
    await preview();
    assert.equal(await page.locator("#sf-result .sf-seam").count(),3);
    assert.equal(await page.inputValue("#sf-seam-0"),"0");
    assert.equal(await page.inputValue("#sf-seam-1"),"0.125");
    await page.fill("#sf-seam-1","1");
    await page.locator("#sf-result").filter({hasText:"起点参数须"}).waitFor();
    await page.fill("#sf-seam-1","0.5");
    await page.locator("#sf-result").filter({hasText:"无有效预览"}).waitFor();
    await page.fill("#sf-seam-1","0");
    await preview();
    await page.click("#pm-ok");
    const edited = await waitForDocument(page,d=>d.kernel?.metrics?.volume>10369);
    assert.ok(Math.abs(edited.kernel.metrics.volume-10369.6270916443)<1e-5);
    await page.evaluate(()=>window.trigger("command","undo"));
    const old = await waitForDocument(page,d=>d.featureDetails?.[2]?.params.blendEnds?.[1]?.seam===.125);
    assert.equal(old.featureDetails[2].params.blendEnds[1].seam,.125);
    assert.ok(Math.abs(old.kernel.metrics.volume-doc.kernel.metrics.volume)<1e-7);
    console.log("PASS shift a sewn ring start, reject out-of-range and folded seams, restore by undo");
  } finally {
    await page.close();
  }
}

async function naturalLoftControls() {
  await reset();
  for (const [offset,radius,x,y] of [[0,6,0,0],[7,10,3,1],[28,7,-1,-2]]) {
    const plane = offset ? (await rpc("AddRefPlane",{kind:"offset",base:"Front",offset})).refPlanes.at(-1).id : "Front";
    await rpc("BeginSketch",plane);
    await rpc("AddEntity",{kind:"circle",pts:[{x,y}],radius});
    await rpc("FinishSketch");
  }
  const ids = (await state()).sketches.map(s=>s.id);
  const page = await open();
  const command = id => page.evaluate(id => window.trigger("command", id), id);
  const param = d => d.featureDetails?.[0]?.params;
  try {
    for (const [cmd,kind] of [["surface:loft","surfaceLoft"],["feature:loft","loft"]]) {
      await command(cmd);
      assert.equal(await page.inputValue("#sf-loft"),"ruled");
      await page.selectOption("#sf-loft","natural");
      await page.click("#sf-more");
      for (let i=0;i<3;i++) await page.selectOption(`[data-station="${i}"] select`,ids[i]);
      assert.equal(await page.locator("#sf-end").count(),0);
      const solid = kind==="loft";
      await page.locator("#sf-result").filter({hasText:solid?"体积":"精确曲面片"}).waitFor();
      await page.click("#pm-ok");
      const doc = await waitForDocument(page,d=>param(d)?.kind===kind);
      assert.equal(param(doc).loftContinuity,"natural");
      assert.deepEqual(param(doc).profileSketchIds,ids);
      if (solid) {
        assert.equal(doc.bodies.length,1);
        if (doc.kernel?.metrics) assert.ok(Math.abs(doc.kernel.metrics.volume-123211*Math.PI/48)<1e-5);
      } else {
        assert.equal(doc.surfaces[0].surface.patchCount,8);
      }
      await page.locator('.node[data-kind="feature"]').first().dblclick();
      assert.equal(await page.inputValue("#sf-loft"),"natural");
      await page.selectOption("#sf-loft","ruled");
      await page.click("#pm-ok");
      await waitForDocument(page,d=>param(d)?.kind===kind && !param(d).loftContinuity);
      await command("undo");
      await waitForDocument(page,d=>param(d)?.loftContinuity==="natural");
      await command("undo");
      await waitForDocument(page,d=>d.features.length===0);
    }
    await command("redo");
    await waitForDocument(page,d=>param(d)?.loftContinuity==="natural");
    console.log("PASS natural sheet and solid loft, three stations, re-edit, undo/redo");
  } finally {
    await page.close();
  }
}

async function coreInteractions() {
  await windowsGraphicsStartup();
  await naturalLoftControls();
  await bridgeControls();
  await networkControls();
  await nurbsControls();
  await openPart();
  await materialDisplay();
  await boreShadow();
  await settings();
  await sketch();
  await numericSketch();
  await profileRecovery();
  await displayPages();
  await cancelRebuild();
  await ambiguousReferences();
  await repairDatumEndpoint();
  await selectOther();
  await loops();
  await filters();
  await navigate();
  await motionDraw();
  await componentDrag();
  await assemblyDraw();
}

try {
  if (process.env.OPEN_SOLID_E2E_FOCUS === "windows-graphics") {
    await windowsGraphicsStartup();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "paging") {
    await displayPages();
    await profileRecovery();
    await cancelRebuild();
    await ambiguousReferences();
    await repairDatumEndpoint();
    await assemblyDraw();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "assembly") {
    await componentDrag();
    await assemblyDraw();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "navigation") {
    await navigate();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "materials") {
    await materialDisplay();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "travel") {
    await linearTravel();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "settings") {
    await openPart();
    await settings();
    await selectOther();
    await navigate();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS !== "sldprt") await coreInteractions();
  if (process.env.OPEN_SOLID_E2E_SLDPRT === "1" || process.env.OPEN_SOLID_E2E_FOCUS === "sldprt") {
    if (process.env.OPEN_SOLID_E2E_FOCUS !== "travel") await linearTravel();
    await solidWorksSketches();
    await curveNetworkDefinition();
    await bridgeDefinition();
    await ringBridgeDefinition();
    await shiftedRingControls();
    await normalWallControls();
  }
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
}

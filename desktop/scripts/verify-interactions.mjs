// Run via bun run test:interactions. TestBrowserInteractions supplies a
// loopback-only in-memory Go workspace, distinct from the running application.
import assert from "node:assert/strict";
import { chrome } from "./test-chrome.mjs";
import { execFileSync } from "node:child_process";
import { chromium } from "playwright-core";

const url = process.argv[2];
assert.match(url, /^http:\/\/127\.0\.0\.1:\d+$/);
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
  // The final Normal To / Fit frame can arrive after the nominal duration
  // on software WebGL. Only pick sketch geometry once that frame is drawn.
  await page.waitForSelector('html[data-boot=ready] #canvas[data-renderer=webgl2]:not([data-camera-transition])');
};
async function open(platform = "linux", dpr = 1, entry = "", graphicsFailure = "") {
  const page = await browser.newPage({ viewport: { width: 1520, height: 988 }, deviceScaleFactor: dpr });
  page.setDefaultTimeout(Number(process.env.OPEN_SOLID_E2E_TIMEOUT_MS || 10000));
  page.on("pageerror", error => errors.push(error.message));
  await page.addInitScript(({platform, graphicsFailure}) => {
    if (graphicsFailure) {
      const getContext = HTMLCanvasElement.prototype.getContext;
      HTMLCanvasElement.prototype.getContext = function (kind, options) {
        if (graphicsFailure === "occupied" && this.id==="canvas" && (kind==="webgl2" || kind==="2d")) return null;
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
          if (args[0] === "renderCamera") window.renderShot = JSON.parse(args[1]);
          if (args[0] === "settings") window.nativeSettings = JSON.parse(args[1]);
          if (args[0] === "catalog") window.nativeCatalog = JSON.parse(args[1]);
          if (args[0] === "dialog") window.nativeDialog = JSON.parse(args[1]);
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
  // Optional A/B setting for the two isolated 2x software benchmarks.
  const sampling=process.env.OPEN_SOLID_BENCH_SAMPLING;
  if (sampling && ["linux-study","linux-wheel","windows-wheel"].includes(process.env.OPEN_SOLID_E2E_FOCUS)) {
    assert.ok(["auto","quality","speed"].includes(sampling));
    await page.addInitScript(policy=>localStorage.setItem("openSolid.settings.v1",
      JSON.stringify({softwareSampling:policy})),sampling);
  }
  await page.goto(url + entry);
  if (["all","occupied"].includes(graphicsFailure) && platform === "linux") {
    await page.waitForSelector('html[data-boot=ready] #canvas[data-renderer=canvas2d]');
  } else if (graphicsFailure === "all") {
    await page.waitForSelector('html[data-boot=ready] #canvas[data-renderer=unavailable]');
  } else {
    await ready(page);
  }
  return page;
}

// Wait for the canvas to receive input at the intended point, including
// the first layout after loading the system fonts. Send exactly one click.
async function rightClickCanvas(page, dx, dy, scenario) {
  const canvas = page.locator("#canvas");
  await page.evaluate(async () => {
    await document.fonts.ready;
    window.menuTrace = [];
    for (const name of ["pointerdown", "pointerup", "contextmenu"]) {
      document.addEventListener(name, e => {
        window.menuTrace.push([e.type, e.target.id || e.target.className, e.button]);
      }, {once:true, capture:true});
    }
  });
  const box = await canvas.boundingBox();
  const position = {x:Math.round(box.width * dx), y:Math.round(box.height * dy)};
  const menu = page.locator(".ctx-menu");
  try {
    await canvas.click({button:"right", position, delay:50});
    await menu.waitFor();
    assert.equal(await menu.count(), 1);
  } catch (error) {
    console.error("Context menu failed", scenario, await page.evaluate(() => ({
      events: window.menuTrace, canceled: window.menuEvents, boot: document.documentElement.dataset.boot,
      doc: document.querySelector("#canvas")?.dataset.revision, focus: document.hasFocus(),
    })), errors);
    throw error;
  }
  return menu;
}

async function canvasContextMenu() {
  for (const [platform, entry] of [["win32", "/canvas.html?graphics=software"], ["win32", ""], ["linux", ""], ["darwin", "/canvas.html"]]) {
    await reset();
    const page = await open(platform, 1, entry);
    try {
      const canvas = page.locator("#canvas");
      await page.evaluate(() => {
        window.menuEvents = [];
        window.addEventListener("contextmenu", e => window.menuEvents.push(e.defaultPrevented));
      });
      const menu = await rightClickCanvas(page, .76, .4, platform + " " + entry);
      assert.deepEqual(await page.evaluate(() => window.menuEvents), [true]);
      // A release can be retargeted to the just-mounted popup or a HUD.
      const canceled = await page.evaluate(() => {
        const cancel = el => !el.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, button: 2 }));
        const input = document.createElement("input");
        document.querySelector("#viewport").append(input);
        const results = [".ctx-menu .ctx-item", "#overlay", "#triad-canvas", "#drawing-stage"]
          .map(selector => cancel(document.querySelector(selector)));
        results.push(cancel(input));
        input.remove();
        return results;
      });
      assert.deepEqual(canceled, [true, true, true, true, false]);
      await menu.locator(".ctx-item").filter({hasText:"适合窗口"}).click();
      await menu.waitFor({state:"detached"});
      await ready(page);
      const box = await canvas.boundingBox();
      const x = box.x + box.width * .76, y = box.y + box.height * .4;
      await page.mouse.move(x,y);
      await page.mouse.down({button:"right"});
      await page.mouse.move(x+64,y,{steps:6});
      await page.mouse.up({button:"right"});
      await ready(page);
      assert.equal(await menu.count(), 0, "right drag should only execute the gesture");
    } finally { await page.close(); }
  }

  await reset();
  const plate = await rpc("OpenPath", "testdata/r2/countersunk-plate.osd");
  const page = await open("win32", 1.25, "/canvas.html?graphics=software");
  try {
    await page.evaluate(() => {
      window.menuEvents = [];
      window.addEventListener("contextmenu", e => window.menuEvents.push(e.defaultPrevented));
    });
    const choose = async (dx, dy, label) => {
      const menu = await rightClickCanvas(page, dx, dy, label);
      await menu.getByText(label, {exact: true}).click();
      await menu.waitFor({state:"detached"});
    };
    // D moves the selection path in WebView client coordinates. Selecting
    // the parent body through it must also synchronize the tree and drop
    // the previous face selection.
    const canvas = page.locator("#canvas");
    const box = await canvas.boundingBox();
    await canvas.click({position:{x:Math.round(box.width*.475), y:Math.round(box.height*.39)}});
    await page.waitForFunction(() => window.nativeState?.breadcrumbs?.at(-1)?.kind === "face");
    const path = await page.evaluate(() => window.nativeState.breadcrumbs);
    const body = path.find(it => it.kind === "body");
    const solid = plate.bodies.find(b => b.id === body?.id);
    assert.ok(solid);
    assert.equal(body.label, solid.name || solid.id);
    await page.mouse.move(56, 220);
    await page.keyboard.press("d");
    await page.waitForFunction(() => window.nativeState?.breadcrumbAt);
    assert.deepEqual(await page.evaluate(() => window.nativeState.breadcrumbAt), {x:56,y:220});
    await page.evaluate(it => window.trigger("workspace:input",JSON.stringify({kind:"breadcrumb",id:it.id,value:it.kind})),body);
    await page.waitForFunction(id => !window.nativeState.breadcrumbAt &&
      window.nativeState.breadcrumbs?.at(-1)?.kind === "body" &&
      window.nativeState.tree.some(it => it.id === id && it.kind === "body" && it.selected),body.id);
    await page.keyboard.press("Escape");
    await page.waitForFunction(() => !window.nativeState?.breadcrumbs?.length);
    // A point on the planar face between the central hole and the top edge.
    await choose(.475, .39, "在面上新建草图");
    const editing = await waitForDocument(page, d => !!d.sketch);
    assert.equal(editing.sketch.supportRef.kind, "face");
    await ready(page);
    await page.mouse.move(333, 291);
    await page.keyboard.press("d");
    await page.waitForFunction(() => window.nativeState?.confirmAt);
    assert.deepEqual(await page.evaluate(() => window.nativeState.confirmAt), {x:333,y:291});
    assert.equal(await page.evaluate(() => !!window.nativeState.breadcrumbAt), false);
    await page.keyboard.press("d");
    await page.waitForFunction(() => !window.nativeState?.confirmAt);
    await choose(.20, .43, "放弃草图修改");
    const back = await waitForDocument(page, d => !d.sketch);
    assert.equal(back.docId, plate.docId);
    assert.equal(back.dirty, false);
    assert.equal(back.sketches.length, plate.sketches.length);
    assert.deepEqual(await page.evaluate(() => window.menuEvents), [true, true]);
    console.log("PASS Windows canvas face and sketch menus, 125% DPI, cancel preserves saved state");
  } finally { await page.close(); }
}

async function documentBrowser() {
  await reset();
  const part = await rpc("OpenPath", "testdata/r2/countersunk-plate.osd");
  await rpc("NewDoc", "assembly");
  const asm = await rpc("InsertComponent", {presetKind:"block", fixed:true});
  const drawing = await rpc("OpenPath", "testdata/r6/inspection-plate.osdrw");
  const current = await rpc("SwitchTab",asm.docId);
  const page = await open("win32", 1.25, "/canvas.html?graphics=software");
  const keyboard = page.keyboard;
  const tray = page.locator(".document-browser[open]");
  const selected = tray.locator('button[aria-pressed="true"]');
  const switches = [];
  page.on("request", req => {
    if (req.url().endsWith("/rpc/Solid.SwitchTab")) switches.push(req.postDataJSON()[0]);
  });
  try {
    await page.locator("#canvas").focus();
    await keyboard.down("Control");
    await keyboard.press("Tab");
    await tray.waitFor();
    const tabs = current.tabs;
    const layout = await tray.evaluate(el => {
      const path = el.querySelector(".document-path");
      const caption = path.textContent;
      path.textContent = "W".repeat(400);
      const grid = el.querySelector(".document-grid");
      const extra = el.clientWidth - grid.offsetWidth;
      path.textContent = caption;
      return { extra, bg: getComputedStyle(el).backgroundColor };
    });
    assert.ok(Math.abs(layout.extra) <= 1, JSON.stringify(layout));
    assert.match(layout.bg,/^rgb\(/);
    const next = (id, step=1) => tabs[(tabs.findIndex(t => t.id === id) + tabs.length + step) % tabs.length].id;
    const first = next(current.docId);
    assert.equal(await selected.getAttribute("data-doc-id"), first);
    for (const id of [part.docId, asm.docId, drawing.docId]) {
      await tray.locator('button[data-doc-id="'+id+'"] img').waitFor();
    }
    await keyboard.press("Tab");
    assert.equal(await selected.getAttribute("data-doc-id"), next(first));
    await keyboard.press("ArrowLeft");
    assert.equal(await selected.getAttribute("data-doc-id"), first);
    await keyboard.press("Shift+Tab");
    assert.equal(await selected.getAttribute("data-doc-id"), current.docId);
    await keyboard.press("Escape");
    await keyboard.up("Control");
    await tray.waitFor({state:"detached"});
    assert.deepEqual(switches, []);
    assert.equal((await state()).docId, current.docId);
    await keyboard.down("Control");
    await keyboard.press("Tab");
    await tray.waitFor();
    await keyboard.press("ArrowRight");
    assert.deepEqual(switches, []);
    await keyboard.up("Control");
    await waitForDocument(page, d => d.docId === next(first));
    assert.deepEqual(switches, [next(first)]);
    await page.evaluate(() => window.triggerAsync("command","browseDocuments"));
    await tray.waitFor();
    const target = tray.locator('button[data-doc-id="'+asm.docId+'"]');
    await target.hover();
    await page.waitForFunction(id => document.querySelector('.document-browser button[aria-pressed="true"]')?.dataset.docId === id, asm.docId);
    await target.click();
    await waitForDocument(page, d => d.docId === asm.docId);
    assert.deepEqual(switches, [next(first),asm.docId]);
    await page.evaluate(() => window.triggerAsync("command","browseDocuments"));
    await tray.waitFor();
    await page.mouse.click(6,6);
    await tray.waitFor({state:"detached"});
    assert.equal(switches.length, 2);
    console.log("PASS Ctrl+Tab, document thumbnails without activation, arrows, Escape, release, Window menu and outside click");
  } finally { await page.close(); }
}

async function componentProperties() {
  await reset();
  await rpc("NewDoc", "assembly");
  const before = await rpc("InsertComponent", {presetKind:"block", fixed:true});
  const page = await open("win32", 1.25, "/canvas.html?graphics=software");
  try {
    const id = before.assembly.components[0].id;
    const tree = () => page.evaluate(id => window.trigger("workspace:input", JSON.stringify({
      kind: "context", id, value: {type:"component", y:80},
    })), id);
    const excluded = d => !!d.assembly.components[0].excludeFromBom;
    await tree();
    await page.locator(".ctx-menu").getByText("零部件属性…",{exact:true}).click();
    const dialog = page.locator("dialog.component-properties");
    const check = dialog.locator("[name=excludeFromBom]");
    await dialog.waitFor();
    const dark = await dialog.evaluate(el => {
      document.documentElement.dataset.theme = "dark";
      const colors = getComputedStyle(el.querySelector("input[name=material]"));
      return [getComputedStyle(el).backgroundColor, colors.backgroundColor, colors.color];
    });
    const channel = css => Number(css.match(/\d+/)[0]);
    assert.match(dark[0],/^rgb\(/);
    assert.ok(channel(dark[0]) < 100 && channel(dark[1]) < 100 && channel(dark[2]) > 180, JSON.stringify(dark));
    assert.equal(await check.isChecked(),false);
    await check.check();
    await dialog.locator("[type=submit]").click();
    await dialog.waitFor({state:"detached"});
    const edited = await waitForDocument(page,excluded);
    assert.equal(edited.bodyRev,before.bodyRev);
    const menu = await rightClickCanvas(page,.5,.5,"component-properties");
    const toggle = menu.getByText("从材料明细表中排除",{exact:true});
    assert.equal(await toggle.locator("..").locator(".ctx-check").textContent(),"✓");
    await toggle.click();
    await waitForDocument(page,d => !excluded(d));
    await page.keyboard.press("Control+z");
    await waitForDocument(page,excluded);
    await tree();
    await page.locator(".ctx-menu").getByText("从材料明细表中排除",{exact:true}).click();
    await waitForDocument(page,d => !excluded(d));
    console.log("PASS Windows component properties, dark fields, BOM toggles on tree and viewport, undo");
  } finally { await page.close(); }
}

async function canvasVisibility() {
  for (const assembly of [false, true]) {
    await reset();
    if (assembly) {
      await rpc("NewDoc", "assembly");
      await rpc("InsertComponent", {presetKind:"block", fixed:true});
    } else {
      await rpc("OpenPath", "testdata/r2/countersunk-plate.osd");
    }
    const page = await open("win32", 1.25, "/canvas.html?graphics=software");
    try {
      const canvas = page.locator("#canvas");
      const dx = assembly ? .5 : .475, dy = assembly ? .5 : .39;
      const box = await canvas.boundingBox();
      const point = {x:Math.round(box.x + box.width*dx), y:Math.round(box.y + box.height*dy)};
      const move = () => page.mouse.move(point.x, point.y);
      const hidden = d => !!(assembly ? d.assembly.components[0] : d.bodies[0]).hidden;
      const initial = await state();
      await canvas.focus();
      await move();
      await page.keyboard.press("Tab");
      const after = await waitForDocument(page, hidden);
      assert.equal(after.docId, initial.docId);
      await page.keyboard.press("Shift+Tab");
      await waitForDocument(page, d => !hidden(d));
      // The face context menu and Tab act on the same object. Holding
      // Control+Shift+Tab previews it without switching the document.
      const menu = await rightClickCanvas(page, dx, dy, "hide");
      await menu.getByText(assembly ? "隐藏零部件" : "隐藏实体", {exact:true}).click();
      await menu.waitFor({state:"detached"});
      const hiddenAgain = await waitForDocument(page, hidden);
      await canvas.focus();
      await move();
      for (const key of ["Control","Shift","Tab"]) await page.keyboard.down(key);
      assert.equal((await state()).revision, hiddenAgain.revision);
      await page.mouse.click(point.x, point.y);
      const restored = await waitForDocument(page, d => !hidden(d));
      for (const key of ["Tab","Shift","Control"]) await page.keyboard.up(key);
      assert.equal(restored.docId, initial.docId);
      assert.equal(restored.revision, hiddenAgain.revision + 1);
      // Tab on a focused form field must retain normal keyboard traversal.
      const prevented = await page.evaluate(() => {
        const input = document.createElement("input");
        document.body.append(input);
        input.focus();
        const event = new KeyboardEvent("keydown",{key:"Tab",cancelable:true,bubbles:true});
        input.dispatchEvent(event);
        input.remove();
        return event.defaultPrevented;
      });
      assert.equal(prevented,false);
      console.log("PASS Windows hide, reveal and pick hidden at 125% DPI", assembly ? "assembly" : "part");
    } finally { await page.close(); }
  }
}

async function canvasIsolation() {
  await reset();
  await rpc("NewDoc","assembly");
  for (const x of [-38,38]) {
    await rpc("InsertComponent",{presetKind:"block",fixed:true,hasPos:true,pos:{x,y:0,z:0}});
  }
  const before=await state();
  // Measure the actual CAD alpha channel, independent of background and
  // toolbar compositing. This also exercises shared component geometry.
  const page=await open("linux",1,"","all");
  try {
    for (const command of ["vis:origin","view:front","view:fit"]) {
      await page.evaluate(c=>window.triggerAsync("command",c),command);
    }
    const centers=await (await page.waitForFunction(()=>{
      const c=document.querySelector("#canvas");
      const box=c.getBoundingClientRect(), w=c.width,h=c.height;
      if (c.hasAttribute("data-camera-transition") || !w || !h || Math.abs(w-box.width)>2 || Math.abs(h-box.height)>2) return null;
      const row=c.getContext("2d").getImageData(0,Math.floor(h/2),w,1).data;
      const runs=[];
      let start=-1;
      for (let i=0;i<=w;i++) {
        if (row[4*i+3]) { if (start<0) start=i; continue; }
        if (start>=0 && i-start>w*.12) runs.push((i+start)/(2*w));
        start=-1;
      }
      if (runs.length===2 && Math.abs(runs[0]+runs[1]-1)<.01) return runs;
    })).jsonValue();
    const bar=page.locator("#isolate-bar");
    const pixels=async (alpha,edges=false)=>{
      await page.mouse.move(1,1);
      await page.waitForFunction(({centers,alpha,edges})=>{
        const c=document.querySelector("#canvas"),w=c.width,h=c.height;
        const row=c.getContext("2d").getImageData(0,Math.floor(h/2),w,1).data;
        const a=x=>row[Math.floor(w*x)*4+3];
        if (a(centers[0])!==255 || a(centers[1])!==alpha) return false;
        if (alpha===0) {
          let ink=0;
          for (let x=Math.ceil(w*.53);x<w*.95;x++) if (row[4*x+3]) ink++;
          return edges ? ink>0 && ink<w*.04 : ink===0;
        }
        return true;
      }, {centers,alpha,edges});
    };
    const menu=await rightClickCanvas(page,centers[0],.5,"isolate");
    await menu.getByText("孤立",{exact:true}).click();
    const first=await waitForDocument(page,d=>d.isolation?.mode==="hidden");
    assert.deepEqual(first.isolation.ids,[before.assembly.components[0].id]);
    for (const mode of ["hidden","transparent","wire","exit"]) {
      if (mode!=="hidden") await bar.locator('[data-mode="'+mode+'"]').click();
      const now=await waitForDocument(page,d=>mode==="exit"?!d.isolation:d.isolation?.mode===mode);
      assert.ok(now.assembly.components.every(c=>!c.hidden&&!c.transparent));
      assert.equal(now.undoLabel,before.undoLabel);
      assert.equal(now.dirty,before.dirty);
      await pixels(mode==="exit"?255:mode==="transparent"?Math.round(.35*255):0,mode==="wire");
      if (mode!=="exit") await bar.locator('[data-mode="'+mode+'"][aria-pressed=true]').waitFor();
    }
    await bar.waitFor({state:"detached"});
    console.log("PASS assembly isolate, transparent, wireframe, exit and unchanged display state");
  } finally { await page.close(); }

  await reset();
  await rpc("OpenPath","testdata/phase0/sketch2d-adv-plate.osd");
  const part=await open("win32",1.25);
  try {
    const initial=await state();
    const bodies=part.locator('.node[data-kind="body"]');
    if (!await bodies.count()) await part.locator('.node[data-key="folder:bodies"] .node-exp').click();
    await bodies.nth(0).click();
    await bodies.nth(1).click({modifiers:["Control"]});
    await bodies.nth(1).click({button:"right"});
    await part.locator(".ctx-menu").getByText("孤立",{exact:true}).click();
    const hidden=await waitForDocument(part,d=>d.isolation?.mode==="hidden");
    assert.deepEqual(hidden.isolation.ids,["body1","body2"]);
    const bar=part.locator("#isolate-bar");
    assert.equal(await bar.locator('[data-mode="wire"]').count(),0);
    await bar.locator('[data-mode="transparent"]').click();
    await waitForDocument(part,d=>d.isolation?.mode==="transparent");
    await part.keyboard.press("Escape");
    const after=await waitForDocument(part,d=>!d.isolation);
    await bar.waitFor({state:"detached"});
    assert.equal(after.dirty,initial.dirty);
    assert.equal(after.undoLabel,initial.undoLabel);
    assert.equal(after.revision,initial.revision+3);
    assert.ok(after.bodies.every(b=>!b.hidden));
    console.log("PASS Windows 125% multi-body tree selection, isolation and Escape");
  } finally { await part.close(); }
}

async function drawingContextMenu() {
  await reset();
  const page = await open("win32", 1.25, "/canvas.html?graphics=software");
  try {
    const before = await rpc("OpenPath", "testdata/r6/inspection-plate.osdrw");
    await page.reload();
    const stage = page.locator("#drawing-stage");
    const menu = page.locator(".ctx-menu");
    await page.waitForSelector('html[data-boot=ready] #drawing-stage .drw-view-frame');
    await page.evaluate(() => {
      window.menuEvents = [];
      window.addEventListener("contextmenu", e => window.menuEvents.push(e.defaultPrevented));
    });
    const choose = async (selector, label, dx = .5, dy = .5) => {
      // A dimension leader crosses the center mark. Pick a visible point
      // on the requested entity, without dispatching a synthetic DOM event.
      const hit = await stage.locator(selector).evaluate((el, [dx,dy]) => {
        const r = el.getBoundingClientRect();
        for (const [u,v] of [[dx,dy], [.25,.25], [.75,.25], [.25,.75], [.75,.75]]) {
          const x = r.x + u*r.width, y = r.y + v*r.height;
          const target = document.elementFromPoint(x,y)?.closest("[data-kind]");
          if (target?.dataset.kind === el.dataset.kind && target.dataset.id === el.dataset.id) return {x,y};
        }
      }, [dx,dy]);
      assert.ok(hit, selector);
      await page.mouse.click(hit.x, hit.y, {button:"right"});
      await menu.waitFor();
      assert.equal(await menu.count(), 1);
      if (selector.includes("drw-view")) {
        assert.equal(await stage.locator(".drw-view.selected").count(), 1);
        await menu.getByText("编辑视图属性…", {exact:true}).waitFor();
        await menu.getByText("投影视图", {exact:true}).waitFor();
      }
      assert.ok(await menu.getByText(label, {exact:true}).count(), await menu.innerText());
      await menu.getByText(label, {exact:true}).click();
      await menu.waitFor({state:"detached"});
    };
    const undo = () => page.evaluate(() => window.trigger("command", "undo"));
    const mark = ".drw-centermark circle";
    const sheet = '.drw-sheet-bg rect[data-kind="sheet"]';
    const view = '.drw-view[data-id="dv5"] .drw-view-frame';
    const input = (kind, id, value) => page.evaluate(action =>
      window.trigger("workspace:input", JSON.stringify(action)), {kind, id, value});
    const panel = () => page.evaluate(() => window.nativeState);
    const close = async () => {
      await input("action", "close");
      await page.waitForFunction(() => !window.nativeState.panel);
    };
    await choose(view, "编辑视图属性…");
    await page.waitForFunction(() => window.nativeState?.panel === "工程视图属性");
    const edit = await panel();
    assert.deepEqual(Object.keys(edit.fields).sort(), ["displayStyle", "orientation", "posX", "posY", "scale", "showLabel"]);
    assert.deepEqual(edit.choices.displayStyle.map(o => o.id), ["hlr","hlv","shadedEdges","shaded","wireframe"]);
    await input("field", "displayStyle", "wireframe");
    await page.waitForFunction(() => window.nativeState.fields.displayStyle === "wireframe");
    await close();
    await choose(view, "适合窗口");
    assert.equal((await state()).revision, before.revision);
    await choose(mark, "删除所选");
    await stage.locator(mark).waitFor({state:"detached"});
    assert.equal((await state()).drawing.centermarks.length, 0);
    await undo();
    await stage.locator(mark).waitFor();
    await choose(sheet, "图纸属性", .84, .38);
    await page.waitForFunction(() => window.nativeState?.panel === "图纸属性");
    const props = await panel();
    assert.equal("sheetId" in props.fields, false);
    assert.equal("standard" in props.fields.titleBlock, false);
    assert.deepEqual(props.choices.orientation.map(o => o.id), ["landscape", "portrait"]);
    assert.deepEqual(props.choices.projectionMethod.map(o => o.id), ["firstAngle", "thirdAngle"]);
    const revision = (await state()).revision;
    await input("field", "orientation", "portrait");
    await input("field", "titleBlock.drawnBy", "TEST");
    await page.waitForFunction(() => window.nativeState.fields.titleBlock.drawnBy === "TEST");
    assert.equal((await state()).revision, revision);
    await input("action", "apply");
    await page.waitForFunction(() => !window.nativeState.panel);
    const afterApply = await state();
    const applied = afterApply.drawing;
    assert.equal(applied.orientation, "portrait");
    assert.equal(applied.titleBlock.drawnBy, "TEST");
    assert.equal(applied.activeSheetId, before.drawing.activeSheetId);
    await undo();
    await page.waitForFunction(rev => document.querySelector("#drawing-stage").dataset.revision !== rev,
      String(afterApply.revision));
    assert.equal((await state()).drawing.orientation, before.drawing.orientation);
    await choose(sheet, "注释", .84, .38);
    await page.waitForFunction(() => window.nativeState?.panel === "注释");
    assert.deepEqual(Object.keys((await panel()).fields).sort(), ["noteFontSize", "noteText"]);
    await input("field", "noteText", "A3 TEST");
    await input("action", "addQuickNote");
    await stage.locator(".drw-note").filter({hasText:"A3 TEST"}).waitFor();
    await close();
    await undo();
    await stage.locator(".drw-note").waitFor({state:"detached"});
    await choose(sheet, "添加图纸", .84, .38);
    await stage.locator(".drw-view").first().waitFor({state:"detached"});
    assert.equal((await state()).drawing.sheets.length, 2);
    await undo();
    await stage.locator(mark).waitFor();
    const restored = await state();
    assert.equal(restored.docId, before.docId);
    assert.equal(restored.drawing.activeSheetId, before.drawing.activeSheetId);
    assert.deepEqual(restored.drawing.centermarks, before.drawing.centermarks);
    assert.equal(restored.drawing.views.length, before.drawing.views.length);
    assert.deepEqual(restored.drawing.titleBlock, before.drawing.titleBlock);
    assert.deepEqual(await page.evaluate(() => window.menuEvents), Array(6).fill(true));
    console.log("PASS Windows drawing menus, native property drafts, notes, delete/add and undo at 125% DPI");
  } finally { await page.close(); }
}

async function viewOrientation() {
  for (const native of [false, true]) {
    await reset();
    let model;
    if (native) {
      model = await rpc("NewDoc", "driveTrain");
    } else {
      const { sketchId } = await rpc("BeginSketch", "Front");
      await rpc("AddEntity", { kind: "rect", pts: [{ x: -44, y: -23 }, { x: 44, y: 23 }] });
      await rpc("FinishSketch");
      model = await rpc("AddFeature", { kind: "extrude", sketchId, op: "boss", depth: 32 });
    }
    const page = await open("darwin", 1, native ? "/canvas.html" : "");
    try {
      await page.setViewportSize({ width: 1050, height: 740 });
      const panel = page.locator("#view-orientation-panel");
      const cube = page.locator(".orient-cube");
      const trigger = page.locator('#headsup-bar [data-command="view:orient"]');
      const openPanel = async () => {
        if (native) {
          await page.evaluate(() => window.triggerAsync("workspace:input", JSON.stringify({
            kind: "command", id: "view:orient", value: { fromRight: 184, top: 40 },
          })));
        } else await trigger.click();
        await panel.waitFor();
        await cube.waitFor();
      };
      const expectView = async name => {
        await ready(page);
        if (native) await page.waitForFunction(view => window.nativeState?.view === view, name);
        else await page.waitForFunction(view => document.querySelector("#view-name").textContent === "*" + view, name);
      };

      await openPanel();
      const bounds = await panel.boundingBox();
      if (native) {
        assert.equal(bounds.y, 40);
        assert.equal(bounds.x + bounds.width + 4, 1050);
      } else {
        const button = await trigger.boundingBox();
        assert.equal(bounds.y, button.y + button.height + 5);
        assert.equal(await trigger.getAttribute("aria-expanded"), "true");
      }
      assert.equal(await panel.locator(".orient-grid button").count(), 8);
      assert.ok(await cube.locator(".orient-cube-bevel").count() > 0);
      if (native && process.env.OPEN_SOLID_ORIENTATION_SCREENSHOT) {
        await page.screenshot({ path: process.env.OPEN_SOLID_ORIENTATION_SCREENSHOT });
      }
      await cube.getByRole("button", { name: "上视", exact: true }).click();
      await expectView("上视");
      await panel.waitFor({ state: "detached" });
      await cube.waitFor({ state: "detached" });

      await openPanel();
      const edge = cube.getByRole("button", { name: "右视 · 上视", exact: true });
      await edge.press("Enter");
      await expectView("自定义");
      const live = await page.evaluate(() => window.__openSolidCapture({ view: "current", width: 320, height: 240 }));
      assert.equal(live.renderer, "webgl");
      assert.match(live.dataUrl, /^data:image\//);

      await openPanel();
      await panel.getByRole("button", { name: "上一视图" }).click();
      await expectView("上视");
      await openPanel();
      await panel.getByRole("button", { name: "下视" }).click();
      await expectView("下视");

      await openPanel();
      await page.keyboard.press("Escape");
      await panel.waitFor({ state: "detached" });
      if (!native) assert.equal(await trigger.getAttribute("aria-expanded"), "false");
      await page.locator("#canvas").focus();
      await page.keyboard.press("Space");
      await panel.waitFor();
      const viewport = await page.locator("#viewport").boundingBox();
      await page.mouse.click(viewport.x + 12, viewport.y + viewport.height - 100);
      await panel.waitFor({ state: "detached" });
      await cube.waitFor({ state: "detached" });
      await expectView("下视");
      assert.equal((await state()).revision, model.revision);
    } finally {
      await page.close();
    }
  }
  console.log("PASS view orientation toolbar, face and keyboard bevel selection, live capture and dismissal");
}

async function linuxPreview() {
  await reset();
  const page = await open("linux", 1, "", "all");
  await page.getByRole("button",{name:"钣金", exact:true}).click();
  const base = page.getByRole("button",{name:"钣金基体", exact:true});
  const width = page.getByLabel("板宽", {exact:true});
  await base.click();
  await width.fill("68");
  await width.press("Escape");
  await width.waitFor({state:"detached"});
  assert.equal((await state()).features.length, 0);
  await base.click();
  await width.fill("");
  await width.press("Enter");
  assert.ok(await width.isVisible());
  await width.fill("68");
  await width.press("Enter");
  const model = await waitForDocument(page, d=>d.features.length===1);
  assert.equal((await rpc("GetFeature",model.features[0].id)).sheet.width,68);
  const pixels = () => page.locator("#canvas").evaluate(c=>{
    const p = c.getContext("2d").getImageData(0,0,c.width,c.height).data;
    let n = 0;
    for (let i=3;i<p.length;i+=4) if (p[i]) n++;
    return n;
  });
  await page.keyboard.press("f");
  await page.waitForFunction(() => {
    const c = document.getElementById("canvas");
    const p = c.getContext("2d").getImageData(0,0,c.width,c.height).data;
    let n = 0;
    for (let i=3;i<p.length;i+=4) if (p[i] && ++n>10000) return true;
    return false;
  });
  const filled=await pixels();
  assert.ok(filled>10000);
  await page.locator("#tb-undo").click();
  await waitForDocument(page, d=>!d.features.length);
  await page.locator("#tb-redo").click();
  await waitForDocument(page, d=>d.features.length===1);
  assert.ok(await page.locator(".cpu-preview").isVisible());
  assert.ok(!await page.locator(".viewport-failure").isVisible());
  await page.close();
  console.log("PASS Linux no-WebGL CPU draw, numeric Esc/Enter, validation, undo/redo", filled);
}

async function mechanicalShortcuts() {
  await reset();
  await rpc("BeginSketch","Front");
  await rpc("AddEntity",{kind:"line",pts:[{x:0,y:0},{x:120,y:0}]});
  const initial=await rpc("FinishSketch");
  const page=await open("linux",1,"","all");
  const tab=title=>page.getByRole("button",{name:title,exact:true}).click();
  const bar=page.locator(".shortcut-bar");
  async function shortcut(title,count){
    await page.keyboard.press("s");
    await bar.waitFor();
    assert.equal(await bar.getAttribute("aria-label"),title+"快捷栏");
    assert.equal(await bar.locator(".sb-btn").count(),count);
    const box=await bar.boundingBox(), size=page.viewportSize();
    assert.ok(box.x>=0 && box.y>=0 && box.x+box.width<=size.width && box.y+box.height<=size.height);
    assert.equal(await bar.locator("button:focus:enabled").count(),1);
  }
  const focused=()=>bar.locator("button:focus").getAttribute("data-cmd");
  try {
    await page.setViewportSize({width:1080,height:720});
    // Deliver S before the queued pick frame. The bar must follow the
    // latest pointer, including when the renderer is occupied.
    await page.evaluate(()=>{
      document.querySelector("#canvas").dispatchEvent(new PointerEvent("pointermove",{
        isPrimary:true,pointerId:1,clientX:580,clientY:346,bubbles:true,
      }));
      window.dispatchEvent(new KeyboardEvent("keydown",{key:"s",bubbles:true,cancelable:true}));
    });
    await bar.waitFor();
    const pos=await bar.boundingBox();
    assert.ok(Math.abs(pos.x-570)<2 && Math.abs(pos.y-336)<2,"S used a stale hover position");
    await page.keyboard.press("Escape");
    await page.mouse.move(1020,670);
    await shortcut("零件",12);
    await page.keyboard.press("s");
    await bar.waitFor({state:"detached"});
    await tab("钣金");
    await shortcut("钣金",12);
    assert.equal(await focused(),"feature:sheet");
    assert.equal(await bar.locator('[data-cmd="sheet:form:flange"]').getAttribute("title"),"请先创建钣金基体");
    await page.keyboard.press("w");
    const search=page.locator("#cmd-search"), option=page.locator(".csr-item").filter({hasText:"边线法兰"});
    await search.fill("边线法兰");
    assert.equal(await option.getAttribute("aria-disabled"),"true");
    assert.ok((await option.innerText()).includes("请先创建钣金基体"));
    await search.press("Enter");
    assert.ok(await option.isVisible());
    await search.press("Escape");
    await tab("焊件");
    await shortcut("焊件",8);
    assert.equal(await focused(),"weld:structuralMember");
    await page.keyboard.press("ArrowRight");
    assert.equal(await focused(),"view:normalTo");
    await page.keyboard.press("Home");
    await page.keyboard.press("Enter");
    await page.locator("#wm-size").waitFor();
    await shortcut("焊件",8);
    assert.ok(await bar.locator('[data-cmd="weld:structuralMember"]').isDisabled());
    await page.keyboard.press("Escape");
    assert.ok(await page.locator("#wm-size").isVisible());
    await page.keyboard.press("d");
    await page.locator("#confirm-corner.teleported").waitFor();
    await page.locator("#cc-cancel").click();
    await page.locator("#wm-size").waitFor({state:"detached"});
    await tab("塑料件");
    await shortcut("塑料件",8);
    await page.keyboard.press("Enter");
    await page.locator("#pl-ribs").waitFor();
    await page.keyboard.press("Escape");
    await page.locator("#pl-ribs").waitFor({state:"detached"});
    assert.equal((await state()).revision,initial.revision);
    console.log("PASS part, sheet, weld, plastics S palettes, W availability, keyboard selection, Esc nesting and D corner");
  } catch(e) {
    console.error("shortcut",await bar.allTextContents(),await page.evaluate(()=>document.activeElement?.outerHTML.slice(0,200)),errors);
    throw e;
  } finally{await page.close()}
  const doc=await rpc("NewDoc","driveTrain");
  const asm=await open("linux",1,"","all");
  try{
    await asm.setViewportSize({width:1120,height:730});
    await asm.keyboard.press("s");
    const palette=asm.locator(".shortcut-bar");
    await palette.waitFor();
    assert.equal(await palette.getAttribute("aria-label"),"装配体快捷栏");
    assert.equal(await palette.locator(".sb-btn").count(),12);
    assert.equal(await palette.locator('[data-cmd^="feature:"]').count(),0);
    await asm.keyboard.press("Escape");
    await asm.getByRole("button",{name:"传动与运动",exact:true}).click();
    await asm.mouse.move(916,420);
    await asm.keyboard.press("s");
    await palette.waitFor();
    assert.equal(await palette.getAttribute("aria-label"),"传动与运动快捷栏");
    assert.equal(await palette.locator(".sb-btn").count(),12);
    if(process.env.OPEN_SOLID_SHORTCUT_SCREENSHOT)await asm.screenshot({path:process.env.OPEN_SOLID_SHORTCUT_SCREENSHOT});
    await palette.locator('[data-cmd="asm:motion"]').click();
    await asm.locator("#ms-summary").filter({hasText:"61 帧"}).waitFor();
    await asm.keyboard.press("Escape");
    await asm.locator("#ms-summary").waitFor({state:"detached"});
    assert.equal((await state()).revision,doc.revision);
  }finally{await asm.close()}
  const native=await open("linux",1,"/canvas.html","all");
  try {
    await native.keyboard.press("s");
    await native.waitForFunction(()=>window.nativeDialog?.title==="装配体快捷栏");
    const dialog=await native.evaluate(()=>window.nativeDialog);
    assert.ok(dialog.choices.some(c=>c.id==="asm:motion"));
    assert.ok(!dialog.choices.some(c=>c.id.startsWith("feature:")));
    await native.evaluate(id=>window.trigger("workspace:input",JSON.stringify({kind:"reply",id:"asm:motion",value:{ID:id}})),dialog.id);
    await native.waitForFunction(()=>window.nativeState?.preview?.includes("61 帧"));
    console.log("PASS assembly and transmission shortcut palettes open studies from web and native dialogs");
  } finally{await native.close()}
}

async function mechanicalMotion() {
  await reset();
  const base=await rpc("NewDoc","driveTrain");
  const page=await open("linux",1,"","all");
  const button=name=>page.getByRole("button",{name,exact:true});
  const motor=key=>page.locator(`[data-motor="motor${key}"]`);
  const ms=id=>page.locator("#ms-"+id);
  const belt=page.locator('.node[data-kind="mate"]').filter({hasText:"皮带1"});
  const menuItem=name=>page.locator(".ctx-list").getByRole("button",{name,exact:true});
  try{
    await page.setViewportSize({width:1170,height:760});
    await button("传动与运动").click();
    await belt.click({button:"right"});
    await menuItem("驱动配合…").click();
    await page.locator(".drive-dialog output").filter({hasText:/294\.4\d* mm/}).waitFor();
    await page.keyboard.press("Escape");
    await page.locator(".drive-dialog").waitFor({state:"detached"});
    await belt.click({button:"right"});
    await menuItem("运动研究…").click();
    const graph=ms("frame");
    const slider=()=>graph.inputValue().then(Number);
    const ready=()=>ms("summary").filter({hasText:"61 帧"}).waitFor();
    const scrub=async(index)=>{
      await graph.evaluate((e,n)=>{e.valueAsNumber=n;e.dispatchEvent(new Event("input",{bubbles:true}))},index);
      assert.equal(await slider(),index);
    };
    await ready();
    assert.equal(await ms("series").inputValue(),"6");
    assert.equal(await slider(),0);
    const area=await ms("frame").boundingBox();
    await page.mouse.click(area.x+area.width/2,area.y+area.height/2);
    assert.equal(await slider(),30);
    assert.equal(await ms("value").textContent(),"10 mm");
    assert.equal((await state()).revision,base.revision);
    await ms("metric").selectOption("acceleration");
    assert.match(await ms("metric").locator("option:checked").textContent(),/解析/);
    assert.match(await ms("value").textContent(),/^-49\.34\d* mm\/s²/);
    await ms("metric").selectOption("position");
    const before=await page.locator("#canvas").evaluate(e=>({bottom:e.getBoundingClientRect().bottom,ink:e.toDataURL().length}));
    const dock=await page.locator(".motion-dock").boundingBox();
    assert.ok(Math.abs(before.bottom-dock.y)<1.1,JSON.stringify({before,dock}));
    await button("末帧").click();
    assert.equal(await slider(),60);
    assert.equal(await ms("value").textContent(),"0 mm");
    await page.keyboard.press("ArrowLeft");
    assert.equal(await slider(),59);
    await page.keyboard.press("End");
    assert.equal(await slider(),60);
    await ms("rate").selectOption("0.25");
    await button("播放").click();
    await page.waitForFunction(()=>document.querySelector("#ms-frame").valueAsNumber>1);
    await button("暂停").click();
    const paused=await slider();
    assert.ok(paused>0 && paused<60);
    await page.waitForTimeout(210);
    assert.equal(await slider(),paused);
    await button("下一帧").click();
    assert.equal(await slider(),paused+1);
    await button("上一帧").click();
    assert.equal(await slider(),paused);
    assert.equal((await state()).revision,base.revision);
    const collect=page.waitForEvent("download");
    await button("导出 CSV").click();
    const download=await collect;
    const path=await download.path();
    assert.match(download.suggestedFilename(),/运动研究\.csv$/);
    const csv=(await import("node:fs")).readFileSync(path,"utf8").trim().split(/\r?\n/);
    assert.equal(csv.length,62);
    assert.equal(Number(csv[31].split(",")[19]),10);
    await motor("FPS").fill("121");
    await page.locator("#pm-error").filter({hasText:"采样率"}).waitFor();
    assert.ok(await button("导出 CSV").isDisabled());
    await motor("FPS").fill("30");
    await ready();
    await motor("Profile").selectOption("smooth");
    await motor("RPM").fill("60");
    await ready();
    await scrub(30);
    assert.equal(await ms("value").textContent(),"10 mm");
    await motor("RPM").press("Escape");
    await graph.waitFor({state:"detached"});
    assert.equal((await state()).revision,base.revision);
    await button("运动研究").click();
    await ready();
    await motor("Reverse").check();
    await ready();
    await scrub(30);
    await motor("Apply").check();
    await page.locator("#cc-ok").click();
    const moved=await waitForDocument(page,d=>d.revision>base.revision);
    assert.ok(Math.abs(moved.assembly.mates[10].drive.travel-10)<1e-6);
    assert.ok(Math.abs(moved.assembly.mates[8].drive.angleA+180)<1e-6);
    assert.equal(moved.assembly.study.rpm,-30);
    await graph.waitFor({state:"detached"});
    await page.locator("#tb-undo").click();
    await waitForDocument(page,d=>d.assembly.study.rpm===30&&Math.abs(d.assembly.mates[10].drive.travel)<1e-6);
    await page.locator('.node').filter({hasText:/运动研究 1 \(2 s\)/}).first().dblclick();
    await ready();
    await motor("Duration").fill("1.5");
    await motor("Duration").press("Enter");
    await waitForDocument(page,d=>d.assembly.study.duration===1.5);
    await graph.waitFor({state:"detached"});
    await button("运动研究").click();
    await ms("summary").filter({hasText:"46 帧"}).waitFor();
    await ms("delete").click();
    await button("确认删除研究").click();
    await waitForDocument(page,d=>!d.assembly.study);
    console.log("PASS drive readout, motion scrub, curve, speed, pause, export, invalid, edit, apply, undo and delete");
  }catch(e){
    console.error("motion study",await page.locator("#panel-props").innerText(),await page.locator(".motion-dock").allTextContents(),errors);
    throw e;
  }finally{await page.close()}
  const native=await open("linux",1,"/canvas.html","all");
  try{
    const input=(kind,id,value)=>native.evaluate(action=>window.trigger("workspace:input",JSON.stringify(action)),{kind,id,value});
    await input("command","asm:motion");
    await native.waitForFunction(()=>window.nativeState?.fields?.motorRPM===30&&window.nativeState.preview.includes("61 帧"));
    await input("field","motorDuration",1);
    await native.waitForFunction(()=>window.nativeState?.preview?.includes("31 帧"));
    await input("action","commit");
    await waitForDocument(native,d=>d.assembly.study?.duration===1);
    await native.locator("#ms-frame").waitFor({state:"detached"});
    console.log("PASS Linux native motor, timeline, solver and commit");
  }finally{await native.close()}
}


async function motorKeyframes() {
  await reset();
  const base=await rpc("NewDoc","driveTrain");
  const page=await open("linux",1,"","all");
  const button=name=>page.getByRole("button",{name,exact:true});
  const motor=key=>page.locator(`[data-motor="motor${key}"]`);
  const frame=(i,name)=>page.getByLabel(`关键帧 ${i} ${name}`,{exact:true});
  const modal=page.locator("dialog.ms-key-dialog");
  const edit=()=>page.locator("#ms-edit-keys").click();
  const ready=(n=17)=>page.locator("#ms-summary").filter({hasText:n+" 帧"}).waitFor();
  try {
    await page.setViewportSize({width:1050,height:710});
    await button("传动与运动").click();
    await button("运动研究").click();
    await ready(61);
    assert.equal(await page.locator("#ms-edit-keys").isVisible(),false);
    await motor("FPS").fill("8");
    await motor("Profile").selectOption("keyframes");
    await ready();
    await edit();
    await modal.waitFor();
    assert.equal(await frame(1,"时刻").isEditable(),false);
    assert.equal(await frame(4,"时刻").isEditable(),false);
    assert.match(await modal.locator(".mk-summary").textContent(),/270°/);
    const shape=modal.locator(".mk-plot"), p=await shape.boundingBox();
    await page.mouse.dblclick(p.x+p.width*.5,p.y+p.height*.5);
    assert.equal(await modal.locator("tbody tr").count(),5);
    assert.ok(Math.abs(Number(await frame(3,"速度").inputValue()))<=1);
    await button("删除第 3 帧").click();
    await button("在第 1 帧后插入").click();
    assert.equal(await frame(2,"速度").inputValue(),"50");
    await button("删除第 2 帧").click();
    const node=modal.locator(".mk-point").nth(1);
    const b=await node.boundingBox();
    await page.mouse.move(b.x+b.width/2,b.y+b.height/2);
    await page.mouse.down();
    await page.mouse.move(p.x+p.width*.3,p.y+p.height*.25,{steps:5});
    await page.mouse.up();
    const dragged=Number(await frame(2,"速度").inputValue());
    assert.ok(Math.abs(dragged-50)<3,dragged);
    await node.press("ArrowUp");
    assert.equal(Number(await frame(2,"速度").inputValue()),dragged+1);
    await frame(2,"时刻").fill("1.7");
    assert.ok(await modal.locator("#mk-ok").isDisabled());
    await frame(2,"时刻").fill("0.65");
    await frame(2,"速度").fill("");
    assert.ok(await modal.locator("#mk-ok").isDisabled());
    await page.keyboard.press("Escape");
    await modal.waitFor({state:"detached"});
    assert.equal((await state()).revision,base.revision);
    await edit();
    assert.equal(await frame(2,"速度").inputValue(),"100");
    assert.equal(await frame(2,"时刻").inputValue(),"0.5");
    await button("中间停留").click();
    assert.match(await modal.locator(".mk-summary").textContent(),/0°/);
    await button("正反转").click();
    assert.match(await modal.locator(".mk-summary").textContent(),/90°/);
    if(process.env.OPEN_SOLID_MOTOR_SCREENSHOT)await page.screenshot({path:process.env.OPEN_SOLID_MOTOR_SCREENSHOT});
    await frame(4,"速度").press("Enter");
    await modal.waitFor({state:"detached"});
    await ready();
    assert.equal((await state()).revision,base.revision);
    assert.equal(await page.locator("#ms-keys i").count(),3);
    await page.locator("#ms-series").selectOption("0");
    await button("末帧").click();
    assert.equal(await page.locator("#ms-value").textContent(),"90 °");
    const dl=page.waitForEvent("download");
    await button("导出 CSV").click();
    const file=await dl;
    const csv=(await import("node:fs")).readFileSync(await file.path(),"utf8").trim().split(/\r?\n/);
    assert.equal(csv.length,18);
    assert.deepEqual(csv[11].split(",").slice(0,4).map(Number),[1.25,157.5,0,-720]);
    await motor("Profile").selectOption("smooth");
    await motor("Duration").fill("4");
    await motor("Profile").selectOption("keyframes");
    await ready(33);
    await edit();
    assert.equal(await frame(4,"时刻").inputValue(),"3");
    assert.equal(await frame(4,"速度").inputValue(),"-100");
    assert.match(await modal.locator(".mk-summary").textContent(),/180°/);
    await modal.locator("#mk-cancel").click();
    await modal.waitFor({state:"detached"});
    await page.locator("#cc-ok").click();
    const saved=await waitForDocument(page,d=>d.revision>base.revision);
    assert.equal(saved.assembly.study.keys.length,5);
    assert.equal(saved.assembly.study.keys[4].time,4);
    assert.equal(saved.assembly.mates[10].drive.travel,0);
    await page.locator("#ms-frame").waitFor({state:"detached"});
    await page.locator("#tb-undo").click();
    await waitForDocument(page,d=>d.assembly.study.profile==="constant"&&!d.assembly.study.keys);
    console.log("PASS motor key drag, keyboard, midpoint, validation, modal cancel, retime, CSV, save and undo");
  } catch(e) {
    console.error("motor keyframes", await modal.allTextContents(),await page.locator("#ms-summary,#pm-error").allTextContents(),errors);
    throw e;
  } finally { await page.close() }
  const native=await open("linux",1,"/canvas.html","all");
  try {
    const input=(kind,id,value)=>native.evaluate(action=>window.trigger("workspace:input",JSON.stringify(action)),{kind,id,value});
    await input("command","asm:motion");
    await native.waitForFunction(()=>window.nativeState?.fields?.motorRPM===30);
    await input("field","motorProfile","keyframes");
    await native.waitForFunction(()=>window.nativeState?.actions?.some(a=>a.id==="keys"));
    await input("action","keys");
    await native.getByRole("button",{name:"中间停留"}).click();
    await native.locator("#mk-ok").click();
    await native.locator("dialog.ms-key-dialog").waitFor({state:"detached"});
    await native.waitForFunction(()=>window.nativeState?.preview?.includes("61 帧") && document.querySelectorAll("#ms-keys i").length===4);
    await input("action","commit");
    await waitForDocument(native,d=>d.assembly.study?.keys?.length===6);
    console.log("PASS Linux native motion keyframe action, draft and save");
  }finally{await native.close()}
}

// Check every channel including overlay anti-aliasing. The CAD buffer
// is checked separately, without any rounding tolerance.
async function assertSameView(page,original,restored,message) {
  if(original.equals(restored)) return;
  const result=await page.evaluate(async pngs=>{
    const [a,b]=await Promise.all(pngs.map(async png=>{
      const img=new Image();
      img.src="data:image/png;base64,"+png;
      await img.decode();
      const c=document.createElement("canvas");
      c.width=img.width;
      c.height=img.height;
      const ctx=c.getContext("2d");
      ctx.drawImage(img,0,0);
      return ctx.getImageData(0,0,c.width,c.height);
    }));
    if(a.width!==b.width || a.height!==b.height) return "viewport dimensions changed";
    for(let i=0;i<a.data.length;i++){
      const d=Math.abs(a.data[i]-b.data[i]);
      if(d>(i%4===3?0:1)) return `pixel (${(i>>2)%a.width},${Math.floor((i>>2)/a.width)}), channel ${i%4}: Δ${d}`;
    }
    return "";
  },[original,restored].map(image=>image.toString("base64")));
  assert.equal(result,"",message+" "+result);
}

async function quickMates() {
  await reset();
  await rpc("NewDoc","assembly");
  await rpc("InsertComponent",{presetKind:"block",fixed:true,hasPos:true,pos:{x:-38,y:0,z:0}});
  const before = await rpc("InsertComponent",{presetKind:"block",hasPos:true,pos:{x:38,y:0,z:16}});
  const page = await open("linux",1,"","all");
  let release;
  try {
    const canvas=page.locator("#canvas");
    // Keep Chromium's gradient dithering and the top toolbar's layer
    // promotion independent of the transient mate popup. Leave every
    // overlay visible. Also compare the uncomposited CAD pixels exactly.
    await page.addStyleTag({content:"#viewport {background:#dde4ec !important} .vp-top-bar {will-change:transform}"});
    for (const command of ["vis:origin","view:front","view:fit"]) {
      await page.evaluate(c=>window.triggerAsync("command",c),command);
    }
    // The CPU surface deliberately changes resolution while fitting. Wait for
    // the full-size front view, even on machines missing several frame ticks.
    const positions=await (await page.waitForFunction(()=>{
      const c=document.querySelector("#canvas");
      const box=c.getBoundingClientRect(), w=c.width,h=c.height;
      if (c.hasAttribute("data-camera-transition") || !w || !h || Math.abs(w-box.width)>2 || Math.abs(h-box.height)>2) return null;
      const row=c.getContext("2d").getImageData(0,Math.floor(h/2),w,1).data;
      const centers=[];
      let start=-1;
      for(let i=0;i<=w;i++){
        if (row[4*i+3]) { if (start<0) start=i; continue; }
        if (start>=0 && i-start>w*.12) centers.push([box.x+(i+start)/2*box.width/w,box.y+box.height/2]);
        start=-1;
      }
      if (centers.length===2 && Math.abs(centers[0][0]+centers[1][0]-2*box.x-box.width)<4) return centers;
    })).jsonValue();
    assert.equal(positions.length,2);
    const pick=async()=>{
      await page.mouse.click(...positions[0]);
      await page.keyboard.down("Control");
      try { await page.mouse.click(...positions[1]); }
      finally { await page.keyboard.up("Control"); }
      await page.locator("#qm-ok").waitFor();
    };
    const pixels=()=>canvas.evaluate(c=>c.toDataURL());
    const initialPixels=await pixels();
    const shot=process.env.OPEN_SOLID_QUICK_SCREENSHOT;
    const capture=async key=>canvas.screenshot(shot?{path:shot+"-"+key+".png"}:{});
    const initial=await capture("before");
    const held=new Promise(resolve=>{ release=resolve; });
    await page.route("**/rpc/Solid.PreviewMate",async route=>{
      const response=await route.fetch();
      await held;
      await route.fulfill({response});
    },{times:1});
    const preview=page.waitForResponse(r=>r.url().endsWith("/rpc/Solid.PreviewMate"));
    await pick();
    await page.keyboard.press("Escape");
    await page.locator("#qm-ok").waitFor({state:"detached"});
    release();
    await preview;
    await page.mouse.move(2,2);
    await page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
    assert.ok(initialPixels===await pixels(),"late quick mate changed the assembly pixels");
    await assertSameView(page,initial,await capture("late"),"overlay after quick mate cancel differs from the idle view");
    assert.equal((await state()).revision,before.revision);
    // Also cancel a solve that has already reached the screen. Both paths
    // must leave zero selected components and restore the two blocks.
    const applied=page.waitForResponse(r=>r.url().endsWith("/rpc/Solid.PreviewMate"));
    await pick();
    assert.ok((await applied).ok());
    await page.mouse.move(2,2);
    await page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
    assert.ok(initialPixels!==await pixels(),"quick mate did not show feedback");
    await page.locator("#qm-cancel").click();
    await page.mouse.move(2,2);
    await page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
    assert.ok(initialPixels===await pixels(),"cancel did not roll back the displayed mate");
    await assertSameView(page,initial,await capture("restored"),"selection remained after cancelling a displayed mate");
    assert.equal((await state()).revision,before.revision);
    await pick();
    await page.locator('[data-qm="distance"]').click();
    const value=page.locator("#qm-val");
    await value.fill("");
    await value.press("Enter");
    assert.ok(await value.isVisible());
    await value.fill("12.75");
    await value.press("Enter");
    const fitted=await waitForDocument(page,d=>d.assembly.mates.length===1);
    assert.equal(fitted.assembly.mates[0].value,12.75);
    await page.keyboard.press("Control+z");
    await waitForDocument(page,d=>d.assembly.mates.length===0);
    console.log("PASS quick mates, Ctrl preselection, cancellation, stale replies, decimal distance and undo");
  } finally {
    release?.();
    await page.close();
  }
}

async function camCurveInteractions() {
  await reset();
  const base=await rpc("NewDoc","driveTrain");
  const page=await open("linux",1,"","all");
  const button=name=>page.getByRole("button",{name,exact:true});
  const cam=id=>page.locator("#cam-"+id), tr=id=>page.locator("#tr-"+id);
  const modal=page.locator(".cam-dialog");
  const closed=()=>modal.waitFor({state:"detached"});
  try{
    await page.setViewportSize({width:1170,height:760});
    await button("传动与运动").click();
    await button("凸轮").click();
    await tr("curve").click();
    await cam("chart").waitFor();
    assert.equal(await cam("law").inputValue(),"harmonic");
    assert.equal(await cam("period").textContent(),"360° / 1 s");
    await cam("law").selectOption("cycloidal");
    await cam("vmax").filter({hasText:"40 mm/s"}).waitFor();
    await cam("rpm").fill("0");
    await cam("error").filter({hasText:"试算转速"}).waitFor();
    assert.ok(await cam("csv").isDisabled());
    await cam("rpm").press("Escape");
    await closed();
    assert.equal(await tr("camLaw").inputValue(),"harmonic");
    await tr("riseDeg").fill("280");
    await tr("curve").click();
    await cam("error").filter({hasText:"360"}).waitFor();
    assert.ok(await cam("ok").isDisabled());
    await cam("cancel").click();
    await closed();
    await page.keyboard.press("Escape");
    await tr("curve").waitFor({state:"detached"});
    assert.equal((await state()).revision,base.revision);
    await page.locator('.node[data-kind="mate"]').filter({hasText:"凸轮1"}).dblclick();
    await tr("riseDeg").fill("90");
    await tr("dwellDeg").fill("60");
    await tr("returnDeg").fill("120");
    await tr("report").filter({hasText:"配合有效"}).waitFor();
    await tr("curve").click();
    await cam("note").filter({hasText:"突变"}).waitFor();
    assert.match(await page.locator(".cam-acceleration .cam-line").getAttribute("d"),/V/);
    await cam("rpm").fill("30");
    await cam("law").selectOption("poly4567");
    await cam("law").selectOption("poly345");
    await cam("vmax").filter({hasText:"37.5 mm/s"}).waitFor();
    assert.equal(await modal.locator(".cam-ghost").count(),3);
    await cam("compare").uncheck();
    assert.equal(await modal.locator(".cam-ghost").count(),0);
    await cam("compare").check();
    const tracker=cam("tracker");
    await tracker.press("End");
    assert.equal(await cam("angle").textContent(),"主动轴 360°");
    await tracker.press("Home");
    await tracker.press("ArrowRight");
    assert.ok(Number(await tracker.getAttribute("aria-valuenow"))>0);
    const area=await tracker.boundingBox();
    await page.mouse.move(area.x+area.width/8,area.y+area.height/3);
    await cam("angle").filter({hasText:"45°"}).waitFor();
    assert.equal(await page.locator(".cam-speed strong").textContent(),"37.5");
    assert.equal(await page.locator(".cam-travel strong").textContent(),"5");
    if(process.env.OPEN_SOLID_CAM_SCREENSHOT)await page.screenshot({path:process.env.OPEN_SOLID_CAM_SCREENSHOT});
    const collect=page.waitForEvent("download");
    await cam("csv").click();
    const download=await collect;
    assert.equal(download.suggestedFilename(),"凸轮运动曲线.csv");
    const csv=(await import("node:fs")).readFileSync(await download.path(),"utf8").trim().split(/\r?\n/);
    assert.ok(csv.length>190&&csv.length<401);
    assert.ok(csv.some(row=>row.startsWith("45,0.25,rise,5,37.5,")));
    await cam("ok").click();
    await closed();
    assert.equal(await tr("camLaw").inputValue(),"poly345");
    await tr("lift").fill("12");
    assert.equal((await state()).revision,base.revision);
    await tr("lift").press("Enter");
    const changed=await waitForDocument(page,d=>d.revision>base.revision);
    const spec=changed.assembly.mates[10].transmission;
    assert.equal(spec.camLaw,"poly345");
    assert.equal(spec.lift,12);
    assert.equal(changed.assembly.study.rpm,30);
    await page.locator("#tb-undo").click();
    await waitForDocument(page,d=>!d.assembly.mates[10].transmission.camLaw&&d.assembly.mates[10].value===10);
    console.log("PASS cam phase plot, jumps, RPM, reference curves, cursor, CSV, draft, edit and undo");
  }catch(e){
    console.error("Cam",await modal.allInnerTexts(),await page.locator("#panel-props").allInnerTexts(),errors);
    throw e;
  }finally{await page.close()}
  const native=await open("linux",1,"/canvas.html","all");
  try{
    const input=(kind,id,value)=>native.evaluate(action=>window.trigger("workspace:input",JSON.stringify(action)),{kind,id,value});
    await input("command","asm:transmission:cam");
    await native.waitForFunction(()=>window.nativeState?.choices?.camLaw?.length===4);
    await input("field","camLaw","poly4567");
    await native.waitForFunction(()=>window.nativeState?.fields?.camLaw==="poly4567");
    await input("field","transmission.lift",16);
    await native.waitForFunction(()=>window.nativeState?.fields?.transmission?.lift===16);
    await input("action","camCurve");
    await native.locator("#cam-chart").waitFor();
    assert.equal(await native.locator("#cam-law").inputValue(),"poly4567");
    await native.locator("#cam-law").selectOption("cycloidal");
    await native.locator("#cam-vmax").filter({hasText:"64 mm/s"}).waitFor();
    await native.locator("#cam-ok").click();
    await native.waitForFunction(()=>window.nativeState?.fields?.camLaw==="cycloidal");
    await input("action","cancel");
    console.log("PASS native cam law field, numeric edits and trial");
  }finally{await native.close()}
}

async function mechanicalTransmission() {
  await reset();
  await rpc("NewDoc","assembly");
  const fixed=await rpc("InsertComponent",{presetKind:"collar",name:"主动轮",hasPos:true,pos:{x:0,y:0,z:0}});
  await rpc("ToggleComponentFixed",fixed.assembly.components[0].id);
  await rpc("InsertComponent",{presetKind:"collar",name:"中间轮",hasPos:true,pos:{x:74,y:0,z:0}});
  await rpc("InsertComponent",{presetKind:"collar",name:"末轮",hasPos:true,pos:{x:147,y:0,z:0}});
  const base=await rpc("InsertComponent",{presetKind:"block",name:"滑块",hasPos:true,pos:{x:147,y:52,z:0}});
  const page=await open("linux",1,"","all");
  const tr=id=>page.locator("#tr-"+id);
  const button=name=>page.getByRole("button",{name,exact:true});
  const select=async(key,part,desc)=>{
    const field=tr("shaft"+key);
    const labels=await field.locator("option").allTextContents();
    const label=labels.find(v=>v.includes(part)&&v.includes(desc));
    assert.ok(label,labels.join("/"));
    await field.selectOption({label});
  };
  const accept=async (input)=>{
    const before=await state();
    if(input)await tr(input).press("Enter");
    else await page.locator("#cc-ok").click();
    const after=await waitForDocument(page,d=>d.revision>before.revision).catch(async e=>{
      console.error("Mate panel",await page.locator("#panel-props").innerText(),errors);
      throw e;
    });
    await page.locator("#pm-ok").waitFor({state:"detached"});
    return after;
  };
  try{
    await page.setViewportSize({width:1170,height:760});
    await button("传动与运动").click();
    await button("皮带").click();
    await select("A","主动轮","Ø36");
    await select("B","中间轮","Ø36");
    await tr("report").filter({hasText:"配合有效"}).waitFor();
    assert.equal(await tr("diameterA").inputValue(),"36");
    await tr("diameterA").fill("124");
    await page.locator("#pm-error").filter({hasText:"中心距"}).waitFor();
    assert.equal((await state()).revision,base.revision);
    await tr("diameterA").fill("18");
    await tr("report").filter({hasText:"带长"}).waitFor();
    await page.keyboard.press("Escape");
    await tr("shaftA").waitFor({state:"detached"});
    assert.equal((await state()).revision,base.revision);
    await button("皮带").click();
    await select("A","主动轮","Ø36");
    await select("B","中间轮","Ø36");
    await page.locator("#mate-reverse").check();
    await tr("diameterA").fill("18");
    const belt=await accept("diameterA");
    assert.ok(Math.abs(belt.assembly.mates[0].value-.5)<1e-10);
    assert.ok(belt.assembly.mates[0].drive.path.wrapA>180);
    await button("链条").click();
    await select("A","中间轮","局部 Z 轴");
    await select("B","末轮","局部 Z 轴");
    await tr("teethA").fill("24");
    await tr("teethB").fill("12");
    await tr("report").filter({hasText:"建议"}).waitFor();
    const chain=await accept();
    assert.equal(chain.assembly.mates[1].value,2);
    assert.ok(chain.assembly.mates[1].drive.path.links>0);
    await button("凸轮").click();
    await select("A","末轮","局部 Z 轴");
    await select("B","滑块","局部 Y 轴");
    await tr("lift").fill("8");
    await tr("riseDeg").fill("90");
    await tr("dwellDeg").fill("60");
    await tr("returnDeg").fill("90");
    await tr("report").filter({hasText:"近休止角 120°"}).waitFor();
    const cam=await accept("returnDeg");
    assert.equal(cam.assembly.mates[2].value,8);
    await page.locator('.node[data-kind="mate"]').filter({hasText:"凸轮"}).first().dblclick();
    assert.equal(await tr("lift").inputValue(),"8");
    assert.equal(await tr("teethA").count(),0);
    assert.equal(await tr("diameterA").count(),0);
    await tr("dwellDeg").fill("90");
    const changed=await accept();
    assert.equal(changed.assembly.mates[2].transmission.dwellDeg,90);
    await page.locator("#tb-undo").click();
    await waitForDocument(page,d=>d.assembly.mates[2].transmission.dwellDeg===60);
    console.log("PASS belt pitch selection, crossing, chain links, cam, edit, undo and confirmation corner");
  }finally{await page.close()}
  const native=await open("linux",1,"/canvas.html","all");
  try{
    const input=(kind,id,value)=>native.evaluate(action=>window.trigger("workspace:input",JSON.stringify(action)),{kind,id,value});
    await input("command","asm:transmission:belt");
    await native.waitForFunction(()=>window.nativeState?.fields?.transmission?.diameterA===20);
    const choices=await native.evaluate(()=>window.nativeState.choices.shaftA);
    await input("field","shaftA",choices.find(o=>o.label.includes("Ø36")).id);
    await native.waitForFunction(()=>window.nativeState?.fields?.transmission?.diameterA===36);
    await input("action","cancel");
    console.log("PASS native transmission references");
  }finally{await native.close()}
}

async function mechanicalPlastics() {
  await reset();
  const {sketchId}=await rpc("BeginSketch","Front");
  await rpc("AddRectangle",{x:-45,y:-34},{x:45,y:34});
  await rpc("FinishSketch");
  const base=await rpc("AddFeature",{kind:"extrude",sketchId,op:"boss",depth:3});
  const page=await open("linux",1,"","all");
  const button=name=>page.getByRole("button",{name,exact:true});
  const pl=id=>page.locator("#pl-"+id);
  const fill=async fields=>{for (const [key,value] of Object.entries(fields)) await pl(key).fill(String(value))};
  const report=text=>pl("report").filter({hasText:text}).waitFor();
  const error=text=>page.locator("#pm-error").filter({hasText:text}).waitFor();
  const accept=async(field)=>{
    const before=await state();
    if (field) await pl(field).press("Enter");
    else await page.locator("#pm-ok").click();
    const after=await waitForDocument(page,d=>d.revision>before.revision);
    await page.locator("#pm-ok").waitFor({state:"detached"});
    assert.equal(after.bodies.length,1);
    return after;
  };
  try {
    await page.setViewportSize({width:1170,height:760});
    await button("塑料件").click();
    await page.keyboard.press("Control+1");
    await page.waitForTimeout(400);
    await button("螺丝柱").click();
    assert.equal(await pl("support").inputValue(),base.bodies[0].faceGroups.find(f=>f.normal.z>.999).topoId);
    await report("外径 5.5 mm");
    await pl("pick").check();
    const bb=await page.locator("#canvas").boundingBox();
    await page.mouse.click(bb.x+bb.width*.4,bb.y+bb.height*.42);
    await page.waitForFunction(()=>document.getElementById("pl-x").valueAsNumber<0);
    assert.ok(Number(await pl("y").inputValue())>0);
    await fill({x:55,y:10});
    await error(/没有有效接触|未完全贴合/);
    assert.equal((await state()).revision,base.revision);
    await fill({x:-25});
    await pl("ribs").check();
    assert.equal(await pl("x").inputValue(),"-25");
    assert.equal(await pl("ribCount").inputValue(),"4");
    assert.equal(await pl("ribThickness").inputValue(),"1.25");
    await fill({ribCount:4.5});
    await report("请检查尺寸");
    await pl("ribCount").press("Enter");
    assert.equal((await state()).revision,base.revision);
    await fill({ribCount:12,ribThickness:1.8});
    await error("支撑筋根部重叠");
    await fill({ribCount:5,ribThickness:1.1,ribLength:4.5,rotation:25});
    await report("轴心至筋端 7.25 mm");
    await report("44.0%");
    const reinforced=await accept("rotation");
    const checked=await rpc("GetFeature",reinforced.features.at(-1).id);
    assert.deepEqual([checked.plastic.ribCount,checked.plastic.ribLength,checked.plastic.ribThickness,checked.plastic.rotation],[5,4.5,1.1,25]);
    assert.equal(reinforced.features.length,2);
    const editBoss=()=>page.locator('.node[data-kind="feature"]').filter({hasText:"螺丝柱"}).first().dblclick();
    await editBoss();
    await pl("ribCount").waitFor();
    assert.equal(await pl("ribCount").inputValue(),"5");
    await pl("ribs").uncheck();
    await pl("ribLength").waitFor({state:"detached"});
    assert.equal(await pl("rotation").inputValue(),"25");
    await pl("bore").press("Escape");
    await pl("bore").waitFor({state:"detached"});
    assert.equal((await state()).revision,reinforced.revision);
    await editBoss();
    await pl("ribs").uncheck();
    await fill({rotation:0});
    const boss=await accept("x");
    assert.ok(boss.volume<reinforced.volume);
    assert.equal(boss.features.length,2);
    const p=await rpc("GetFeature",boss.features.at(-1).id);
    assert.equal(p.merge,true);
    assert.ok(!p.plastic.ribCount && !p.plastic.ribThickness && !p.plastic.ribLength);
    assert.deepEqual([p.plastic.kind,p.plastic.x,p.plastic.y],["boss",-25,10]);
    console.log("PASS radial boss ribs, placement, invalid count and overlap, dimension rules, edit, Esc and plain boss");

    await button("卡扣").click();
    const support=boss.bodies[0].faceGroups.find(f=>f.normal.z>.999&&f.area>4000);
    assert.equal(await pl("support").inputValue(),support.topoId);
    await fill({x:25,y:10});
    await report("悬臂应变估算");
    await accept();
    await button("加强筋").click();
    await fill({length:48,thickness:1.4,y:-12,draft:15});
    await error("筋顶过薄");
    await fill({draft:1});
    await report("筋顶厚度");
    const rib=await accept("draft");
    const rim={length:84,width:62,cornerRadius:4,thickness:1.4};
    await button("止口凸缘").click();
    await fill(rim);
    const housing=await accept();
    assert.equal(housing.features.length,5);
    assert.ok(housing.volume>rib.volume);
    await button("壁厚检查").click();
    assert.ok(await button("卡扣").isDisabled());
    await pl("support").selectOption(housing.bodies[0].faceGroups.find(f=>f.normal.z<-.999&&f.area>6000).topoId);
    await fill({samples:64,minimum:3.1});
    await report(/最薄 \(蓝\) 3 mm/);
    assert.match(await pl("report").innerText(),/偏薄 [1-9]/);
    await pl("whole").check();
    await fill({samples:512});
    await report("整个实体");
    await pl("support").selectOption("");
    await report("整个实体");
    assert.equal(await pl("minimum").inputValue(),"3.1");
    assert.equal(await pl("samples").inputValue(),"512");
    assert.match(await pl("report").innerText(),/已排除 [1-9]\d* 条跨薄区射线/);
    const thinVisible=visible=>page.waitForFunction(want=>{
      const c=document.querySelector("#canvas");
      const data=c.getContext("2d").getImageData(0,0,c.width,c.height).data;
      let red=0;
      for(let i=0;i<data.length;i+=4) if (data[i]===204&&data[i+1]===36&&data[i+2]===43&&++red>16) return want;
      return !want;
    },visible);
    await thinVisible(true);
    await pl("preview").uncheck();
    await report("整个实体");
    await thinVisible(false);
    await pl("preview").press("Escape");
    await pl("support").waitFor({state:"detached"});
    await button("螺丝柱").click();
    assert.equal(await pl("support").inputValue(),housing.bodies[0].faceGroups.find(f=>f.normal.z>.999&&f.area>4000).topoId);
    await pl("support").press("Escape");
    await pl("support").waitFor({state:"detached"});
    assert.equal((await state()).revision,housing.revision);
    await page.locator("#tb-undo").click();
    await waitForDocument(page,d=>d.features.length===4);
    await button("止口凹槽").click();
    await fill({...rim,height:4});
    await error("凹槽穿透");
    await fill({height:1.4});
    const cut=await accept("height");
    assert.ok(cut.volume<rib.volume);
    await page.locator('.node[data-kind="feature"]').filter({hasText:"止口凹槽"}).first().dblclick();
    assert.equal(await pl("length").inputValue(),"84");
    await fill({clearance:.1});
    const edited=await accept("clearance");
    assert.ok(edited.volume>cut.volume&&edited.features.length===cut.features.length);
    // The click and confirmation can precede the local coordinate reply.
    await button("螺丝柱").click();
    await pl("pick").check();
    let releasePoint;
    const held=new Promise(resolve=>{releasePoint=resolve});
    await page.route("**/rpc/Solid.PlasticPoint",async route=>{await held;await route.continue()},{times:1});
    const gotPoint=page.waitForRequest("**/rpc/Solid.PlasticPoint");
    const area=await page.locator("#canvas").boundingBox();
    await page.mouse.click(area.x+area.width*.57,area.y+area.height*.46);
    await gotPoint;
    await page.locator("#pm-ok").click();
    assert.equal((await state()).revision,edited.revision);
    releasePoint();
    const placed=await waitForDocument(page,d=>d.features.length===6);
    const placedBoss=await rpc("GetFeature",placed.features.at(-1).id);
    assert.ok(placedBoss.plastic.x>0&&placedBoss.plastic.y>0);
    console.log("PASS plastic point placement, branched support, boss, snap, rib, lip, whole-body wall markers and groove edit");
  } finally { await page.close(); }
  const native=await open("linux",1,"/canvas.html","all");
  try {
    const input=(kind,id,value)=>native.evaluate(action=>window.trigger("workspace:input",JSON.stringify(action)),{kind,id,value});
    await input("command","plastic:boss");
    await native.waitForFunction(()=>window.nativeState?.fields?.plastic?.height===9);
    await input("field","plastic.height",12.5);
    await native.waitForFunction(()=>window.nativeState?.fields?.plastic?.height===12.5);
    await input("field","bossRibs",true);
    await native.waitForFunction(()=>window.nativeState?.fields?.plastic?.ribCount===4);
    await input("field","plastic.ribCount",3);
    await native.waitForFunction(()=>window.nativeState?.fields?.plastic?.ribCount===3);
    await input("field","bossRibs",false);
    await native.waitForFunction(()=>window.nativeState?.fields?.bossRibs===false && !("ribLength" in window.nativeState.fields.plastic));
    assert.equal(await native.evaluate(()=>window.nativeState.fields.plastic.height),12.5);
    assert.ok(await native.evaluate(()=>window.nativeState.choices.plasticSupport.length>4));
    await input("action","cancel");
    await input("command","plastic:wall");
    await native.waitForFunction(()=>window.nativeState?.fields?.wall?.samples===128);
    await input("field","wholeBody",true);
    await native.waitForFunction(()=>window.nativeState?.fields?.wholeBody && window.nativeState.preview?.includes("整个实体"));
    await input("action","cancel");
    assert.equal((await state()).features.length,6);
    console.log("PASS native plastics and wall analysis panel");
  } finally { await native.close(); }
}

async function mechanicalWeld() {
  await reset();
  await rpc("BeginSketch","Front");
  for(const p of [{x:250,y:0},{x:0,y:250}]) await rpc("AddEntity",{kind:"line",pts:[{x:0,y:0},p]});
  await rpc("FinishSketch");
  const page=await open("linux",1,"","all");
  const button=name=>page.getByRole("button",{name,exact:true});
  const wm=id=>page.locator("#wm-"+id);
  const accept=async(field)=>{
    const before=await state();
    if (field) await wm(field).press("Enter");
    else await wm("ok").click();
    const after=await waitForDocument(page,d=>d.revision>before.revision);
    await wm("ok").waitFor({state:"detached"});
    return after;
  };
  let planes;
  try {
    await page.setViewportSize({width:1160,height:750});
    await button("焊件").click();
    assert.ok(await button("角焊缝").isDisabled());
    await button("结构构件").click();
    await wm("size").selectOption("50×50×4");
    const base=await accept();
    assert.equal(base.bodies.length,2);
    planes=["y","x"].map((k,i)=>base.bodies[i].faceGroups.find(f=>f.planar && f.normal[k]>.999 && f.origin[k]>24.99).topoId);
    await button("角焊缝").click();
    await wm("support-0").selectOption(planes[0]);
    await wm("support-1").selectOption(planes[1]);
    await wm("leg").fill("4");
    await wm("length").fill("10");
    await wm("pitch").fill("8");
    await page.locator("#pm-error").filter({hasText:"节距必须大于"}).waitFor();
    assert.equal((await state()).revision,base.revision);
    await wm("pitch").fill("18");
    await wm("offset").fill("");
    await wm("ok").click();
    assert.equal((await state()).revision,base.revision);
    await wm("offset").fill("3");
    const welded=await accept("offset");
    assert.equal(welded.bodies.length,5);
    assert.equal(welded.weldment.cutList.weldLengthMm,30);
    await button("切割清单").click();
    await page.getByText(/焊长 30\.0 mm/).waitFor();
    await wm("cancel").click();
    await page.locator('.node[data-kind="feature"]').filter({hasText:"角焊缝"}).first().dblclick();
    assert.equal(await wm("leg").inputValue(),"4");
    assert.equal(await wm("support-1").inputValue(),planes[1]);
    await wm("pitch").fill("0");
    await wm("length").fill("0");
    await wm("reverse").check();
    const edited=await accept();
    assert.equal(edited.bodies.length,3);
    assert.equal(edited.weldment.cutList.weldLengthMm,47);
    await page.locator("#tb-undo").click();
    await waitForDocument(page,d=>d.bodies.length===5);
    await page.locator("#tb-undo").click();
    await waitForDocument(page,d=>d.bodies.length===2);

    await button("角焊缝").click();
    for(const i of [0,1])await wm("support-"+i).selectOption(planes[i]);
    await wm("mode").selectOption("unequal");
    await wm("leg").fill("3");
    await wm("leg2").fill("4");
    await wm("offset").fill("3");
    await wm("end-offset").fill("7");
    const info=s=>wm("section").filter({hasText:s}).waitFor();
    await info("焊长 40 mm · 体积 240 mm³");
    await info("喉厚 2.4 mm · 截面 6 mm²");
    await wm("swap").click();
    assert.equal(await wm("leg").inputValue(),"4");
    assert.equal(await wm("leg2").inputValue(),"3");
    assert.equal(await wm("support-0").inputValue(),planes[0]);
    const angled=await accept("leg2");
    const section=angled.weldment.cutList.items.at(-1).weldSection;
    assert.deepEqual([section.leg1,section.leg2],[4,3]);
    assert.ok(Math.abs(section.throat-2.4)<1e-6);
    await page.locator('.node[data-kind="feature"]').filter({hasText:"角焊缝"}).first().dblclick();
    assert.equal(await wm("mode").inputValue(),"unequal");
    assert.equal(await wm("end-offset").inputValue(),"7");
    await info("喉厚 2.4 mm");
    await wm("mode").selectOption("throat");
    assert.ok(Math.abs(Number(await wm("throat").inputValue())-2.4)<1e-6);
    await wm("throat").fill("3");
    await wm("length").fill("10");
    await wm("pitch").fill("18");
    await info("2 段 · 焊长 20 mm · 体积 180 mm³");
    await wm("mode").selectOption("equal");
    assert.ok(Math.abs(Number(await wm("leg").inputValue())-3*Math.SQRT2)<1e-6);
    await info("喉厚 3 mm");
    await wm("mode").selectOption("throat");
    await wm("end-offset").fill("44");
    await page.locator("#pm-error").filter({hasText:"公共长度"}).waitFor();
    assert.equal(await wm("section").innerText(),"");
    await wm("end-offset").fill("7");
    const throat=await accept("end-offset");
    assert.equal(throat.weldment.cutList.weldLengthMm,20);
    assert.equal(throat.bodies.length,4);
    await page.locator("#tb-undo").click();
    await waitForDocument(page,d=>d.bodies.length===3&&d.weldment.cutList.weldLengthMm===40);
    await page.locator("#tb-undo").click();
    await waitForDocument(page,d=>d.bodies.length===2);
    console.log("PASS unequal fillet welds, swap legs, two setbacks, actual throat preview, edit and undo");

    await button("角撑板").click();
    for (const i of [0,1]) await wm("support-"+i).selectOption(planes[i]);
    await wm("gus-d1").fill("35");
    const braced=await accept();
    assert.equal(braced.bodies.length,3);
    await button("顶端盖").click();
    await wm("cap-thick").fill("4.5");
    const capped=await accept();
    assert.equal(capped.bodies.length,4);
    await button("剪裁/延伸").click();
    await wm("trim-type").selectOption("end_miter");
    await wm("gap").fill("0.5");
    await wm("gap").press("Escape");
    assert.equal((await state()).revision,capped.revision);
    await button("剪裁/延伸").click();
    await wm("trim-type").selectOption("end_miter");
    await wm("gap").fill("1.5");
    const trimmed=await accept();
    assert.equal(trimmed.features.at(-1).kind,"weldmentTrim");
    console.log("PASS structural member, intermittent/continuous bead, validation, undo, gusset, end cap and trim");
  } finally { await page.close(); }

  const native=await open("linux",1,"/canvas.html","all");
  try {
    const input=(kind,id,value)=>native.evaluate(action=>window.trigger("workspace:input",JSON.stringify(action)),{kind,id,value});
    await input("command","weld:weldBead");
    await native.waitForFunction(()=>window.nativeState?.fields?.weldLeg===3);
    const choices=await native.evaluate(()=>window.nativeState.choices.support1);
    assert.ok(choices.length>4);
    await input("field","support1",choices[1].id);
    await native.waitForFunction(()=>window.nativeState?.fields?.support2==="");
    assert.ok(!await native.evaluate(()=>Object.hasOwn(window.nativeState.fields,"capThickness")));
    await input("field","weldMode","unequal");
    await native.waitForFunction(()=>window.nativeState?.fields?.weldLeg2===3);
    await input("field","weldLeg2",4);
    await input("action","swapLegs");
    await native.waitForFunction(()=>window.nativeState?.fields?.weldLeg===4 && window.nativeState?.fields?.weldLeg2===3);
    await input("field","weldMode","throat");
    await native.waitForFunction(()=>window.nativeState?.fields?.weldThroat>0 && !Object.hasOwn(window.nativeState.fields,"weldLeg"));
    await input("action","cancel");
    await native.waitForFunction(()=>!window.nativeState.panel);
    console.log("PASS native weldment support menus and cancel");
  } finally { await native.close(); }
}

async function trayInteractions() {
  await reset();
  const page=await open("linux",1,"","all");
  const button=name=>page.getByRole("button",{name,exact:true});
  const field=name=>page.getByLabel(name,{exact:true});
  const accept=async()=>{
    const rev=(await state()).revision;
    await page.locator("#pm-ok").click();
    const after=await waitForDocument(page,d=>d.revision>rev);
    await page.locator("#pm-ok").waitFor({state:"detached"});
    return after;
  };
  try {
    await page.setViewportSize({width:1080,height:715});
    await button("钣金").click();
    await button("钣金基体").click();
    await button("托盘").click();
    await field("板宽").fill("60");
    const preview=page.locator("#sheet-flat-summary");
    await preview.locator("polygon").waitFor();
    assert.equal(await preview.locator("path[stroke-dasharray]").count(),4);
    const {features:[base]}=await accept();
    const spec=async()=> (await rpc("GetFeature",base.id)).sheet;
    const initial=await spec();
    assert.equal(initial.sideFlanges.length,2);
    await button("编辑折弯").click();
    await field("折弯 4 补偿方式").selectOption("k");
    await page.locator("[data-bend-value='3']:enabled").fill("0.36");
    await button("移除近边法兰").click();
    assert.equal(await field("折弯 3 补偿值").inputValue(),"0.36");
    await accept();
    assert.equal((await spec()).sideFlanges[0].edge,"far");
    for (const command of ["vis:origin","view:top","view:fit"]) {
      await page.evaluate(c=>window.triggerAsync("command",c),command);
      if(command.startsWith("view:")) await page.waitForTimeout(550);
    }
    // The top view looks down +Y, with -Z up. Click the first visible
    // pixel on the original panel, where its near bend was removed.
    const free=await (await page.waitForFunction(()=>{
      const c=document.querySelector("#canvas"),b=c.getBoundingClientRect();
      const w=c.width,h=c.height,mid=Math.floor(w/2);
      if (Math.abs(b.width-w)>2 || Math.abs(b.height-h)>2) return null;
      const p=c.getContext("2d").getImageData(mid,0,1,h).data;
      let i=0,count=0;
      for(;i<h && !p[i*4+3];i++){}
      for(let j=i;j<h;j++)if(p[j*4+3])count++;
      if(i>h*.4||count<h*.28)return null;
      return [b.x+b.width/2,b.y+(i+1.5)*b.height/h];
    })).jsonValue();
    await page.mouse.click(...free);
    const toolbar=page.locator(".context-toolbar");
    await toolbar.getByRole("button",{name:"边线法兰",exact:true}).click();
    assert.equal(await field("自由边").inputValue(),"near");
    assert.equal(await field("支撑直段").inputValue(),"2");
    await field("切线长度").fill("17.25");
    await field("自由边").selectOption("start");
    await field("支撑直段").waitFor({state:"detached"});
    await field("自由边").selectOption("near");
    assert.equal(await field("切线长度").inputValue(),"17.25");
    await field("支撑直段").selectOption("1");
    await field("支撑直段").selectOption("2");
    await field("折弯角").fill("95");
    await page.locator("#pm-error").filter({hasText:"90°"}).waitFor();
    await field("折弯角").fill("90");
    await preview.locator("polygon").waitFor();
    await page.locator("[data-reverse-bend]").click();
    const snap=await accept();
    const after=await spec();
    assert.equal(after.sideFlanges.length,2);
    assert.equal(after.sideFlanges[1].panelKey,2);
    assert.equal(after.sideFlanges[1].angle,-90);
    assert.equal(after.sideFlanges[1].length,17.25);
    assert.equal(after.bendRules[2].value,.36);
    await button("展开/折叠").click();
    const bar=page.getByRole("toolbar",{name:"展开状态"});
    await bar.getByRole("button",{name:"展开图"}).click();
    const plan=page.getByRole("dialog",{name:"钣金展开图"});
    await plan.locator("polygon").waitFor();
    assert.equal(await plan.locator('path[stroke-dasharray][d*="H"]').count(),2);
    assert.equal(await plan.locator('path[stroke-dasharray][d*="V"]').count(),2);
    assert.match(await plan.innerText(),/近边 Y/);
    await page.keyboard.press("Escape");
    await plan.waitFor({state:"detached"});
    await page.keyboard.press("Escape");
    await bar.waitFor({state:"detached"});
    await page.locator("#tb-undo").click();
    await waitForDocument(page,d=>d.revision!==snap.revision);
    assert.equal((await spec()).sideFlanges.length,1);
    console.log("PASS transverse tray, pick, switch free edge, bend rules, bounded marks and undo");
  } finally { await page.close(); }
}

async function sheetStageInteractions() {
  await reset();
  const sheet=await rpc("FormSheet",{width:60,thickness:2,insideRadius:3,kFactor:.5,lengths:[80],angles:[]},
    ["near","start","far","end"].map(edge=>({edge,kind:"flange",length:12,angle:90})));
  const model=await rpc("AddFeature",{kind:"sheet",sheet});
  const before=await rpc("SheetPattern");
  assert.equal(before.bends.length,4);
  const page=await open("linux",1,"",process.env.OPEN_SOLID_STAGE_CPU?"all":"");
  const button=name=>page.getByRole("button",{name,exact:true});
  const dock=page.locator(".bend-dock");
  const canvas=page.locator("#canvas");
  const row=i=>dock.locator(`[data-bend="${i}"]`);
  const badge=i=>page.locator(`.bend-labels [data-bend="${i}"]`);
  const step=action=>dock.locator(`[data-step=${action}]`).click();
  const fixed=dock.locator("[data-fixed]");
  const current=async (n,pct,panel)=>{
    await page.locator('.bend-dock[aria-busy="false"]').waitFor();
    const status=await dock.getByRole("status").textContent();
    assert.ok(status.includes(`已选 ${n} / 4 道`),status);
    if(n) assert.ok(status.includes(`展开 ${pct}%`),status);
    if(panel) assert.equal(await fixed.inputValue(),String(panel));
    assert.equal(await dock.locator('[aria-pressed="true"]').count(),n);
  };
  const command=async id=>page.evaluate(c=>window.triggerAsync("command",c),id);
  try {
    await page.setViewportSize({width:1280,height:855});
    await button("钣金").click();
    await command("vis:origin");
    await command("view:front");
    await command("view:fit");
    await page.waitForTimeout(550);
    const initial=await canvas.screenshot();
    await button("展开/折叠").click();
    await page.locator(".sheet-fold-bar [data-stage]").click();
    await current(0);
    await badge(4).click();
    await current(1,100);
    assert.equal(await row(4).locator(".bend-angle").textContent(),"0°");
    await step("next");
    await current(2,100);
    assert.equal(await row(1).getAttribute("aria-pressed"),"true");
    await step("previous");
    await current(1,100);
    assert.equal(await row(4).getAttribute("aria-pressed"),"true");
    await row(1).click();
    await current(2,100);
    await fixed.selectOption("2");
    await current(2,100,2);
    const percent=dock.getByRole("spinbutton");
    await percent.fill("50");
    await percent.press("Enter");
    await current(2,50,2);
    for(const i of [1,4]) assert.match(await row(i).innerText(),/45°/);
    for(const i of [2,3]) assert.match(await row(i).innerText(),/90°/);
    const snap=process.env.OPEN_SOLID_STAGE_SCREENSHOT;
    if(snap)await page.screenshot({path:snap+".png"});
    const range=dock.getByRole("slider");
    await range.press("ArrowRight");
    await current(2,51,2);

    // A slow geometry request must not create a backlog of intermediate
    // slider positions. Keep rendering its result while the next one waits.
    const stageURL="**/rpc/Solid.PreviewSheetStage";
    const issued=[];
    let proceed;
    const holdFirst=new Promise(resolve=>proceed=resolve);
    await page.route(stageURL,async route=>{
      issued.push(route.request().postDataJSON()[0].percent);
      if(issued.length===1) await holdFirst;
      await route.continue();
    });
    const slide=values=>range.evaluate((r,values)=>{
      for(const x of values){r.value=x;r.dispatchEvent(new Event("input",{bubbles:true}))}
      r.dispatchEvent(new Event("change",{bubbles:true}));
    },values);
    const first=page.waitForRequest(stageURL);
    await slide([25]);
    await first;
    await slide(Array.from({length:51},(_,i)=>i+26));
    assert.equal(await percent.inputValue(),"76");
    proceed();
    await current(2,76,2);
    assert.deepEqual(issued,[25,76]);
    await page.unroute(stageURL);
    await step("fold");
    await current(0,null,2);
    await fixed.selectOption("1");
    await current(0,null,1);

    // In the top view the large central panel faces the viewer. Its
    // center must remain a pickable fixed face, even on a non-default key.
    await command("view:top");
    await command("view:fit");
    await page.waitForTimeout(550);
    await canvas.click();
    await current(0,null,2);
    await step("all");
    await current(4,100,2);
    await dock.locator("[data-fit]").click();
    await page.waitForTimeout(550);
    // Click the straightened strip away from the DOM marker. This must
    // hit the temporary face, not the original solid behind the preview.
    const b=await badge(2).boundingBox();
    assert.ok(b);
    await page.mouse.click(b.x+b.width/2,b.y+b.height/2+40);
    await current(3,100,2);
    assert.equal(await row(2).getAttribute("aria-pressed"),"false");

    await dock.locator("[data-plan]").click();
    const plan=page.getByRole("dialog",{name:"钣金展开图"});
    await plan.waitFor();
    assert.equal(await plan.locator("path[stroke-dasharray]").count(),4);
    await page.keyboard.press("Escape");
    await plan.waitFor({state:"detached"});
    await current(3,100,2);
    await page.setViewportSize({width:900,height:660});
    await page.waitForFunction(()=>{
      const rect=s=>document.querySelector(s).getBoundingClientRect();
      return Math.abs(rect("#canvas").bottom-rect(".bend-dock").top)<2;
    });
    const compact=await dock.evaluate(d=>["strong","[data-exit]"].map(sel=>d.querySelector(sel).getBoundingClientRect().top));
    assert.ok(Math.abs(compact[0]-compact[1])<10,"exit button wrapped onto a separate row");
    await dock.locator("[data-exit]").scrollIntoViewIfNeeded();
    if(snap)await page.screenshot({path:snap+"-small.png"});
    await page.setViewportSize({width:1280,height:855});
    await page.waitForTimeout(180);
    let release;
    const held=new Promise(resolve=>release=resolve);
    const pending=page.waitForRequest("**/rpc/Solid.PreviewSheetStage");
    await page.route("**/rpc/Solid.PreviewSheetStage",async route=>{
      await held;
      await route.continue().catch(()=>{});
    });
    await step("next");
    await pending;
    await page.keyboard.press("Escape");
    release();
    await dock.waitFor({state:"detached"});
    await page.waitForTimeout(350);
    assert.equal(await page.locator(".bend-labels").count(),0);
    assert.equal((await state()).revision,model.revision);
    assert.deepEqual(await rpc("SheetPattern"),before);
    const restored=await canvas.screenshot();
    await assertSameView(page,initial,restored,"sheet stage changed the previous view");
  } finally { await page.close(); }

  const native=await open("linux",1,"/canvas.html","all");
  try {
    const input=id=>native.evaluate(action=>window.trigger("workspace:input",JSON.stringify(action)),{kind:"command",id});
    await input("sheet:unfold");
    await native.locator("[data-stage]").click();
    await native.locator(".bend-dock [data-step=next]:enabled").click();
    await native.locator('.bend-dock[aria-busy="false"] [data-bend="1"][aria-pressed="true"]').waitFor();
    await input("sheet:unfold");
    await native.locator(".bend-dock").waitFor({state:"detached"});
    assert.equal((await state()).revision,model.revision);
  } finally { await native.close(); }
  console.log("PASS fixed-face and individual bend picking, process steps, percentage, full blank, cancellation and native canvas");
}

async function multipleFlanges() {
  await reset();
  const page=await open("linux",1,"","all");
  const button=name=>page.getByRole("button",{name,exact:true});
  try {
    await page.setViewportSize({width:1100,height:755});
    await button("钣金").click();
    await button("钣金基体").click();
    await button("平板").click();
    await page.getByLabel("板宽",{exact:true}).fill("60");
    await page.locator("#pm-ok").click();
    const first=await waitForDocument(page,d=>d.features.length===1);
    const spec=async()=> (await rpc("GetFeature",first.features[0].id)).sheet;
    const flat=await spec();
    for(const command of ["vis:origin","view:top","view:fit"]) {
      await page.evaluate(c=>window.triggerAsync("command",c),command);
      if(command.startsWith("view:")) await page.waitForTimeout(550);
    }
    const [near,far]=await (await page.waitForFunction(()=>{
      const c=document.querySelector("#canvas"),box=c.getBoundingClientRect(),w=c.width,h=c.height;
      if(Math.abs(w-box.width)>2||Math.abs(h-box.height)>2)return null;
      const p=c.getContext("2d").getImageData(Math.floor(w/2),0,1,h).data;
      let a=0,b=h-1;
      while(a<h&&!p[4*a+3])a++;
      while(b>0&&!p[4*b+3])b--;
      if(b-a<h*.35)return null;
      const mid=box.x+box.width/2;
      return [[mid,box.y+(a+1)*box.height/h],[mid,box.y+(b-1)*box.height/h]];
    })).jsonValue();
    await page.mouse.click(...near);
    await page.keyboard.down("Control");
    try{await page.mouse.click(...far);}finally{await page.keyboard.up("Control");}
    await page.locator(".context-toolbar").getByRole("button",{name:"边线法兰"}).click();
    const peers=page.locator("[data-sheet-peer]");
    assert.equal(await page.locator("[data-sheet-peer='near']").isChecked(),true);
    assert.equal(await peers.count(),3);
    await page.getByLabel("切线长度",{exact:true}).fill("12.75");
    await page.locator("[data-sheet-peer='start']").check();
    await page.locator("[data-sheet-peer='end']").check();
    await page.locator(".sheet-edge-set legend").filter({hasText:"共 4 条"}).waitFor();
    const marks=page.locator("#sheet-flat-summary path[stroke-dasharray]");
    // Axis-aligned SVG lines have a zero width or height bounding box.
    await marks.nth(3).waitFor({state:"attached"});
    assert.deepEqual(await marks.evaluateAll(lines=>lines.map(p=>p.getTotalLength()>1 && parseFloat(getComputedStyle(p).strokeWidth)>0)),[true,true,true,true]);
    assert.deepEqual(await spec(),flat);
    await page.getByLabel("切线长度",{exact:true}).press("Enter");
    const formed=await waitForDocument(page,d=>d.revision>first.revision);
    const result=await spec();
    assert.deepEqual(result.lengths,[12.75,80,12.75]);
    assert.equal(result.sideFlanges.length,2);
    assert.ok(result.sideFlanges.every(f=>f.length===12.75&&f.panelKey===1));
    await page.locator("#tb-undo").click();
    await waitForDocument(page,d=>d.revision!==formed.revision);
    assert.deepEqual(await spec(),flat);
    console.log("PASS Ctrl-picked sides, simultaneous 4-edge flange, untouched preview, Enter and one undo");
  } finally {await page.close();}
}

async function mechanicalSheet() {
  await reset();
  const page=await open("linux",1,"","all");
  const button=name=>page.getByRole("button",{name,exact:true});
  const field=name=>page.getByLabel(name,{exact:true});
  const accept=async()=>{
    const rev=(await state()).revision;
    await page.locator("#pm-ok").click();
    const after=await waitForDocument(page,d=>d.revision>rev);
    await page.locator("#pm-ok").waitFor({state:"detached"});
    return after;
  };
  try {
    await page.setViewportSize({width:1120,height:730});
    await button("钣金").click();
    assert.ok(await button("斜接法兰").isDisabled());
    await button("钣金基体").click();
    await button("平板").click();
    await field("板宽").fill("60");
    const {features:[base]}=await accept();
    const spec=async()=> (await rpc("GetFeature",base.id)).sheet;
    assert.equal((await spec()).lengths.length,1);
    for (const command of ["vis:origin","view:front","view:fit"]) await page.evaluate(c=>window.triggerAsync("command",c),command);
    await button("斜接法兰").click();
    await field("斜接角").fill("85");
    await page.locator("#pm-error").filter({hasText:"超出板宽"}).waitFor();
    await field("斜接角").fill("35");
    // Locate the visible arrow twice. The previous valid preview must be
    // on screen when editing the length, not an empty scene on a fast RPC.
    const readArrow=async()=> (await page.waitForFunction(()=>{
      const c=document.querySelector("#canvas"),box=c.getBoundingClientRect();
      const w=c.width,h=c.height;
      if (Math.abs(w-box.width)>2 || Math.abs(h-box.height)>2) return null;
      const p=c.getContext("2d").getImageData(0,0,w,h).data;
      for(let y=1;y<h*.47;y++)for(let x=Math.floor(w*.65);x<w;x++){
        const i=(y*w+x)*4;
        if(p[i]<55 && p[i+2]>120 && p[i+2]>p[i+1]*1.55 && p[i+3]){
          return [box.x+(x+.5)*box.width/w,box.y+(y+3)*box.height/h];
        }
      }
    })).jsonValue();
    const summary=page.locator("#sheet-flat-summary polygon");
    await summary.waitFor();
    const initialArrow=await readArrow();
    await field("切线长度").fill("14.1234");
    await summary.waitFor();
    const arrow=await readArrow();
    assert.ok(arrow[1]>initialArrow[1]+12,"flat summary published ahead of the 3D preview");
    await page.mouse.move(...arrow);
    await page.mouse.down();
    const valueLabel=page.locator(".vp-handle-value");
    assert.ok(await valueLabel.isVisible(),"flange tip not pickable");
    await page.mouse.move(arrow[0]+1,arrow[1]+1);
    await page.mouse.up();
    assert.equal(await field("切线长度").inputValue(),"14.1234");
    // Grab the shaft, beyond the cone. A short click must not round a
    // typed value, and dragging the bar must update the actual parameter.
    await page.mouse.move(arrow[0],arrow[1]+84);
    await page.mouse.down();
    assert.ok(await valueLabel.isVisible(),"flange shaft not pickable");
    await page.mouse.move(arrow[0],arrow[1]+60,{steps:4});
    await page.mouse.up();
    const dragged=Number(await field("切线长度").inputValue());
    assert.ok(dragged>14.5 && dragged<26,"flange arrow did not change tangent length: "+dragged);
    await field("斜接角").fill("33");
    await field("斜接角").fill("35");
    assert.equal(Number(await field("切线长度").inputValue()),dragged);
    await accept();
    assert.equal((await spec()).endCuts[0].angle,35);
    assert.equal((await spec()).lengths[1],dragged);
    await button("撕裂").click();
    await field("撕裂深度").fill("10");
    await accept();
    await button("卷边").click();
    assert.equal(await field("自由边").inputValue(),"start");
    await field("间隙").fill("3");
    await page.locator("#sheet-flat-summary polygon").waitFor();
    const folded=await accept();
    const before=await spec();
    assert.equal(before.bendDetails[0].kind,"hem");
    assert.equal(before.bendDetails[0].radius,1.5);
    assert.equal(before.endCuts[1].depth,10);
    await page.locator("#canvas").waitFor();
    await page.waitForFunction(()=>document.querySelector(".cpu-preview")?.textContent==="CPU 预览");
    await button("展开/折叠").click();
    const bar=page.getByRole("toolbar",{name:"展开状态"});
    await bar.getByRole("button",{name:"展开图"}).click();
    const plan=page.getByRole("dialog",{name:"钣金展开图"});
    await plan.locator("polygon").waitFor();
    assert.match(await plan.innerText(),/净面积.*切割总长/);
    await page.keyboard.press("Escape");
    await plan.waitFor({state:"detached"});
    await page.keyboard.press("Escape");
    await bar.waitFor({state:"detached"});
    assert.equal((await state()).revision,folded.revision);
    assert.deepEqual(await spec(),before);
    await button("编辑折弯").click();
    assert.equal(await field("卷边 1 间隙").inputValue(),"3");
    assert.equal(await field("折弯 1 补偿方式").locator('option[value="deduction"]').count(),0);
    await field("卷边 1 间隙").press("Escape");
    await page.locator("#tb-undo").click();
    await waitForDocument(page,d=>d.revision!==folded.revision);
    assert.equal((await spec()).lengths.length,2);
    await button("圆卷边").click();
    assert.equal(await field("自由边").inputValue(),"start");
    await field("卷曲角").fill("180");
    await page.locator("#pm-error").filter({hasText:"小于 360°"}).waitFor();
    await field("卷曲角").fill("270");
    await page.locator("[data-reverse-bend]").click();
    await field("内半径").fill("5");
    await field("末端直长").fill("1.5");
    await page.locator("#sheet-flat-summary polygon").waitFor();
    await accept();
    const roll=await spec();
    assert.equal(roll.angles[0],-270);
    assert.equal(roll.bendDetails[0].kind,"curl");
    assert.equal(roll.bendDetails[0].atStart,true);
    await button("编辑折弯").click();
    assert.equal(await field("圆卷边 1 半径").inputValue(),"5");
    assert.equal(await field("折弯 1 补偿方式").locator('option[value="deduction"]').count(),0);
    await field("折弯 1").press("Escape");
    console.log("PASS miter, rip, hem, rolled curl, flat preview, refold and single undo");
  } finally { await page.close(); }

  await reset();
  const native=await open("linux",1,"/canvas.html","all");
  try {
    const input=(kind,id,value)=>native.evaluate(action=>window.trigger("workspace:input",JSON.stringify(action)),{kind,id,value});
    await input("command","feature:sheet");
    await native.waitForFunction(()=>window.nativeState?.fields?.sheet?.width===45);
    await input("action","stock:box");
    await native.waitForFunction(()=>window.nativeState?.fields?.sheet?.lengths?.length===4);
    await input("action","ok");
    const base=await waitForDocument(native,d=>d.features.length===1);
    await input("command","sheet:form:closedCorner");
    await native.waitForFunction(()=>window.nativeState?.panel==="闭合角");
    await input("field","sheetForm.gap",.8);
    await native.waitForFunction(()=>window.nativeState?.fields?.sheetForm?.gap===.8);
    await input("action","ok");
    const done=await waitForDocument(native,d=>d.revision!==base.revision);
    const sheet=(await rpc("GetFeature",done.features[0].id)).sheet;
    assert.equal(sheet.lengths.length,4);
    assert.ok(sheet.lengths[0]!==30 && sheet.lengths[3]!==30);
    await input("command","sheet:unfold");
    await native.locator("[data-fold]").click();
    assert.equal((await state()).revision,done.revision);
    await input("command","sheet:form:flange");
    await native.waitForFunction(()=>window.nativeState?.panel==="边线法兰");
    await input("field","sheetForm.edge","near");
    await native.waitForFunction(()=>window.nativeState?.fields?.sheetForm?.segment===2);
    await input("field","sheetAdditional.far",true);
    await native.waitForFunction(()=>window.nativeState?.fields?.sheetAdditional?.far);
    await input("field","sheetForm.length",12);
    await native.waitForFunction(()=>window.nativeState?.fields?.sheetForm?.length===12);
    await input("action","ok");
    const result=await waitForDocument(native,d=>d.revision!==done.revision);
    const added=(await rpc("GetFeature",result.features[0].id)).sheet;
    assert.deepEqual(added.sideFlanges.map(f=>f.edge).sort(),["far","near"]);
    assert.equal(added.sideFlanges[0].length,12);
    console.log("PASS native property commands, closed corner, refold and transverse flange");
  } finally {await native.close();}
}

// Losing a live GL context leaves the canvas bound to its original type.
// Exercise the recovery path in a real renderer, including input while offline.
// A first physical wheel detent must reach the software preview even
// when detents are separated by much more than the burst threshold.
// Record input to readable backing pixels, not the monitor scanout.
// Hold an actual kernel response in flight. Verify that the same point on
// the visible arrow moves on the CPU surface, then release or cancel without
// letting a late response recreate the handle.
async function linuxHandle() {
  await reset();
  const initial=await rpc("AddFeature",{kind:"sheet",sheet:{width:60,thickness:2,
    insideRadius:3,kFactor:.4,lengths:[80],angles:[]}});
  const page=await open("linux",1);
  const canvas=page.locator("#canvas"), pm=page.locator("#form-length");
  const sharp=()=>page.waitForSelector('#canvas[data-renderer="webgl2"]:not([data-motion-backend])');
  let release;
  try {
    await page.setViewportSize({width:1120,height:730});
    await page.getByRole("button",{name:"钣金",exact:true}).click();
    for (const c of ["vis:origin","view:front","view:fit"]) await page.evaluate(k=>window.triggerAsync("command",k),c);
    await page.getByRole("button",{name:"斜接法兰",exact:true}).click();
    const summary=page.locator("#sheet-flat-summary polygon");
    await summary.waitFor();
    for (const cancel of [false,true]) {
      await page.mouse.move(10,10);
      await sharp();
      const arrow=await canvas.evaluate(async(c,png)=>{
        const img=new Image();
        img.src="data:image/png;base64,"+png;
        await img.decode();
        const w=img.width,h=img.height,box=c.getBoundingClientRect();
        const ctx=new OffscreenCanvas(w,h).getContext("2d");
        ctx.drawImage(img,0,0);
        const p=ctx.getImageData(0,0,w,h).data;
        for(let y=1;y<h*.47;y++)for(let x=Math.floor(w*.65);x<w;x++){
          const i=(y*w+x)*4;
          if(p[i]<60 && p[i+2]>135 && p[i+2]>p[i+1]*1.5 && p[i+3]) {
            return [box.x+(x+.5)*box.width/w,box.y+(y+3)*box.height/h];
          }
        }
      },(await canvas.screenshot()).toString("base64"));
      if (!arrow && process.env.OPEN_SOLID_HANDLE_SCREENSHOT) await page.screenshot({path:process.env.OPEN_SOLID_HANDLE_SCREENSHOT});
      assert.ok(arrow,"no blue flange arrow on WebGL before "+(cancel?"cancel":"release"));
      assert.equal(await page.evaluate(([x,y])=>document.elementFromPoint(x,y)?.id,arrow),"canvas",
        "confirmation corner blocks the flange tip");
      const [x,y]=arrow, target="**/rpc/Solid.PreviewFeature";
      const before=Number(await pm.inputValue());
      const held=new Promise(r=>{release=r});
      await page.route(target,async route=>{await held;await route.continue()},{times:1});
      const request=page.waitForRequest(target);
      await page.mouse.move(x,y+84);
      await page.mouse.down();
      await page.locator(".vp-handle-value").waitFor();
      await page.mouse.move(x,y+60);
      await request;
      const cpu=page.locator(".cpu-navigation:not([hidden])");
      await cpu.waitFor();
      assert.equal(await canvas.getAttribute("data-motion-backend"),"canvas2d");
      const tip=await cpu.evaluate((c,[x,y])=>{
        const box=c.getBoundingClientRect(),w=c.width,h=c.height;
        const p=c.getContext("2d").getImageData(0,0,w,h).data;
        for(let j=0;j<h;j++){
          const dy=box.y+(j+.5)*box.height/h-y;
          if (dy < -42 || dy > 4) continue;
          for(let i=0;i<w;i++){
            if(Math.abs(box.x+(i+.5)*box.width/w-x)>8)continue;
            const k=4*(w*j+i);
            if ((p[k]>125 && p[k+1]>65 && p[k+2]<68) ||
                (p[k]<60 && p[k+2]>110 && p[k+2]>p[k+1]*1.5))return dy;
          }
        }
      },arrow);
      assert.ok(tip < -16 && tip > -36,"stale handle while waiting for preview, tip Δy="+tip);
      assert.ok(Number(await pm.inputValue())>before);
      const reply=page.waitForResponse(target);
      if (cancel) {
        await page.keyboard.press("Escape");
        await pm.waitFor({state:"detached"});
        await page.mouse.move(x,y+38);
        assert.ok(!await page.locator(".vp-handle-value").isVisible(),"cancelled drag reappeared");
      }
      await page.mouse.up();
      release();
      await reply;
      if (!cancel) await summary.waitFor();
      await sharp();
      assert.ok(!await page.locator(".vp-handle-value").isVisible());
      assert.equal((await state()).revision,initial.revision);
    }
    console.log("PASS Linux dimension drag follows pointer before RPC, restores WebGL, Esc cancels capture and late preview");
  } finally {release?.();await page.close()}
}

async function navigationRing() {
  await reset();
  const { sketchId } = await rpc("BeginSketch","Front");
  for(const radius of [42,16]) await rpc("AddEntity",{kind:"circle",pts:[{x:0,y:0}],radius});
  await rpc("FinishSketch");
  return rpc("AddFeature",{kind:"extrude",sketchId,op:"boss",depth:40});
}

async function waitForFullDPI(page) {
  // Startup layout and panel resizing can temporarily use the adaptive buffer.
  await page.waitForFunction(()=>{
    const canvas=document.querySelector('#canvas[data-renderer="webgl2"]:not([data-motion-backend])');
    if (!canvas) return false;
    const rect=canvas.getBoundingClientRect();
    return Math.abs(canvas.width-2*rect.width)<2 && Math.abs(canvas.height-2*rect.height)<2;
  });
}

// Sampling is a context creation option. Applying the preference must
// leave the live document and WebGL context alone until the next startup.
async function samplingSettings(platform = "linux"){
  const doc=await navigationRing();
  const page=await open(platform,2);
  const canvas=page.locator("#canvas");
  const screenshot=process.env.OPEN_SOLID_SAMPLING_SCREENSHOT;
  const observe=async id=>{
    await waitForFullDPI(page);
    const r=await canvas.evaluate(c=>{
      const gl=c.getContext("webgl2"), rect=c.getBoundingClientRect();
      return {profile:c.dataset.webglProfile,samples:gl.getParameter(gl.SAMPLES),
        msaa:gl.getContextAttributes().antialias,w:c.width,h:c.height,cw:rect.width,ch:rect.height,
        glError:gl.getError()};
    });
    assert.equal(r.glError,0);
    assert.ok(Math.abs(r.w-2*r.cw)<2&&Math.abs(r.h-2*r.ch)<2,JSON.stringify(r));
    if(screenshot)await canvas.screenshot({path:screenshot+"-"+id+".png"});
    return r;
  };
  try{
    const fast=await observe("auto");
    assert.equal(fast.msaa,false);
    assert.equal(fast.profile,"single-sample");
    await openSettings(page,"性能");
    const choice=page.locator("#set-softwareSampling");
    assert.equal(await choice.inputValue(),"auto");
    await choice.selectOption("quality");
    await confirmSettings(page);
    assert.equal(await canvas.getAttribute("data-webgl-profile"),fast.profile);
    await page.reload();
    await ready(page);
    const full=await observe("quality");
    assert.equal(full.profile,"standard");
    // The host can deny multisampling, even when requested.
    if(full.msaa) assert.ok(full.samples>fast.samples);
    assert.deepEqual([full.w,full.h],[fast.w,fast.h]);
    await openSettings(page,"性能");
    assert.equal(await choice.inputValue(),"quality");
    await settingsButton(page,"重置本页").click();
    assert.equal(await choice.inputValue(),"auto");
    await confirmSettings(page);
    assert.equal((await state()).revision,doc.revision);
    console.log("PASS",platform,"high DPI sampling and settings",JSON.stringify({fast,full}));
  }finally{await page.close()}
}

async function linuxHover() {
  const doc=await navigationRing();
  const page=await open("linux",2);
  try {
    const canvas=page.locator("#canvas");
    await page.keyboard.press("Control+1");
    await page.waitForTimeout(500);
    const original=await canvas.screenshot();
    // Move across the front annulus and off the part once per animation
    // frame. Count full-scene clears, independently of machine speed.
    const results=await canvas.evaluate(async c=>{
      const gl=c.getContext("webgl2");
      const rect=c.getBoundingClientRect();
      const y=rect.y+rect.height*.52;
      const x=rect.x+rect.width/2+rect.height*.17;
      const away=rect.x+rect.width*.94;
      const next=()=>new Promise(requestAnimationFrame);
      const move=clientX=>c.dispatchEvent(new PointerEvent("pointermove",{
        isPrimary:true,pointerType:"mouse",pointerId:1,clientX,clientY:y,bubbles:true
      }));
      let clears=0;
      const clear=gl.clear;
      gl.clear=function(mask){if(mask&gl.COLOR_BUFFER_BIT) clears++;return clear.call(this,mask)};
      try {
        await next();
        clears=0;
        const start=performance.now();
        for(let i=0;i<12;i++){move(i%2?away:x);await next()}
        const elapsedMs=Math.round(performance.now()-start),during=clears;
        move(x);
        await next();
        await new Promise(r=>setTimeout(r,180));
        await next();
        return {elapsedMs,during,settled:clears-during,glError:gl.getError()};
      }finally{gl.clear=clear}
    });
    console.log("Linux hover",JSON.stringify(results));
    assert.equal(results.glError,0);
    assert.ok(results.settled>0,"no render on a stable hover");
    assert.ok(!original.equals(await canvas.screenshot()),"no face highlight on a stable hover");
    const rect=await canvas.boundingBox();
    await page.mouse.move(rect.x+rect.width*.94,rect.y+rect.height*.52);
    await page.waitForTimeout(240);
    assert.ok(original.equals(await canvas.screenshot()),"highlight survived moving off the part");
    assert.equal((await state()).revision,doc.revision);
    if(process.env.OPEN_SOLID_HOVER_REFERENCE!=="1")assert.ok(results.during<6,"excess redraws on transient hover");
  }finally{await page.close()}
}

// Compare an isolated keyboard step with repeated timeline input. A CPU
// surface must hold the latest pose until full-resolution WebGL is back.
async function linuxStudy() {
  await reset();
  const base=await rpc("NewDoc","driveTrain");
  const page=await open("linux",2);
  try{
    const button=name=>page.getByRole("button",{name,exact:true});
    await button("传动与运动").click();
    await button("运动研究").click();
    await page.locator("#ms-summary").filter({hasText:"61 帧"}).waitFor();
    await waitForFullDPI(page);
    const count=Math.min(16,Math.max(1,Number(process.env.OPEN_SOLID_STUDY_TRIALS)||2));
    const reference=process.env.OPEN_SOLID_STUDY_REFERENCE==="1";
    const sample=await page.locator("#canvas").evaluate(async(c,count)=>{
      const gl=c.getContext("webgl2"), slider=document.querySelector("#ms-frame");
      const next=()=>new Promise(requestAnimationFrame);
      const sleep=ms=>new Promise(r=>setTimeout(r,ms));
      const completed=async()=>{
        const start=performance.now(), sync=gl.fenceSync(gl.SYNC_GPU_COMMANDS_COMPLETE,0);
        if(!sync)throw Error("no study fence");
        gl.flush();
        try{
          while(true){
            const status=gl.clientWaitSync(sync,0,0);
            if(status===gl.ALREADY_SIGNALED||status===gl.CONDITION_SATISFIED)return;
            if(status===gl.WAIT_FAILED||performance.now()-start>20000)throw Error("study completion timeout");
            await sleep(1);
          }
        }finally{gl.deleteSync(sync)}
      };
      const scrub=index=>{
        slider.valueAsNumber=index;
        slider.dispatchEvent(new Event("input",{bubbles:true}));
      };
      await sleep(450);
      await next();await completed();
      const initial=[c.width,c.height], timings=[];
      for(let i=0;i<count;i++){
        await sleep(310);
        const start=performance.now();
        slider.dispatchEvent(new KeyboardEvent("keydown",{key:"ArrowRight",bubbles:true,cancelable:true}));
        if(slider.valueAsNumber!==i+1)throw Error("keyboard step");
        await next();
        const cpu=document.querySelector(".cpu-navigation:not([hidden])");
        if(cpu)cpu.getContext("2d").getImageData(0,0,1,1);
        else await completed();
        const feedback=performance.now()-start;
        while(c.dataset.motionBackend){
          if(performance.now()-start>20000)throw Error("timeline never settled");
          await next();
        }
        await completed();
        timings.push({backend:cpu?"canvas2d":"webgl2",feedbackMs:+feedback.toFixed(1),fullMs:+(performance.now()-start).toFixed(1)});
      }
      const start=performance.now();
      for(let i=1;i<=120;i++)scrub(i%61);
      scrub(30);
      slider.dispatchEvent(new Event("change",{bubbles:true}));
      const burstMs=performance.now()-start;
      await next();
      const a=document.querySelector(".cpu-navigation:not([hidden])");
      if(!a||slider.valueAsNumber!==30||document.querySelector("#ms-value").textContent!=="10 mm")throw Error("incorrect playhead after input burst");
      const atHalf=a.toDataURL();
      scrub(1);
      await next();
      const changed=atHalf!==a.toDataURL();
      return {initial,msaa:gl.getContextAttributes()?.antialias,timings,burstMs:+burstMs.toFixed(1),changed,glError:gl.getError()};
    },count);
    console.log("Linux timeline",JSON.stringify(sample));
    for(const m of sample.timings)assert.equal(m.backend,reference?"webgl2":"canvas2d");
    assert.ok(sample.changed,"stale preview after timeline scrub");
    assert.equal(sample.glError,0);
    await page.keyboard.press("Escape");
    await page.locator("#ms-frame").waitFor({state:"detached"});
    const canvas=page.locator('#canvas[data-renderer="webgl2"]:not([data-motion-backend])');
    await canvas.waitFor();
    assert.equal((await state()).revision,base.revision);
    assert.equal(await page.locator(".cpu-navigation:visible").count(),0);
    console.log("PASS Linux motion study step, burst, latest pose and escape");
  }finally{await page.close()}
}

async function softwareWheel(platform = "linux") {
  const doc=await navigationRing();
  const entry=platform==="win32"?"/canvas.html":"/";
  const page=await open(platform,2,entry+(process.env.OPEN_SOLID_WHEEL_NO_MSAA==="1"?"?graphics=software":""));
  if(platform==="win32") await page.setViewportSize({width:1200,height:760});
  const count=Math.min(16,Math.max(1,Number(process.env.OPEN_SOLID_WHEEL_TRIALS)||2));
  try {
    const canvas=page.locator("#canvas");
    await waitForFullDPI(page);
    const sample=await canvas.evaluate(async (c,count)=>{
      const gl=c.getContext("webgl2");
      const ext=gl.getExtension("WEBGL_debug_renderer_info");
      const driver=gl.getParameter(ext?.UNMASKED_RENDERER_WEBGL??gl.RENDERER);
      const next=()=>new Promise(requestAnimationFrame);
      const pause=ms=>new Promise(r=>setTimeout(r,ms));
      const completed=async()=>{
        const t=performance.now();
        const sync=gl.fenceSync(gl.SYNC_GPU_COMMANDS_COMPLETE,0);
        if(!sync)throw Error("no WebGL fence");
        gl.flush();
        try{
          for(;;){
            const status=gl.clientWaitSync(sync,0,0);
            if(status===gl.ALREADY_SIGNALED||status===gl.CONDITION_SATISFIED)return;
            if(status===gl.WAIT_FAILED||performance.now()-t>16000)throw Error("wheel WebGL completion timeout");
            await pause(1);
          }
        }finally{gl.deleteSync(sync)}
      };
      const initial=[c.width,c.height];
      const rect=c.getBoundingClientRect();
      const results=[];
      window.waitSceneDraw=completed;
      await next();await completed();
      for(let i=0;i<count;i++){
        await pause(350);
        const t=performance.now();
        c.dispatchEvent(new WheelEvent("wheel",{
          clientX:rect.x+rect.width/2,clientY:rect.y+rect.height/2,
          deltaY:i%2?-100:100,deltaMode:0,cancelable:true,bubbles:true
        }));
        await next();
        const cpu=document.querySelector(".cpu-navigation:not([hidden])");
        if(cpu)cpu.getContext("2d").getImageData(0,0,1,1);
        else await completed();
        const feedback=performance.now()-t;
        const backend=cpu?"canvas2d":"webgl2";
        while(c.dataset.motionBackend || c.width!==initial[0] || c.height!==initial[1]){
          if(performance.now()-t>16000)throw Error("wheel never restored WebGL");
          await next();
        }
        await completed();
        const total=performance.now()-t;
        results.push({backend,feedbackMs:Math.round(feedback*10)/10,fullMs:Math.round(total*10)/10});
      }
      return {driver,initial,msaa:gl.getContextAttributes()?.antialias,results,glError:gl.getError()};
    },count);
    console.log(platform,"isolated wheel",JSON.stringify(sample));
    assert.equal(sample.glError,0);
    if(process.env.OPEN_SOLID_WHEEL_NO_MSAA==="1")assert.equal(sample.msaa,false);
    assert.equal((await state()).revision,doc.revision);
    const expected=process.env.OPEN_SOLID_WHEEL_REFERENCE==="1"?"webgl2":"canvas2d";
    for(const entry of sample.results)assert.equal(entry.backend,expected,"unexpected first-notch renderer");
    assert.equal(await page.locator(".cpu-navigation:visible").count(),0);
    assert.deepEqual(await canvas.evaluate(c=>[c.width,c.height]),sample.initial);
    console.log("PASS",platform,"isolated wheel feedback and high-resolution recovery");
    // A stationary middle press draws the orbit pivot. Waiting for the first
    // pointermove to enter navigation would queue a full GL frame ahead of it.
    if (process.env.OPEN_SOLID_WHEEL_REFERENCE!=="1") {
      const box=await canvas.boundingBox();
      const x=box.x+box.width/2,y=box.y+box.height/2;
      const results=[];
      const trials=Math.min(12,Math.max(1,Number(process.env.OPEN_SOLID_PRESS_TRIALS)||1));
      for(let i=0;i<trials;i++){
        await page.mouse.move(x,y);
        await page.evaluate(async()=>{await new Promise(requestAnimationFrame);await window.waitSceneDraw()});
        await canvas.evaluate(c=>{
          c.addEventListener("pointerdown",()=>{
            const start=performance.now();
            window.pressDraw=new Promise((resolve,reject)=>requestAnimationFrame(async()=>{
              try{
                const cpu=document.querySelector(".cpu-navigation:not([hidden])");
                if(cpu)cpu.getContext("2d").getImageData(0,0,1,1);
                else await window.waitSceneDraw();
                resolve({backend:cpu?"canvas2d":"webgl2",feedbackMs:Math.round((performance.now()-start)*10)/10});
              }catch(e){reject(e)}
            }));
          },{once:true});
        });
        await page.mouse.down({button:"middle"});
        results.push(await page.evaluate(()=>window.pressDraw));
        await page.mouse.move(x+12,y+8);
        await page.mouse.up({button:"middle"});
        await waitForFullDPI(page);
        await page.evaluate(async()=>{await new Promise(requestAnimationFrame);await window.waitSceneDraw()});
      }
      console.log(platform,"middle press",JSON.stringify(results));
      const pressExpected=process.env.OPEN_SOLID_PRESS_REFERENCE==="1"?"webgl2":"canvas2d";
      for(const entry of results)assert.equal(entry.backend,pressExpected,"unexpected middle press renderer");
      assert.deepEqual(await canvas.evaluate(c=>[c.width,c.height]),sample.initial);
      assert.equal(await canvas.evaluate(c=>c.getContext("webgl2").getError()),0);
      assert.equal((await state()).revision,doc.revision);
    }
  }finally{await page.close()}
}

async function linuxContextRecovery() {
  await reset();
  const initial=await rpc("AddFeature",{kind:"sheet",sheet:{width:48,thickness:2,
    insideRadius:3,kFactor:.4,lengths:[86],angles:[]}});
  const page=await open("linux");
  try {
    await page.setViewportSize({width:960,height:720});
    const canvas=page.locator("#canvas");
    const lose=()=>canvas.evaluate(c=>{
      window.lose=c.getContext("webgl2").getExtension("WEBGL_lose_context");
      if(!window.lose) throw new Error("WEBGL_lose_context missing");
      window.lose.loseContext();
    });
    const cpu=page.locator(".cpu-navigation:not([hidden])");
    const recover=async()=>{
      await page.evaluate(()=>window.lose.restoreContext());
      await page.waitForSelector('#canvas[data-renderer="webgl2"]:not([data-motion-backend])');
      await cpu.waitFor({state:"hidden"});
      assert.equal(await page.locator(".viewport-failure:visible,.cpu-preview:visible").count(),0);
      assert.equal(await canvas.evaluate(c=>c.getContext("webgl2").isContextLost()),false);
    };
    await lose();
    await page.waitForSelector('#canvas[data-renderer="canvas2d"][data-motion-backend="canvas2d"]');
    await page.locator(".cpu-preview").filter({hasText:"等待图形设备恢复"}).waitFor();
    for(const command of ["vis:origin","view:top","view:fit"]) {
      await page.evaluate(c=>window.triggerAsync("command",c),command);
      if(command.startsWith("view:"))await page.waitForTimeout(500);
    }
    await cpu.waitFor();
    const bounds=await canvas.boundingBox();
    assert.deepEqual(await cpu.boundingBox(),bounds);
    const centre=await cpu.evaluate(c=>{
      const ctx=c.getContext("2d"),w=c.width,h=c.height;
      return [...ctx.getImageData(w/2,h/2,1,1).data,...ctx.getImageData(4,h/2,1,1).data];
    });
    assert.ok(centre.slice(0,3).some((v,i)=>Math.abs(v-centre[i+4])>10),"CPU fallback is blank");
    const x=bounds.x+bounds.width/2,y=bounds.y+bounds.height/2;
    await page.mouse.click(x,y);
    await page.locator(".context-toolbar").getByRole("button",{name:"正视于"}).waitFor();
    await page.mouse.move(x,y);
    await page.mouse.down({button:"middle"});
    await page.mouse.move(x+65,y+37,{steps:8});
    await page.mouse.up({button:"middle"});
    await page.waitForFunction(()=>JSON.parse(document.getElementById("canvas").dataset.navigation??"{}").backend==="canvas2d");
    await recover();
    assert.equal((await state()).revision,initial.revision);
    // Recovery must not accumulate hidden canvases or duplicate listeners.
    await lose();
    await cpu.waitFor();
    await recover();
    assert.equal(await page.locator(".cpu-navigation").count(),1);
    assert.equal((await state()).revision,initial.revision);
    console.log("PASS Linux live WebGL loss, CPU redraw, picking, orbit and repeated recovery");
  } finally {await page.close();}
  // A partial GL startup can already own the canvas, preventing a 2D context
  // there. Exercise the independent surface even without a live renderer.
  const occupied=await open("linux",1,"","occupied");
  try {
    const cpu=occupied.locator(".software-viewport .cpu-navigation:not([hidden])");
    await cpu.waitFor();
    await occupied.locator(".cpu-preview").filter({hasText:"WebGL 初始化失败"}).waitFor();
    assert.equal(await occupied.locator(".viewport-failure:visible").count(),0);
    assert.deepEqual(await cpu.boundingBox(),await occupied.locator("#canvas").boundingBox());
    assert.ok(await cpu.evaluate(c=>c.width>0 && c.height>0 && c.getContext("2d")!==null));
    assert.equal((await state()).revision,initial.revision);
    console.log("PASS Linux partial WebGL startup with the original canvas occupied");
  } finally {await occupied.close();}
}

async function windowsGraphicsStartup() {
  await reset();
  const linux = await open("linux", 1, "/canvas.html", "antialias");
  assert.equal(await linux.locator("#canvas").getAttribute("data-webgl-profile"), "compatibility");
  await linux.close();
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

async function languages() {
  await reset();
  const page = await open();
  const choose = async (code, confirm = true) => {
    await page.locator("#tb-settings").click();
    await page.locator("#set-language").selectOption(code);
    await page.locator("#settings-modal footer button").nth(confirm ? 3 : 2).click();
    await page.locator("#settings-modal").waitFor({state:"detached"});
  };
  await choose("ja", false);
  assert.equal(await page.locator("html").getAttribute("lang"), "zh-CN");
  for (const [code, heading, label, command, plane] of [
    ["en", "Settings", "Language", "Extruded Boss/Base", "Front Plane"],
    ["ja", "設定", "言語", "押し出しボス/ベース", "正面基準面"],
    ["zh-CN", "设置", "语言", "拉伸凸台/基体", "前视基准面"],
  ]) {
    await choose(code);
    assert.equal(await page.locator("html").getAttribute("lang"), code);
    assert.equal(await page.locator('#commands [data-command="feature:extrude"]').innerText(), command);
    assert.ok((await page.locator('[data-key="plane:Front"]').first().innerText()).includes(plane));
    await page.reload();
    await ready(page);
    assert.equal(await page.locator("html").getAttribute("lang"), code);
    for (const [width, height] of [[1020,640],[1920,1160]]) {
      await page.setViewportSize({width, height});
      await page.locator("#tb-settings").click();
      const dialog = page.getByRole("dialog", {name:heading, exact:true});
      assert.equal(await dialog.getByRole("combobox", {name:label,exact:true}).inputValue(), code);
      for (const button of await dialog.locator("nav button").all()) {
        await button.click();
        const overflow = await dialog.evaluate(root => [...root.querySelectorAll("button, section, nav, label, footer")]
          .filter(el => el.scrollWidth > el.clientWidth + 1 || (el.matches("button") && el.scrollHeight > el.clientHeight + 1))
          .map(el => el.innerText.slice(0,40)));
        assert.deepEqual(overflow, [], code + " " + width + " " + overflow);
      }
      await page.keyboard.press("Escape");
      await dialog.waitFor({state:"detached"});
      for (const tab of await page.locator("#tabs .tab").evaluateAll(tabs => tabs.map(el => el.dataset.tab))) {
        await page.locator(`#tabs [data-tab="${tab}"]`).click();
        const clipped = await page.locator("#commands").evaluate(root => [...root.querySelectorAll("button, .cmd-group-label")]
          .filter(el => el.scrollWidth > el.clientWidth + 1 || el.getBoundingClientRect().bottom > root.getBoundingClientRect().bottom + 1)
          .map(el => el.innerText));
        assert.deepEqual(clipped, [], code + " " + tab + " " + clipped);
      }
      await page.locator('#tabs [data-tab="features"]').click();
    }
    await page.locator("#cmd-search").fill(command);
    assert.ok((await page.locator("#cmd-search-results").innerText()).includes(command));
    await page.keyboard.press("Escape");
  }
  await page.close();
  const native = await open("linux", 1, "/canvas.html", "all");
  for (const [code, title, plane] of [["ja","外観","上面基準面"], ["en","Appearance","Top Plane"], ["zh-CN","外观","上视基准面"]]) {
    await native.evaluate(language => window.trigger("workspace:input",
      JSON.stringify({kind:"settings", id:"", value:{language}})), code);
    await native.waitForFunction(([title, plane]) => window.nativeSettings?.[0].title === title &&
      window.nativeState?.tree?.some(node => node.id === "Top" && node.label === plane), [title, plane]);
  }
  await native.close();
  console.log("PASS language selection, persistence, search, layout and native settings sync");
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
  assert.equal(await page.locator("#settings-modal nav button").count(),10);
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
  const orientation = page.locator("#view-orientation-panel");
  assert.equal(await orientation.getByRole("button", { name: "左视", exact: true }).getAttribute("title"), "左视 (Ctrl+3 / Ctrl+4)");
  assert.equal(await orientation.getByRole("button", { name: "右视", exact: true }).getAttribute("title"), "右视");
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

async function solidWorksExport() {
  const page = await open("darwin");
  const plate = await rpc("OpenPath", "testdata/r2/countersunk-plate.osd");
  await page.reload();
  await ready(page);
  async function exportPlate(format, status) {
    const pending = page.waitForResponse("**/rpc/Solid.ExportFileInFrame");
    await page.evaluate(id => window.trigger("command", id), "export:"+format);
    const output = await (await pending).json();
    assert.ok(output.result?.endsWith(format === "iges" ? "export.iges" : "export.step"), JSON.stringify(output));
    const current = await state();
    assert.equal(current.revision, plate.revision);
    assert.ok(current.message.includes(status),current.message);
  }
  await exportPlate("step-exact", "已跳过回读校验");
  const option = page.getByLabel("默认保存为 SOLIDWORKS 文件（实验性）", {exact:true});
  const verify = page.getByLabel("导出精确 STEP 或 IGES 后回读校验（较慢）", {exact:true});
  await openSettings(page, "保存");
  assert.equal(await option.isChecked(), false);
  assert.equal(await verify.isChecked(), false);
  await verify.check();
  await option.check();
  const change = page.waitForResponse("**/rpc/Solid.SetDefaultSolidWorks");
  const verification = page.waitForResponse("**/rpc/Solid.SetVerifyExactExport");
  await confirmSettings(page);
  assert.deepEqual((await change).request().postDataJSON(),[true]);
  assert.deepEqual((await verification).request().postDataJSON(),[true]);
  await page.reload();
  await ready(page);
  await openSettings(page, "保存");
  assert.ok(await option.isChecked());
  assert.ok(await verify.isChecked());
  await settingsButton(page,"取消").click();
  await exportPlate("iges", "已导出并回读");
  console.log("PASS default quick STEP and persisted IGES readback");
  for (const [file, ext] of [["r2/countersunk-plate.osd","sldprt"], ["r5/flanged-slide.osa","sldasm"], ["r6/inspection-plate.osdrw","slddrw"]]) {
    const source = await rpc("OpenPath", "testdata/"+file);
    const visible = () => ext === "slddrw" ? page.waitForSelector('html[data-boot=ready] #drawing-stage svg .drw-sheet-bg') : ready(page);
    await page.reload();
    await visible();
    const method = ext === "slddrw" ? "ExportDrawingFile" : "ExportFileInFrame";
    const reply = name => page.waitForResponse("**/rpc/Solid."+name, {timeout:60000}).then(r=>r.json());
    const exported = reply(method);
    await page.evaluate(()=>window.trigger("command", "export:solidworks"));
    const output = await exported;
    assert.ok(output.result?.endsWith("export."+ext), JSON.stringify(output));
    assert.equal((await state()).revision,source.revision);
    const saved = reply("SaveAs");
    await page.evaluate(()=>window.trigger("command", "saveAs"));
    const pair = await saved;
    assert.ok(pair.result?.endsWith("save."+ext), JSON.stringify(pair));
    assert.equal((await state()).path, pair.result+file.slice(file.lastIndexOf(".")));
    const loaded = await rpc("OpenPath", output.result);
    assert.equal(loaded.docType,source.docType);
    assert.ok(loaded.dirty);
    await page.reload();
    await visible();
    if (ext === "slddrw") {
      const image = "#drawing-stage svg .drw-sheet-bg image";
      const lines = "#drawing-stage svg .drw-cached-vectors line";
      await page.waitForSelector(image);
      assert.equal(loaded.drawing.background.vectorScope, "linework");
      await page.evaluate(()=>window.trigger("command", "drw:sheetProps"));
      await page.locator("#sf-background").selectOption("vector");
      await page.locator("#sf-apply").click();
      await page.waitForSelector(lines, {state:"attached"});
      assert.equal(await page.locator(image).count(), 0);
      assert.ok(await page.locator(".drw-cached-vectors text").count() > 5);
      await page.evaluate(()=>window.trigger("command", "undo"));
      await page.waitForSelector(image);
      assert.equal(await page.locator(lines).count(), 0);
    }
    console.log("PASS export and reopen", ext);
  }
  if (process.env.OPEN_SOLID_SW_ITEM_DRAWING) {
    const source = await rpc("OpenPath", process.env.OPEN_SOLID_SW_ITEM_DRAWING);
    assert.equal(source.drawing.background.mode, "preview");
    assert.ok(source.drawing.staticItemNames.length > 0);
    await page.reload();
    await page.waitForSelector("html[data-boot=ready] #drawing-stage svg .drw-sheet-bg image");
    await page.evaluate(() => window.trigger("command", "drw:sheetProps"));
    const list = page.locator(".property details").filter({hasText:"原图明细（只读）"});
    await list.locator("summary").click();
    assert.deepEqual(await list.locator("li").allTextContents(), source.drawing.staticItemNames);
    await page.locator("#sf-background").selectOption("vector");
    await page.locator("#sf-apply").click();
    await page.waitForSelector(".drw-cached-vectors text");
    const labels = await page.locator(".drw-cached-vectors text").allTextContents();
    for (const name of source.drawing.staticItemNames) assert.ok(labels.includes(name));
    await page.evaluate(() => window.trigger("command", "undo"));
    await page.waitForSelector("#drawing-stage svg .drw-sheet-bg image");
    assert.deepEqual((await state()).drawing.staticItemNames, source.drawing.staticItemNames);
    console.log("PASS static item list, vector labels, preview undo", source.drawing.staticItemNames.length);
  }
  await openSettings(page,"保存");
  await settingsButton(page,"重置本页").click();
  assert.equal(await option.isChecked(),false);
  const reset = page.waitForResponse("**/rpc/Solid.SetDefaultSolidWorks");
  await confirmSettings(page);
  assert.deepEqual((await reset).request().postDataJSON(),[false]);
  // Exercise the separate native property panel bridge on the same sheet.
  // Without the optional parts list fixture this is the linework sample.
  const before = await state();
  await page.goto(url + "/canvas.html");
  await page.waitForSelector("html[data-boot=ready] #drawing-stage svg .drw-sheet-bg image");
  const input = (kind, id, value) => page.evaluate(action => window.trigger("workspace:input", JSON.stringify(action)), {kind, id, value});
  await input("command", "drw:sheetProps");
  await page.waitForFunction(() => window.nativeState?.fields?.backgroundMode === "preview");
  const panel = await page.evaluate(() => window.nativeState);
  assert.deepEqual(panel.choices.backgroundMode.map(c => c.id), ["preview", "vector"]);
  for (const [i, name] of (before.drawing.staticItemNames ?? []).slice(0,12).entries()) {
    assert.ok(panel.preview.split("\n").includes(`${i + 1}  ${name}`));
  }
  await input("field", "backgroundMode", "vector");
  await page.waitForFunction(() => window.nativeState?.fields?.backgroundMode === "vector");
  assert.equal((await state()).revision, before.revision);
  await input("action", "apply");
  await page.waitForSelector(".drw-cached-vectors text");
  assert.equal((await state()).drawing.background.mode, "vector");
  await input("command", "undo");
  await page.waitForSelector("#drawing-stage svg .drw-sheet-bg image");
  assert.deepEqual((await state()).drawing.staticItemNames, before.drawing.staticItemNames);
  console.log("PASS native drawing properties, staged layer change and undo", before.drawing.background.vectorScope);
  await page.close();
  console.log("PASS SOLIDWORKS export, reopen, paired save and default preference");
}

async function sketchMirror(native) {
  await reset();
  await rpc("BeginSketch", "Front");
  const page = await open(native ? "darwin" : "linux", 1, native ? "/canvas.html" : "");
  const send = (kind,id) => page.evaluate(action => window.triggerAsync("workspace:input",JSON.stringify(action)), {kind,id});
  const command = id => native ? send("command",id) : page.evaluate(id => window.triggerAsync("command",id),id);
  const box = await page.locator("#canvas").boundingBox();
  const click = (dx,dy) => page.mouse.click(box.x+box.width/2+dx,box.y+box.height/2+dy);
  const count = n => waitForDocument(page,d => d.sketch?.entities.length === n);
  const enter = () => native ? command("sketch:mirror") : page.locator('[data-command="sketch:mirror"]').click();
  const panel = (sources,axis) => native
    ? page.waitForFunction(({sources,axis}) => window.nativeState?.panel === "镜像实体" &&
      window.nativeState.actions.some(a => a.id === "mirrorSources" && a.label.includes(`(${sources})`)) &&
      window.nativeState.actions.some(a => a.id === "mirrorAxis" && a.label.includes("已选") === axis), {sources,axis})
    : page.waitForFunction(({sources,axis}) => document.querySelector('[data-mirror="sources"]')?.textContent.includes(`(${sources})`) &&
      document.querySelector('[data-mirror="axis"]')?.textContent.includes("已选") === axis, {sources,axis});
  const action = (id,nativeID) => native ? send("action",nativeID) : page.locator(`[data-mirror="${id}"]`).click();

  await command("sketch:centerline");
  await click(0,-130); await click(0,130);
  await count(1);
  await command("sketch:circle");
  await click(95,-45); await click(122,-45);
  await count(2);
  await command("sketch:line");
  await click(70,75); await click(150,75);
  const before = await count(3);
  await page.keyboard.press("Escape");

  await enter();
  await panel(0,false);
  await click(122,-45);
  await panel(1,false);
  await action("cancel","mirrorCancel");
  assert.equal((await state()).revision,before.revision);

  await enter();
  await panel(1,false);
  await action("sources","mirrorSources");
  await click(108,75);
  await panel(2,false);
  await action("axis","mirrorAxis");
  await click(122,-45);
  await panel(2,false);
  await click(0,95);
  await panel(2,true);
  assert.equal((await state()).revision,before.revision);
  await action("confirm","mirrorConfirm");
  const after = await count(5);
  assert.equal(after.revision,before.revision+1);
  assert.deepEqual(after.sketch.entities.slice(3).map(e=>e.kind),["circle","line"]);
  for (const [i, e] of after.sketch.entities.slice(3).entries()) {
    const source = before.sketch.entities[i+1];
    for (const [j, p] of e.pts.entries()) {
      assert.ok(Math.abs(source.pts[j].x+p.x)<1e-6 && Math.abs(source.pts[j].y-p.y)<1e-6);
    }
  }
  assert.equal(after.sketch.constraints.filter(c=>c.kind==="symmetric").length,2);
  await page.keyboard.press("Control+z");
  await count(3);
  console.log(`PASS ${native ? "native panel bridge" : "web PropertyManager"} sketch mirror selection, cancel, confirmation and undo`);
  await page.close();
}

async function nativeSketchControls() {
  await reset();
  await rpc("BeginSketch", "Front");
  const page = await open("darwin", 1, "/canvas.html");
  const send = (kind,id) => page.evaluate(action => window.trigger("workspace:input",JSON.stringify(action)), {kind,id});
  const click = (x,y) => page.mouse.click(760+x,494-y);
  try {
    await send("command","sketch:line");
    await click(0,0);
    await click(150,0);
    await click(180,100);
    await waitForDocument(page,d=>d.sketch.entities.length===2);
    await send("command","sketch:select");
    await send("manager","tree");
    await click(70,0);
    await page.keyboard.down("Shift");
    await click(165,50);
    await page.keyboard.up("Shift");
    await page.waitForFunction(()=>window.nativeState?.manager==="props" && window.nativeState.actions.some(a=>a.id==="relation:perpendicular"));
    assert.ok(await page.evaluate(() => {
      const action = window.nativeState.actions.find(a => a.id === "relation:perpendicular");
      return window.nativeCatalog.icons[action.icon]?.includes("<path");
    }));
    await send("action","relation:perpendicular");
    await waitForDocument(page,d=>d.sketch.constraints.some(c=>c.kind==="perpendicular"));
    await page.locator('#viewport [data-relation-kind="perpendicular"] svg').waitFor();
    await send("command","sketch:dimension");
    const input = page.locator("#dp-val");
    for (const action of ["Escape", "#dp-cancel", "#dp-ok"]) {
      await click(70,0);
      await click(70,-80);
      await input.waitFor();
      const rect = await input.boundingBox();
      assert.ok(Math.abs(rect.x-830)<32 && Math.abs(rect.y-574)<32);
      assert.ok(await input.evaluate(el=>document.activeElement===el && !window.nativeDialog));
      await input.fill("42");
      if (action === "Escape") await input.press(action);
      else await page.locator(action).click();
      await input.waitFor({state:"detached"});
      if (action !== "#dp-ok") assert.ok(!(await state()).sketch.constraints.some(c=>c.value===42));
    }
    await waitForDocument(page,d=>d.sketch.constraints.some(c=>c.value===42));
    console.log("PASS native sketch relation actions and pointer-local dimension cancel/confirm");
    await send("command","sketch:line");
    await click(-430,200);
    await click(-130,200);
    await waitForDocument(page,d=>d.sketch.entities.length===3);
    await send("command","sketch:arc3pt");
    await click(-430,200);
    await click(-130,200);
    await click(-280,10);
    const before = await waitForDocument(page,d=>d.sketch.entities.length===4);
    const [line,arc] = before.sketch.entities.slice(2);
    assert.equal(before.sketch.constraints.filter(c=>c.kind==="coincident" && [c.a.entity,c.b.entity].includes(arc.id)).length,2);
    await send("command","sketch:select");
    await page.mouse.move(480,484);
    await page.mouse.move(480,330,{steps:8});
    await page.mouse.down();
    await page.mouse.move(480,294,{steps:8});
    await page.mouse.up();
    const after = await waitForDocument(page,d=>d.sketch.constraints.some(c=>c.kind==="midpoint" && c.a.entity===arc.id));
    const center = after.sketch.entities[3].pts[0];
    for (const k of ["x","y"]) assert.ok(Math.abs(center[k]-(line.pts[0][k]+line.pts[1][k])/2)<1e-6);
    console.log("PASS drag three-point arc center onto chord midpoint");
  } finally { await page.close(); }
}

async function faceSketchVisibility() {
  await reset();
  const {sketchId} = await rpc("BeginSketch", "Front");
  await rpc("AddRectangle", {x:-45,y:-34}, {x:45,y:34});
  await rpc("FinishSketch");
  const block = await rpc("AddFeature", {kind:"extrude",sketchId,op:"boss",depth:25});
  const face = block.bodies[0].faceGroups.find(f=>f.planar && f.normal.z>.999);
  const editing = await rpc("BeginSketchOnPlane", {kind:"face",topoId:face.topoId});
  await rpc("AddEntity", {kind:"circle",pts:[{x:0,y:0}],radius:15});

  const page = await open();
  const command = id => page.evaluate(c=>window.triggerAsync("command",c),id);
  const ink = async () => page.evaluate(async png=>{
    const bytes = Uint8Array.from(atob(png), c=>c.charCodeAt(0));
    const image = await createImageBitmap(new Blob([bytes], {type:"image/png"}));
    const ctx = new OffscreenCanvas(image.width, image.height).getContext("2d");
    ctx.drawImage(image,0,0);
    const rgba = ctx.getImageData(0,0,image.width,image.height).data;
    let count = 0;
    for (let i=0;i<rgba.length;i+=4) {
      if (Math.abs(rgba[i]-20)<4 && Math.abs(rgba[i+1]-85)<4 && Math.abs(rgba[i+2]-121)<4) count++;
    }
    return count;
  }, (await page.locator("#canvas").screenshot()).toString("base64"));
  try {
    await command("sketch:finish");
    const finished = await waitForDocument(page,d=>!d.sketch);
    assert.equal(finished.sketches.find(s=>s.id===editing.sketchId).visible,true);
    for (const view of ["front", "iso", "back"]) {
      await command(`view:${view}`);
      await ready(page);
      const pixels = await ink();
      if (view === "back") assert.equal(pixels,0,"the solid should hide the far-side sketch");
      else assert.ok(pixels>100,`the completed face sketch should be legible in ${view} view (${pixels} pixels)`);
    }
    await command("view:front");
    await ready(page);
    await command(`vis:toggle:sketch:${editing.sketchId}`);
    await waitForDocument(page,d=>d.sketches.find(s=>s.id===editing.sketchId).visible===false);
    assert.equal(await ink(),0,"a hidden sketch should leave no strokes");
    console.log("PASS finished face sketch in front and isometric views, solid occlusion and sketch visibility");
  } finally { await page.close(); }
}

async function overlappingFaceSketchLines() {
  await reset();
  const {sketchId} = await rpc("BeginSketch", "Front");
  await rpc("AddRectangle", {x:-40,y:-30}, {x:40,y:30});
  await rpc("FinishSketch");
  const block = await rpc("AddFeature", {kind:"extrude",sketchId,op:"boss",depth:24});
  const face = block.bodies[0].faceGroups.find(f=>f.planar && f.normal.z>.999);
  const {sketch: {plane}} = await rpc("BeginSketchOnPlane", {kind:"face",topoId:face.topoId});
  const onSketch = (x,y) => {
    const dx = x-plane.origin.x, dy = y-plane.origin.y;
    return {x:dx*plane.xdir.x+dy*plane.xdir.y,y:dx*plane.ydir.x+dy*plane.ydir.y};
  };
  await rpc("AddEntity", {kind:"line",pts:[onSketch(-33,30),onSketch(27,30)]});
  const {sketch: {entities: [outer, inner]}} = await rpc("AddEntity", {
    kind:"line",pts:[onSketch(-21,30),onSketch(-5,30)],
  });

  const page = await open();
  try {
    await page.keyboard.press("Control+1");
    await page.keyboard.press("f");
    await ready(page);
    const canvas = page.locator("#canvas");
    const bb = await canvas.boundingBox();
    const scale = Math.min(bb.width/80,bb.height/60)/1.28;
    const x = bb.width/2 - 13*scale, y = bb.height/2 - 30*scale;
    const png = await canvas.screenshot();
    const hasSketchInk = await page.evaluate(async ({png,x,y}) => {
      const bitmap = await createImageBitmap(new Blob([Uint8Array.from(atob(png),c=>c.charCodeAt(0))], {type:"image/png"}));
      const ctx = new OffscreenCanvas(bitmap.width,bitmap.height).getContext("2d");
      ctx.drawImage(bitmap,0,0);
      const pixels = ctx.getImageData(Math.round(x)-4,Math.round(y)-2,9,5).data;
      for (let i=0;i<pixels.length;i+=4) {
        if ([13,106,194].every((channel,j)=>Math.abs(channel-pixels[i+j])<10)) return true;
      }
      return false;
    }, {png:png.toString("base64"),x,y});
    assert.ok(hasSketchInk,"the unselected sketch stroke should be visible on the solid edge");

    await page.mouse.click(bb.x+x,bb.y+y);
    await page.keyboard.press("Delete");
    const deleted = await waitForDocument(page,d=>d.sketch.entities.length===1);
    assert.equal(deleted.sketch.entities[0].id,outer.id,"click should select the contained sketch line");
    await page.keyboard.press("Control+z");
    await waitForDocument(page,d=>d.sketch.entities.some(e=>e.id===inner.id));

    await page.mouse.click(bb.x+bb.width/2+34*scale,bb.y+y);
    await page.locator(".ct-btn", {hasText:"转换实体引用 (1)"}).waitFor();
    console.log("PASS coincident solid edge shows sketch ink, the contained line wins, and the exposed solid edge stays selectable");
  } finally { await page.close(); }
}

async function sketchOnOffsetFace() {
  await reset();
  const extrude = async (a,b,op) => {
    const {sketchId} = await rpc("BeginSketch", "Front");
    await rpc("AddRectangle", a, b);
    await rpc("FinishSketch");
    return rpc("AddFeature", {kind:"extrude",sketchId,op,depth:10,through:op==="cut"});
  };
  await extrude({x:100,y:110},{x:140,y:140},"boss");
  const cut = await extrude({x:98,y:122},{x:108,y:128},"cut");
  const corner = cut.bodies[0].edgeGroups.find(e=>e.curveKind==="line" &&
    [e.a,e.b].every(p=>Math.abs(p.x-100)<1e-6 && Math.abs(p.y-140)<1e-6));
  assert.ok(corner,"expected a surviving corner next to the cut");

  const page = await open();
  try {
    await page.keyboard.press("Control+5");
    await page.keyboard.press("f");
    await ready(page);
    const bb = await page.locator("#canvas").boundingBox();
    const x = bb.x+bb.width/2, y = bb.y+bb.height/2;
    const scale = Math.min(bb.width/40,bb.height/10)/1.28;
    const command = id => page.evaluate(c=>window.triggerAsync("command",c),id);
    await page.mouse.click(x,y);
    await command("sketch:new");
    const edit = await waitForDocument(page,d=>!!d.sketch);
    assert.ok(Math.abs(edit.sketch.plane.origin.y-140)<1e-6);
    assert.equal(edit.sketch.plane.origin.x,0);
    await ready(page);

    // The model sits far from the origin. Its edge should still be under the same pixel.
    await command("sketch:convert");
    await page.mouse.click(x-20*scale,y);
    const converted = await waitForDocument(page,d=>d.sketch?.entities.length===1);
    assert.equal(converted.sketch.entities[0].projection.edgeTopoId,corner.topoId);
    console.log("PASS creating a sketch preserves the offset view and converts the corner beside a split face");
  } finally { await page.close(); }
}

async function sketchFeedback() {
  await reset();
  await rpc("BeginSketch", "Front");
  const page = await open();
  try {
    const box = await page.locator("#canvas").boundingBox();
    const x = box.x + box.width/2, y = box.y + box.height/2;
    const click = (a,b) => page.mouse.click(x+a,y-b);
    const move = (a,b) => page.mouse.move(x+a,y-b);
    const badge = page.locator(".vp-cursor-badge");
    await page.keyboard.press("l");
    await click(0,0);
    await click(150,0);
    const line = await waitForDocument(page,d => d.sketch.entities.length === 1);
    await page.keyboard.press("Escape");
    await page.locator('[data-command="sketch:dimension"]').first().click();
    await click(75,0);
    await move(215,80);
    await badge.filter({hasText:"水平"}).waitFor();
    await click(215,80);
    const field = page.locator("#dp-val");
    await field.fill("42");
    await field.press("Enter");
    const sized = await waitForDocument(page,d => d.sketch.constraints.some(c=>c.kind==="distance"));
    assert.equal(sized.sketch.constraints.find(c=>c.kind==="distance").dir,"horizontal");
    assert.ok(Math.abs(sized.sketch.entities[0].pts[1].x-42)<1e-6);
    await page.keyboard.press("Escape");
    await page.keyboard.press("Control+z");
    await waitForDocument(page,d => d.revision !== sized.revision && d.sketch.constraints.length === line.sketch.constraints.length);

    // Keep the pointer still while the modifier changes. A preview cannot
    // change the document or consume an undo step.
    await page.keyboard.press("l");
    await click(-250,-105);
    await click(-112,-205);
    const free = await waitForDocument(page,d=>d.sketch.entities.length===2);
    await page.keyboard.press("Escape");
    await move(-112,-205);
    await page.mouse.down();
    const preview = async action => {
      const response = page.waitForResponse(r => r.url().endsWith("/Solid.PreviewSketchMove"));
      await action();
      const res = await response;
      assert.ok(res.ok());
      return (await res.json()).result.entities[1].pts;
    };
    const snapped = await preview(() => move(-90,-108));
    assert.ok(Math.abs(snapped[0].y-snapped[1].y)<1e-6);
    await badge.filter({hasText:"水平"}).waitFor();
    const raw = await preview(() => page.keyboard.down("Control"));
    assert.ok(Math.abs(raw[0].y-raw[1].y)>1e-3);
    await badge.waitFor({state:"hidden"});
    assert.deepEqual(await preview(() => page.keyboard.up("Control")),snapped);
    assert.equal((await state()).revision,free.revision);
    await page.mouse.up();
    const drop = await waitForDocument(page,d=>d.revision!==free.revision);
    assert.deepEqual(drop.sketch.entities[1].pts,snapped);
    await page.keyboard.press("Control+z");
    const undo = await waitForDocument(page,d=>d.revision!==drop.revision);
    assert.deepEqual(undo.sketch.entities,free.sketch.entities);
    console.log("PASS outlying Smart Dimension, Ctrl snap preview, drop and undo");

    // A fixed length and automatic axis snap were individually feasible,
    // but dropping inside the radius used to roll the whole gesture back.
    await reset();
    await rpc("BeginSketch","Front");
    const pts = line.sketch.entities[0].pts;
    const pivot = await rpc("AddEntityEx",{
      kind:"line",pts,dimensions:["length"],anchors:[{kind:"coincident",point:0}],
    },[]);
    assert.equal(pivot.sketch.dof,1);
    await page.reload();
    await ready(page);
    await move(150,0);
    await page.mouse.down();
    const projected = page.waitForResponse(r => r.url().endsWith("/Solid.PreviewSketchMove"));
    await move(-100,1);
    const result = (await (await projected).json()).result;
    assert.ok(Math.abs(result.entities[0].pts[1].x + pts[1].x)<1e-6);
    await page.mouse.up();
    const rotated = await waitForDocument(page,d=>d.revision!==pivot.revision);
    assert.equal(rotated.sketch.dof,0);
    assert.deepEqual(rotated.sketch.entities[0].pts,result.entities[0].pts);
    await page.keyboard.press("Control+z");
    const original = await waitForDocument(page,d=>d.revision!==rotated.revision);
    assert.equal(original.sketch.dof,1);
    assert.deepEqual(original.sketch.entities[0].pts,pts);
    console.log("PASS constrained endpoint across pivot with automatic horizontal relation");
  } finally { await page.close(); }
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
  assert.deepEqual(corner.sketch.constraints.map(c => c.kind).sort(), ["coincident", "coincident", "horizontal", "vertical"]);
  await page.locator('#viewport [data-relation-kind="coincident"][title="重合"] svg').waitFor();
  assert.equal(await page.locator('#pm-rel-list .rel-glyph svg').count(), corner.sketch.constraints.length);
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
  assert.equal(normal.sketch.constraints.filter(c => c.kind === "coincident" && c.a.entity && c.b.entity).length, 2);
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

async function sketch3DRelationIcons() {
  await reset();
  await rpc("BeginSketch3D");
  await rpc("AddEntity3D", {kind:"3d_line",pts:[{x:0,y:0,z:0},{x:30,y:0,z:0}]}, [
    {kind:"along_x",refs:["__new__"]},
    {kind:"coincident_3d",a:{entity:"__new__",point:0},b:{entity:"__origin__",point:0}},
  ]);
  const page = await open();
  try {
    const axis = page.locator('#viewport [data-relation-kind="along_x"]');
    await axis.locator("svg").waitFor();
    await page.locator('#viewport [data-relation-kind="coincident_3d"] svg').waitFor();
    assert.equal(await page.locator('#pm3-clist .rel-glyph svg').count(), 2);
    const toggle = () => page.evaluate(() => window.triggerAsync("command", "vis:relations"));
    await toggle();
    await axis.waitFor({state:"hidden"});
    await toggle();
    await axis.click();
    await page.getByRole("button", {name:"删除几何关系"}).click();
    await waitForDocument(page,d => d.sketch3d.constraints.length === 1);
    console.log("PASS 3D relation icons, visibility and deletion");
  } finally { await page.close(); }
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

async function resizeViewport() {
  await reset();
  const { sketchId } = await rpc("BeginSketch", "Front");
  await rpc("AddEntity", { kind:"circle", pts:[{x:0,y:0}], radius:25 });
  await rpc("FinishSketch");
  const part = await rpc("AddFeature", { kind:"extrude", sketchId, op:"boss", depth:24 });
  const page = await open("darwin", 2, "/canvas.html");
  await page.setViewportSize({width:1040,height:720});
  await page.evaluate(() => window.trigger("command", "view:perspective"));
  await page.locator('#canvas[data-projection="perspective"]').waitFor();
  const canvas = page.locator("#canvas");
  const sizes = await canvas.evaluate(async c => {
    const parent = c.parentElement;
    const frame = () => new Promise(requestAnimationFrame);
    const sizes = [];
    const observer = new MutationObserver(() => sizes.push({ width: c.width, cssWidth: c.clientWidth }));
    observer.observe(c, { attributes: true, attributeFilter: ["width"] });
    try {
      for (const width of [1000, 960, 920, 880, 840, 800]) {
        parent.style.width = width + "px";
        await frame();
        await frame();
      }
      await frame();
    } finally {
      observer.disconnect();
    }
    return sizes;
  });
  assert.ok(sizes.some(s => s.width === s.cssWidth), `continuous resize should submit a lower-resolution frame: ${JSON.stringify(sizes)}`);
  await page.waitForFunction(() => {
    const c = document.getElementById("canvas");
    return c.width === c.clientWidth * 2 && c.height === c.clientHeight * 2;
  });
  assert.equal(await canvas.getAttribute("data-revision"), String(part.revision));
  assert.equal((await state()).revision, part.revision);
  await page.close();
  console.log("PASS perspective live resize, reduced and restored backing resolution, stable document revision");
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
  const openAt = async (x,y,expected = 2) => {
    await page.mouse.click(x,y,{button:"right"});
    await page.locator(".ctx-item", {hasText:"选择其他"}).click();
    await rows.first().waitFor();
    assert.equal(await rows.count(), expected);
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
  await openAt(x,y,3);
  await rows.filter({hasText:"草图原点"}).click();
  await page.locator("#sk-sel-chips .pm-chip",{hasText:"草图原点"}).waitFor();
  await openAt(x,y,3);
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
  await rpc("AddEntity", {kind:"circle",pts:[{x:-12,y:5}],radius:10});
  await rpc("FinishSketch");
  const block = await rpc("AddFeature", {kind:"extrude",sketchId,op:"boss",depth:18});
  const face = block.bodies[0].faceGroups.find(f=>f.planar && f.normal.z>.999);
  const source = await rpc("BeginSketchOnPlane",{kind:"face",topoId:face.topoId});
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
  const command = id => page.evaluate(c=>window.triggerAsync("command",c),id);
  const switchFace = page.locator(".ct-btn", {hasText:"切换相邻面"});
  const context = label => page.locator(".ctx-item",{hasText:label}).first();
  await page.mouse.click(x+40*s,y+8*s,{button:"right"});
  await context("选择环").click();
  await convert(4).waitFor();
  await switchFace.click();
  await convert(1).waitFor(); // the adjacent wall contributes only its on-plane edge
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
  await page.mouse.click(x-2*s,y-5*s);
  await page.keyboard.up("Control");
  await switchFace.waitFor();
  await convert(1).click();
  const inner = await waitForDocument(page,d=>d.sketch.entities.length===1);
  assert.equal(inner.sketch.entities[0].kind,"circle");
  assert.ok(Math.abs(inner.sketch.entities[0].radius-10)<1e-6);
  await page.keyboard.press("Control+z");
  await waitForDocument(page,d=>d.sketch.entities.length===0);
  await page.mouse.click(x-22*s,y-5*s,{button:"right"});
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
  await page.keyboard.press("Control+z");
  await waitForDocument(page,d=>d.sketch.entities.length===0);
  await page.mouse.click(x+40*s,y-30*s);
  await convert(1).click();
  const vertex = await waitForDocument(page,d=>d.sketch.entities.length===1);
  assert.equal(vertex.sketch.entities[0].kind,"point");
  assert.match(vertex.sketch.entities[0].projection.endpoint,/^(start|end)$/);
  await page.keyboard.press("Control+z");
  await waitForDocument(page,d=>d.sketch.entities.length===0);

  const centerX = x-12*s, centerY = y-5*s;
  const centerColor = async color => {
    const clip = {x:Math.floor(centerX)-5,y:Math.floor(centerY)-5,width:10,height:10};
    const png = await page.screenshot({clip});
    return page.evaluate(async ({png,color})=>{
      const bitmap = await createImageBitmap(new Blob([Uint8Array.from(atob(png),c=>c.charCodeAt(0))]));
      const ctx = new OffscreenCanvas(bitmap.width,bitmap.height).getContext("2d");
      ctx.drawImage(bitmap,0,0);
      const pixels = ctx.getImageData(0,0,bitmap.width,bitmap.height).data;
      for (let i=0;i<pixels.length;i+=4) {
        if (color.every((channel,j)=>Math.abs(channel-pixels[i+j])<8)) return true;
      }
      return false;
    },{png:png.toString("base64"),color});
  };
  const orange = [255,139,26], blue = [43,124,255];
  assert.equal(await centerColor(orange),false);
  await page.mouse.move(x-22*s,centerY);
  await page.waitForTimeout(100);
  assert.equal(await centerColor(orange),true,"hovering the rim should reveal its center");
  await page.mouse.click(centerX,centerY);
  await page.mouse.move(x+5*s,y+5*s);
  assert.equal(await centerColor(blue),true,"the revealed center should be selectable");
  assert.equal((await state()).sketch.entities.length,0);

  await command("sketch:point");
  const drawnCount = n => waitForDocument(page,d=>d.sketch.entities.filter(e=>!e.projection).length===n);
  await page.mouse.click(x+40*s-4,y-30*s+3);
  await drawnCount(1);
  await page.mouse.click(x+40*s-4,y+10*s);
  await drawnCount(2);
  await page.mouse.move(x-22*s,centerY);
  await page.waitForTimeout(100);
  assert.equal(await centerColor(orange),true,"the active point tool should reveal model rim centers");
  await page.mouse.click(centerX+3,centerY+2);
  const snapped = await drawnCount(3);
  const {origin,xdir,ydir} = snapped.sketch.plane;
  const world = ({x:u,y:v}) => ({x:origin.x+u*xdir.x+v*ydir.x,y:origin.y+u*xdir.y+v*ydir.y});
  const drawn = snapped.sketch.entities.filter(e=>!e.projection);
  const [atVertex,atEdge,atCenter] = drawn.map(e=>world(e.pts[0]));
  assert.ok(Math.hypot(atVertex.x-40,atVertex.y-30)<1e-6,JSON.stringify(atVertex));
  assert.ok(Math.abs(atEdge.x-40)<1e-6,JSON.stringify(atEdge));
  assert.ok(Math.hypot(atCenter.x+12,atCenter.y-5)<1e-6,JSON.stringify(atCenter));
  const byId = new Map(snapped.sketch.entities.map(e=>[e.id,e]));
  const [vertexRelation,edgeRelation,centerRelation] = drawn.map(e=>snapped.sketch.constraints.find(c=>c.a.entity===e.id));
  assert.equal(vertexRelation.kind,"coincident");
  assert.match(byId.get(vertexRelation.b.entity).projection.endpoint,/^(start|end)$/);
  assert.equal(edgeRelation.kind,"pointOnLine");
  assert.equal(byId.get(edgeRelation.refs[0]).projection.curveKind,"line");
  assert.equal(centerRelation.kind,"coincident");
  assert.equal(byId.get(centerRelation.b.entity).projection.curveKind,"circle");
  await page.keyboard.press("Escape");
  for (const n of [2,1,0]) {
    await page.keyboard.press("Control+z");
    await drawnCount(n);
  }
  assert.equal((await state()).sketch.entities.length,0);

  await page.keyboard.press("l");
  await page.mouse.click(x+25*s,y+14*s);
  await page.mouse.click(x+25*s,y-14*s);
  const beforeCollinear = await waitForDocument(page,d=>d.sketch.constraints?.some(c=>c.kind==="vertical"));
  await command("sketch:select");
  await page.mouse.click(x+25*s,y);
  await page.keyboard.down("Control");
  await page.mouse.click(x+40*s,y+8*s);
  await page.keyboard.up("Control");
  await page.locator("#pm-rel button",{hasText:"共线"}).click();
  const collinear = await waitForDocument(page,d=>d.sketch.constraints?.some(c=>c.kind==="collinear"));
  assert.equal(collinear.sketch.dof,beforeCollinear.sketch.dof-1);
  assert.ok(collinear.sketch.entities.some(e=>e.projection?.curveKind==="line"));
  assert.equal((collinear.sketch.redundantIds ?? []).length,0);
  await page.keyboard.press("Control+z");
  await waitForDocument(page,d=>d.sketch.entities.length===1);
  await page.keyboard.press("Control+z");
  await waitForDocument(page,d=>d.sketch.entities.length===0);

  await command("sketch:dimension");
  await page.mouse.click(x+40*s,y+10*s);
  await page.mouse.click(x+40*s+25,y+10*s);
  const measured = await waitForDocument(page,d=>d.sketch.constraints?.some(c=>c.kind==="distance"));
  const dimension = measured.sketch.constraints.find(c=>c.kind==="distance");
  assert.equal(dimension.driving,false);
  assert.ok(Math.abs(dimension.value-60)<1e-6);
  assert.equal(measured.sketch.entities[0].construction,true);
  assert.ok(measured.sketch.entities[0].projection?.edgeTopoId);
  await page.keyboard.press("Escape");
  await page.keyboard.press("Control+z");
  await waitForDocument(page,d=>d.sketch.entities.length===0);

  await command("view:back");
  await ready(page);
  await page.mouse.click(x+40*s,y+8*s);
  assert.equal(await page.locator(".ct-btn").count(),0,"offset parallel edge should not be selected");
  await command("sketch:convert");
  await page.mouse.click(x+40*s,y+8*s);
  const back = await waitForDocument(page,d=>d.sketch.entities.length===1);
  const rearSources = block.bodies[0].edgeGroups.filter(e=>e.a.z===0 && e.b.z===0).map(e=>e.topoId);
  assert.ok(rearSources.includes(back.sketch.entities[0].projection.edgeTopoId));
  console.log("PASS linked coplanar snap relations, manual collinearity, reference dimension, loops and explicit rear-edge projection");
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
  await page.evaluate(() => window.trigger("command","sketch:point"));
  await page.mouse.click(x+2,y-3);
  const anchored = await waitForDocument(page,d => d.sketch.entities.length === 1);
  assert.equal(anchored.sketch.entities[0].kind,"point");
  assert.deepEqual(anchored.sketch.entities[0].pts,[{x:0,y:0}]);
  assert.deepEqual(anchored.sketch.constraints.map(c => [c.kind,c.a.entity,c.b?.entity ?? ""]),
    [["coincident",anchored.sketch.entities[0].id,""]]);
  await page.locator('.rel-glyph[title="与草图原点重合"]').waitFor();
  await press("Escape");
  await press("Control+z");
  await waitForDocument(page,d => d.sketch.entities.length === 0);
  await press("r");
  await page.mouse.click(x-108,y+2);
  await page.mouse.click(x+108,y+65);
  const rect = await waitForDocument(page,d => d.sketch.entities.length === 4);
  const edge = rect.sketch.entities[0];
  const contact = rect.sketch.constraints.find(c => c.kind === "pointOnLine" && c.a.entity === "");
  assert.deepEqual(contact?.refs,[edge.id]);
  await page.locator('.rel-glyph[title="草图原点在线上"]').waitFor();
  await press("Escape");
  await page.mouse.move(x-108,y);
  await page.mouse.down();
  await page.mouse.move(x-88,y-25,{steps:8});
  await page.mouse.up();
  const dragged = await waitForDocument(page,d => d.revision > rect.revision);
  const [start,end] = dragged.sketch.entities.find(e => e.id === edge.id).pts;
  assert.ok(start.x > edge.pts[0].x && start.x < 0 && end.x > 0);
  assert.ok(Math.abs(start.y) < 1e-6 && Math.abs(end.y) < 1e-6);
  await press("Control+z");
  await waitForDocument(page,d => d.sketch.entities[0]?.pts[0].x === edge.pts[0].x);
  await press("Control+z");
  await waitForDocument(page,d => d.sketch.entities.length === 0);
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
  await page.mouse.click(x,y);
  await count(1);
  assert.equal(await chips.first().innerText(),"草图原点");
  await press("Delete");
  await page.locator("#toast",{hasText:"草图原点不能删除"}).waitFor();
  assert.equal((await state()).revision,line.revision);
  await page.keyboard.down("Shift");
  await page.mouse.click(x+108,y);
  await page.keyboard.up("Shift");
  await count(2);
  await page.getByRole("button",{name:/重合/}).first().waitFor();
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
    let backend="webgl2",surface=c;
    for(let i=1;i<=27;i++) {
      const painted=new Promise((resolve,reject)=>{
        const timer=setTimeout(()=>reject(Error("no navigation frame")),4000);
        c.addEventListener("opensolid-test-painted",()=>{clearTimeout(timer);resolve();},{once:true});
      });
      const start=performance.now();
      c.dispatchEvent(new PointerEvent("pointermove",{isPrimary:true,pointerType:"mouse",pointerId:1,buttons:4,
        clientX:x+i*3,clientY:y+Math.sin(i/8)*36,bubbles:true}));
      await painted;
      if (c.dataset.motionBackend==="canvas2d") {
        backend="canvas2d";
        surface=document.querySelector(".cpu-navigation:not([hidden])");
        if(!surface) throw Error("missing CPU navigation frame");
        // Force pixel availability instead of fencing an idle GL context.
        surface.getContext("2d").getImageData(0,0,1,1);
        if(i>3) times.push(performance.now()-start);
        continue;
      }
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
    return {renderer,backend,dpr:devicePixelRatio,width:surface.width,height:surface.height,count:times.length,medianMs:pct(.5),p95Ms:pct(.95),error:gl.getError()};
  },{x,y});
  await page.mouse.up({button:"middle"});
  await canvas.evaluate(c=>c.dispatchEvent(new CustomEvent("opensolid-test-buffer",{detail:"reset"})));
  assert.equal(sample.error,0);
  if (process.env.OPEN_SOLID_E2E_GPU === "1") {
    assert.doesNotMatch(sample.renderer,/swiftshader|llvmpipe|software|basic render driver/i);
    if (process.platform === "darwin") assert.match(sample.renderer,/Metal Renderer/i);
  }
  assert.equal(sample.width*sample.height<2400*1500,accelerated);
  console.log(sample.backend==="canvas2d"?"CPU frame":"WebGL fence",JSON.stringify({accelerated,...sample}));
}

// Test the final composited image, including the restored high-resolution
// pass. A red block is behind the centre gear and a green one in front of
// its neighbour. Bores, depth, tint, and selectable geometry must survive.
async function linuxProjection() {
  await reset();
  await rpc("NewDoc","assembly");
  const seed=await rpc("InsertComponent",{presetKind:"gear40",fixed:true});
  const source=seed.assembly.components[0];
  await rpc("AddComponentPattern",{kind:"linear",sourceIds:[source.id],
    dir1:{x:1,y:0,z:0},spacing1:90,count1:9,dir2:{x:0,y:1,z:0},spacing2:90,count2:9});
  for (const [x,z,color] of [[360,-36,"#eb1a1a"],[450,14,"#10e11a"]]) {
    const name="block-"+color;
    const doc=await rpc("InsertComponent",{presetKind:"block",name,fixed:true,hasPos:true,pos:{x,y:360,z}});
    const block=doc.assembly.components.find(c=>c.name.startsWith(name));
    assert.ok(block);
    await rpc("SetComponentAppearance",block.id,color,false,false,"");
  }
  const page=await open("linux");
  page.on("console",msg => { if (msg.type()==="error") errors.push(msg.text()); });
  try {
    const canvas=page.locator("#canvas");
    for (const command of ["vis:origin","view:front","view:fit"]) {
      await page.evaluate(c=>window.trigger("command",c),command);
      if (command!=="vis:origin") await page.waitForTimeout(500);
    }
    assert.equal(await canvas.getAttribute("data-projected-copies"),"81");
    const sample=async ()=>page.evaluate(async data=>{
      const img=new Image();
      img.src="data:image/png;base64,"+data;
      await img.decode();
      const ctx=new OffscreenCanvas(img.width,img.height).getContext("2d");
      ctx.drawImage(img,0,0);
      const w=img.width,h=img.height;
      const read=x=>Array.from(ctx.getImageData(Math.floor(w/2+x),Math.floor(h/2),1,1).data).slice(0,3);
      // Measure the displayed pitch from the front block instead of
      // duplicating the camera's fit algorithm in the test.
      const front=[];
      for (let x=0; x<w*.4; x++) {
        const [r,g,b]=read(x);
        if (g>r+65 && g>b+65) front.push(x);
      }
      const pitch=(front[0]+front.at(-1))/2 || 0;
      return {pitch,back:read(0),ring:read(pitch*.17),front:read(pitch*.83),bore:read(-pitch),
        neighbour:read(-pitch*.70),bg:read(-w*.45),side:read(-pitch*1.7)};
    }, (await canvas.screenshot()).toString("base64"));
    const pixels=await sample();
    console.log("Linux projected pixels", JSON.stringify(pixels), errors.slice(0,1));
    const {pitch,back,ring,front,bore,bg,neighbour,side}=pixels;
    assert.ok(pitch>20 && pitch<110);
    assert.ok(back[0]>back[1]+70 && ring[0]<ring[1]+50 && front[1]>front[0]+65);
    assert.ok(bore.every((n,i)=>Math.abs(n-bg[i])<=3),"projected bore did not preserve the background");
    assert.ok(neighbour.some((n,i)=>Math.abs(n-side[i])>10),"instances lost their colours");
    const box=await canvas.boundingBox();
    await page.mouse.click(box.x+box.width/2-pitch*.70,box.y+box.height/2);
    await page.mouse.move(2,2);
    await page.waitForFunction(()=>document.querySelector("#canvas").dataset.projectedCopies==="80");
    const selected=await sample();
    assert.ok(selected.neighbour.some((n,i)=>Math.abs(n-neighbour[i])>12),"missing selection highlight");
    assert.ok(selected.ring.every((n,i)=>Math.abs(n-ring[i])<=3),"selection affected another copy");
    await page.keyboard.press("Escape");
    await page.waitForFunction(()=>document.querySelector("#canvas").dataset.projectedCopies==="81");
    // Zoom into the centre bore. A tile would now exceed the memory
    // budget, but the 80 offscreen copies must not submit their strokes.
    await canvas.evaluate(c=>{
      const box=c.getBoundingClientRect();
      for(let i=0;i<4;i++) c.dispatchEvent(new WheelEvent("wheel",{
        clientX:box.x+box.width/2,clientY:box.y+box.height/2,ctrlKey:true,deltaY:-110,cancelable:true
      }));
    });
    await page.waitForFunction(()=>document.querySelector("#canvas").dataset.culledCopies==="80");
    const detail=await sample();
    assert.ok(detail.back[0]>detail.back[1]+70,"zoom occluded the block in the centre bore");
    await page.keyboard.press("f");
    await page.waitForFunction(()=>document.querySelector("#canvas").dataset.projectedCopies==="81");
    assert.equal(await canvas.getAttribute("data-culled-copies"),null);
    await page.evaluate(async()=>{
      await window.triggerAsync("command","scene:dark");
      await new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve)));
    });
    const dark=await sample();
    assert.ok(dark.bg.every(n=>n<60),"dark studio did not apply");
    const x=box.x+box.width/2,y=box.y+box.height/2;
    await page.mouse.move(x,y);
    await page.mouse.down({button:"middle"});
    await page.mouse.move(x+50,y-10,{steps:3});
    const moving=await page.locator(".cpu-navigation:not([hidden])").evaluate(surface=>
      Array.from(surface.getContext("2d").getImageData(surface.width*.05,surface.height*.5,1,1).data));
    await page.mouse.up({button:"middle"});
    await page.locator(".cpu-navigation").waitFor({state:"hidden"});
    const restored=await sample();
    assert.ok(moving[3]===255 && dark.bg.every((n,i)=>Math.abs(n-moving[i])<=3 && Math.abs(n-restored.bg[i])<=3),
      JSON.stringify({idle:dark.bg,moving,restored:restored.bg}));
    assert.equal(await canvas.evaluate(c=>c.getContext("webgl2").getError()),0);
    console.log("PASS Linux assembly projections, zoom culling, colours, occlusion, bores, picking and dark studio");
  } finally { await page.close(); }
}

async function navigate(platform = "darwin") {
  const started = performance.now();
  const phase = label => {
    if (process.env.OPEN_SOLID_NAV_PHASES === "1") console.log("Navigation phase", label, Math.round(performance.now()-started), "ms");
  };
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
  const page = await open(platform, 2, process.env.OPEN_SOLID_NAV_SOFTWARE==="1" ? "/?graphics=software" : "");
  phase("loaded");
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
  phase("configured");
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
    phase("pointerdown");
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
    phase("rotated");
    if (process.env.OPEN_SOLID_NAV_CHECK_RASTER === "1" && accelerated) {
      const pixels = await page.locator(".cpu-navigation:not([hidden])").evaluate(surface => {
        const {width:w,height:h}=surface;
        const rgba=surface.getContext("2d").getImageData(0,0,w,h).data;
        const quadrants=[0,0,0,0];
        for (let y=0; y<h; y++) for (let x=0; x<w; x++) {
          const i=(y*w+x)*4, bg=y*w*4;
          if (rgba[i+3] && (rgba[i+3]!==rgba[bg+3] || Math.abs(rgba[i]-rgba[bg])>5 ||
              Math.abs(rgba[i+1]-rgba[bg+1])>5 || Math.abs(rgba[i+2]-rgba[bg+2])>5)) {
            quadrants[Number(x>=w/2)+2*Number(y>=h/2)]++;
          }
        }
        return quadrants.map(n=>+(4*n/(w*h)).toFixed(4));
      });
      console.log("Navigation coverage", JSON.stringify(pixels));
      assert.ok(pixels.every(p=>p>.02 && p<.97),"expected visible shaded geometry across the viewport");
    }
    const released = performance.now();
    await page.mouse.up({ button: "middle" });
    await page.waitForFunction(([w, h]) => {
      const c = document.getElementById("canvas");
      return c.dataset.navigation && c.width === w && c.height === h;
    }, [width, height]);
    if (process.env.OPEN_SOLID_NAV_PHASES === "1") {
      const submittedMs=Math.round(performance.now()-released);
      await canvas.evaluate(async c => {
        const gl=c.getContext("webgl2");
        const sync=gl.fenceSync(gl.SYNC_GPU_COMMANDS_COMPLETE,0);
        if(!sync) throw Error("missing WebGL fence for idle frame");
        gl.flush();
        try {
          for (;;) {
            const status=gl.clientWaitSync(sync,0,0);
            if(status===gl.ALREADY_SIGNALED || status===gl.CONDITION_SATISFIED) break;
            if(status===gl.WAIT_FAILED) throw Error("idle frame fence failed");
            await new Promise(resolve=>setTimeout(resolve,1));
          }
        } finally { gl.deleteSync(sync); }
      });
      console.log("Navigation recovery",JSON.stringify({submittedMs,completedMs:Math.round(performance.now()-released),
        projectedCopies: Number(await canvas.getAttribute("data-projected-copies"))}));
    }
    const stats = await canvas.evaluate(c => JSON.parse(c.dataset.navigation));
    assert.equal(await canvas.getAttribute("data-motion-backend"),null);
    assert.equal(await page.locator(".cpu-navigation:not([hidden])").count(),0);
    if (!accelerated) assert.ok(!stats.backend || stats.backend==="webgl2");
    assert.equal(stats.width * stats.height < width * height, accelerated);
    assert.equal(stats.gesture,"orbit");
    assert.equal(stats.adaptive,accelerated);
    assert.equal(stats.blurredFrames > 0, platform === "darwin" && accelerated);
    assert.equal(stats.displayLink, false);
    assert.equal(await canvas.evaluate(c => c.getContext("webgl2").getError()), 0);
    assert.deepEqual([stats.idleWidth,stats.idleHeight],[width,height]);
    assert.ok(stats.calls>0 && stats.submitP95Ms>=0);
    if (doc.assembly) assert.ok(stats.calls<50,"dense assembly returned to per-copy draw calls");
    assert.ok(stats.intervals >= 32, "one captured gesture should not split on slow frames");
    assert.deepEqual(await canvas.boundingBox(), bb);
    assert.equal((await state()).revision, doc.revision);
    console.log("Navigation", platform, JSON.stringify(stats));
    if (process.env.OPEN_SOLID_NAV_FENCES==="1") await completedFrames(page,accelerated,x,y);
    await page.waitForTimeout(400);
  };
  const trials = Number(process.env.OPEN_SOLID_NAV_TRIALS ?? 1);
  assert.ok(Number.isInteger(trials) && trials >= 1 && trials <= 5);
  for (let i=0; i<trials; i++) {
    // Alternate which mode runs first to reduce warm-up bias.
    for (const accelerated of process.env.OPEN_SOLID_NAV_ADAPTIVE_ONLY==="1" ? [true] : i%2 ? [false,true] : [true,false]) {
      await openSettings(page, "性能");
      await page.locator("#set-adaptiveNavigation").setChecked(accelerated);
      await motionBlur.setChecked(accelerated);
      await confirmSettings(page);
      await run(accelerated);
    }
  }
  await page.close();
  console.log("PASS adaptive navigation at 2x, restore and CSS bounds");
}

async function assemblyNavigation() {
  if (!process.env.OPEN_SOLID_E2E_EXAMPLE) {
    await rpc("NewDoc", "assembly");
    const seed = await rpc("InsertComponent", { presetKind: "gear40", fixed: true });
    await rpc("AddComponentPattern", {kind:"linear", sourceIds:[seed.assembly.components[0].id],
      dir1:{x:1,y:0,z:0}, spacing1:90, count1:20, dir2:{x:0,y:1,z:0}, spacing2:90, count2:20});
  }
  const doc = await state();
  const page = await open("darwin", 2);
  try {
    const canvas = page.locator("#canvas");
    const box = await canvas.boundingBox();
    const x = box.x + box.width/2, y = box.y + box.height/2;
    const renderer = await canvas.evaluate(c => {
      const gl = c.getContext("webgl2");
      const debug = gl.getExtension("WEBGL_debug_renderer_info");
      return gl.getParameter(debug?.UNMASKED_RENDERER_WEBGL ?? gl.RENDERER);
    });
    if (process.env.OPEN_SOLID_E2E_GPU === "1") assert.doesNotMatch(renderer,/swiftshader|llvmpipe|software/i);
    const sample = async gesture => {
      const result = await canvas.evaluate(async (c,{x,y,gesture}) => {
        delete c.dataset.navigation;
        const gl = c.getContext("webgl2");
        let triangles = 0;
        const restore = [];
        for (const [name, count, instances] of [["drawArrays",2], ["drawElements",1],
            ["drawArraysInstanced",2,3], ["drawElementsInstanced",1,4]]) {
          const original = gl[name];
          gl[name] = function (...args) {
            if (args[0] === gl.TRIANGLES) triangles += args[count]/3 * (args[instances] ?? 1);
            return original.apply(this,args);
          };
          restore.push(() => { delete gl[name]; });
        }
        const frames = [];
        const completion = [];
        try {
          for (let i=1; i<=24; i++) {
            triangles = 0;
            const started = performance.now();
            if (gesture === "orbit") {
              c.dispatchEvent(new PointerEvent("pointermove",{pointerType:"mouse",isPrimary:true,
                pointerId:1,buttons:4,clientX:x+3*i,clientY:y+Math.sin(i/8)*28,bubbles:true}));
            } else {
              c.dispatchEvent(new WheelEvent("wheel",{clientX:x,clientY:y,deltaY:i%2 ? -14 : 14,cancelable:true}));
            }
            await new Promise(requestAnimationFrame);
            const sync = gl.fenceSync(gl.SYNC_GPU_COMMANDS_COMPLETE,0);
            if (!sync) throw Error("missing draw fence");
            gl.flush();
            try {
              for (;;) {
                const status = gl.clientWaitSync(sync,0,0);
                if (status === gl.CONDITION_SATISFIED || status === gl.ALREADY_SIGNALED) break;
                if (status === gl.WAIT_FAILED || performance.now()-started > 3000) throw Error("draw fence failed");
                await new Promise(resolve => setTimeout(resolve, 1));
              }
            } finally { gl.deleteSync(sync); }
            if (i > 3) {
              frames.push(triangles);
              completion.push(performance.now()-started);
            }
          }
        } finally { for (const fn of restore) fn(); }
        const pct = (values,p) => +values.sort((a,b)=>a-b)[Math.ceil(values.length*p)-1].toFixed(1);
        return { triangles:pct(frames,.5), medianMs:pct(completion,.5), p95Ms:pct(completion,.95), error:gl.getError() };
      },{x,y,gesture});
      assert.equal(result.error,0);
      assert.ok(result.triangles > 0);
      console.log("Assembly navigation",JSON.stringify({renderer,gesture,...result}));
    };
    const finished = async gesture => {
      const result = await page.waitForFunction(gesture => {
        const c = document.querySelector("#canvas");
        const stats = JSON.parse(c.dataset.navigation ?? "{}");
        return stats.gesture === gesture && c.width === stats.idleWidth && c.height === stats.idleHeight && stats;
      },gesture);
      const stats = await result.jsonValue();
      console.log("Assembly navigation submission",JSON.stringify(stats));
      assert.equal(stats.deferredAssemblyEdges,true);
      assert.ok(stats.width * stats.height < stats.idleWidth * stats.idleHeight);
      return stats;
    };
    await page.mouse.move(x,y);
    await page.mouse.down({button:"middle"});
    await sample("orbit");
    await page.mouse.up({button:"middle"});
    await finished("orbit");
    await page.keyboard.press("Control+7");
    await ready(page);
    await canvas.evaluate((c,{x,y}) => {
      for (let i=0;i<4;i++) c.dispatchEvent(new WheelEvent("wheel",{
        clientX:x,clientY:y,ctrlKey:true,deltaY:-100,cancelable:true,
      }));
    },{x,y});
    await page.waitForTimeout(480);
    await sample("zoom");
    const detail = await finished("zoom");
    if (!process.env.OPEN_SOLID_E2E_EXAMPLE) assert.ok(detail.culledAssemblyCopies >= 275);
    assert.equal((await state()).revision,doc.revision);
  } finally { await page.close(); }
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

async function rotorDrag() {
  const base = await rpc("OpenPath", process.env.OPEN_SOLID_ROTOR_FIXTURE);
  const rotor = base.assembly.components[1];
  const page = await open("darwin", 1, "/canvas.html");
  try {
    const canvas = page.locator("#canvas");
    const box = await canvas.boundingBox();
    const x = box.x + box.width/2, y = box.y + box.height/2;
    const reply = method => page.waitForResponse(r => r.url().endsWith(`/rpc/Solid.${method}`)).then(r => r.json());
    // The horizontal strut belongs to the fixed frame. Grab the exposed lower rim.
    const radius = Math.min(box.width, box.height)*.17;
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
    await ready(page);
    // Wait for the paged assembly and the front camera to settle on slower renderers.
    await page.waitForFunction(async () => {
      try { return !(await window.__openSolidCapture({})).error; }
      catch { return false; }
    }, undefined, {polling:250});
    await page.evaluate(() => window.triggerAsync("command", "view:front"));
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
    await ready(page);
    const arcPixels = async () => page.evaluate(async png => {
      const img = new Image();
      img.src = 'data:image/png;base64,'+png;
      await img.decode();
      const ctx = new OffscreenCanvas(300,120).getContext('2d');
      ctx.drawImage(img,150-img.width/2,-img.height/2-115);
      const data = ctx.getImageData(0,0,300,120).data;
      return Array.from({length:9000},(_,i)=>data[16*i+1]);
    }, (await canvas.screenshot()).toString('base64'));
    // Software WebGL can present the last camera frame after the transition
    // flag clears. Wait only before picking, never retry post-release samples.
    const deadline = Date.now()+10000;
    while ((await arcPixels()).filter(v=>v<230).length<=3000) {
      assert.ok(Date.now()<deadline,'lower rim not ready');
    }
    let starts = 0;
    page.on('request', req => { if (req.url().endsWith('/rpc/Solid.StartComponentDrag')) starts++; });
    await page.mouse.move(x+radius, y+12);
    await page.mouse.down();
    await page.mouse.move(x+radius+25, y+28);
    await page.mouse.up();
    assert.equal((await state()).revision,base.revision);
    assert.equal(starts,0,'fixed frame started a component drag');
    await page.mouse.move(x, y+radius);
    await page.mouse.down();
    const distance = (a,b) => 2*Math.acos(Math.min(1,Math.abs(a.x*b.x+a.y*b.y+a.z*b.z+a.w*b.w)));
    let last = 0, finalPose, priorPixels;
    for (const deg of [8, 18, 32, 55, 72]) {
      const next = reply("DragPickedComponentFrame");
      const angle = deg*Math.PI/180;
      await page.mouse.move(x+radius*Math.sin(angle), y+radius*Math.cos(angle));
      const frame = await next;
      assert.ok(!frame.error, frame.error);
      const placement = frame.result.placements[0];
      assert.equal(placement.id, rotor.id);
      finalPose = placement.pose.rot;
      const turn = distance(finalPose,rotor.pose.rot);
      assert.ok(turn>last);
      last = turn;
      await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
      const pixels = await arcPixels();
      assert.ok(pixels.filter(v=>v<230).length>3000, 'rotor disappeared');
      if (priorPixels) assert.ok(pixels.filter((v,i)=>Math.abs(v-priorPixels[i])>30).length>100, 'rotor did not redraw');
      priorPixels = pixels;
    }
    let reloads = 0;
    page.on('request', req => { if (req.url().endsWith('/rpc/Solid.ViewportPage')) reloads++; });
    const finish = reply("FinishComponentDrag");
    await page.mouse.up();
    const result = (await finish).result;
    assert.ok(last>.3 && distance(result.assembly.components[1].pose.rot, finalPose)<1e-6);
    assert.equal(result.revision,base.revision+1);
    assert.equal(result.bodyRev,base.bodyRev);
    assert.equal(result.bodiesOmitted,true);
    await page.waitForFunction(rev => document.querySelector('#canvas').dataset.revision === String(rev),result.revision);
    for (let i=0;i<4;i++) {
      const pixels = await arcPixels();
      assert.ok(pixels.filter(v=>v<230).length>3000,'rotor disappeared after release');
      assert.ok(pixels.filter((v,j)=>Math.abs(v-priorPixels[j])>30).length<100,'rotor jumped after release');
    }
    assert.equal(reloads,0,'release requested new mesh pages');
    // Drag again immediately on the committed rotor, then abandon this turn.
    await page.mouse.move(x,y+radius);
    await page.mouse.down();
    const again = reply('DragPickedComponentFrame');
    await page.mouse.move(x-48,y+radius-10);
    const second = (await again).result.placements[0];
    assert.equal(second.id,rotor.id);
    assert.ok(distance(second.pose.rot,finalPose)>.1);
    const cancel = reply('FinishComponentDrag');
    await page.keyboard.press('Escape');
    await page.mouse.up();
    assert.equal((await cancel).result,null);
    const restored = await state();
    assert.equal(restored.revision,result.revision);
    assert.ok(distance(restored.assembly.components[1].pose.rot,finalPose)<1e-6);
    assert.equal(starts,2);
    assert.equal(reloads,0);
    console.log('PASS fixed frame, five rotor previews, four release samples, second drag + Esc, zero geometry page reloads');
  } finally { await page.close(); }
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
    for (const action of ["blur", "escape", "return", "commit"]) {
      await page.mouse.move(x, y);
      await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
      await page.mouse.down();
      const first = reply("DragPickedComponentFrame");
      await page.mouse.move(x+18, y);
      const frame = await first;
      assert.ok(!frame.error, frame.error);
      assert.equal(frame.result.placements[0].id, id);
      assert.equal(frame.result.snapshot, undefined);
      assert.equal((await state()).revision, base.revision);
      const last = reply("DragPickedComponentFrame");
      await page.mouse.move(x+54, y);
      await last;
      const shifted = await edgeX();
      assert.ok(Math.abs(shifted - startX - 54) < 4, `preview edge ${startX} → ${shifted} for a 54 px drag`);
      const capture = await page.evaluate(() => window.__openSolidCapture({}));
      assert.ok(capture.error, "published a transient pose as a committed capture");
      const finish = reply("FinishComponentDrag");
      if (action === "blur") await page.evaluate(() => window.dispatchEvent(new Event("blur")));
      if (action === "return") {
        const back = reply("DragPickedComponentFrame");
        await page.mouse.move(x,y);
        await back;
      }
      if (action === "escape") {
        // Hold a late preview and the cancel acknowledgement separately.
        // Esc must restore immediately and the late preview must stay hidden.
        const hold = async name => {
          let signal;
          const intercepted = new Promise(resolve => { signal = resolve; });
          await page.route(`**/rpc/Solid.${name}`, route => signal(route), {times:1});
          return {intercepted};
        };
        const late = await hold('DragPickedComponentFrame');
        const cancel = await hold('FinishComponentDrag');
        await page.mouse.move(x+72,y);
        const request = await late.intercepted;
        await page.keyboard.press("Escape");
        assert.ok(Math.abs(await edgeX()-startX)<4, 'Esc waited for pending preview');
        await request.continue();
        const ack = await cancel.intercepted;
        assert.ok(Math.abs(await edgeX()-startX)<4, 'stale preview flashed after Esc');
        await ack.continue();
      }
      // A release can arrive beyond the last delivered move (coalesced input).
      if (action === "commit") await canvas.evaluate((el, pos) => {
        el.dispatchEvent(new PointerEvent('pointerup', {pointerId:1, isPrimary:true, pointerType:'mouse',
          clientX:pos.x, clientY:pos.y, button:0, bubbles:true}));
      }, {x:x+88,y});
      await page.mouse.up();
      const ended = await finish;
      assert.ok(!ended.error, ended.error);
      if (action !== "commit") {
        assert.equal(ended.result, null);
        const unchanged = await state();
        assert.equal(unchanged.revision,base.revision);
        assert.deepEqual(unchanged.assembly.components[0].pose, base.assembly.components[0].pose);
      } else {
        const moved = await waitForDocument(page, d => d.revision > base.revision);
        assert.notDeepEqual(moved.assembly.components[0].pose, base.assembly.components[0].pose);
        const edge = await edgeX();
        assert.ok(Math.abs(edge-startX-88)<4, `release lost final pointer position: moved ${edge-startX}px, expected 88px`);
        await page.evaluate(() => window.trigger("command", "undo"));
        const restored = await waitForDocument(page, d => d.revision > moved.revision);
        assert.deepEqual(restored.assembly.components[0].pose, base.assembly.components[0].pose);
      }
      const resetX = await edgeX();
      assert.ok(Math.abs(resetX - startX) < 4, `canvas retained placement ${startX} → ${resetX}`);
    }
    await page.mouse.move(x, y);
    await page.mouse.down();
    const preview = reply("DragPickedComponentFrame");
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
    console.log("PASS component drag pixels, focus loss, Esc with delayed preview, return without edits, 88px release after 54px move, undo and tab switch");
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

async function nativeRenderControls() {
  await reset();
  const {sketchId} = await rpc("BeginSketch", "Front");
  await rpc("AddRectangle", {x:10,y:20}, {x:70,y:60});
  await rpc("FinishSketch");
  const doc = await rpc("AddFeature", {kind:"extrude",sketchId,op:"boss",depth:30});
  const page = await open("darwin", 1, "/canvas.html");
  const input = (kind,id) => page.evaluate(a => window.trigger("workspace:input",JSON.stringify(a)),{kind,id});
  try {
    const canvas = page.locator("#canvas");
    const before = await canvas.screenshot();
    await input("tab","render");
    await page.waitForFunction(()=>window.nativeState?.tab==="render");
    const panel = await page.evaluate(()=>window.nativeState);
    assert.deepEqual(panel.renderItems.map(item=>item.id),doc.bodies.map(body=>body.id));
    assert.ok(!panel.disabled["render:start"]);
    assert.equal(await page.evaluate(()=>!!window.renderShot),false);
    assert.ok(before.equals(await canvas.screenshot()),"render tab changed the modeling preview");
    await input("renderCamera","capture");
    await page.waitForFunction(()=>window.renderShot?.action==="capture");
    const saved = await page.evaluate(()=>window.renderShot);
    assert.equal(saved.docID,doc.docId);
    assert.equal(saved.revision,doc.revision);
    assert.ok(saved.camera.distance>0);
    assert.deepEqual(saved.camera.target,{x:40,y:40,z:15});
    await page.evaluate(()=>window.triggerAsync("command","view:front"));
    await page.waitForSelector("#canvas:not([data-camera-transition])");
    await input("renderCamera","start");
    await page.waitForFunction(()=>window.renderShot?.action==="start");
    const shot = await page.evaluate(()=>window.renderShot);
    assert.notDeepEqual(shot.camera.rotation,saved.camera.rotation);
    assert.equal((await state()).revision,doc.revision);
    console.log("PASS native Render tab preserves viewport pixels and captures the current camera only on request");
  } finally { await page.close(); }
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
    if (process.env.OPEN_SOLID_SW_PUMP_DIR) {
      await page.evaluate(path => {
        const call = window.mygo.callWith;
        window.mygo.callWith = (method, args) => method === "Solid.PickSolidWorksPath" ? Promise.resolve(path) : call(method, args);
        window.trigger("command", "openSolidWorksHistory");
      }, `${process.env.OPEN_SOLID_SW_PUMP_DIR}/Wassel.SLDPRT`);
      const ring = await waitForDocument(page, d => d.reconstruction?.steps[0]?.rule === "thinRing");
      assert.equal(ring.reconstruction.source.drivingDimensions, 1);
      await page.locator(".reconstruction-record summary").click();
      await page.locator(".reconstruction-record").filter({hasText:"圆环薄壁拉伸"}).waitFor();
      const feature = page.locator('.node[data-kind="feature"]').filter({hasText:"Extrude-Thin1"});
      await feature.dblclick();
      assert.equal(await page.inputValue("#f-thin-side"), "reverse");
      assert.equal(Number(await page.inputValue("#f-thin-t")), 1.9);
      await page.selectOption("#f-thin-side", "one");
      await page.fill("#f-thin-t", "1.5");
      await page.press("#f-thin-t", "Tab");
      await page.locator("#pm-ok").click();
      const volume = Math.PI * (6**2 - 4.5**2) * .7;
      await waitForDocument(page, d => d.docId === ring.docId && Math.abs(d.kernel?.metrics?.volume - volume) < 1e-6);
      await page.evaluate(() => window.trigger("command", "undo"));
      await waitForDocument(page, d => d.docId === ring.docId && Math.abs(d.kernel?.metrics?.volume - ring.reconstruction.initial.volume) < 1e-6);
      console.log("PASS native thin ring, wall side, thickness edit and undo");
    }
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
  await nativeRenderControls();
  await materialDisplay();
  await boreShadow();
  await settings();
  await languages();
  await nativeSketchControls();
  await faceSketchVisibility();
  await overlappingFaceSketchLines();
  await sketchOnOffsetFace();
  await sketchFeedback();
  await sketch();
  await numericSketch();
  await profileRecovery();
  await displayPages();
  await cancelRebuild();
  await ambiguousReferences();
  await repairDatumEndpoint();
  await resizeViewport();
  await selectOther();
  await loops();
  await filters();
  await viewOrientation();
  await navigate();
  await motionDraw();
  await componentDrag();
  await assemblyDraw();
}

try {
  if (process.env.OPEN_SOLID_E2E_FOCUS === "component-drag") {
    await componentDrag();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "rotor-drag") {
    await rotorDrag();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "context-menu") {
    await canvasContextMenu();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "orientation") {
    await viewOrientation();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "solidworks-export") {
    await solidWorksExport();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "sketch-feedback") {
    await sketchFeedback();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "sketch-mirror") {
    await sketchMirror(false);
    await sketchMirror(true);
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "sketch-controls") {
    await nativeSketchControls();
    await sketch3DRelationIcons();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "selection") {
    await sketch();
    await selectOther();
    await filters();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "resize") {
    await resizeViewport();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "face-sketch") {
    await faceSketchVisibility();
    await overlappingFaceSketchLines();
    await sketchOnOffsetFace();
    await loops();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "drawing-context") {
    await drawingContextMenu();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "isolation") {
    await canvasIsolation();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "visibility") {
    await canvasVisibility();
    await canvasIsolation();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "documents") {
    await documentBrowser();
    await componentDrag();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "windows-desktop") {
    await documentBrowser();
    await canvasContextMenu();
    await componentProperties();
    await canvasVisibility();
    await canvasIsolation();
    await drawingContextMenu();
    await windowsGraphicsStartup();
    await samplingSettings("win32");
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "windows-graphics") {
    await windowsGraphicsStartup();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "windows-wheel") {
    await softwareWheel("win32");
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "windows-sampling") {
    await samplingSettings("win32");
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "shortcuts") {
    await mechanicalShortcuts();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "linux-handle") {
    await linuxHandle();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "linux-sampling") {
    await samplingSettings();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "linux-study") {
    await linuxStudy();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "linux-wheel") {
    await softwareWheel();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "linux-hover") {
    await linuxHover();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "linux-recovery") {
    await linuxContextRecovery();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "stages") {
    await sheetStageInteractions();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "tray") {
    await trayInteractions();
    await multipleFlanges();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "flange") {
    await mechanicalSheet();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "mechanical" || process.env.OPEN_SOLID_E2E_FOCUS === "sheet") {
    await linuxPreview();
    await mechanicalSheet();
    await trayInteractions();
    await multipleFlanges();
    await sheetStageInteractions();
    if (process.env.OPEN_SOLID_E2E_FOCUS === "mechanical") {
      await mechanicalShortcuts();
      await mechanicalWeld();
      await mechanicalPlastics();
      await quickMates();
      await mechanicalTransmission();
      await camCurveInteractions();
      await mechanicalMotion();
      await motorKeyframes();
      if (process.env.OPEN_SOLID_E2E_GPU!=="1") {
        await linuxProjection();
        await samplingSettings();
        await linuxContextRecovery();
        await linuxHandle();
        await softwareWheel();
        await linuxStudy();
        await linuxHover();
      }
    }
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "motion") {
    await mechanicalMotion();
    await motorKeyframes();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "keys") {
    await motorKeyframes();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "quick-mates") {
    const trials=Number(process.env.OPEN_SOLID_QUICK_TRIALS||1);
    assert.ok(Number.isInteger(trials)&&trials>=1&&trials<=20);
    for(let i=0;i<trials;i++) await quickMates();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "cam") {
    await camCurveInteractions();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "transmission") {
    await mechanicalTransmission();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "plastic") {
    await mechanicalPlastics();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "weld") {
    await mechanicalWeld();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "linux-preview") {
    await linuxPreview();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "linux-projection") {
    await linuxProjection();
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
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "assembly-navigation") {
    await assemblyNavigation();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "navigation") {
    await navigate(process.env.OPEN_SOLID_NAV_PLATFORM);
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "render") {
    await nativeRenderControls();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "materials") {
    await materialDisplay();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "travel") {
    await linearTravel();
  } else if (process.env.OPEN_SOLID_E2E_FOCUS === "languages") {
    await languages();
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

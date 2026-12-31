// bun run build:web
// With the matching OCCT worker available:
// OPEN_SOLID_E2E_BROWSER=1 OPEN_SOLID_E2E_FOCUS=advanced go test -v -count=1 -run '^TestBrowserInteractions$' .
import assert from "node:assert/strict";
import { chromium } from "playwright-core";
import { chrome } from "../scripts/test-chrome.mjs";

const url = process.argv[2];
assert.match(url, /^http:\/\/127\.0\.0\.1:\d+$/);
const browser = await chromium.launch({
  executablePath:chrome,
  args:["--use-angle=swiftshader","--enable-unsafe-swiftshader","--disable-dev-shm-usage"],
});
const page = await browser.newPage({viewport:{width:1140,height:760}});
const errors = [];
page.on("pageerror", e=>errors.push(e.message));
page.setDefaultTimeout(Number(process.env.OPEN_SOLID_E2E_TIMEOUT_MS || 18000));
await page.addInitScript(()=>{
  const events = {};
  window.sendWorkspace = action => Promise.all((events["workspace:input"] ?? []).map(fn=>fn(JSON.stringify(action))));
  window.trigger = name => Promise.all((events.command ?? []).map(fn=>fn(name)));
  window.mygo = {
    platform:"darwin", locale:"zh-CN",
    on(name, fn) { (events[name] ??= []).push(fn); return () => {}; },
    call:(method,...args)=>window.mygo.callWith(method,args),
    async callWith(method,args) {
      if (location.pathname === "/canvas.html" && method === "Solid.WorkspaceSync") {
        const [channel,data] = args;
        if (channel === "state") window.workspace = JSON.parse(data);
        return;
      }
      const data = await (await fetch("/rpc/"+method,{method:"POST",body:JSON.stringify(args)})).json();
      if (data.error) throw Error(data.error);
      return data.result;
    },
  };
});
const rpc = async (method,...args) => {
  const data = await (await fetch(url+"/rpc/Solid."+method,{method:"POST",body:JSON.stringify(args)})).json();
  assert.ok(!data.error, data.error);
  return data.result;
};
const reset = () => fetch(url+"/__e2e/reset",{method:"POST"});
const open = async () => {
  await page.goto(url,{waitUntil:"domcontentloaded"});
  await page.waitForSelector("html[data-boot=ready] #canvas[data-renderer=webgl2]:not([data-camera-transition])");
};
const command = async id => {
  await page.evaluate(id=>window.trigger(id),id);
  await page.locator("#pm-ok").waitFor();
};
const commit = async kind => {
  await page.locator("#pm-ok").click();
  await page.locator("#pm-ok").waitFor({state:"hidden"});
  const doc = await rpc("State");
  const last = doc.featureDetails.at(-1);
  assert.equal(last.params.kind, kind);
  assert.ok(!doc.features.at(-1).error);
  console.log(kind, doc.surfaces?.length || 0, doc.kernel?.metrics?.volume ?? doc.volume);
  return last;
};
const rectangle = async (x0,x1) => {
  const {sketchId} = await rpc("BeginSketch","Front");
  await rpc("AddRectangle",{x:x0,y:-2},{x:x1,y:2});
  await rpc("FinishSketch");
  return sketchId;
};
const line = async (plane,a,b) => {
  await rpc("BeginSketch",plane);
  await rpc("AddEntity",{kind:"line",pts:[a,b]});
  await rpc("FinishSketch");
};

async function extrusionLimits() {
  // Exercise the same split lens and off-centre hole as the strict MCP
  // fixture, created here from two ordinary sketch arcs in the editor.
  await reset();
  await rpc("BeginSketch","Front");
  const a = {x:0,y:-8}, b = {x:0,y:8};
  await rpc("AddEntity",{kind:"arc",pts:[{x:-6,y:0},a,b],radius:10});
  await rpc("AddEntity",{kind:"arc",pts:[{x:6,y:0},b,a],radius:10});
  await rpc("AddEntity",{kind:"circle",pts:[{x:0,y:2}],radius:1.4});
  await rpc("FinishSketch");
  await open();
  await command("feature:extrude");
  const number = async (id,n) => {
    await page.fill(id, String(n));
    await page.locator(id).blur();
  };
  await number("#f-depth",5);
  await number("#f-draft",8);
  await page.check("#f-both");
  await number("#f-depth2",3);
  await number("#f-draft2",12);
  const lens = await commit("extrude");
  assert.equal(lens.params.both,true);
  assert.equal(lens.params.draft2,12);
  const lensState = await rpc("State");
  assert.equal(lensState.kernel?.source,"occt",lensState.kernel?.reason);
  assert.ok(Math.abs(lensState.kernel.metrics.volume - 791.16470528) < 1e-5);
  const arc = lensState.bodies[0].edgeGroups.find(e=>e.curveKind==="arc" && e.a.z>1);
  assert.ok(arc?.topoId);
  await command("ref:point");
  await page.selectOption("#datum-kind","edge");
  await page.selectOption("#datum-edgeId",arc.topoId);
  await page.fill("#datum-fraction","25");
  await page.click("#pm-ok");
  await page.locator("#pm-ok").waitFor({state:"hidden"});
  const point = (await rpc("State")).datums[0];
  assert.equal(point.input.edgeId,arc.topoId);
  assert.equal(point.input.fraction,.25);
  assert.match(point.startVertexId,/^vertex:/);
  assert.ok(Math.abs(point.pos.z-5)<1e-6);

  await page.locator('[data-key="refPoint:'+point.id+'"]').first().dispatchEvent("dblclick");
  await page.selectOption("#datum-position","end");
  await page.fill("#datum-distance","1000");
  await page.locator(".datum-report.error").waitFor();
  assert.equal(await page.isDisabled("#pm-ok"),true);
  await page.fill("#datum-distance","2.5");
  await page.click("#pm-ok");
  await page.locator("#pm-ok").waitFor({state:"hidden"});
  const dist = (await rpc("State")).datums[0];
  assert.equal(dist.id,point.id);
  assert.equal(dist.input.distance,2.5);
  assert.equal(dist.input.fromEnd,true);
  assert.equal(dist.input.fraction,undefined);
  assert.notEqual(dist.startVertexId,point.startVertexId);
  const chord = Math.hypot(dist.pos.x-arc.b.x, dist.pos.y-arc.b.y, dist.pos.z-arc.b.z);
  assert.ok(Math.abs(2*arc.radius*Math.asin(chord/(2*arc.radius))-2.5)<1e-6);

  const seam = lensState.bodies[0].edgeGroups.find(e=>e.curveKind==="arc" && Math.abs(e.a.z)<1e-7 && Math.abs(e.b.z)<1e-7);
  assert.ok(seam?.topoId);
  await command("ref:point");
  await page.selectOption("#datum-kind","edge");
  await page.selectOption("#datum-edgeId",seam.topoId);
  await page.click("[data-percent='0']");
  await page.click("#pm-ok");
  await page.locator("#pm-ok").waitFor({state:"hidden"});
  const neutral = (await rpc("State")).datums.find(d=>d.input.edgeId===seam.topoId);
  assert.match(neutral.vertexId,/\|waist[+-]$/);
  assert.ok(Math.abs(neutral.pos.z)<1e-7 && Math.abs(Math.abs(neutral.pos.y)-8)<1e-6);

  // The two gauge posts share a base plane. Only the post attached
  // to the top rim should move when the first extrusion gets longer.
  await reset();
  const gauges = await rpc("OpenPath","testdata/advanced/draft-gauges.osd");
  await open();
  await page.locator('[data-key="feature:'+gauges.features[0].id+'"]').first().dispatchEvent("dblclick");
  await page.locator("#pm-ok").waitFor();
  assert.equal(Number(await page.inputValue("#f-depth")),5);
  await number("#f-depth",7);
  await page.locator("#pm-ok").click();
  await page.locator("#pm-ok").waitFor({state:"hidden"});
  const checkGauges = (state,z,v) => {
    assert.equal(state.kernel?.source,"occt",state.kernel?.reason);
    assert.equal(state.kernel.metrics.solids,3);
    assert.ok(Math.abs(state.kernel.metrics.volume-v)<1e-5);
    for (const i of [1,2]) {
      const stop = state.featureDetails[i].params.targetFaces[0];
      assert.equal(stop.topoId,gauges.featureDetails[i].params.targetFaces[0].topoId);
      assert.ok(Math.abs(stop.point.z-(i===1?0:z))<1e-7);
    }
  };
  checkGauges(await rpc("State"),7,1161.43267676);
  checkGauges(await rpc("Undo"),5,905.16470528);
  await open();
  await page.locator('[data-key="feature:'+gauges.features[2].id+'"]').first().dispatchEvent("dblclick");
  const marker = page.locator('[data-extrusion-stop="vertex"]');
  await marker.waitFor();
  assert.equal(await marker.getAttribute("aria-label"),"终止顶点");
  assert.equal(await marker.evaluate(e => getComputedStyle(e).pointerEvents),"none");
  assert.equal(await page.inputValue("#f-endcond"),"upToVertex");
  const initialMarker = await marker.evaluate(e => e.style.transform);
  await page.evaluate(() => window.trigger("view:front"));
  await page.waitForFunction(initial => {
    const el = document.querySelector("[data-extrusion-stop]");
    return el && el.style.transform !== initial && !document.querySelector("#canvas[data-camera-transition]");
  }, initialMarker);
  await page.click("#pm-cancel");
  await marker.waitFor({state:"detached"});

  // An L has an unambiguous concave corner at the centre of its fitted
  // front view. Both the planar target and the vertex must be mouse picks.
  await reset();
  const {sketchId} = await rpc("BeginSketch","Front");
  const loop = [[-10,-10],[10,-10],[10,0],[0,0],[0,10],[-10,10]].map(([x,y])=>({x,y}));
  for (const [i,p] of loop.entries()) await rpc("AddEntity",{kind:"line",pts:[p,loop[(i+1)%loop.length]]});
  await rpc("FinishSketch");
  await rpc("AddFeature",{kind:"extrude",op:"boss",sketchId,depth:10});
  await rpc("BeginSketch","Front");
  await rpc("AddRectangle",{x:2,y:2},{x:5,y:5});
  await rpc("FinishSketch");
  await open();
  await command("feature:extrude");
  await page.uncheck("#f-merge");
  for (const id of ["view:front","view:fit"]) {
    await page.evaluate(id=>window.trigger(id),id);
    await page.waitForSelector("#canvas:not([data-camera-transition])");
  }
  const bounds = await page.locator("#canvas").boundingBox();
  const x=bounds.x+bounds.width/2, y=bounds.y+bounds.height/2;
  await page.selectOption("#f-endcond","upToSurface");
  assert.equal(await page.isDisabled("#pm-ok"),true);
  assert.equal(await page.isDisabled("#f-both"),true);
  await page.mouse.click(x-42,y+24);
  await page.locator("#f-limit.populated").waitFor();
  await page.selectOption("#f-endcond","offsetFromSurface");
  assert.equal(await page.inputValue("#f-depth"),"0");
  await number("#f-depth",2);
  assert.equal(await page.isDisabled("#pm-ok"),false);
  await page.selectOption("#f-endcond","upToVertex");
  assert.equal(await page.isDisabled("#f-depth"),true);
  assert.equal(await page.isDisabled("#pm-ok"),true);
  await page.mouse.click(x,y);
  await page.locator("#f-limit.populated").waitFor();
  await marker.waitFor();
  await page.click("#f-clear-limit");
  await marker.waitFor({state:"detached"});
  assert.equal(await page.isDisabled("#pm-ok"),true);
  await page.mouse.click(x,y);
  await page.locator("#f-limit.populated").waitFor();
  const target = (await commit("extrude")).params;
  await marker.waitFor({state:"detached"});
  assert.equal(target.endCondition,"upToVertex");
  assert.match(target.targetFaces[0].topoId,/^vertex:/);
  assert.equal(target.targetFaces[0].point.z,10);
  assert.ok(!target.targetVertex);
  assert.equal(Math.round((await rpc("State")).volume),3090);
  await command("ref:point");
  await page.selectOption("#datum-kind","vertex");
  assert.equal(await page.isDisabled("#pm-ok"),true);
  await page.mouse.click(x,y);
  await page.locator("#pm-ok:enabled").waitFor();
  await page.click("#pm-ok");
  await page.locator("#pm-ok").waitFor({state:"hidden"});
  const linked = (await rpc("State")).datums[0];
  assert.equal(linked.vertexId,target.targetFaces[0].topoId);
  assert.equal(linked.pos.z,10);
  assert.equal(linked.input.kind,"edge");
  assert.ok(!linked.input.targetVertex);
  // Re-select the same named corner from a different projected
  // vertex. This goes through the property panel and a real mouse pick.
  const edge = (await rpc("State")).bodies[0].edgeGroups.find(e => e.curveKind === "line" &&
    e.a.x < -9 && Math.abs(e.a.z-10)<1e-7 && Math.abs(e.b.z-10)<1e-7);
  assert.ok(edge?.topoId);
  await rpc("BeginSketch", "Front");
  const projected = await rpc("ConvertEntities", [{topoId:edge.topoId,endpoint:"start"}], []);
  const entity = projected.sketch.entities[0];
  assert.ok(entity.projection.vertexId);
  assert.notEqual(entity.projection.vertexId,linked.vertexId);
  await open();
  for (const id of ["view:front","view:fit"]) {
    await page.evaluate(id=>window.trigger(id),id);
    await page.waitForSelector("#canvas:not([data-camera-transition])");
  }
  await page.click(`[data-projection-id="${entity.id}"]`);
  await page.click("[data-rebind]");
  const canvas = await page.locator("#canvas").boundingBox();
  await page.mouse.click(canvas.x+canvas.width/2,canvas.y+canvas.height/2);
  const refreshed = await page.waitForFunction(async ({id,vertex})=>{
    const state=await window.mygo.call("Solid.State");
    return state.sketch?.entities?.some(e => e.id===id && e.projection?.vertexId===vertex);
  },{id:entity.id,vertex:linked.vertexId},{polling:200});
  await refreshed.dispose();
  console.log("split draft, rim point, planar and vertex limits, linked vertex and projection rebind");
}

async function diskProfiles() {
  for (const mode of ["circleLens", "circleCrescent"]) {
    await reset();
    await rpc("BeginSketch", "Front");
    await open();
    await page.evaluate(() => window.trigger("sketch:circle"));
    await page.click('[data-sketch-mode="'+mode+'"]');
    await page.locator('[data-sketch-mode="'+mode+'"][aria-pressed="true"]').waitFor();
    const box = await page.locator("#canvas").boundingBox();
    const x = box.x+box.width/2, y = box.y+box.height/2;
    await page.keyboard.down("Control");
    await page.mouse.click(x-72, y);
    await page.mouse.click(x+72, y);
    await page.mouse.move(x, y-96, {steps:3});
    await page.mouse.click(x, y-96);
    await page.keyboard.up("Control");
    await page.waitForFunction(async () => {
      const state = await window.mygo.call("Solid.State");
      return state.sketch?.entities?.length === 2;
    }, null, {polling:250});
    const sketch = (await rpc("State")).sketch;
    const [a,b] = sketch.entities;
    assert.equal(a.kind,"arc");
    assert.equal(b.kind,"arc");
    assert.ok(!a.cw);
    assert.equal(!!b.cw,mode==="circleCrescent");
    assert.equal(sketch.constraints.filter(c=>c.kind==="coincident").length,2);
    assert.equal(sketch.solved,true);
    assert.deepEqual(a.pts[1],b.pts[2]);
    assert.deepEqual(a.pts[2],b.pts[1]);
    assert.equal((await rpc("Undo")).sketch.entities?.length ?? 0,0);
  }
  console.log("two centres and a contact, lens and crescent sketch tools");
}

async function vertexPairAxis() {
  // In both the front and back views a re-entrant corner of the L falls at
  // the centre of the canvas. The two picks must name opposite cap vertices.
  await reset();
  const {sketchId} = await rpc("BeginSketch","Front");
  const loop = [[-10,-10],[10,-10],[10,0],[0,0],[0,10],[-10,10]].map(([x,y])=>({x,y}));
  for (const [i,p] of loop.entries()) await rpc("AddEntity",{kind:"line",pts:[p,loop[(i+1)%loop.length]]});
  await rpc("FinishSketch");
  const initial = await rpc("AddFeature",{kind:"extrude",op:"boss",sketchId,depth:12});
  await open();
  const view = async side => {
    for (const id of ["view:"+side, "view:fit"]) {
      await page.evaluate(id=>window.trigger(id),id);
      await page.waitForSelector("#canvas:not([data-camera-transition])");
    }
  };
  const atCorner = async () => {
    const box = await page.locator("#canvas").boundingBox();
    await page.mouse.click(box.x+box.width/2,box.y+box.height/2);
  };
  await view("front");
  await command("ref:axis");
  await page.selectOption("#ra-axisMethod","vertexPair");
  assert.equal(await page.isDisabled("#pm-ok"),true);
  await atCorner();
  assert.equal(await page.inputValue("#ra-axisVertex"),"1");
  await atCorner();
  await page.locator("#ra-status.error").waitFor();
  assert.equal(await page.isDisabled("#pm-ok"),true);
  await page.selectOption("#ra-axisVertex","1");
  await view("back");
  await atCorner();
  await page.locator("#pm-ok:enabled").waitFor();
  assert.equal((await rpc("State")).revision,initial.revision);
  await page.click("#ra-flip");
  await page.locator("#ra-status").filter({hasText:"(0, 0, 1)"}).waitFor();
  await page.click("#pm-ok");
  await page.locator("#ra-status").waitFor({state:"detached"});
  const saved = await rpc("State");
  const [base,tip] = saved.datums;
  const [axis] = saved.refAxes;
  assert.equal(saved.revision,initial.revision+1);
  assert.equal(base.pos.z,12);
  assert.equal(tip.pos.z,0);
  assert.ok(base.hidden && tip.hidden && base.vertexId !== tip.vertexId);
  assert.equal(axis.input.kind,"pointPair");
  assert.deepEqual(axis.input.pointIds,[base.id,tip.id]);
  assert.equal(axis.dir.z,1);
  const undone = await rpc("Undo");
  assert.equal(undone.datums?.length ?? 0,0);
  assert.equal(undone.refAxes?.length ?? 0,0);
  console.log("linked vertices",base.vertexId,tip.vertexId);
}

async function axesAndPattern() {
  await reset();
  await rpc("SetUnits","mm");
  const sketchId = await rectangle(-4,4);
  let state = await rpc("AddFeature",{kind:"extrude",op:"boss",sketchId,depth:3});
  for (const z of [0,10]) state = await rpc("ApplyDatum",{kind:"xyz",pos:{x:20,y:0,z}},state.docId,state.revision);
  const [a,b] = state.datums;
  await open();
  // Mixed preselection must survive either click order. Deselecting a
  // reference keeps the remaining picks without introducing a default point.
  const selectTree = async (key, add=false) => page.locator('#tree .node[data-key="'+key+'"]').first()
    .click({modifiers:add ? ["Control"] : []});
  await selectTree("refPoint:"+b.id);
  await selectTree("plane:Top",true);
  await command("ref:axis");
  assert.equal(await page.inputValue("#ra-axisMethod"),"pointNormal");
  assert.equal(await page.inputValue("#ra-axisPoint1"),b.id);
  assert.equal(await page.inputValue("#ra-axisPlane1"),"Top");
  await page.click("#pm-cancel");
  await page.locator("#pm-ok").waitFor({state:"hidden"});
  await selectTree("plane:Top");
  await selectTree("refPoint:"+b.id,true);
  await command("ref:plane");
  assert.equal(await page.inputValue("#rp-method"),"parallel");
  assert.equal(await page.inputValue("#rp-base"),"Top");
  assert.equal(await page.inputValue("#rp-pt0"),b.id);
  await page.click("#pm-cancel");
  await page.locator("#pm-ok").waitFor({state:"hidden"});
  await selectTree("refPoint:"+a.id);
  await selectTree("plane:Top",true);
  await selectTree("refPoint:"+b.id,true);
  await selectTree("plane:Top",true);
  await page.keyboard.press("F2");
  await page.locator('#tree .node[data-key="refPoint:'+b.id+'"] input.node-rename').waitFor();
  await page.keyboard.press("Escape");
  await command("ref:axis");
  assert.equal(await page.inputValue("#ra-axisMethod"),"pointPair");
  await page.selectOption("#ra-axisPoint2",a.id);
  await page.locator("#ra-status.error").waitFor();
  assert.equal(await page.isDisabled("#pm-ok"),true);
  assert.equal((await rpc("State")).revision,state.revision);
  await page.selectOption("#ra-axisPoint2",b.id);
  await page.fill("#ra-name","转轴 A");
  await page.locator("#ra-status").filter({hasText:"(0, 0, 1)"}).waitFor();
  await page.click("#pm-ok");
  await page.locator("#ra-status").waitFor({state:"detached"});
  const axis = (await rpc("State")).refAxes[0];
  assert.equal(axis.name,"转轴 A");
  assert.deepEqual(axis.input.pointIds,[a.id,b.id]);

  await command("feature:circular");
  await page.selectOption("#f-cpat-axis",axis.id);
  await page.click('#panel-props [data-axis="z"]');
  assert.equal(await page.inputValue("#f-cpat-axis"),"");
  await page.selectOption("#f-cpat-axis",axis.id);
  await page.fill("#f-count","2");
  await page.fill("#f-angle","90");
  const pattern = await commit("circularPattern");
  assert.equal(pattern.params.axis,axis.id);
  const built = await rpc("State");
  assert.ok(Math.abs(built.volume-192)<1e-5);
  await page.locator('[data-key="feature:'+pattern.id+'"]').first().dispatchEvent("dblclick");
  await page.locator("#f-cpat-axis").waitFor();
  assert.equal(await page.inputValue("#f-cpat-axis"),axis.id);
  await page.click("#pm-cancel");
  await page.locator("#pm-ok").waitFor({state:"hidden"});

  const tree = page.locator('[data-key="refAxis:'+axis.id+'"]').first();
  await tree.click({button:"right"});
  await page.locator(".ctx-item").filter({hasText:"编辑基准轴"}).click();
  await page.locator("#ra-status").filter({hasText:"(0, 0, 1)"}).waitFor();
  assert.equal(await page.inputValue("#ra-axisPoint1"),a.id);
  // A superseded preview must not overwrite direction or unlock OK while a
  // newer edit is pending. Hold the actual RPC response across that edit.
  let resume;
  const pause = new Promise(resolve=>{ resume=resolve; });
  await page.route("**/rpc/Solid.PreviewRefAxis",async route=>{
    const response=await route.fetch();
    await pause;
    await route.fulfill({response});
  },{times:1});
  const request = page.waitForRequest("**/rpc/Solid.PreviewRefAxis");
  await page.selectOption("#ra-axisMethod","pointNormal");
  await request;
  await page.click("#ra-flip");
  assert.equal(await page.isDisabled("#pm-ok"),true);
  resume();
  await page.locator("#ra-status").filter({hasText:"(0, 0, -1)"}).waitFor();
  assert.equal((await rpc("State")).revision,built.revision);
  await page.click("#pm-ok");
  await page.locator("#ra-status").waitFor({state:"detached"});
  const edited = await rpc("State");
  assert.equal(edited.refAxes[0].id,axis.id);
  assert.equal(edited.refAxes[0].input.kind,"pointNormal");
  assert.deepEqual(edited.refAxes[0].input.pointIds,[a.id]);
  assert.equal(edited.refAxes[0].dir.z,-1);
  assert.equal(edited.featureDetails.at(-1).params.axis,axis.id);
  assert.equal(edited.revision,built.revision+1);
  assert.ok(Math.abs(edited.volume-192)<1e-5);
  if (process.env.OPEN_SOLID_OCCT_WORKER) assert.equal(edited.kernel.source,"occt",edited.kernel.reason);
  await tree.dispatchEvent("dblclick");
  await page.selectOption("#ra-axisMethod","twoPlane");
  await page.selectOption("#ra-axisPlane2","Front");
  await page.locator("#ra-status.error").waitFor();
  await page.click("#pm-cancel");
  await page.locator("#ra-status").waitFor({state:"detached"});
  assert.equal((await rpc("State")).revision,edited.revision);
  console.log("linked reference axis",axis.id,"pattern",pattern.id,edited.volume);
}

// Use the actual desktop canvas entry. Only the native widgets are replaced
// with an event sink. All previews and edits run on the ordinary Go service.
async function canvasReferences() {
  await page.goto(url+"/canvas.html",{waitUntil:"domcontentloaded"});
  await page.waitForFunction(()=>window.workspace?.docID && document.documentElement.dataset.boot==="ready");
  const initial = await rpc("State");
  const point = initial.datums[0], axis = initial.refAxes[0];
  const guard = {docID:initial.docId,revision:initial.revision};
  const send = (kind,id,value)=>page.evaluate(a=>window.sendWorkspace(a),{kind,id,value});
  const ready = async () => page.waitForFunction(()=>window.workspace.actions.some(a=>a.id==="ok"));

  await send("manager","config");
  await send("design","set",guard);
  const editor = page.locator('dialog[data-config-editor="set"]');
  // Native unit changes normally invalidate an open travel check. A configuration
  // editor instead owns uncommitted inputs and must block the same event.
  await page.waitForFunction(()=>window.workspace.configLocked);
  await send("units","IPS");
  await editor.locator("[data-search]").fill(point.id+".X");
  await editor.locator(".design-params label:visible input").fill("25");
  await editor.locator("[data-preview]").click();
  const result=editor.locator("[data-trial]");
  await result.waitFor();
  assert.match(await result.innerText(),/192/);
  await editor.locator("[data-cancel]").first().click();
  await page.waitForFunction(()=>!window.workspace.configLocked);
  assert.equal((await rpc("State")).revision,guard.revision);

  await send("activate",axis.id,"refAxis");
  await ready();
  let panel=await page.evaluate(()=>window.workspace);
  assert.equal(panel.fields.axisMethod,"pointNormal");
  assert.equal(panel.fields.axisPoint1,point.id);
  assert.deepEqual(panel.choices.axisPoint1.map(p=>p.id),initial.datums.map(p=>p.id));
  assert.ok(panel.configLocked);
  await send("field","axisMethod","pointPair");
  await page.waitForFunction(()=>window.workspace.fields.axisPoint2);
  await ready();
  assert.match(await page.evaluate(()=>window.workspace.preview),/\(0, 0, 1\)/);
  await send("action","cancel");
  await page.waitForFunction(()=>window.workspace.manager==="tree");
  await send("command","ref:plane");
  await page.waitForFunction(()=>window.workspace.fields.planeMethod==="offset");
  panel=await page.evaluate(()=>window.workspace);
  assert.equal(panel.fields.docId,undefined);
  assert.equal(panel.fields.revision,undefined);
  assert.equal(panel.choices.planeMethod.length,7);
  await send("field","planeMethod","angle");
  await page.waitForFunction(()=>window.workspace.choices?.planeAxis?.length>1);
  await send("field","planeAxis",axis.id);
  await page.waitForFunction(id=>window.workspace.fields.planeAxis===id,axis.id);
  await send("field","planeMethod","parallel");
  await page.waitForFunction(()=>window.workspace.fields.planePoint1==="");
  await send("field","planePoint1",point.id);
  await send("field","planeOffset",6);
  await page.waitForFunction(()=>window.workspace.preview?.includes("(0, 0, 6)"));
  await ready();
  await send("action","ok");
  await page.waitForFunction(rev=>window.workspace.revision===rev,guard.revision+1);
  const created=await rpc("State");
  assert.equal(created.refPlanes[0].input.pointIds[0],point.id);
  assert.equal(created.refPlanes[0].origin.z,6);
  assert.equal(created.refAxes[0].input.kind,"pointNormal");
  await send("units","IPS");
  await page.waitForFunction(rev=>window.workspace.revision===rev,created.revision+1);
  assert.equal((await rpc("State")).units,"in");
  console.log("desktop canvas",axis.id,created.refPlanes[0].id);
}

async function datumLimits() {
  await reset();
  await rpc("SetUnits","in");
  await open();
  await command("ref:point");
  await page.fill("#datum-z","0.5");
  await page.click("#pm-ok");
  await page.locator("#pm-ok").waitFor({state:"hidden"});
  assert.ok(Math.abs((await rpc("State")).datums[0].pos.z-12.7)<1e-8);
  await reset();
  const point = (await rpc("ApplyDatum",{kind:"xyz",pos:{x:0,y:0,z:8}},"",0)).datums[0];
  const frame = (await rpc("ApplyDatum",{kind:"frame",originId:point.id,xRef:"X",yRef:"Y"},"",0)).datums[1];
  await open();
  await command("ref:plane");
  await page.selectOption("#rp-method","parallel");
  await page.selectOption("#rp-pt0",point.id);
  await page.fill("#rp-off","6");
  await page.fill("#rp-cnt","11");
  assert.equal(await page.isDisabled("#pm-ok"),true);
  await page.fill("#rp-cnt","2");
  await page.locator("#rp-status").filter({hasText:"(0, 0, 20)"}).waitFor();
  assert.equal((await rpc("State")).refPlanes?.length || 0,0);
  await page.click("#pm-cancel");
  await page.locator("#rp-status").waitFor({state:"detached"});
  assert.equal((await rpc("State")).refPlanes?.length || 0,0);
  await command("ref:plane");
  await page.selectOption("#rp-method","parallel");
  await page.selectOption("#rp-pt0",point.id);
  await page.fill("#rp-name","限位");
  await page.fill("#rp-off","6");
  await page.locator("#rp-status").filter({hasText:"(0, 0, 14)"}).waitFor();
  await page.click("#pm-ok");
  await page.locator("#rp-status").waitFor({state:"detached"});
  const plane = (await rpc("State")).refPlanes[0];
  assert.equal(plane.name,"限位");
  assert.equal(plane.input.pointIds[0],point.id);
  await rectangle(-5,5);
  await open();
  await command("feature:extrude");
  await page.selectOption("#f-endcond","upToVertex");
  await page.selectOption("#f-limit-datum",point.id);
  const marker = page.locator('[data-extrusion-stop="vertex"]');
  await marker.waitFor();
  await page.selectOption("#f-endcond","upToSurface");
  await marker.waitFor({state:"detached"});
  assert.equal(await page.inputValue("#f-limit-datum"),"");
  assert.equal(await page.isDisabled("#pm-ok"),true);
  await page.selectOption("#f-limit-datum",frame.id);
  await page.selectOption("#f-endcond","offsetFromSurface");
  assert.equal(await page.inputValue("#f-limit-datum"),frame.id);
  await page.selectOption("#f-limit-datum",plane.id);
  await page.fill("#f-depth","2");
  await page.locator("#f-depth").blur();
  const first = await commit("extrude");
  assert.equal(first.params.targetDatumId,plane.id);
  assert.equal(first.params.targetFaces?.length || 0,0);
  const before = await rpc("State");
  assert.ok(Math.abs(before.volume-480)<1e-5);
  await page.locator('[data-key="refPlane:'+plane.id+'"]').first().click({button:"right"});
  await page.locator(".ctx-item").filter({hasText:"编辑基准面"}).click();
  assert.equal(await page.inputValue("#rp-pt0"),point.id);
  assert.equal(await page.inputValue("#rp-off"),"6");
  assert.equal(await page.locator("#rp-cnt").count(),0);
  await page.fill("#rp-off","-12");
  await page.locator("#rp-status.error").waitFor();
  assert.equal(await page.isDisabled("#pm-ok"),true);
  assert.equal((await rpc("State")).revision,before.revision);
  await page.fill("#rp-off","8");
  await page.locator("#rp-status").filter({hasText:"(0, 0, 16)"}).waitFor();
  await page.click("#pm-ok");
  await page.locator("#rp-status").waitFor({state:"detached"});
  const edited = await rpc("State");
  assert.equal(edited.refPlanes[0].id,plane.id);
  assert.equal(edited.kernel.source,"occt");
  assert.ok(Math.abs(edited.volume-560)<1e-5);
  assert.ok(Math.abs((await rpc("Undo")).volume-480)<1e-5);
  await open();
  await page.locator('[data-key="feature:'+before.features[0].id+'"]').first().dispatchEvent("dblclick");
  await page.locator("#f-limit-datum").waitFor();
  assert.equal(await page.inputValue("#f-limit-datum"),plane.id);
  await page.selectOption("#f-endcond","upToVertex");
  await page.selectOption("#f-limit-datum",point.id);
  await page.click("#f-clear-limit");
  assert.equal(await page.isDisabled("#pm-ok"),true);
  await page.selectOption("#f-limit-datum",point.id);
  const after = await commit("extrude");
  assert.equal(after.params.targetDatumId,point.id);
  const linked = await rpc("State");
  assert.ok(Math.abs(linked.volume-320)<1e-5);
  const updated = await rpc("ApplyDatum",{kind:"xyz",id:point.id,pos:{x:17,y:2,z:11}},linked.docId,linked.revision);
  assert.ok(Math.abs(updated.volume-440)<1e-5);
  assert.equal(updated.kernel.source,"occt");
  const undone = await rpc("Undo");
  assert.ok(Math.abs(undone.volume-320)<1e-5);
  console.log("first boss on a datum plane, signed offset, frame and linked point edits");

  await open();
  await page.click('.mtab[data-panel="config"]');
  await page.click('#panel-config [data-action="create"]');
  const dialog = page.locator("dialog.design-dialog");
  const search = dialog.locator("[data-search]");
  const row = dialog.locator(".design-params label:visible input");
  const submit = dialog.locator('[type=submit]');
  await dialog.locator('[name="name"]').fill("按参考点加高");
  await search.fill(point.id + ".z");
  assert.equal(await row.count(),1);
  await row.fill("");
  await search.fill(plane.id + ".offset");
  await search.press("Enter");
  assert.equal(await dialog.isVisible(),true);
  await submit.click();
  assert.equal(await search.inputValue(),"");
  assert.equal((await rpc("State")).revision,undone.revision);
  await search.fill(point.id + ".Z");
  await row.fill("10+2");
  await search.fill(plane.id + ".offset");
  await row.fill("-4");
  await search.fill("10+2");
  assert.equal(await row.inputValue(),"10+2");
  const preview = dialog.locator("[data-preview]");
  const result = dialog.locator("[data-trial]");
  const visibleValue = dialog.locator(".design-params label:visible output");
  await preview.click();
  await result.waitFor();
  assert.match(await result.innerText(),/OCCT/);
  assert.match(await result.locator("[data-trial-volume]").innerText(),/480 mm³/);
  assert.match(await result.locator("[data-trial-delta]").innerText(),/\+160 mm³/);
  assert.equal(await visibleValue.innerText(),"8 → 12 mm");
  await search.fill(plane.id + ".offset");
  assert.equal(await visibleValue.innerText(),"6 → -4 mm");
  assert.equal(await result.isVisible(),true);
  assert.equal((await rpc("State")).revision,undone.revision);
  await row.fill("1/0");
  assert.equal(await result.isVisible(),false);
  assert.equal(await visibleValue.innerText(),"6 mm");
  await preview.click();
  await dialog.locator("[data-preview]:enabled").waitFor();
  assert.ok(await dialog.locator("[role=alert]").innerText());
  assert.equal((await rpc("State")).revision,undone.revision);
  await row.fill("-4");

  // Hold a real reply until the next edit. A stale trial must not replace
  // the edited value, even if the final expression is also valid.
  let resume;
  const pause = new Promise(resolve => { resume=resolve; });
  await page.route("**/rpc/Solid.PreviewConfiguration",async route=>{
    const response=await route.fetch();
    await pause;
    await route.fulfill({response});
  },{times:1});
  await preview.click();
  assert.equal(await submit.isDisabled(),true);
  await row.fill("-3");
  resume();
  await dialog.locator("[data-preview]:enabled").waitFor();
  assert.equal(await result.isVisible(),false);
  assert.equal(await row.inputValue(),"-3");
  await row.fill("-4");
  await submit.click();
  await dialog.waitFor({state:"detached"});
  const configured = await rpc("State");
  assert.ok(Math.abs(configured.volume-480)<1e-5);
  assert.equal(configured.refPlanes[0].origin.z,8);
  assert.equal(configured.kernel.source,"occt");
  assert.equal(configured.revision,undone.revision+1);
  await page.click('#panel-config [data-action="import_csv"]');
  await preview.click();
  await result.waitFor();
  assert.match(await result.innerText(),/按参考点加高/);
  await dialog.locator("[data-cancel]").first().click();
  assert.equal((await rpc("State")).revision,configured.revision);
  await page.click('#panel-config [data-action="set"]');
  await dialog.locator("[data-driven]").check();
  assert.equal(await row.count(),1);
  assert.equal(await row.inputValue(),"10+2");
  await dialog.locator("[data-cancel]").first().click();
  await page.click('#panel-config [data-config="0"]');
  await page.locator('#panel-config [data-config="0"][aria-pressed="true"]').waitFor();
  assert.ok(Math.abs((await rpc("State")).volume-320)<1e-5);
  console.log("filtered design table, equation and signed offset, configuration activation");
}

try {
  await diskProfiles();
  await datumLimits();
  await vertexPairAxis();
  await axesAndPattern();
  await canvasReferences();
  await extrusionLimits();
  // The same non-construction line can split a disk and define the
  // revolution axis. Commit must keep the original axis and the picked half.
  {
    await reset();
    const {sketchId} = await rpc("BeginSketch", "Front");
    await rpc("AddEntity", {kind:"circle", pts:[{x:3,y:7}], radius:5});
    await rpc("AddEntity", {kind:"line", pts:[{x:-13,y:-5},{x:19,y:19}]});
    await rpc("FinishSketch");
    const sk = (await rpc("State")).sketches.find(s=>s.id===sketchId);
    const axis = sk.entities.find(e=>e.kind==="line").id;
    assert.equal(sk.contours.length,2);
    await open();
    await command("feature:revolve");
    await page.selectOption("#f-axis-line",axis);
    const choices = page.locator("[data-region]");
    assert.equal(await choices.count(),2);
    await choices.first().uncheck();
    await page.click("#f-regions-auto");
    assert.equal(await page.locator("[data-region]:checked").count(),2);
    await choices.last().uncheck();
    const feature = await commit("revolve");
    assert.deepEqual(feature.params.contourIds,[sk.contours[0].id]);
    assert.equal(feature.params.axisEntityId,axis);
    const {kernel} = await rpc("State");
    assert.equal(kernel.source, "occt", kernel.reason);
    assert.ok(Math.abs(kernel.metrics.volume - 4*Math.PI*125/3) < 1e-5, "unexpected spherical volume "+kernel.metrics.volume);
  }
  // Changing the selected side of a secant is a model edit, even when
  // a complete turn generates the same ellipsoid on both sides.
  {
    await reset();
    const {sketchId} = await rpc("BeginSketch", "Front");
    await rpc("AddEntity", {kind:"ellipse",pts:[{x:4,y:2}],rx:5,ry:3});
    await rpc("AddEntity", {kind:"line",pts:[{x:-3,y:2},{x:12,y:2}]});
    await rpc("FinishSketch");
    const sk = (await rpc("State")).sketches.find(s=>s.id===sketchId);
    const axis = sk.entities.find(e=>e.kind==="line").id;
    assert.equal(sk.contours.length,2);
    await open();
    await command("feature:revolve");
    await page.selectOption("#f-axis-line",axis);
    await page.locator("[data-region]").last().uncheck();
    const turn = await commit("revolve");
    const check = (state,index) => {
      const f = state.featureDetails.at(-1);
      assert.equal(f.id,turn.id);
      assert.equal(f.params.axisEntityId,axis);
      assert.deepEqual(f.params.contourIds,[sk.contours[index].id]);
      assert.equal(state.kernel.source,"occt",state.kernel.reason);
      assert.equal(state.kernel.metrics.solids,1);
      assert.ok(Math.abs(state.kernel.metrics.volume-60*Math.PI)<1e-5);
    };
    check(await rpc("State"),0);
    await page.locator('[data-key="feature:'+turn.id+'"]').first().dispatchEvent("dblclick");
    await page.locator("#pm-ok").waitFor();
    await page.locator("[data-region]").last().check();
    await page.locator("[data-region]").first().uncheck();
    await commit("revolve");
    check(await rpc("State"),1);
    check(await rpc("Undo"),0);
    check(await rpc("Redo"),1);
  }
  // Delay a real kernel reply across a panel change. Then make two
  // additive picks and accept before the first result has been delivered.
  {
    await reset();
    await rpc("BeginSketch","Front");
    await rpc("AddEntity",{kind:"circle",pts:[{x:0,y:0}],radius:25});
    await rpc("AddEntity",{kind:"line",pts:[{x:-30,y:0},{x:30,y:0}]});
    await rpc("FinishSketch");
    await open();
    await page.evaluate(() => {
      const original = window.mygo.callWith;
      window.profileReplies = [];
      window.mygo.callWith = async (method,args,opts) => {
        const result = await original(method,args,opts);
        if (method === "Solid.PickProfileAt") {
          window.profileReplies.push(result);
          if (window.holdPick) {
            window.holdPick = false;
            await new Promise(resolve => {window.releasePick = resolve;});
          }
        }
        return result;
      };
    });
    await command("feature:extrude");
    await page.evaluate(()=>window.trigger("view:front"));
    await page.waitForSelector("#canvas:not([data-camera-transition])");
    await page.evaluate(()=>window.trigger("view:fit"));
    await page.waitForSelector("#canvas:not([data-camera-transition])");
    const b = await page.locator("#canvas").boundingBox();
    const x=b.x+b.width/2+7, y=b.y+b.height/2;
    const pick = async () => {
      await page.evaluate(()=>{window.holdPick=true;window.releasePick=undefined;});
      await page.mouse.click(x,y-32);
      await page.waitForFunction(()=>!!window.releasePick);
      assert.ok(await page.evaluate(()=>window.profileReplies.at(-1)));
    };
    await pick();
    await page.click("#pm-cancel");
    await command("feature:extrude");
    await page.evaluate(()=>window.releasePick());
    await page.evaluate(()=>new Promise(requestAnimationFrame));
    assert.equal(await page.locator("[data-region]:checked").count(),2);
    await pick();
    await page.fill("#f-depth", "13");
    await page.locator("#f-depth").blur();
    await page.keyboard.down("Control");
    await page.mouse.click(x,y+32);
    await page.keyboard.up("Control");
    await page.click("#pm-ok");
    assert.equal(await page.locator("#pm-ok").count(),1);
    await page.evaluate(()=>window.releasePick());
    await page.locator("#pm-ok").waitFor({state:"hidden"});
    const replies = await page.evaluate(()=>window.profileReplies.slice(1));
    const state = await rpc("State");
    assert.equal(new Set(replies).size,2);
    assert.ok(replies.every(id=>id.includes("/trim/")));
    assert.equal(state.featureDetails.at(-1).params.depth,13);
    assert.deepEqual(state.featureDetails.at(-1).params.contourIds,replies);
    console.log("ordered profile picks",replies.length);
  }
  // A manual world point must pass unchanged through preview, commit and
  // editing. Its projection onto the point sketch skips the first instance.
  {
    await reset();
    const base = await rectangle(-4,4);
    const stock = await rpc("AddFeature",{kind:"extrude",op:"boss",sketchId:base,depth:8});
    const {sketchId} = await rpc("BeginSketch","Front");
    for (const p of [{x:3,y:-5},{x:25,y:8}]) {
      await rpc("AddEntity",{kind:"point",pts:[p]});
    }
    await rpc("FinishSketch");
    await open();
    await command("feature:sketchPattern");
    await page.selectOption("#adv-sketch",sketchId);
    await page.selectOption("#adv-src",stock.features[0].id);
    await page.check("#adv-custom-origin");
    await page.fill("#adv-origin-x","");
    await page.locator("#pm-error").filter({hasText:"定位点"}).waitFor();
    await page.fill("#adv-origin-x","3");
    await page.fill("#adv-origin-y","-5");
    const pending = page.waitForRequest(r => r.url().endsWith("/rpc/Solid.PreviewFeature") &&
      r.postDataJSON()[0].patternOrigin?.z === 7);
    await page.fill("#adv-origin-z","7");
    const origin = {x:3,y:-5,z:7};
    assert.deepEqual((await pending).postDataJSON()[0].patternOrigin,origin);
    const result = await commit("sketchPattern");
    assert.deepEqual(result.params.patternOrigin,origin);
    assert.equal((await rpc("State")).bodies.length,2);
    await page.locator('[data-key="feature:'+result.id+'"]').first().dispatchEvent("dblclick");
    await page.locator("#adv-origin-y").waitFor();
    assert.equal(await page.inputValue("#adv-origin-y"),"-5");
    await page.uncheck("#adv-custom-origin");
    assert.equal((await commit("sketchPattern")).params.patternOrigin,undefined);
    assert.equal((await rpc("State")).bodies.length,3);
  }

  await reset();
  const a = await rectangle(-4,0);
  const b = await rectangle(0,4);
  await open();
  await command("surface:fill");
  assert.equal((await commit("surfaceFill")).params.sketchId,a);
  await command("surface:fill");
  await page.selectOption("#sf-sketch",b);
  assert.equal((await commit("surfaceFill")).params.sketchId,b);
  await command("surface:knit");
  await page.locator("[data-knit]").first().uncheck();
  await page.locator("#pm-error").waitFor();
  await page.locator("[data-knit]").first().check();
  const knit = await commit("surfaceKnit");
  assert.equal(knit.params.surfaceIds.length,2);
  const knittedState = await rpc("State");
  assert.equal(knittedState.surfaces.length,1);
  if (process.env.OPEN_SOLID_OCCT_WORKER) {
    assert.equal(knittedState.kernel?.source,"occt",knittedState.kernel?.reason);
    assert.equal(knittedState.kernel.metrics.solids,0);
    assert.equal(knittedState.kernel.metrics.shells,1);
    assert.equal(knittedState.kernel.metrics.surfaceFaces,2);
    assert.ok(Math.abs(knittedState.kernel.metrics.surfaceArea-32)<1e-7);
  }
  await page.locator('[data-key="feature:'+knit.id+'"]').first().dispatchEvent("dblclick");
  await page.locator("#pm-ok").waitFor();
  assert.equal(await page.locator("[data-knit]:checked").count(),2);
  await page.click("#pm-cancel");

  if (process.env.OPEN_SOLID_OCCT_WORKER) {
    await reset();
    const circle = async plane => {
      const {sketchId} = await rpc("BeginSketch",plane);
      await rpc("AddEntity",{kind:"circle",pts:[{x:0,y:0}],radius:8});
      await rpc("FinishSketch");
      return sketchId;
    };
    const base = await circle("Front");
    const raised = (await rpc("AddRefPlane",{kind:"offset",base:"Front",offset:10})).refPlanes[0].id;
    const cap = await circle(raised);
    await rpc("AddFeature",{kind:"surfaceExtrude",op:"surface",sketchId:base,depth:10});
    await rpc("AddFeature",{kind:"surfaceFill",op:"surface",sketchId:base});
    await rpc("AddFeature",{kind:"surfaceFill",op:"surface",sketchId:cap});
    await open();
    await command("surface:knit");
    assert.ok(await page.locator("#sf-knit-solid").isDisabled());
    await page.click("#pm-cancel");
    await page.evaluate(()=>window.trigger("requireExact"));
    await page.locator("#stat-exact").filter({hasText:"严格 B-Rep"}).waitFor();
    await command("surface:knit");
    assert.equal(await page.locator("#sf-knit-solid").isChecked(),false);
    // Live preview must report the missing cap without committing anything.
    assert.equal(await page.locator("[data-knit]:checked").count(),2);
    await page.locator("#sf-knit-solid").check();
    await page.locator("#pm-error").filter({hasText:"开放边界"}).waitFor();
    assert.equal((await rpc("State")).surfaces.length,3);
    const missing = await page.locator("[data-knit]:not(:checked)").getAttribute("data-knit");
    await page.locator("[data-knit="+JSON.stringify(missing)+"]").check();
    const solidKnit = await commit("surfaceKnit");
    assert.equal(solidKnit.params.op,"boss");
    const result = await rpc("State");
    assert.equal(result.bodies.length,1);
    assert.equal(result.surfaces?.length || 0,0);
    assert.equal(result.kernel?.source,"occt",result.kernel?.reason);
    assert.equal(result.kernel.metrics.solids,1);
    assert.ok(Math.abs(result.kernel.metrics.volume - 640*Math.PI)<1e-6);
    await page.locator("#stat-volume").filter({hasText:"2010.62"}).waitFor();
    await page.locator('[data-key="feature:'+solidKnit.id+'"]').first().dispatchEvent("dblclick");
    await page.locator("#pm-ok").waitFor();
    assert.ok(await page.locator("#sf-knit-solid").isChecked());
    assert.equal(await page.locator("[data-knit]:checked").count(),3);
    await page.click("#pm-cancel");

    await rpc("Undo");
    await open();
    await command("surface:knit");
    const openGroup = await commit("surfaceKnit");
    assert.equal(openGroup.params.op,"surface");
    const openState = await rpc("State");
    assert.equal(openState.surfaces.length,2);
    assert.equal(openState.kernel.metrics.solids,0);
    await command("surface:knit");
    assert.equal(await page.locator("[data-knit]:checked").count(),2);
    await page.locator("#sf-knit-solid").check();
    const staged = await commit("surfaceKnit");
    assert.ok(staged.params.surfaceIds.includes(openGroup.id));
    const stagedState = await rpc("State");
    assert.equal(stagedState.kernel?.source,"occt",stagedState.kernel?.reason);
    assert.equal(stagedState.kernel.metrics.solids,1);
    assert.equal(stagedState.surfaces?.length || 0,0);
    assert.ok(Math.abs(stagedState.kernel.metrics.volume - 640*Math.PI)<1e-6);
  }

  await reset();
  const pts = [{x:0,y:0},{x:20,y:0},{x:20,y:10},{x:0,y:10}];
  for (let i=0;i<4;i++) await line("Front",pts[i],pts[(i+1)%4]);
  await open();
  await command("surface:boundary");
  await page.locator('[data-order="down"]').first().click();
  await page.locator("#pm-error").waitFor();
  await page.locator('[data-order="down"]').first().click();
  assert.equal((await commit("surfaceBoundary")).params.profileSketchIds.length,4);

  await reset();
  const offset = (await rpc("AddRefPlane",{kind:"offset",base:"Front",offset:25})).refPlanes[0].id;
  for (const [plane,radius] of [["Front",10],[offset,5]]) {
    await rpc("BeginSketch",plane);
    await rpc("AddEntity",{kind:"circle",pts:[{x:0,y:0}],radius});
    await rpc("FinishSketch");
  }
  await open();
  await command("surface:blend");
  assert.equal(await page.inputValue("#sf-continuity"),"G2");
  await page.selectOption("#sf-continuity","G1");
  const blend = await commit("surfaceBlend");
  assert.equal(blend.params.continuity,"G1");
  await command("surface:blend");
  await page.selectOption("#sf-continuity","custom");
  await page.selectOption("#sf-cont-0","G1");
  await page.fill("#sf-gain-0","1.25");
  const custom = await commit("surfaceBlend");
  assert.equal(custom.params.continuity,undefined);
  assert.deepEqual(custom.params.blendEnds.map(e=>[e.continuity,e.gain||1]),[["G1",1.25],["G2",1]]);
  await command("feature:loft");
  await page.selectOption("#sf-loft","smooth");
  await page.selectOption("#sf-end","curvature");
  assert.equal((await commit("loft")).params.loftContinuity,"curvature");
  if (process.env.OPEN_SOLID_OCCT_WORKER) {
    // Verify the loft alone after removing the independent blend sheet.
    const solid = await rpc("DeleteFeature",blend.id);
    assert.equal(solid.kernel?.source,"occt",solid.kernel?.reason);
    assert.ok(Math.abs(solid.kernel.metrics.volume - 25*Math.PI*(50+25*181/462))<1e-5);
    await open();
    await page.locator("#stat-volume").filter({hasText:"4696.24"}).waitFor({state:"attached"});
  }

  await reset();
  await rectangle(-2,2);
  await line("Top",{x:0,y:0},{x:0,y:-30});
  await open();
  await command("feature:sweep");
  await page.fill("#adv-end-scale","0");
  await page.locator("#pm-error").waitFor();
  await page.fill("#adv-end-scale","2");
  await page.fill("#adv-twist","180");
  await page.locator("#adv-twist").blur();
  const sweep = await commit("sweep");
  assert.equal(sweep.params.endScale,2);
  assert.equal(sweep.params.twistDeg,180);
  assert.ok(Math.abs((await rpc("State")).volume-1120)<1);
  if (process.env.OPEN_SOLID_OCCT_WORKER) {
    const twist = await rpc("State");
    assert.equal(twist.kernel?.source,"occt",twist.kernel?.reason);
    assert.ok(Math.abs(twist.kernel.metrics.volume-1120)<1e-4);
    await rpc("Undo");
    await open();
    await command("feature:sweep");
    await page.fill("#adv-end-scale","2");
    await page.locator("#adv-end-scale").blur();
    await commit("sweep");
    const state = await rpc("State");
    assert.equal(state.kernel?.source,"occt",state.kernel?.reason);
    assert.equal(state.kernel.metrics.planes,6);
    assert.ok(Math.abs(state.kernel.metrics.volume-1120)<1e-6);
    await page.locator("#stat-volume").filter({hasText:"1120.00"}).waitFor({state:"attached"});
  }
  await reset();
  const {sketchId} = await rpc("BeginSketch","Front");
  await rpc("AddRectangle",{x:-20,y:-15},{x:20,y:15});
  await rpc("FinishSketch");
  const part = await rpc("AddFeature",{kind:"extrude",op:"boss",sketchId,depth:20});
  const body = part.bodies[0];
  const frontView = async () => {
    await open();
    await page.evaluate(()=>window.trigger("view:front"));
    await page.waitForSelector("#canvas:not([data-camera-transition])");
    await page.evaluate(()=>window.trigger("view:fit"));
    await page.waitForSelector("#canvas:not([data-camera-transition])");
    const bb = await page.locator("#canvas").boundingBox();
    return {x:bb.x+bb.width/2,y:bb.y+bb.height/2,scale:Math.min(bb.width/40,bb.height/30)/1.28};
  };
  const front = await frontView();
  await command("feature:fillet");
  await page.waitForTimeout(900);
  await page.mouse.click(front.x+24,front.y-15*front.scale);
  await page.waitForTimeout(450);
  assert.equal(await page.locator('[data-slot="edges"] .pm-chip').count(),1);
  await page.click('[data-ft="variable"]');
  await page.selectOption("#adv-stations","4");
  await page.fill("#adv-radius-1","1.5");
  await page.fill("#adv-radius-2","1.25");
  await page.click("#adv-reverse");
  const fillet = await commit("fillet");
  assert.deepEqual(fillet.params.radiusStations,[1,1.25,1.5,2]);
  assert.ok(fillet.params.edges[0].topoId);
  if (process.env.OPEN_SOLID_OCCT_WORKER) {
    const state = await rpc("State");
    assert.equal(state.kernel?.source,"occt",state.kernel?.reason);
    assert.equal(state.kernel.metrics.planes,6);
    assert.equal(state.kernel.metrics.faces,7);
    assert.ok(state.kernel.metrics.volume < 24000);
    await page.locator("#stat-volume").filter({hasText:state.kernel.metrics.volume.toFixed(2)}).waitFor({state:"attached"});
  }
  await rpc("Undo");
  const top = body.faceGroups.find(g=>g.normal.z>0.9).topoId;
  const bottom = body.faceGroups.find(g=>g.normal.z< -0.9).topoId;
  const {x,y} = await frontView();
  await command("feature:shell");
  await page.mouse.click(x+25,y-20);
  await page.waitForTimeout(450);
  assert.equal(await page.locator('[data-slot="faces"] .pm-chip').count(),1);
  await page.click('[data-slot="walls"]');
  await page.evaluate(()=>window.trigger("view:back"));
  await page.waitForSelector("#canvas:not([data-camera-transition])");
  await page.mouse.click(x+25,y-20);
  await page.waitForTimeout(450);
  await page.fill("#wall-0","4");
  const shell = await commit("shell");
  assert.equal(shell.params.faces[0].topoId,top);
  assert.deepEqual(shell.params.faceThickness,{[bottom]:4});
  const state = await rpc("State");
  assert.equal(Math.round(state.volume),24000-36*26*16);
  if (process.env.OPEN_SOLID_OCCT_WORKER) {
    assert.equal(state.kernel?.source,"occt",state.kernel?.reason);
    assert.equal(state.kernel.metrics.planes,11);
    await page.locator("#stat-volume").filter({hasText:"9024.00"}).waitFor({state:"attached"});
  }
  assert.deepEqual(errors,[]);
} catch (error) {
  console.error(errors,await page.locator("#panel-props,#toast").allTextContents(),
    await page.evaluate(()=>({boot:document.documentElement.dataset.boot,renderer:document.querySelector("#canvas")?.dataset.renderer})));
  throw error;
} finally {
  await browser.close();
}

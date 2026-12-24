// Run with bun tests/drawing-performance.mjs [local DrawingSheetView JSON]
import { chromium } from 'playwright-core';
import assert from 'node:assert/strict';

const bundle = await Bun.build({ entrypoints: ['./src/drawing_canvas.ts'], target: 'browser', plugins: [{
  name: 'ui-first', setup(build) {
    build.onLoad({filter:/drawing_canvas\.ts$/}, async ({path}) => ({
      contents:`import './ui';\n${await Bun.file(path).text()}`,loader:'ts',
    }));
  },
}] });
if (!bundle.success) throw new AggregateError(bundle.logs);
const browser = await chromium.launch({executablePath: process.env.OPEN_SOLID_CHROME});
try {
  const page = await browser.newPage({ viewport: {width: 1400, height: 940} });
  await page.route('http://localhost/**', async route => {
    const url = new URL(route.request().url());
    if (url.pathname === '/canvas.js') return route.fulfill({contentType:'text/javascript', body:await bundle.outputs[0].text()});
    if (url.pathname === '/sheet') return route.fulfill({contentType:'application/json', path:process.argv[2]});
    await route.fulfill({contentType:'text/html', body:'<div id="stage" style="height:900px"></div>'});
  });
  await page.goto('http://localhost/');
  const result = await page.evaluate(async (custom) => {
    const {DrawingCanvas} = await import('/canvas.js');
    const stage = document.getElementById('stage');
    const sheet = custom ? await (await fetch('/sheet')).json() : {
      width:420,height:297,activeSheetId:'sh',frame:{border:{},title:{}},
      bomTables:[{id:'bom',pos:{x:240,y:140}}],
      bomLayouts:{bom:{width:60,height:24,headerHeight:8}},
      balloons:[{id:'item',itemNo:1,anchor:{x:70,y:80},elbow:{x:90,y:100},textPos:{x:110,y:100}}],
      views:[{view:{id:'v',pos:{x:80,y:80},displayStyle:'shadedEdges',showLabel:true,name:'View'},
        projected:{boundsMin:{x:60,y:60},boundsMax:{x:100,y:100},
          shadedPaths:Array.from({length:5000},(_,i)=>({fill:i%2?'#667788':'#8899aa',path:`M${60+i%100*.4} ${197+Math.floor(i/100)*.8}l.4 0l0 .8Z`})),
          visibleLines:[{a:{x:60,y:60},b:{x:100,y:100}}]}}],
    };
    const commits = [];
    const canvas = new DrawingCanvas(stage,{onMoveView:(id,pos)=>commits.push({id,pos})});
    const render = () => {canvas.setSheet(sheet);canvas.setTool('select');canvas.setSelected(null,null)};
    const frame = () => new Promise(resolve=>requestAnimationFrame(resolve));
    const start = performance.now();
    render();
    const init = performance.now()-start;
    await frame();await frame();
    const svg = stage.querySelector('svg');
    const target = () => [...stage.querySelectorAll('.drw-view-frame')].at(-1);
    const original = target();
    const group = original.parentNode;
    const {x,y} = original.getBoundingClientRect();
    const event = (el,type,i=0) => el.dispatchEvent(new PointerEvent(type,{bubbles:true,clientX:x+5+i,clientY:y+5,pointerId:10}));
    const begin = performance.now();
    event(target(),'pointermove');
    const hovered = group.classList.contains('hovered');
    event(target(),'pointerdown');
    const selected = group.classList.contains('selected');
    for(let i=1;i<=6;i++) event(svg,'pointermove',i*5);
    const drag = performance.now()-begin;
    const translated = target().parentNode.hasAttribute('transform');
    event(svg,'pointercancel');
    const reset = !target().parentNode.hasAttribute('transform') && !commits.length;
    event(target(),'pointerdown');event(svg,'pointermove',30);event(svg,'pointerup',30);
    canvas.restoreMove(sheet,sheet.views.at(-1).view.id);
    const restored = !group.hasAttribute('transform');
    render();
    if (!custom) {
      const bom = () => stage.querySelector('.drw-bom');
      const leader = () => stage.querySelector('.drw-balloon polyline');
      const points = () => leader().getAttribute('points');
      event(bom(),'pointerdown');
      event(svg,'pointermove',30);
      if (!bom().hasAttribute('transform')) throw new Error('Missing BOM drag preview');
      event(svg,'pointercancel');
      if (bom().hasAttribute('transform')) throw new Error('BOM drag not cancelled');
      const before = points();
      event(leader(),'pointerdown');
      event(svg,'pointermove',30);
      if (before === points() || before.split(' ')[0] !== points().split(' ')[0]) throw new Error('Invalid balloon leader preview');
      event(svg,'pointercancel');
      if (before !== points()) throw new Error('Balloon drag not cancelled');
    }
    const stable = target()===original && group.isConnected;
    const times=[];
    for(let i=0;i<10;i++) {
      const t=performance.now();
      canvas.zoomIn();
      await frame();
      times.push(performance.now()-t);
    }
    const nodes=stage.querySelectorAll('*').length;
    const raster = stage.querySelectorAll('.drw-view image.drw-shaded').length;
    const expectedRaster = sheet.views.filter(v=>v.projected.shadedPng).length;
    canvas.setSheet({...sheet,activeSheetId:'new-sheet',views:[]});
    const switched = !group.isConnected && !target();
    canvas.dispose();
    return {init,drag,zoomMedian: times.sort((a,b)=>a-b)[5],nodes,stable,translated,reset,hovered,selected,restored,switched,raster,expectedRaster,commits,view:sheet.views.at(-1).view.id};
  }, !!process.argv[2]);
  console.log(result);
  assert.ok(result.stable && result.translated && result.reset);
  assert.ok(result.hovered && result.selected && result.restored && result.switched);
  assert.equal(result.raster,result.expectedRaster);
  assert.equal(result.commits.length,1);
  assert.equal(result.commits[0].id,result.view);
} finally { await browser.close(); }

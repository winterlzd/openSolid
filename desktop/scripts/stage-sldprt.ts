// Package one fixed, offline reader beside this host's OCCT worker. The
// desktop app never runs a system Javascript executable or a user script.
import { copyFileSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";

const host = process.platform === "win32" ? "windows" : process.platform;
const root = resolve(import.meta.dir, "..");
const src = join(root, "integrations/sldprt");
const outdir = join(root, "build/exchange/sldprt");

export async function bundleReader() {
  const build = await Bun.build({
    entrypoints: [join(src, "reader.js")], target: "browser", format: "iife", outdir,
    plugins: [{ name: "offline-inflate", setup(b) {
      // Reuse the pinned writer's edge and face caches for open shells too.
      // A mixed STEP transfer uses a generic shape representation.
      b.onLoad({ filter: /[\\/]sldprt[\\/]src[\\/]step[\\/]write\.js$/ }, args => {
        const source = readFileSync(args.path, "utf8");
        const body = "for(const b of M.bodies){";
        const rep = "emit('ADVANCED_BREP_SHAPE_REPRESENTATION('";
        if (![body, rep].every(s => source.split(s).length === 2)) throw new Error("STEP 曲面写入接口已变化");
        return { loader: "js", contents: source.replace(body, `${body}
          if (b.type === 'sheet' && opts.surfaceFaces) {
            const shells = b.regions[0].shells.map(sh => emit("OPEN_SHELL('',"+list(shellFaces(sh,false))+')'));
            items.push(emit("SHELL_BASED_SURFACE_MODEL('',"+list(shells)+')'));
            continue;
          }`).replace(rep, "emit((opts.surfaceFaces?'SHAPE_REPRESENTATION(':'ADVANCED_BREP_SHAPE_REPRESENTATION(')") };
      });
      // Reuse one parsed STEP table across all solids. Select each shell
      // explicitly instead of the upstream single-solid convenience lookup.
      b.onLoad({ filter: /[\\/]sldprt[\\/]src[\\/]step[\\/]read\.js$/ }, args => {
        const source = readFileSync(args.path, "utf8");
        const start = "function readBrep(text){\n  const E=parse(text);";
        const bodies = "const bodies=[...E.entries()].filter(([,e])=>e.type==='MANIFOLD_SOLID_BREP');";
        const fallback = "throw Error('STEP: unsupported surface '+t);";
        const shell = "if(shell.type!=='CLOSED_SHELL')";
        if (![start, bodies, fallback, shell].every(s => source.split(s).length === 2)) throw new Error("STEP 实体读取接口已变化");
        return { loader: "js", contents: source.replace(start, "function readBrep(E,selected,extraSurface){")
          .replace(bodies, "const bodies=[[0,selected]];")
          .replace(shell, "if(shell.type!==(selected.sheet?'OPEN_SHELL':'CLOSED_SHELL'))")
          .replace(fallback, "return extraSurface(e, {get,curve,surface,pt,dir,L});") };
      });
      b.onResolve({ filter: /^opensolid-spline-eval$/ }, () => ({ path: join(src,"spline-eval.js") }));
      b.onResolve({ filter: /^opensolid-bicubic$/ }, () => ({ path: join(src,"bicubic.js") }));
      b.onResolve({ filter: /^opensolid-curve-seed$/ }, () => ({ path: join(src,"curve-seed.js") }));
      b.onResolve({ filter: /^opensolid-surface-grid$/ }, () => ({ path: join(src,"surface-grid.js") }));
      b.onLoad({ filter: /[\\/]sldprt[\\/]src[\\/]geom[\\/]eval\.js$/ }, args => {
        const source = readFileSync(args.path,"utf8");
        const core = "function bsplineSurface(s,u,v){";
        const grid = "const G=Math.max(24,nu*4),H=Math.max(24,nv*4),top=[];";
        const curve = "function bsplineCurve(c,t){";
        const surface = "function bsplineCore(s,u,v){";
        const seed = "let best={t:a,d:Infinity};\n  for(let i=0;i<=N;i++)";
        if (![core,grid,curve,surface,seed].every(s => source.split(s).length === 2)) throw new Error("SLDPRT 样条曲面接口已变化");
        // Retain the same eight seeds and all subsequent Newton iterations.
        return { loader: "js", contents: source.replace(core, `const {bicubic} = require('opensolid-bicubic');
          const {projectionGrid,gridSeeds} = require('opensolid-surface-grid');
          const {evaluateCurve,evaluateSurface} = require('opensolid-spline-eval');
          const {curveSeed} = require('opensolid-curve-seed');
          ${core} const patch = bicubic(s,u,v); if (patch) return patch;`)
          .replace(seed, `const coarse=curveSeed(c,p,a,b,N,span,basisFuns);
          let best=coarse||{t:a,d:Infinity};
          if (!coarse) for(let i=0;i<=N;i++)`)
          .replace(curve, `${curve} if(c.degree<=32) return evaluateCurve(c,t,span);`)
          .replace(surface, `${surface} if(s.du<=32 && s.dv<=32) return evaluateSurface(s,u,v,span);`)
          .replace(grid, `${grid} const xyz=projectionGrid(s,G,H,bsplineSurface);
            if (xyz) gridSeeds(s,G,H,xyz,p,top); else`) };
      });
      // A seam vertex on a closed spline projects to both ends of its
      // domain. Resolve this tie before testing the edge's travel direction.
      b.onLoad({ filter: /[\\/]sldprt[\\/]src[\\/]brep[\\/]procedural\.js$/ }, args => {
        const source = readFileSync(args.path,"utf8");
        const anchor = "let t0=a.t,t1=b.t;";
        if (source.split(anchor).length !== 2) throw new Error("SLDPRT 曲线端点接口已变化");
        return {loader:"js", contents:source.replace(anchor, `${anchor}
          if (c.type==='bspline' && c.closed && e.v[0]!==e.v[1] && (t1>t0)!==same) {
            const [lo,hi]=G.curveRange(c), start=same?lo:hi, end=same?hi:lo;
            if (G.dist(G.curvePoint(c,start),p0)<=1e-11) t0=start;
            if (G.dist(G.curvePoint(c,end),p1)<=1e-11) t1=end;
          }`)};
      });
      // Adapt the pinned fitter in memory. Fail on upstream drift.
      b.onLoad({ filter: /[\\/]sldprt[\\/]src[\\/]brep[\\/]fit\.js$/ }, args => {
        let source = readFileSync(args.path, "utf8");
        const patch = (needle: string, replacement: string) => {
          if (source.split(needle).length !== 2) throw new Error("SLDPRT 圆角采样接口已变化");
          source = source.replace(needle,replacement);
        };
        patch("sweptPlaneEdge(e,c,p0,p1)||intersectionEdge(e,c,p0,p1,tol)",
          "sweptPlaneEdge(e,c,p0,p1)||G.fitIntersection(e,c,p0,p1,tol,intersectionEdge)");
        patch("nearestParam(sp,x,ref===undefined?G.curveProject(sp,x).t:ref)",
          "G.localSpineParam(sp,x,ref===undefined?G.curveProject(sp,x).t:ref,nearestParam)");
        // Replace both error passes. Keep nearestParam itself for the
        // general spine projection fallback outside these fits.
        const station = "const u=nearestParam(curve,q,";
        if (source.split(station).length !== 3) throw new Error("SLDPRT 拟合投影接口已变化");
        source = source.replaceAll(station,"const u=G.fitParameter(curve,q,");
        patch("let segs=1;", `const full = !lim.length && G.fullBlendRange(sp,face,N.edges);
          if (full) [t0,t1] = full;
          let segs=1;`);
        // Start with four subintervals per supplied offset chart chord.
        // Both adaptive refinement passes and their error thresholds stay
        // intact. Keep the original sampling on arbitrary intersection edges.
        patch("poly=[A],n=16;", `poly=[A],n=(S1.type==='offset'||S2.type==='offset') && chart.length>=4 ? 4 : 16;`);
        patch("function footOn(s,p,cache){", `function footOn(s,p,cache){
          if (s.type==="offset" || s.type==="spun") {
            const foot=G.spunFoot(s,p,cache);
            if (foot) return foot;
          }`);
        patch("const A=c.start.p,B=c.end.p,cd=sub(c.chart[1],c.chart[0]);",
          `out=G.fitSpunSpine(c,tol/10,limit=>{
            const A=c.start.p,B=c.end.p,cd=sub(c.chart[1],c.chart[0]);`);
        patch("fitPoints(fn,ss,tol/10,{fixed:poly});out={curve:r.curve,error:r.error};",
          "fitPoints(G.cachedStation(fn),ss,limit,{fixed:poly});return {curve:r.curve,error:r.error};});");
        patch("fitPoints(fn,ss,tol,{fixed:poly})", "fitPoints(G.cachedStation(fn),ss,tol,{fixed:poly})");
        patch("const t=spineParam(sp,X,us[i]),C=", `
          const fixed = sp.type === 'bspline';
          const t = fixed ? us[i]+(us[i+1]-us[i])*f : spineParam(sp,X,us[i]);
          if (fixed) e = Math.max(e,G.blendStationError(X,section,t,v));
          const C=`);
        return { loader: "js", contents: source };
      });
      b.onResolve({ filter: /^\.\.\/geom\/eval$/ }, args => {
        if (/[\\/]brep[\\/]fit\.js$/.test(args.importer)) return { path: join(src, "fit-geometry.js") };
      });
      b.onResolve({ filter: /^zlib$/ }, () => ({ path: join(src, "inflate.js") }));
    }}],
  });
  if (!build.success) throw new AggregateError(build.logs, "SLDPRT 读取组件构建失败");
  return build.outputs[0]!.path;
}

if (import.meta.main && (host === "darwin" || process.env.GITHUB_ACTIONS === "true")) {
  const stage = join(root, "resources", host + "-" + (process.arch === "x64" ? "amd64" : process.arch), "occt");
  mkdirSync(stage, { recursive: true });
  const script = await bundleReader();
  const run = (cmd: string[]) => {
    const r = Bun.spawnSync(cmd, { stdout: "inherit", stderr: "inherit" });
    if (r.exitCode !== 0) throw new Error("无法构建 SLDPRT 读取组件");
  };
  if (host === "darwin") {
    const worker = join(stage, "opensolid-sldprt");
    run(["xcrun", "clang++", "-std=c++17", "-fobjc-arc", "-O2", "-framework", "Foundation",
      "-framework", "JavaScriptCore", "-Wl,-sectcreate,__TEXT,__sldprt," + script,
      join(src, "main.mm"), "-o", worker]);
    run(["codesign", "--force", "--sign", "-", worker]);
  } else {
    const bytes = readFileSync(script);
    const lines = [];
    for (let i = 0; i < bytes.length; i += 64) lines.push(bytes.subarray(i, i + 64).join(",") + ",");
    writeFileSync(join(outdir, "reader.inc"), lines.join("\n"));
    run(["cmake", "-S", src, "-B", outdir, "-DCMAKE_BUILD_TYPE=Release", ...(host === "windows" ? ["-A", "x64"] : [])]);
    run(["cmake", "--build", outdir, "--config", "Release", "--target", "opensolid-sldprt", "--parallel", "4"]);
    run(["cmake", "--install", outdir, "--config", "Release", "--prefix", stage]);
  }
  for (const name of ["LICENSE", "NOTICE"])
    copyFileSync(join(root, "node_modules/sldprt", name), join(stage, "SLDPRT-" + name + ".txt"));
  for (const name of ["machine", "slide", "gb"])
    copyFileSync(join(root, "internal/exchange/swlayouts", "LICENSE." + name), join(stage, "SW-layout-" + name + "-LICENSE.txt"));
}

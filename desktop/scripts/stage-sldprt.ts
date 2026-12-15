// Build only a native host helper. Windows uses the SOLIDWORKS COM adapter.
import { copyFileSync, mkdirSync } from "node:fs";
import { join, resolve } from "node:path";

if (process.platform === "darwin") {
  const root = resolve(import.meta.dir, "..");
  const stage = join(root, "resources", "darwin-" + (process.arch === "x64" ? "amd64" : process.arch), "occt");
  const src = join(root, "integrations/sldprt");
  const outdir = join(root, "build/exchange/sldprt");
  mkdirSync(stage, { recursive: true });
  const build = await Bun.build({
    entrypoints: [join(src, "reader.js")], target: "browser", format: "iife", outdir,
    plugins: [{ name: "offline-inflate", setup(b) {
      b.onResolve({ filter: /^\.\.\/geom\/eval$/ }, args => {
        if (args.importer.endsWith("/brep/fit.js")) return { path: join(src, "fit-geometry.js") };
      });
      b.onResolve({ filter: /^zlib$/ }, () => ({ path: join(src, "inflate.js") }));
    }}],
  });
  if (!build.success) throw new AggregateError(build.logs, "SLDPRT 读取组件构建失败");
  const worker = join(stage, "opensolid-sldprt");
  const run = (cmd: string[]) => {
    const r = Bun.spawnSync(cmd, { stdout: "inherit", stderr: "inherit" });
    if (r.exitCode !== 0) throw new Error("无法构建 macOS SLDPRT 读取组件");
  };
  run(["xcrun", "clang++", "-std=c++17", "-fobjc-arc", "-O2", "-framework", "Foundation",
    "-framework", "JavaScriptCore", "-Wl,-sectcreate,__TEXT,__sldprt," + build.outputs[0].path,
    join(src, "main.mm"), "-o", worker]);
  run(["codesign", "--force", "--sign", "-", worker]);
  for (const name of ["LICENSE", "NOTICE"])
    copyFileSync(join(root, "node_modules/sldprt", name), join(stage, "SLDPRT-" + name + ".txt"));
}

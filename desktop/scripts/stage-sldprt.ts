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
      b.onResolve({ filter: /^\.\.\/geom\/eval$/ }, args => {
        if (args.importer.endsWith("/brep/fit.js")) return { path: join(src, "fit-geometry.js") };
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
}

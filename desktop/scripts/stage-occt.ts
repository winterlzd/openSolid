// Stage only the current host's worker and its own OCCT libraries. Source
// downloads and the Windows/Linux builds belong exclusively to GitHub Actions.
import { copyFileSync, existsSync, mkdirSync, readFileSync, readdirSync, appendFileSync } from "node:fs";
import { basename, dirname, join, resolve } from "node:path";

const host = process.platform === "win32" ? "windows" : process.platform;
const arch = process.arch === "x64" ? "amd64" : process.arch;
const ci = process.env.GITHUB_ACTIONS === "true";
const suffix = host === "windows" ? ".exe" : "";
const root = resolve(import.meta.dir, "..");
const cache = resolve(process.env.OPEN_SOLID_GEOMETRY_BUILD_DIR ||
  join(process.env.OPEN_SOLID_CACHE_DIR || resolve(root, "../../.openSolid-cache"), "OCCT/7.9.3"));
const prefix = join(cache, "install");
const src = join(cache, "source/OCCT-7_9_3");
const stage = join(root, "resources", host + "-" + arch, "occt");
const command = (cmd: string[], cwd = root) => {
  const result = Bun.spawnSync(cmd, { cwd, stdout: "inherit", stderr: "inherit" });
  if (result.exitCode !== 0) throw new Error(`运行 ${cmd[0]} 失败（${result.exitCode}）`);
};
const files = (dir: string, match: RegExp): string[] => {
  if (!existsSync(dir)) return [];
  return readdirSync(dir, { withFileTypes: true }).flatMap(e =>
    e.isDirectory() ? files(join(dir, e.name), match) : match.test(e.name) ? [join(dir, e.name)] : []);
};
const configFile = () => files(prefix, /^OpenCASCADEConfig\.cmake$/i)[0];
const jobs = process.env.OPEN_SOLID_BUILD_JOBS || "4";

// CI restores this pinned installation and its license texts together.
function buildDependency() {
  if (!ci) throw new Error("请提供已有的 OCCT 7.9.3 缓存，不会在本机下载或重建内核");
  if (!process.env.OPEN_SOLID_GEOMETRY_BUILD_DIR) throw new Error("CI 缺少 OCCT 缓存路径");
  const archive = join(cache, "occt-7.9.3.tar.gz");
  mkdirSync(dirname(src), { recursive: true });
  if (!existsSync(archive)) command(["curl", "-fL", "--retry", "3", "-o", archive,
    "https://github.com/Open-Cascade-SAS/OCCT/archive/refs/tags/V7_9_3.tar.gz"]);
  const hash = new Bun.CryptoHasher("sha256").update(readFileSync(archive)).digest("hex");
  if (hash !== "5ecf094ec6b12d5413dfb851d8c3590c354058aee556e32e408bdfbf8c357d57") {
    throw new Error("OCCT 源码校验失败");
  }
  command(["tar", "-xzf", archive, "-C", dirname(src)]);
  const build = join(cache, "occt");
  command(["cmake", "-S", src, "-B", build, "-DCMAKE_BUILD_TYPE=Release",
    "-DCMAKE_INSTALL_PREFIX=" + prefix, "-DBUILD_LIBRARY_TYPE=Shared",
    "-DBUILD_SOVERSION_NUMBERS=2", "-DBUILD_MODULE_ApplicationFramework=OFF",
    "-DBUILD_MODULE_DataExchange=OFF", "-DBUILD_MODULE_DETools=OFF",
    "-DBUILD_MODULE_Draw=OFF", "-DBUILD_MODULE_Visualization=OFF",
    "-DBUILD_MODULE_FoundationClasses=ON", "-DBUILD_MODULE_ModelingData=ON",
    "-DBUILD_MODULE_ModelingAlgorithms=OFF",
    "-DBUILD_ADDITIONAL_TOOLKITS=TKBO;TKPrim;TKTopAlgo;TKGeomAlgo;TKShHealing;TKMesh;TKDE;TKXSBase;TKDESTEP;TKDEIGES;TKFillet;TKOffset",
    "-DUSE_TCL=OFF", "-DUSE_TK=OFF", "-DUSE_FREETYPE=OFF", "-DUSE_OPENGL=OFF",
    "-DUSE_XLIB=OFF", "-DINSTALL_TEST_CASES=OFF", "-DINSTALL_SAMPLES=OFF",
    ...(host === "darwin" ? ["-DCMAKE_INSTALL_NAME_DIR=@rpath"] : []),
    ...(host === "windows" ? ["-A", "x64"] : [])]);
  command(["cmake", "--build", build, "--config", "Release", "--target", "install", "--parallel", jobs]);
}

function stageWorker() {
  if (!configFile()) buildDependency();
  const cfg = configFile();
  if (!cfg) throw new Error("未找到 OpenCASCADEConfig.cmake");
  const pattern = host === "darwin" ? /^libTK.*\.7\.9\.dylib$/ :
    host === "windows" ? /^TK.*\.dll$/i : /^libTK.*\.so\.7\.9$/;
  const libs = files(prefix, pattern);
  if (!libs.length) throw new Error("缺少 OCCT 运行库");
  const names = new Set(libs.map(path => basename(path).replace(/^lib/, "").split(".")[0].toLowerCase()));
  for (const toolkit of ["TKFillet", "TKOffset"]) {
    if (!names.has(toolkit.toLowerCase()))
      throw new Error(`已有 OCCT 7.9.3 缓存缺少 ${toolkit}，请在原缓存构建并安装 TKFillet、TKOffset。`);
  }
  const build = join(root, "build/exchange");
  command(["cmake", "-S", join(root, "geometry"), "-B", build, "-DCMAKE_BUILD_TYPE=Release",
    "-DOpenCASCADE_DIR=" + dirname(cfg), ...(host === "windows" ? ["-A", "x64"] : [])]);
  command(["cmake", "--build", build, "--config", "Release", "--parallel", jobs]);
  command(["cmake", "--install", build, "--config", "Release", "--prefix", stage]);
  const worker = join(stage, "opensolid-occt" + suffix);
  for (const lib of libs) {
    const path = join(stage, basename(lib));
    copyFileSync(lib, path);
    if (host === "darwin") command(["codesign", "--force", "--sign", "-", path]);
  }
  for (const name of ["LICENSE_LGPL_21.txt", "OCCT_LGPL_EXCEPTION.txt", "README.md"]) {
    copyFileSync(join(src, name), join(stage, name));
  }
  if (host === "darwin") command(["codesign", "--force", "--sign", "-", worker]);
  command([worker, "--version"]);
  if (ci && process.env.GITHUB_ENV) appendFileSync(process.env.GITHUB_ENV, "OPEN_SOLID_OCCT_WORKER=" + worker + "\n");
  console.log(`已安装 ${libs.length} 个 OCCT 库与精确几何组件 ${worker}`);
}

if (import.meta.main) {
  const optional = process.argv.includes("--if-available");
  if (!configFile() && optional && !ci && !process.env.OPEN_SOLID_GEOMETRY_BUILD_DIR) {
    console.warn("未配置 OCCT 缓存，保留已暂存的组件。缺少组件时应用会禁用精确几何功能。");
  } else if (ci && optional && process.env.OPEN_SOLID_OCCT_WORKER === join(stage, "opensolid-occt" + suffix)) {
    command([process.env.OPEN_SOLID_OCCT_WORKER, "--version"]);
  } else {
    stageWorker();
  }
}

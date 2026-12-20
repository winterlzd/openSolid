// MyGo defaults to CGO_ENABLED=0, including native builds. Only the macOS
// window adapter uses AppKit. Keep cross-compilation and the CAD kernel pure Go.
const env = { ...process.env };
if (process.platform === "darwin" && !env.CGO_ENABLED) env.CGO_ENABLED = "1";
const child = Bun.spawn(["mygo", ...process.argv.slice(2)], {
  env, stdin: "inherit", stdout: "inherit", stderr: "inherit",
});
const code = await child.exited;
if (code === 0 && process.platform === "linux" && process.argv[2] === "build") {
  const { version } = await Bun.file("package.json").json();
  const arch = process.arch === "x64" ? "amd64" : process.arch;
  const deb = `build/linux-${arch}/opensolid_${version}_${arch}.deb`;
  if (await Bun.file(deb).exists()) {
    const pack = Bun.spawn(["sh", "scripts/package-deb.sh", deb], { stdout: "inherit", stderr: "inherit" });
    process.exit(await pack.exited);
  }
}
process.exit(code);

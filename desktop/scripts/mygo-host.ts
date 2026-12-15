// MyGo defaults to CGO_ENABLED=0, including native builds. Only the macOS
// window adapter uses AppKit. Keep cross-compilation and the CAD kernel pure Go.
const env = { ...process.env };
if (process.platform === "darwin" && !env.CGO_ENABLED) env.CGO_ENABLED = "1";
const child = Bun.spawn(["mygo", ...process.argv.slice(2)], {
  env, stdin: "inherit", stdout: "inherit", stderr: "inherit",
});
process.exit(await child.exited);

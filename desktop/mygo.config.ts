import { defineConfig } from "mygo-cli";

export default defineConfig({
  name: "openSolid",
  identifier: "dev.opensolid.desktop",
  version: "3.2.5",
  devUrl: "http://localhost:5173",
  devCommand: "bun run dev:web",
  buildCommand: "bun run build:web",
  frontendDist: "dist",
  bindings: "src/mygo.ts",
  out: "build",
  windows: { installerInclude: "scripts/installer.nsh" },
  fileAssociations: process.platform === "darwin" ? [
    { ext: ["osd"], name: "openSolid 零件" },
    { ext: ["osa"], name: "openSolid 装配体" },
    { ext: ["osdrw"], name: "openSolid 工程图" },
    { ext: ["sldprt"], name: "SOLIDWORKS 零件", role: "Viewer" },
    { ext: ["sldasm"], name: "SOLIDWORKS 装配体", role: "Viewer" },
    { ext: ["slddrw"], name: "SOLIDWORKS 工程图", role: "Viewer" },
    { ext: ["step", "stp"], name: "STEP 模型", role: "Viewer" },
    { ext: ["iges", "igs"], name: "IGES 模型", role: "Viewer" },
  ] : [],
  macos: {
    icon: "AppIcon.icon",
  },
});

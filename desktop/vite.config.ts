import { defineConfig } from "vite";
import { readFileSync } from "node:fs";

export default defineConfig({
  plugins: [{
    name: "opensolid-license",
    generateBundle() {
      this.emitFile({
        type: "asset", fileName: "licenses/openSolid.txt",
        source: readFileSync(new URL("../LICENSE", import.meta.url), "utf8"),
      });
      this.emitFile({
        type: "asset", fileName: "licenses/OFL-Zhuque.txt",
        source: readFileSync(new URL("./src/assets/fonts/OFL-Zhuque.txt", import.meta.url), "utf8"),
      });
    },
  }],
  build: {
    rolldownOptions: {
      input: ["index.html", "canvas.html"],
      output: {
        codeSplitting: {
          groups: [
            { name: "three-core", test: /node_modules[\\/]three[\\/]build[\\/]three\.core/, priority: 30, minSize: 0 },
            { name: "three-module", test: /node_modules[\\/]three[\\/]build/, priority: 20, minSize: 0 },
            { name: "three-picking", test: /node_modules[\\/]three-mesh-bvh[\\/]/, priority: 15, minSize: 0 },
            { name: "three-addons", test: /node_modules[\\/]three[\\/]examples/, priority: 10, minSize: 0 },
          ],
        },
      },
    },
  },
  server: {
    // The app loads this address during `mygo dev` (devUrl in mygo.json).
    port: 5173,
    strictPort: true,
    // The development app and the packaged builds are not the page's.
    watch: { ignored: ["**/.mygo/**", "**/build/**"] },
  },
});

<p align="center">
  <img src="docs/images/opensolid-logo.png" alt="openSolid" height="72" />
  &nbsp;&nbsp;&nbsp;&nbsp;
  <a href="https://github.com/egoist/mygo">
    <img src="https://github.com/user-attachments/assets/c3eee9bc-5f22-4032-95b6-776e8381910a" alt="MyGo!!!!!" height="72" />
  </a>
</p>

<p align="center">
  <a href="README.md">简体中文</a> · <strong>English</strong> · <a href="README.ja.md">日本語</a>
</p>

# openSolid

openSolid is a cross-platform parametric CAD prototype that preserves **SolidWorks-style sketching, feature tree, and viewport interactions**. The desktop app ships with a built-in **MCP (Model Context Protocol) server**, allowing AI assistants to collaborate with you on the same document—build a part with an assistant, double-click a feature to edit dimensions, undo steps, or generate engineering drawings from the part.

[Flange Sample](docs/examples/flange.osd) · [MCP Guide & Tool Reference](desktop/MCP.md) · [Running Desktop](#running--project-structure)

## v2.8.0 · Change the impeller window material

Open the [impeller](desktop/testdata/advanced/impeller-window.osd), select the circular window and choose **评估 → 材质与渲染**. The other 29 bodies stay unchanged. Each of the 22 materials has a density that contributes to the total mass.

![v2.8.0 · Change the impeller window material](docs/images/impeller-workspace.png)

Borosilicate glass | Graphite ABS | Brass
--- | --- | ---
![Borosilicate glass](docs/images/window-glass.jpg) | ![Graphite ABS](docs/images/window-abs.jpg) | ![Brass](docs/images/window-brass.jpg)

### Check sleeve travel

Open the [slide assembly](desktop/testdata/r5/flanged-slide.osa) and scan from −100 to +100 mm along Z under **装配体 → 干涉检查 → 直线行程检查**. Drag the slider between the stops at ±80 mm. Closing the preview restores the starting position. Sampling can miss narrow collisions.

![Check sleeve travel](docs/images/travel-workspace.png)

*Workspace screenshots come from browser interaction tests. The material views come from the packaged app’s WebGL viewport.*

## Connect Local MCP

Launch [openSolid Desktop](desktop/) and keep the window open. The MCP server starts with the application by default and stops on exit. You can verify readiness in your terminal; the response should include `"status":"ok"`.

```bash
curl -fsS http://127.0.0.1:1206/health
```

In an MCP client on the same machine, choose **Streamable HTTP** and enter `http://127.0.0.1:1206/mcp`. If your client uses `mcpServers` configuration, merge the following entry:

```json
{
  "mcpServers": {
    "openSolid": {
      "url": "http://127.0.0.1:1206/mcp"
    }
  }
}
```

The server listens only on the local loopback address. Connected clients can modify documents and write files, so only connect trusted clients. Set `OPEN_SOLID_MCP_DISABLED=1` before launch to disable the server, or `OPEN_SOLID_MCP_ADDR=127.0.0.1:1207` to bind a different port.

For an independent workspace, let the client start the desktop executable with `--mcp-stdio --profile=text`. It opens no window or port. For the Python SDK, start just the loopback server with `--mcp-http`. Both modes start fresh. Save before exiting. Add `--gb-views` for Left and first-angle projection. [Configuration and lifecycle](desktop/MCP.md#启动独立建模进程)

## Try Building a Flange with an Assistant

Send the prompt below to your connected assistant, or download [flange.osd](docs/examples/flange.osd) and open it directly in Desktop via **File → Open**.

> Use openSolid's `build_part` to create a flange step by step in a new tab, in mm. Centered on the Top Plane origin, build a 110 × 80 × 12 base plate with R10 fillets on its four vertical edges. Stack two concentric cylindrical bosses on top: lower Ø60 × 10 high, upper Ø46 × 18 high. Cut a Ø28 through-hole at the center. Use the Hole Wizard to place 4 ISO M8 counterbored through-holes at the corners, spaced 84 × 56 symmetric about the origin. Check solid count, open edges, and total height when done.

| Step 2 · Base Plate & Fillets | Step 4 · Two-Tier Bosses | Step 6 · Center & Mounting Holes |
| :---: | :---: | :---: |
| ![Base plate with filleted corners](docs/images/flange-step-2.jpg) | ![Concentric cylindrical bosses stacked on plate](docs/images/flange-step-4.jpg) | ![Flange center through-hole and four counterbored mounting holes](docs/images/flange-step-6.jpg) |

These three images come from the MCP `inspect` tool (`{"what":"snapshot"}`), allowing the assistant to inspect the current 3D viewport on demand while text queries avoid sending raw meshes. Use `{"what":"check"}` to validate geometry and `{"what":"summary"}` to verify feature count and bounding box. This sample has **6 features, 1 closed solid, 0 open edges, and a total height of 40 mm**.

**Text-only clients** can connect to `http://127.0.0.1:1206/mcp?profile=text`. Start with `inspect` and `{"what":"summary"}`. Use `views` for orthographic projections and thickness probes, `section_view` for cross sections, `pick` for visible faces, `ray` for world-space thickness and `holes` to check Hole Wizard sites. Preview a batch with `build_part` and `dryRun:true`. [Python example](sdk/python/README.md#numeric-views-and-isolated-previews).

<details>
<summary>View build_part arguments used for the screenshots</summary>

Pass the JSON below as `arguments` to `build_part`. Here `offset` is measured from the Top Plane, so the two bosses start at 12 mm and 22 mm respectively. The center hole cuts 42 mm through the 40 mm total height.

```json
{
  "newPart": true,
  "title": "法兰座",
  "mode": "live",
  "ops": [
    {"type": "primitive", "params": {
      "kind": "box", "plane": "top", "width": 110, "height": 80, "depth": 12
    }},
    {"type": "feature", "params": {
      "kind": "fillet", "radius": 10, "edgeFilter": "vertical"
    }},
    {"type": "primitive", "params": {
      "kind": "cylinder", "plane": "top", "offset": 12, "radius": 30, "depth": 10
    }},
    {"type": "primitive", "params": {
      "kind": "cylinder", "plane": "top", "offset": 22, "radius": 23, "depth": 18
    }},
    {"type": "primitive", "params": {
      "kind": "cylinder", "plane": "top", "op": "cut", "radius": 14, "depth": 42
    }},
    {"type": "feature", "params": {
      "kind": "hole", "plane": "top", "offset": 12, "standard": "ISO",
      "size": "M8", "holeType": "counterbore", "through": true,
      "points": [[-42, -28], [42, -28], [42, 28], [-42, 28]]
    }}
  ]
}
```

</details>

### Controlling Assistant Edits

- **Step-by-step preview** · `build_part` in `live` mode refreshes the viewport after each step and supports step-wise undo. If a step fails mid-way, committed steps are preserved; call `inspect` to check state before resuming.
- **Atomic batching** · Omitting `mode` defaults to `atomic`, rolling back the entire batch if any step fails—ideal for applying a known set of edits together.
- **Prevent overwriting manual edits** · Have the assistant read the active document and `revision` via `inspect`, then pass that revision as `ifRevision` to `manage_feature` `update`. Stale writes are rejected if you switch documents or modify the model in between.

MCP provides 11 tools, 3 read-only resources, and 1 built-in prompt (`model_part`). Assistants can also manipulate sketches and reference geometry, query faces and edges, manage assemblies, dimension drawings, and export files. See the [MCP Manual](desktop/MCP.md) for full schemas and examples.

![Flange created in openSolid Desktop via MCP, with Extrude, Fillet, Cut, and Hole Wizard listed in the left FeatureManager tree](docs/images/flange-workspace.png)

## Familiar SolidWorks Workflow

When using sketchless MCP modeling, the assistant only supplies box/cylinder parameters while openSolid automatically generates editable sketches and features. Open the flange sample, double-click **「拉伸3」** in the left feature tree to see the upper boss depth (**18 mm**), change it to **14 mm**, and confirm—the total height updates to **36 mm**. One undo restores the original height.

| Task | Desktop Action |
| --- | --- |
| Start from a sketch | Select a plane or planar face, enter Sketch, draw lines with `L`, rectangles with `R`, circles with `C`. Add Smart Dimensions, then switch to Features to extrude or cut. |
| Orbit, pan, zoom | Drag middle mouse button to orbit, hold `Ctrl` (`⌘` on macOS) + middle-drag to pan, scroll wheel to zoom around cursor. Double-click middle button or press `F` to fit. |
| Switch view orientation | Press `Space` for the orientation popup. `Ctrl/⌘ + 7` for Isometric, `Ctrl/⌘ + 8` for Normal To selected plane. |
| Box selection | Drag left-to-right to select objects fully inside the box; drag right-to-left to select objects intersecting the box. |
| Project model edges | Right-click an edge to select a loop or tangent edges. In a sketch, select a face and Ctrl-click a hole rim to convert just that loop. |
| Quick commands | `S` opens the shortcut bar at cursor, `W` searches commands, `Enter` confirms a feature, `Esc` cancels preview. |

Press `L` to chain lines, double-click to end the chain, or press `A` to switch to a tangent arc. Enable on-screen numeric input in Settings to enter a length, press `Tab` for the angle and confirm with `Enter`. High-DPI navigation acceleration can be turned off in Settings.

The standard side view defaults to Right and new sheets use third-angle projection. Enable the GB preference in Settings to switch the standard side view, sketch reference plane, `Ctrl/⌘ + 4` and MCP three-view queries to Left. New sheets then use first-angle projection. Existing references and saved views retain their orientation.

### From Part to Engineering Drawing

Click **Make Drawing from Part** on the Features tab, or ask the assistant to call `drawing` `create_from_doc`. Below is the same flange placed on an A3 sheet using first-angle projection with standard three views and an isometric view, with centermarks and dimensions added via MCP.

![A3 engineering drawing of the flange with front, top, left, and isometric views plus dimensions](docs/images/flange-drawing.png)

After modifying the model, use `drawing` `inspect` to check dimension associativity: `local` dimensions move with the view and should be re-verified after model edits, while `linked` dimensions update automatically with recognized geometry.

## Running & Project Structure

All MCP features, screenshots, and shortcuts above are from **[openSolid Desktop](desktop/README.md)**, supporting macOS, Windows, and Linux. It is built with Go, mygo, TypeScript, and Three.js, supporting Parts (`.osd`), Assemblies (`.osa`), and Drawings (`.osdrw`).

On macOS, install Go 1.27.4 and Bun 1.4.x, then run in development mode from the repository root:

```bash
cd desktop
bun install
bun run dev
```

Run `bun run build` inside `desktop/` to package the macOS app. Windows and Linux builds are handled by [GitHub Actions](.github/workflows/desktop.yml).

**Compatibility** · Desktop exchanges FreeCAD `.FCStd` geometry. macOS, Windows and Linux include an offline reader for supported closed solids in `.sldprt` files. Some recent files also yield editable, detached sketches with geometric relations and driving dimensions. The default import leaves the base unchanged. A separate File menu command can reconstruct supported extrusions, cuts, full revolutions and cylinder root fillets as editable features. Inferred parameters are accepted only after comparing both material differences and exact metrics against the imported solid. Windows `.sldprt` export and Fusion `.f3d` exchange still need their host applications and await in-app verification. [`.sldasm`](desktop/README.md#离线打开-solidworks-装配体) opens at the saved pose with fixed components. Recovery of selected top-level mates is optional. `.slddrw` supports saved previews only. `.f3z` remains unsupported. OCCT 7.9.3 powers supported part rebuilds and exact STEP / IGES exchange. See the [Desktop README](desktop/README.md#freecadsolidworks-与-autodesk-fusion-零件交换).

## License

openSolid's own code and documentation are available under the [MIT License](LICENSE). Third-party dependencies and bundled resources retain their respective licenses and notices, including OCCT (LGPL 2.1 with the OCCT exception) and the SLDPRT reader (Apache 2.0).

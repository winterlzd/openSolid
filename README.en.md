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

[MCP Guide & Tool Reference](desktop/MCP.md) · [Running Desktop](#running--project-structure)

**Try the linked gauge in 3.7.** Open the [crescent with an offset hole](desktop/testdata/advanced/crescent-stop.osd). In the Configuration Manager, switch from outward draft (外扩) to inward draft (内收), then to straight walls (直壁). The brass gauge follows the same wall intersection. Its height changes from 2.850 to 1.629 to 2.900 mm. [Model details](desktop/README.md#试用月牙拔模和随动量柱) · [Benchmarks](desktop/MODELING_PERFORMANCE.md)

![Crescent, offset hole and brass gauge in the outward draft configuration](docs/images/v3.7.0-crescent-stop.png)

In the [adjustable circular pattern](desktop/testdata/advanced/crescent-axis.osd), switch from eight parts (八等分) to six on a tilted axis (倾轴六等分). [Both reference points](desktop/README.md#用倾轴阵列核对拓扑命名) stay 1.25 mm along their respective edges from the top, one on the seed and one on its first copy.

The native MyGo [Home dialog](docs/images/desktop-home.png) opens at startup. Create a part, assembly or drawing, or browse recent files and folders. The ten most recent entries include recovery copies, which open as unsaved documents.

To change the interface language, click the gear on Home or in the title bar. Choose **设置 → 外观 → 语言** (Settings → Appearance → Language), select **English**, **日本語** or **简体中文**, then click **确定** (OK). Your choice is saved locally.

## Materials and rendering

Use the [Render tab](desktop/README.md#材质与渲染) in a part or assembly to frame the shot in the regular viewport, then choose appearances, lighting, camera settings and resolution. Select **Start rendering** to save a CPU ray-traced PNG or JPEG. This image uses the [gear pair sample](desktop/testdata/r5/gear-pair.osa) with brushed steel and copper finishes.

![Rendered gear pair](docs/images/render-gears.jpg)

Assign metal, plastic, glass or other materials to a part or an individual body. Compare reflections, highlights and transmission in the viewport. Material density contributes to mass and center of mass. Assembly instances can inherit or override the part appearance.

![Materials and rendering](docs/images/impeller-workspace.png)

Borosilicate glass | Graphite ABS | Brass
--- | --- | ---
![Borosilicate glass](docs/images/window-glass.jpg) | ![Graphite ABS](docs/images/window-abs.jpg) | ![Brass](docs/images/window-brass.jpg)

## Mechanical design

Unfold the [four-sided tray](desktop/testdata/mechanical/tray.osd), edit a miter flange on the [sheet metal bracket](desktop/testdata/mechanical/miter-bracket.osd), change the stitch spacing on the [welded frame](desktop/testdata/mechanical/stitch-weld.osd), or check wall thickness on the [plastic housing](desktop/testdata/mechanical/housing.osd).

Open the [drive assembly](desktop/testdata/mechanical/drive-train.osa) and choose **传动与运动 → 运动研究**. Drag the playhead to 1 s to see the belt, chain and eccentric cam move together. The follower rises 10 mm. Export position, velocity and acceleration to CSV. The study solves mate kinematics and excludes contact forces and loads.

## Linear travel in assemblies

Select a moving component and a reference component, then specify a direction and range. Review the available travel and the center of mass at each end. Drag the slider or play the preview. Closing it restores the original pose. Sampling checks only the selected pair and can miss narrow collisions.

![Linear travel in assemblies](docs/images/travel-workspace.png)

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

## MCP modeling and geometry checks

An assistant can create features in batches, preview edits and check for open edges. `inspect` provides viewport images, sections, hole locations and bounding boxes on request.

Fillets | Bosses | Through holes and counterbores
:---: | :---: | :---:
![Fillets](docs/images/flange-step-2.jpg) | ![Bosses](docs/images/flange-step-4.jpg) | ![Through holes and counterbores](docs/images/flange-step-6.jpg)

**Text-only clients** can connect to `http://127.0.0.1:1206/mcp?profile=text`. Start with `inspect` and `{"what":"summary"}`. Use `views` for orthographic projections and thickness probes, `section_view` for cross sections, `pick` for visible faces, `ray` for world-space thickness and `holes` to check Hole Wizard sites. Preview a batch with `build_part` and `dryRun:true`. [Python example](sdk/python/README.md#numeric-views-and-isolated-previews).

### Controlling Assistant Edits

- **Step-by-step preview** · `build_part` in `live` mode refreshes the viewport after each step and supports step-wise undo. If a step fails mid-way, committed steps are preserved; call `inspect` to check state before resuming.
- **Atomic batching** · Omitting `mode` defaults to `atomic`, rolling back the entire batch if any step fails—ideal for applying a known set of edits together.
- **Prevent overwriting manual edits** · Have the assistant read the active document and `revision` via `inspect`, then pass that revision as `ifRevision` to `manage_feature` `update`. Stale writes are rejected if you switch documents or modify the model in between.

MCP provides 11 tools, 3 read-only resources, and 1 built-in prompt (`model_part`). Assistants can also manipulate sketches and reference geometry, query faces and edges, manage assemblies, dimension drawings, and export files. See the [MCP Manual](desktop/MCP.md) for full schemas and examples.

![Editable feature tree and 3D viewport](docs/images/flange-workspace.png)

## Familiar SolidWorks Workflow

Double-click a feature to edit its dimensions. The model rebuilds in feature order when you confirm. Primitives created through MCP also have editable sketches and features.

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

Generate a drawing from a part, arrange orthographic and isometric views, and add center marks and dimensions. MCP also supports creating views and adjusting their layout.

![Drawing views and dimensions](docs/images/flange-drawing.png)

After modifying the model, use `drawing` `inspect` to check dimension associativity: `local` dimensions move with the view and should be re-verified after model edits, while `linked` dimensions update automatically with recognized geometry.

## Running & Project Structure

All MCP features, screenshots, and shortcuts above are from **[openSolid Desktop](desktop/README.md)**, supporting macOS, Windows, and Linux. It is built with Go, mygo, TypeScript, and Three.js, supporting Parts (`.osd`), Assemblies (`.osa`), and Drawings (`.osdrw`).

On macOS, install Go and Bun, then run in development mode from the repository root:

```bash
cd desktop
bun install
bun run dev
```

Run `bun run build` inside `desktop/` to package the macOS app. Windows and Linux builds are handled by [GitHub Actions](.github/workflows/desktop.yml).

**Compatibility** · Desktop exchanges FreeCAD `.FCStd` geometry. macOS, Windows and Linux include an offline reader for supported solid and surface bodies in `.sldprt` files. Some recent files also yield editable, detached sketches with geometric relations and driving dimensions. The default import leaves the base unchanged. A separate File menu command can reconstruct supported extrusions, cuts, full revolutions and cylinder root fillets as editable features. Inferred parameters are accepted only after comparing both material differences and exact metrics against the imported solid. All three platforms can [export SOLIDWORKS files offline](desktop/GUIDE.md#实验性导出-solidworks-文件). This experimental writer supports final solid and surface bodies, fixed assemblies and non-associative drawings. We opened the test files read-only in SOLIDWORKS 2027 SP0 on Windows and checked the 3D models after rebuilding. See the [test results and limitations](desktop/SOLIDWORKS.md). Fusion `.f3d` exchange still requires Fusion. [`.sldasm`](desktop/GUIDE.md#离线打开-solidworks-装配体) opens at the saved pose with fixed components. Recovery of selected top-level mates is optional. The `.slddrw` reader supports saved previews and some static vector graphics. `.f3z` remains unsupported. OCCT powers supported part rebuilds and exact STEP / IGES exchange. See the [Desktop README](desktop/GUIDE.md#freecadsolidworks-与-autodesk-fusion-零件交换).

## License

openSolid's own code and documentation are available under the [MIT License](LICENSE). Third-party dependencies and bundled resources retain their respective licenses and notices, including OCCT (LGPL 2.1 with the OCCT exception) and the SLDPRT reader (Apache 2.0).

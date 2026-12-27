// Independent, read-only verifier. Built manually by verify-solidworks.ps1.
// Never linked into openSolid or installed with the application.
using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Runtime.InteropServices;
using System.Web.Script.Serialization;
using SolidWorks.Interop.sldworks;
using SolidWorks.Interop.swconst;

public static class VerifySolidWorks {
    [STAThread]
    public static int Main(string[] paths) {
        var sw = (ISldWorks)Marshal.GetActiveObject("SldWorks.Application");
        var json = new JavaScriptSerializer();
        var originals = new Dictionary<string, string>(StringComparer.OrdinalIgnoreCase);
        bool compare = paths.Length > 1 && paths[0] == "--references";
        if (compare) {
            string list = Path.GetFullPath(paths[1]);
            var names = json.Deserialize<string[]>(File.ReadAllText(list));
            if (names == null || names.Length == 0) throw new IOException("Empty reference list");
            for (int i = 0; i < names.Length; i++) {
                string file = Path.GetFullPath(Path.Combine(Path.GetDirectoryName(list), names[i]));
                if (DocumentType(file) < 1) throw new IOException("Expected SOLIDWORKS originals");
                originals.Add((i + 1).ToString("000") + "-" + Path.GetFileName(file), file);
            }
            paths = paths.Skip(2).ToArray();
        }
        int failures = 0;
        foreach (var path in paths) {
            if (sw.GetDocumentCount() != 0)
                throw new InvalidOperationException("Use an empty session. No existing documents will be closed.");
            var row = new Dictionary<string, object> {
                {"file", Path.GetFileName(path)}, {"version", sw.RevisionNumber()}
            };
            try {
                string name = Path.GetFileName(path);
                if (compare && !originals.ContainsKey(name)) throw new IOException("Unexpected output");
                Expected actual = Inspect(sw, Path.GetFullPath(path), row);
                row["ok"] = true;
                if (compare) {
                    try {
                        CompareOriginal(sw, originals[name], actual, row);
                        row["matchesOriginal"] = true;
                    } catch (Exception e) {
                        row["matchesOriginal"] = false;
                        row["originalError"] = e.Message;
                        failures++;
                    }
                }
            } catch (Exception e) {
                row["ok"] = false;
                row["error"] = e.Message;
                failures++;
            }
            originals.Remove(Path.GetFileName(path));
            Console.WriteLine(json.Serialize(row));
        }
        foreach (string missing in originals.Keys) {
            failures++;
            Console.WriteLine(json.Serialize(new { file = missing, ok = false, error = "Missing output" }));
        }
        return failures == 0 && paths.Length > 0 ? 0 : 1;
    }

    // Optional independent reference produced before export by the Go test.
    public class Expected {
        public int Solids, Components, SurfaceFaces;
        public double VolumeMM3, SurfaceAreaMM2;
        public int[] HiddenSolids;
        public double[] HiddenVolumes;
        public Paper[] Sheets;
        public double[][] Placements, GroupPlacements;
        public Instance[] InstanceGeometry;
        public string Active;
    }

    public class Paper {
        public string Name;
        public double WidthMM, HeightMM, Scale;
    }

    public class Instance {
        public int Solids, SurfaceFaces;
        public double VolumeMM3, SurfaceAreaMM2;
        public bool DefinitionVolume;
        public string Name;
    }

    sealed class GeometryMismatch : IOException {
        public GeometryMismatch(string message) : base(message) {}
    }

    // Assembly features can modify just one instance of a shared part.
    // Read the occurrence bodies, even when its definition was checked.
    static Instance MeasureInstance(Component2 c, Dictionary<string, double> verified) {
        object info;
        var bodies = c.GetBodies3(0, out info) as object[];
        if (bodies == null || bodies.Length == 0)
            throw new IOException("No solid bodies for " + c.Name2);
        var result = new Instance { Solids = bodies.Length, Name = c.Name2 };
        object sheetInfo;
        var sheets = c.GetBodies3((int)swBodyType_e.swSheetBody, out sheetInfo) as object[];
        if (sheets != null) {
            foreach (Body2 sheet in sheets) {
                result.SurfaceFaces += sheet.GetFaceCount();
                result.SurfaceAreaMM2 += SheetArea(sheet);
            }
        }
        // GetMassProperties on a Body2 offers no accuracy setting. Only
        // ordinary, unmodified occurrences in the active part configuration
        // can use the document's high-accuracy volume. Assembly cuts must
        // always use the actual occurrence bodies.
        var kinds = info as Array;
        if (kinds != null && kinds.Length == bodies.Length &&
            kinds.Cast<object>().All(k => Convert.ToInt32(k) == (int)swBodyInfo_e.swNormalBody_e)) {
            var model = c.GetModelDoc2() as ModelDoc2;
            if (model != null && model.GetType() == 1 &&
                String.Equals(c.ReferencedConfiguration, model.ConfigurationManager.ActiveConfiguration.Name,
                    StringComparison.OrdinalIgnoreCase) &&
                Bodies((PartDoc)model, 0).Length == bodies.Length) {
                string path = model.GetPathName();
                string key = path + "\n" + c.ReferencedConfiguration;
                if (String.IsNullOrEmpty(path) || !verified.TryGetValue(key, out result.VolumeMM3)) {
                    // A component can still carry its first, coarse value
                    // after one recalculation. Require two stable reads of
                    // the whole part document. Never select a component.
                    double previous = DocumentVolume(model);
                    for (int attempt = 0; attempt < 3; attempt++) {
                        double current = DocumentVolume(model);
                        if (Math.Abs(current - previous) <= Math.Max(1e-6, current * 1e-7)) {
                            result.VolumeMM3 = current;
                            break;
                        }
                        previous = current;
                    }
                    if (!(result.VolumeMM3 > 0)) throw new IOException("Unstable part volume for " + c.Name2);
                    if (bodies.Length == 1)
                        result.VolumeMM3 = SurfaceIntegral.Measure((Body2)bodies[0], true, result.VolumeMM3);
                    if (!String.IsNullOrEmpty(path)) verified[key] = result.VolumeMM3;
                }
                result.DefinitionVolume = true;
                return result;
            }
        }
        foreach (Body2 b in bodies) {
            var values = b.GetMassProperties(1000) as double[];
            if (values == null || values.Length < 4 || !(values[3] > 0) || Double.IsInfinity(values[3]))
                throw new IOException("Missing body volume for " + c.Name2);
            result.VolumeMM3 += SurfaceIntegral.Measure(b, true, values[3] * 1e9);
        }
        return result;
    }

    // Capture all positions before measuring bodies. Loading the mass
    // properties of an original mechanism can trigger a fresh solve.
    static void ReadPlacements(object[] items, Expected result, bool viewOnly = false) {
        var parts = new List<Component2>();
        var positions = new List<double[]>();
        var groups = new List<double[]>();
        foreach (var item in items.Cast<Component2>()) {
            // In View Only a component can return the graphics document.
            int type = DocumentType(item.GetPathName());
            if (type <= 0) {
                var model = item.GetModelDoc2() as ModelDoc2;
                if (model != null) type = model.GetType();
            }
            if (type != 1 && type != 2 || item.Transform2 == null)
                throw new IOException("Unresolved placement for " + item.Name2);
            var m = ((double[])item.Transform2.ArrayData).Take(13).ToArray();
            if (type == 1) {
                parts.Add(item);
                positions.Add(m);
            } else groups.Add(m);
        }
        result.Placements = positions.ToArray();
        result.GroupPlacements = groups.ToArray();
        if (!viewOnly) {
            var verified = new Dictionary<string, double>(StringComparer.OrdinalIgnoreCase);
            result.InstanceGeometry = parts.Select(c => MeasureInstance(c, verified)).ToArray();
            result.SurfaceFaces = result.InstanceGeometry.Sum(i => i.SurfaceFaces);
            result.SurfaceAreaMM2 = result.InstanceGeometry.Sum(i => i.SurfaceAreaMM2);
        }
    }

    static bool SamePosition(double[] a, double[] b) {
        return a.Length == 13 && b.Length == 13 &&
            Enumerable.Range(0, 13).All(i => Math.Abs(a[i] - b[i]) <= 1e-8);
    }

    // GetComponents(false) is unordered. Match each occurrence once,
    // including repeated positions and identical virtual definitions.
    static void CheckPlacements(Expected measured, Expected expected, bool viewOnly = false) {
        var parts = Enumerable.Range(0, expected.Placements.Length).ToList();
        var groups = expected.GroupPlacements == null ? null : expected.GroupPlacements.ToList();
        var geometry = expected.InstanceGeometry;
        if (geometry != null && geometry.Length != parts.Count)
            throw new IOException("Instance geometry count differs");
        for (int i = 0; i < measured.Placements.Length; i++) {
            var p = measured.Placements[i];
            int index = parts.FindIndex(j => SamePosition(p, expected.Placements[j]));
            if (index < 0) throw new IOException("Unexpected part position at occurrence " + (i + 1));
            if (!viewOnly && geometry != null) {
                Instance size = measured.InstanceGeometry[i];
                Instance reference = geometry[parts[index]];
                index = parts.FindIndex(j => SamePosition(p, expected.Placements[j]) &&
                    size.SurfaceFaces == geometry[j].SurfaceFaces &&
                    Math.Abs(size.SurfaceAreaMM2 - geometry[j].SurfaceAreaMM2) <= Math.Max(1e-6, geometry[j].SurfaceAreaMM2 * 1e-5) &&
                    size.Solids == geometry[j].Solids && Math.Abs(size.VolumeMM3 - geometry[j].VolumeMM3) <=
                    Math.Max(1e-6, geometry[j].VolumeMM3 * 1e-5));
                if (index < 0) throw new GeometryMismatch(String.Format(System.Globalization.CultureInfo.InvariantCulture,
                    "Geometry at {0} is {1} solids, {2:R} mm3, {5} sheet faces, {6:R} mm2, expected {3} solids, {4:R} mm3, {7} sheet faces, {8:R} mm2",
                    size.Name, size.Solids, size.VolumeMM3, reference.Solids, reference.VolumeMM3,
                    size.SurfaceFaces, size.SurfaceAreaMM2, reference.SurfaceFaces, reference.SurfaceAreaMM2));
            }
            parts.RemoveAt(index);
        }
        if (parts.Count != 0) throw new IOException("Missing part placements");
        if (groups == null) return; // Older sidecars only contain parts.
        foreach (var m in measured.GroupPlacements) {
            int index = groups.FindIndex(p => SamePosition(p, m));
            if (index < 0) throw new IOException("Unexpected subassembly position");
            groups.RemoveAt(index);
        }
        if (groups.Count != 0) throw new IOException("Missing subassembly placements");
    }

    // Reference search and status-bar updates can still be queued when
    // OpenDoc6 returns. Give the UI time to process them before closing a
    // resolved assembly. Only close the document we actually opened.
    static void CloseChecked(ISldWorks sw, string file, ModelDoc2 doc) {
        if (doc == null || !String.Equals(file, doc.GetPathName(), StringComparison.OrdinalIgnoreCase)) return;
        bool assembly = doc.GetType() == 2;
        if (assembly) {
            GC.Collect();
            GC.WaitForPendingFinalizers();
            System.Threading.Thread.Sleep(1000);
        }
        string title = doc.GetTitle();
        if (String.IsNullOrEmpty(title) || !String.Equals(file, doc.GetPathName(), StringComparison.OrdinalIgnoreCase))
            throw new IOException("Document changed during inspection");
        sw.CloseDoc(title);
        if (assembly) System.Threading.Thread.Sleep(750);
        if (sw.GetDocumentCount() != 0)
            throw new IOException("Session not empty after closing " + title);
    }

    static int DocumentType(string file) {
        return Array.IndexOf(new[] {"", ".sldprt", ".sldasm", ".slddrw"}, Path.GetExtension(file ?? String.Empty).ToLowerInvariant());
    }

    static Paper ReadPaper(Sheet sheet) {
        var p = (double[])sheet.GetProperties2();
        if (!(p[2] > 0 && p[3] > 0 && p[5] > 0 && p[6] > 0))
            throw new IOException("Invalid sheet size or scale");
        return new Paper { Name = sheet.GetName(), WidthMM = p[5]*1000, HeightMM = p[6]*1000, Scale = p[2]/p[3] };
    }

    static bool SamePaper(Paper a, Paper b) {
        return a.Name == b.Name && Math.Abs(a.WidthMM - b.WidthMM) <= 1e-5 &&
            Math.Abs(a.HeightMM - b.HeightMM) <= 1e-5 && Math.Abs(a.Scale - b.Scale) <= 1e-7;
    }

    static int Visible(PartDoc part) {
        var bodies = part.GetBodies2(0, true) as object[];
        return bodies == null ? 0 : bodies.Length;
    }

    static object[] Bodies(PartDoc part, int kind) {
        return part.GetBodies2(kind, false) as object[] ?? new object[0];
    }

    // The fourth mass-property value on a sheet is area (m²), not volume.
    // Face2.GetArea is an approximation and cannot be summed reliably.
    static double SheetArea(Body2 b) {
        double[] values = b.GetMassProperties(1000) as double[];
        if (values == null || values.Length < 4 || !(values[3] > 0) || Double.IsInfinity(values[3]))
            throw new IOException("Missing sheet area in " + b.Name);
        return SurfaceIntegral.Measure(b, false, values[3] * 1e6);
    }

    static void MeasureSurfaces(PartDoc part, Expected result) {
        foreach (Body2 b in Bodies(part, 1)) {
            result.SurfaceFaces += b.GetFaceCount();
            result.SurfaceAreaMM2 += SheetArea(b);
        }
    }

    static void CheckSurfaces(Expected measured, Expected reference, string source, double tolerance) {
        if (measured.SurfaceFaces != reference.SurfaceFaces ||
            Math.Abs(measured.SurfaceAreaMM2 - reference.SurfaceAreaMM2) > Math.Max(1e-6, tolerance * reference.SurfaceAreaMM2))
            throw new IOException("Sheet face count or area differs from " + source);
    }

    static double[] HiddenVolumes(object[] bodies) {
        return bodies.Cast<Body2>().Where(b => !b.Visible)
            .Select(b => ((double[])b.GetMassProperties(1000))[3] * 1e9).OrderBy(v => v).ToArray();
    }

    static void CheckVisibility(object[] bodies, Expected expected) {
        if (bodies == null || bodies.Length != expected.Solids)
            throw new IOException("Solid count differs from openSolid");
        if (expected.HiddenSolids == null) return;
        var names = new HashSet<string>(expected.HiddenSolids.Select(i => "Imported" + i));
        if (!names.SetEquals(bodies.Cast<Body2>().Where(b => !b.Visible).Select(b => b.Name)))
            throw new IOException("Unexpected hidden bodies");
    }

    // A second read, independent of openSolid's interpretation of the
    // original. Never rebuild the reference, even when it has warnings.
    static void CompareOriginal(ISldWorks sw, string file, Expected actual, Dictionary<string, object> row) {
        if (sw.GetDocumentCount() != 0) throw new IOException("Session not empty before comparison");
        int type = DocumentType(file);
        int errors = 0, warnings = 0;
        var mode = swOpenDocOptions_e.swOpenDocOptions_Silent | swOpenDocOptions_e.swOpenDocOptions_ReadOnly;
        ModelDoc2 doc = null;
        IOException placementError = null;
        try {
            doc = sw.OpenDoc6(file, type, (int)mode, "", ref errors, ref warnings);
            row["originalErrors"] = errors;
            row["originalWarnings"] = warnings;
            if (doc == null || errors != 0 || doc.GetType() != type ||
                !String.Equals(file, doc.GetPathName(), StringComparison.OrdinalIgnoreCase))
                throw new IOException("Could not open original");
            if (type == 3) {
                var drawing = (DrawingDoc)doc;
                var names = (string[])drawing.GetSheetNames();
                row["originalSheets"] = names;
                if (names == null || !names.SequenceEqual(actual.Sheets.Select(p => p.Name)) ||
                    ((Sheet)drawing.GetCurrentSheet()).GetName() != actual.Active)
                    throw new IOException("Sheet list or active sheet differs from original");
                foreach (var page in actual.Sheets) {
                    if (!drawing.ActivateSheet(page.Name) || !SamePaper(page, ReadPaper((Sheet)drawing.GetCurrentSheet())))
                        throw new IOException("Sheet size or scale differs from original on " + page.Name);
                }
                return;
            }
            Expected source = null;
            if (type == 1) {
                var bodies = Bodies((PartDoc)doc, 0);
                var original = new Expected();
                MeasureSurfaces((PartDoc)doc, original);
                row["originalSurfaceFaces"] = original.SurfaceFaces;
                row["originalSurfaceAreaMM2"] = original.SurfaceAreaMM2;
                CheckSurfaces(actual, original, "original", 1e-5);
                row["originalSolids"] = bodies.Length;
                row["originalVisibleSolids"] = Visible((PartDoc)doc);
                if (bodies.Length != actual.Solids)
                    throw new IOException("Solid count differs from original");
                var hidden = HiddenVolumes(bodies);
                row["originalHiddenMM3"] = hidden;
                if (hidden.Length != actual.HiddenVolumes.Length ||
                    !hidden.Zip(actual.HiddenVolumes, (a,b) => Math.Abs(a-b) <= Math.Max(1e-6, a*1e-5)).All(x => x))
                    throw new IOException("Hidden bodies differ from original");
            } else {
                var all = (object[])((AssemblyDoc)doc).GetComponents(false);
                var items = all.Cast<Component2>().Where(c => !c.IsSuppressed()).ToArray();
                row["originalComponents"] = items.Length;
                if (items.Length != actual.Components ||
                    items.Any(c => c.GetModelDoc2() == null || c.Transform2 == null))
                    throw new IOException("Missing or unresolved original component");
                source = new Expected();
                ReadPlacements(items, source);
                row["originalSurfaceFaces"] = source.SurfaceFaces;
                row["originalSurfaceAreaMM2"] = source.SurfaceAreaMM2;
                CheckSurfaces(actual, source, "original", 1e-5);
                row["originalInstances"] = source.InstanceGeometry.Length;
                row["originalDefinitionVolumes"] = source.InstanceGeometry.Count(s => s.DefinitionVolume);
                try { CheckPlacements(source, actual); }
                catch (GeometryMismatch) { throw; }
                catch (IOException ex) { placementError = ex; }
            }
            // Evaluate volume after capturing the initial positions. Computing
            // mass properties can trigger additional changes in the source.
            double volume = type == 1 && actual.Solids == 0 ? 0 : Volume(doc, row, "original", source);
            row["originalMM3"] = volume;
            if (Math.Abs(volume - actual.VolumeMM3) > Math.Max(1e-6, volume * 1e-5))
                throw new IOException("Volume differs from original");
        } finally {
            CloseChecked(sw, file, doc);
        }
        if (placementError == null) return;

        // Resolving a mechanism can move its components even before a mass
        // query. Check the saved display separately for diagnosis. This never
        // turns a mismatch in normal mode into a passing comparison.
        if (sw.GetDocumentCount() != 0) throw placementError;
        doc = null;
        errors = warnings = 0;
        try {
            mode |= swOpenDocOptions_e.swOpenDocOptions_ViewOnly;
            doc = sw.OpenDoc6(file, type, (int)mode, "", ref errors, ref warnings);
            row["viewErrors"] = errors;
            row["viewWarnings"] = warnings;
            if (doc == null || errors != 0 || doc.GetType() != type ||
                !String.Equals(file, doc.GetPathName(), StringComparison.OrdinalIgnoreCase))
                throw new IOException("Cannot read saved assembly display");
            var items = ((AssemblyDoc)doc).GetComponents(false) as object[] ?? new object[0];
            var active = items.Cast<Component2>().Where(c => !c.IsSuppressed()).ToArray();
            if (active.Length != actual.Components) throw new IOException("Saved component count differs");
            var saved = new Expected();
            ReadPlacements(active, saved, true);
            CheckPlacements(saved, actual, true);
            row["matchesSavedPlacements"] = true;
        } catch (Exception e) {
            row["matchesSavedPlacements"] = false;
            row["savedPlacementError"] = e.Message;
        } finally {
            CloseChecked(sw, file, doc);
        }
        throw placementError;
    }

    static Expected Inspect(ISldWorks sw, string file, Dictionary<string, object> row) {
        var actual = new Expected();
        int type = DocumentType(file);
        if (type < 1 || !File.Exists(file)) throw new IOException("Invalid file");
        string path = file + ".expected.json";
        Expected expected = File.Exists(path) ? new JavaScriptSerializer().Deserialize<Expected>(File.ReadAllText(path)) : null;
        row["compareSource"] = expected != null;
        int errors = 0, warnings = 0;
        var mode = swOpenDocOptions_e.swOpenDocOptions_Silent | swOpenDocOptions_e.swOpenDocOptions_ReadOnly;
        ModelDoc2 doc = null;
        try {
            doc = sw.OpenDoc6(file, type, (int)mode, "", ref errors, ref warnings);
            row["errors"] = errors;
            row["warnings"] = warnings;
            if (doc == null || errors != 0 || warnings != 0 || doc.GetType() != type ||
                !String.Equals(file, doc.GetPathName(), StringComparison.OrdinalIgnoreCase))
                throw new IOException("Expected document was not opened");
            row["title"] = doc.GetTitle();
            if (type == 3) {
                if (doc.GetTitle().IndexOf(".drwdot", StringComparison.OrdinalIgnoreCase) >= 0)
                    throw new IOException("Drawing opened as a template");
                var drawing = (DrawingDoc)doc;
                var names = (string[])drawing.GetSheetNames();
                if (names == null || names.Length == 0) throw new IOException("No sheets");
                actual.Active = ((Sheet)drawing.GetCurrentSheet()).GetName();
                if (expected != null && (!names.SequenceEqual(expected.Sheets.Select(p => p.Name)) ||
                    actual.Active != expected.Active))
                    throw new IOException("Sheet list or active sheet differs from openSolid");
                var sheets = new List<object>();
                var pages = new List<Paper>();
                foreach (string name in names) {
                    var sheet = (Sheet)drawing.GetCurrentSheet();
                    if (sheet.GetName() != name && !drawing.ActivateSheet(name))
                        throw new IOException("Cannot activate " + name);
                    sheet = (Sheet)drawing.GetCurrentSheet();
                    var view = (View)drawing.GetFirstView();
                    var sketch = (Sketch)view.GetSketch();
                    var format = (Sketch)sheet.GetTemplateSketch();
                    var segments = sketch == null ? null : sketch.GetSketchSegments() as object[];
                    var formatSegments = format == null ? null : format.GetSketchSegments() as object[];
                    int lines = segments == null ? 0 : segments.Length;
                    int formatLines = formatSegments == null ? 0 : formatSegments.Length;
                    int notes = view.GetNoteCount();
                    int images = format == null ? 0 : format.GetSketchPictureCount();
                    if (sketch != null) images += sketch.GetSketchPictureCount();
                    if (sheet.GetName() != name || lines + formatLines + notes + images == 0)
                        throw new IOException("No visible drawing records on " + name);
                    var page = ReadPaper(sheet);
                    pages.Add(page);
                    if (expected != null && !SamePaper(page, expected.Sheets[pages.Count - 1]))
                        throw new IOException("Sheet size or scale differs from openSolid");
                    sheets.Add(new { page, lines, formatLines, notes, images });
                }
                actual.Sheets = pages.ToArray();
                row["sheets"] = sheets;
                return actual;
            }
            if (type == 1) {
                var bodies = Bodies((PartDoc)doc, 0);
                MeasureSurfaces((PartDoc)doc, actual);
                if (bodies.Length == 0 && actual.SurfaceFaces == 0) throw new IOException("No solid or sheet bodies");
                row["surfaceFaces"] = actual.SurfaceFaces;
                row["surfaceAreaMM2"] = actual.SurfaceAreaMM2;
                if (expected != null) {
                    row["sourceSurfaceAreaMM2"] = expected.SurfaceAreaMM2;
                    // Sheet integration uses Body2, which has no accuracy level.
                    CheckSurfaces(actual, expected, "openSolid", 1e-5);
                }
                row["solids"] = actual.Solids = bodies.Length;
                row["visibleSolids"] = Visible((PartDoc)doc);
                // Record individual, unrounded API readings as diagnostics.
                // Use the high-accuracy document measurement for acceptance.
                if (bodies.Length > 1)
                    row["bodyVolumesMM3"] = bodies.Cast<Body2>()
                        .Select(b => ((double[])b.GetMassProperties(1000))[3] * 1e9)
                        .OrderBy(v => v).ToArray();
                row["hiddenMM3"] = actual.HiddenVolumes = HiddenVolumes(bodies);
                if (expected != null) CheckVisibility(bodies, expected);
                row["faces"] = bodies.Sum(b => ((Body2)b).GetFaceCount());
            } else {
                var items = ((AssemblyDoc)doc).GetComponents(false) as object[];
                if (items == null || items.Length == 0 ||
                    items.Cast<Component2>().Any(c => c.GetModelDoc2() == null || c.Transform2 == null))
                    throw new IOException("Missing or unresolved component");
                row["components"] = actual.Components = items.Length;
                ReadPlacements(items, actual);
                row["surfaceFaces"] = actual.SurfaceFaces;
                row["surfaceAreaMM2"] = actual.SurfaceAreaMM2;
                row["checkedInstances"] = actual.InstanceGeometry.Length;
                row["definitionVolumes"] = actual.InstanceGeometry.Count(s => s.DefinitionVolume);
                row["groupPlacements"] = actual.GroupPlacements.Length;
                if (expected != null && items.Length != expected.Components)
                    throw new IOException("Component count differs from openSolid");
                if (expected != null) {
                    if (items.Cast<Component2>().Any(c => !c.IsFixed()))
                        throw new IOException("Unexpected floating component");
                    row["sourceSurfaceAreaMM2"] = expected.SurfaceAreaMM2;
                    CheckSurfaces(actual, expected, "openSolid", 1e-5);
                    CheckPlacements(actual, expected);
                    row["compareInstanceGeometry"] = expected.InstanceGeometry != null;
                    row["placements"] = expected.Placements.Length;
                }
            }
            int checkedBodies = CheckBodies(doc);
            row["checkedBodies"] = checkedBodies;
            double before = type == 1 && actual.Solids == 0 ? 0 : Volume(doc, row, "opened", actual);
            row["volumeMM3"] = actual.VolumeMM3 = before;
            if (expected != null) {
                row["sourceMM3"] = expected.VolumeMM3;
                if (Math.Abs(expected.VolumeMM3 - before) > Math.Max(1e-6, expected.VolumeMM3 * 1e-5))
                    throw new IOException("Volume differs from openSolid");
            }
            if (!doc.ForceRebuild3(false)) throw new IOException("Rebuild failed");
            if (type == 1) {
                var rebuilt = new Expected();
                MeasureSurfaces((PartDoc)doc, rebuilt);
                row["rebuiltSurfaceAreaMM2"] = rebuilt.SurfaceAreaMM2;
                CheckSurfaces(rebuilt, actual, "before rebuild", 1e-7);
                CheckVisibility(Bodies((PartDoc)doc, 0), expected ?? actual);
            }
            Expected rebuiltAssembly = null;
            if (type == 2) {
                rebuiltAssembly = new Expected();
                ReadPlacements((object[])((AssemblyDoc)doc).GetComponents(false), rebuiltAssembly);
                row["rebuiltSurfaceAreaMM2"] = rebuiltAssembly.SurfaceAreaMM2;
                CheckSurfaces(rebuiltAssembly, actual, "before rebuild", 1e-7);
                CheckPlacements(rebuiltAssembly, actual);
            }
            if (CheckBodies(doc) != checkedBodies) throw new IOException("Body count changed on rebuild");
            double after = type == 1 && actual.Solids == 0 ? 0 : Volume(doc, row, "rebuilt", rebuiltAssembly);
            row["rebuiltMM3"] = after;
            if (Math.Abs(after - before) > Math.Max(1e-6, before * 1e-7))
                throw new IOException("Volume changed on rebuild");
            return actual;
        } finally {
            CloseChecked(sw, file, doc);
        }
    }

    // Opening and rebuilding alone do not establish that the Parasolid
    // boundary representation is usable in subsequent modeling operations.
    static int CheckPart(PartDoc part, string name) {
        var bodies = Bodies(part, 0).Concat(Bodies(part, 1)).ToArray();
        if (bodies.Length == 0) throw new IOException("Missing bodies in " + name);
        foreach (Body2 body in bodies) {
            var faults = body.Check3;
            if (faults == null || faults.Count == 0) continue;
            var codes = Enumerable.Range(0, Math.Min(16, faults.Count))
                .Select(i => ((swFaultEntityErrorCode_e)faults.get_ErrorCode(i)).ToString());
            throw new IOException(name + "/" + body.Name + " Check3: " + String.Join(", ", codes));
        }
        return bodies.Length;
    }

    static int CheckBodies(ModelDoc2 doc) {
        if (doc.GetType() == 1) return CheckPart((PartDoc)doc, doc.GetTitle());
        var items = (object[])((AssemblyDoc)doc).GetComponents(false);
        var definitions = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
        int count = 0;
        foreach (Component2 item in items) {
            var model = (ModelDoc2)item.GetModelDoc2();
            if (model == null) throw new IOException("Unresolved component " + item.Name2);
            if (model.GetType() != 1) continue;
            string path = model.GetPathName();
            if (!String.IsNullOrEmpty(path) && !definitions.Add(path + "\n" + item.ReferencedConfiguration)) continue;
            count += CheckPart((PartDoc)model, item.Name2);
        }
        if (count == 0) throw new IOException("Assembly contains no bodies");
        return count;
    }

    static double DocumentVolume(ModelDoc2 doc, Dictionary<string, object> row = null, string phase = null) {
        int status;
        // A freshly opened part can still return the saved low-accuracy
        // integration even when requesting level 2. Initialize mass properties
        // and recalculate at high accuracy before taking the measurement.
        var props = doc.Extension.CreateMassProperty2() as MassProperty2;
        if (props == null) throw new IOException("No mass properties");
        props.UseSystemUnits = true;
        props.IncludeHiddenBodiesOrComponents = true;
        props.AccuracyLevel = (int)swMassPropertyAccuracyLevel_e.swMassPropertyAccuracyLevel_Higher;
        doc.Extension.GetMassProperties2(2, out status, false);
        if (!props.Recalculate()) throw new IOException("Mass property calculation failed");
        // Even with accuracy 2, the extension can return a different assembly
        // total from the freshly recalculated mass property. Use the latter for
        // every assembly and record both readings independently of the target.
        bool assembly = doc.GetType() == 2;
        double total = assembly ? props.Volume * 1e9 : 0;
        var data = (double[])doc.Extension.GetMassProperties2(2, out status, false);
        if (data == null || data.Length < 6 || status != 0 || !(data[3] > 0) || Double.IsInfinity(data[3]))
            throw new IOException("Missing volume");
        if (!assembly) return data[3] * 1e9;
        row[phase + "ExtensionMM3"] = data[3] * 1e9;
        if (!(total > 0) || Double.IsInfinity(total)) throw new IOException("Missing recalculated assembly volume");
        return total;
    }

    static double Volume(ModelDoc2 doc, Dictionary<string, object> row, string phase, Expected geometry) {
        double measured = DocumentVolume(doc, row, phase);
        if (doc.GetType() == 2) {
            // A rigid assembly of ordinary, unmodified occurrences has an
            // independent total. Do not substitute the sum for the measured
            // volume, or infer it from the expected values of the export.
            if (geometry == null || geometry.InstanceGeometry == null || geometry.InstanceGeometry.Length == 0)
                throw new IOException("Missing measured instance geometry");
            double sum = geometry.InstanceGeometry.Sum(i => i.VolumeMM3);
            row[phase + "InstanceSumMM3"] = sum;
            if (geometry.InstanceGeometry.All(i => i.DefinitionVolume) &&
                geometry.Placements.All(p => Math.Abs(p[12] - 1) <= 1e-8) &&
                Math.Abs(sum - measured) > Math.Max(1e-6, measured * 1e-5))
                throw new IOException("Recalculated assembly volume differs from the sum of its occurrences");
            return measured;
        }
        var bodies = Bodies((PartDoc)doc, 0);
        if (bodies.Length != 1) return measured;
        double integrated = SurfaceIntegral.Measure((Body2)bodies[0], true, measured);
        if (integrated != measured) row[phase + "MassPropertyMM3"] = measured;
        return integrated;
    }
}

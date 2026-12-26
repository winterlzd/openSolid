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
        public int Solids, Components;
        public double VolumeMM3;
        public int[] HiddenSolids;
        public double[] HiddenVolumes;
        public Paper[] Sheets;
        public double[][] Placements;
        public string Active;
    }

    public class Paper {
        public string Name;
        public double WidthMM, HeightMM, Scale;
    }

    // GetComponents(false) is unordered. Match each leaf once, even when
    // several instances are coincident or share a virtual definition.
    static void CheckPlacements(object[] items, Expected expected) {
        var target = expected.Placements.ToList();
        foreach (var item in items.Cast<Component2>()) {
            if (((ModelDoc2)item.GetModelDoc2()).GetType() != 1) continue;
            var m = (double[])item.Transform2.ArrayData;
            int index = target.FindIndex(p => p.Length == 13 && m.Length >= p.Length &&
                Enumerable.Range(0, p.Length).All(i => Math.Abs(p[i] - m[i]) <= 1e-8));
            if (index < 0) throw new IOException("Unexpected world transform for " + item.Name2);
            target.RemoveAt(index);
        }
        if (target.Count != 0) throw new IOException("Missing part placements");
    }

    static int DocumentType(string file) {
        return Array.IndexOf(new[] {"", ".sldprt", ".sldasm", ".slddrw"}, Path.GetExtension(file).ToLowerInvariant());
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
            double volume = Volume(doc);
            row["originalMM3"] = volume;
            if (type == 1) {
                var bodies = ((PartDoc)doc).GetBodies2(0, false) as object[];
                row["originalSolids"] = bodies == null ? 0 : bodies.Length;
                row["originalVisibleSolids"] = Visible((PartDoc)doc);
                if (bodies == null || bodies.Length != actual.Solids)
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
                CheckPlacements(items, actual);
            }
            if (Math.Abs(volume - actual.VolumeMM3) > Math.Max(1e-6, volume * 1e-5))
                throw new IOException("Volume differs from original");
        } finally {
            if (doc != null && String.Equals(file, doc.GetPathName(), StringComparison.OrdinalIgnoreCase))
                sw.CloseDoc(doc.GetTitle());
        }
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
                var bodies = ((PartDoc)doc).GetBodies2(0, false) as object[];
                if (bodies == null || bodies.Length == 0) throw new IOException("No solids");
                row["solids"] = actual.Solids = bodies.Length;
                row["visibleSolids"] = Visible((PartDoc)doc);
                row["hiddenMM3"] = actual.HiddenVolumes = HiddenVolumes(bodies);
                if (expected != null) CheckVisibility(bodies, expected);
                row["faces"] = bodies.Sum(b => ((Body2)b).GetFaceCount());
            } else {
                var items = ((AssemblyDoc)doc).GetComponents(false) as object[];
                if (items == null || items.Length == 0 ||
                    items.Cast<Component2>().Any(c => c.GetModelDoc2() == null || c.Transform2 == null))
                    throw new IOException("Missing or unresolved component");
                row["components"] = actual.Components = items.Length;
                actual.Placements = items.Cast<Component2>().Where(c => ((ModelDoc2)c.GetModelDoc2()).GetType() == 1)
                    .Select(c => ((double[])c.Transform2.ArrayData).Take(13).ToArray()).ToArray();
                if (expected != null && items.Length != expected.Components)
                    throw new IOException("Component count differs from openSolid");
                if (expected != null) {
                    if (items.Cast<Component2>().Any(c => !c.IsFixed()))
                        throw new IOException("Unexpected floating component");
                    CheckPlacements(items, expected);
                    row["placements"] = expected.Placements.Length;
                }
            }
            double before = Volume(doc);
            row["volumeMM3"] = actual.VolumeMM3 = before;
            if (expected != null) {
                row["sourceMM3"] = expected.VolumeMM3;
                if (Math.Abs(expected.VolumeMM3 - before) > Math.Max(1e-6, expected.VolumeMM3 * 1e-5))
                    throw new IOException("Volume differs from openSolid");
            }
            if (!doc.ForceRebuild3(false)) throw new IOException("Rebuild failed");
            if (expected != null && type == 1)
                CheckVisibility(((PartDoc)doc).GetBodies2(0, false) as object[], expected);
            if (expected != null && type == 2)
                CheckPlacements((object[])((AssemblyDoc)doc).GetComponents(false), expected);
            double after = Volume(doc);
            row["rebuiltMM3"] = after;
            if (Math.Abs(after - before) > Math.Max(1e-6, before * 1e-7))
                throw new IOException("Volume changed on rebuild");
            return actual;
        } finally {
            if (doc != null && String.Equals(file, doc.GetPathName(), StringComparison.OrdinalIgnoreCase))
                sw.CloseDoc(doc.GetTitle());
        }
    }

    static double Volume(ModelDoc2 doc) {
        int status;
        // Use maximum accuracy for curved faces. The default integration
        // varies with the document's mass property preferences.
        var data = (double[])doc.Extension.GetMassProperties2(2, out status, false);
        if (data == null || data.Length < 6 || status != 0 || !(data[3] > 0) || Double.IsInfinity(data[3]))
            throw new IOException("Missing volume");
        return data[3] * 1e9;
    }
}

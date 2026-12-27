// Optional, read-only cross-check for thin offset walls and open sheets.
// SOLIDWORKS mass integration can lose precision on these shapes even at
// high accuracy. Integrate the actual SOLIDWORKS surfaces independently.
// This code is built only by verify-solidworks.ps1.
using System;
using System.Linq;
using System.Runtime.InteropServices;
using SolidWorks.Interop.sldworks;
using SolidWorks.Interop.swconst;

internal static class SurfaceIntegral {
    // Positive abscissae and weights of Gauss-Legendre rules on [-1,1].
    static readonly double[][] Rules = {
        new double[] {
            .1252334085114689, .2491470458134028, .3678314989981802, .2334925365383548,
            .5873179542866175, .2031674267230659, .7699026741943047, .1600783285433462,
            .9041172563704749, .1069393259953184, .9815606342467192, .0471753363865118
        },
        new double[] {
            .0950125098376374, .1894506104550685, .2816035507792589, .1826034150449236,
            .4580167776572274, .1691565193950025, .6178762444026437, .1495959888165767,
            .7554044083550030, .1246289712555339, .8656312023878318, .0951585116824928,
            .9445750230732326, .0622535239386479, .9894009349916499, .0271524594117541
        }
    };

    // GetBSurfParams2 returns (uOrder,vOrder) and (uCount,vCount) as
    // pairs of packed 32-bit integers. Only use knot locations to split
    // the quadrature. All points and derivatives come from Evaluate.
    static bool Spans(Surface surface, out double[] u, out double[] v) {
        u = v = null;
        bool sense;
        Surface basis = surface;
        if (surface.IsOffset()) {
            object underlying;
            surface.GetOffsetSurfParams2(out underlying, out sense);
            basis = underlying as Surface;
        }
        if (basis == null || basis.Identity() != (int)swSurfaceTypes_e.BSURF_TYPE) return false;
        var data = basis.GetBSurfParams2(false, false, new double[3], 1e-9, out sense) as double[];
        if (data == null || data.Length < 4) return false;
        long orders = BitConverter.DoubleToInt64Bits(data[0]), counts = BitConverter.DoubleToInt64Bits(data[1]);
        long nu = (uint)orders + (long)(uint)counts, nv = (orders >> 32) + (counts >> 32);
        if (nu < 4 || nv < 4 || nu + nv > data.Length - 4 || nu + nv > 4096) return false;
        u = data.Skip(4).Take((int)nu).Distinct().ToArray();
        v = data.Skip(4 + (int)nu).Take((int)nv).Distinct().ToArray();
        return u.Length >= 2 && v.Length >= 2;
    }

    // A face can use only a trimmed portion of its spline. Require a
    // single loop and a distinct physical edge along each parameter side.
    static bool FullPatch(Face2 face, Surface surface, double[] u, double[] v) {
        if (face.GetLoopCount() != 1 || face.GetEdgeCount() != 4) return false;
        double[] b = (double[])face.GetUVBounds();
        double[] range = {u[0], u.Last(), v[0], v.Last()};
        for (int i = 0; i < 4; i++)
            if (Math.Abs(b[i]-range[i]) > 1e-8 * (range[i|1]-range[i & ~1])) return false;
        var edges = ((object[])face.GetEdges()).Cast<Edge>().ToList();
        for (int side = 0; side < 4; side++) {
            int axis = side < 2 ? 2 : 0;
            var samples = Enumerable.Range(0, 9).Select(i => {
                double t = range[axis] + (range[axis+1]-range[axis])*i/8;
                return (double[])(side < 2 ? surface.Evaluate(range[side], t, 0, 0)
                                           : surface.Evaluate(t, range[side], 0, 0));
            }).ToArray();
            var match = edges.FirstOrDefault(e => samples.All(p => {
                var q = e.GetClosestPointOn(p[0], p[1], p[2]) as double[];
                return q != null && q.Length >= 3 && Math.Abs(q[0]-p[0]) <= 1e-8 &&
                    Math.Abs(q[1]-p[1]) <= 1e-8 && Math.Abs(q[2]-p[2]) <= 1e-8;
            }));
            if (match == null) return false;
            edges.Remove(match);
        }
        return true;
    }

    static double Sample(double[] rule, int i, double a, double b) {
        return ((a+b) + (i%2 == 0 ? -1 : 1) * rule[i & ~1] * (b-a)) / 2;
    }

    static double Integrate(Surface surface, double[] u, double[] v, bool volume, double[] rule) {
        double sum = 0;
        for (int k = 1; k < u.Length; k++) for (int l = 1; l < v.Length; l++) {
            double cell = (u[k]-u[k-1]) * (v[l]-v[l-1]) / 4;
            if (!(cell > 0)) return double.NaN;
            for (int i = 0; i < rule.Length; i++) for (int j = 0; j < rule.Length; j++) {
                var p = (double[])surface.Evaluate(Sample(rule, i, u[k-1], u[k]), Sample(rule, j, v[l-1], v[l]), 1, 1);
                double x = p[4]*p[8]-p[5]*p[7], y = p[5]*p[6]-p[3]*p[8], z = p[3]*p[7]-p[4]*p[6];
                // dA = |du x dv|. The divergence theorem gives the signed
                // volume contribution p . (du x dv) / 3 for closed solids.
                double term = volume ? (p[0]*x+p[1]*y+p[2]*z)/3 : Math.Sqrt(x*x+y*y+z*z);
                sum += cell * rule[i|1] * rule[j|1] * term;
            }
        }
        return sum;
    }

    public static double Measure(Body2 body, bool volume, double standard) {
        // Unavailable parameter data, trims and inconclusive integrals keep
        // the standard API measurement, with the same acceptance criteria.
        if (body.GetFaceCount() > 32) return standard;
        try {
            var faces = ((object[])body.GetFaces()).Cast<Face2>().ToArray();
            if (volume && !faces.Any(f => ((Surface)f.GetSurface()).IsOffset())) return standard;
            if (!volume && faces.All(f => ((Surface)f.GetSurface()).IsPlane())) return standard;
            var totals = new double[2];
            int cells = 0;
            foreach (var f in faces) {
                Surface s = (Surface)f.GetSurface();
                double[] u, v;
                if (!volume && s.IsPlane()) {
                    // A planar trim need not fill its UV rectangle. Query the
                    // measure of a temporary sheet carrying the actual trim.
                    Body2 patch = (Body2)f.CreateSheetBody();
                    if (patch == null) return standard;
                    try {
                        var m = patch.GetMassProperties(1) as double[];
                        if (m == null || m.Length < 4 || !(m[3] > 0)) return standard;
                        totals[0] += m[3]*1e6;
                        totals[1] += m[3]*1e6;
                    } finally { Marshal.ReleaseComObject(patch); }
                    continue;
                }
                if (!Spans(s, out u, out v)) return standard;
                // A single quintic span can have sharply varying metric.
                // Divide the same parameter domain for both quadrature
                // orders, without changing either acceptance threshold.
                if (!volume && u.Length == 2 && v.Length == 2) {
                    u = new[] {u[0], .5*(u[0]+u[1]), u[1]};
                    v = new[] {v[0], .5*(v[0]+v[1]), v[1]};
                }
                cells += (u.Length-1)*(v.Length-1);
                if (cells > 128 || !FullPatch(f, s, u, v)) return standard;
                double scale = volume ? (f.FaceInSurfaceSense() ? -1e9 : 1e9) : 1e6;
                for (int k = 0; k < Rules.Length; k++) totals[k] += scale * Integrate(s, u, v, volume, Rules[k]);
            }
            double value = totals[1];
            if (value > 0 && Math.Abs(totals[0]-value) <= Math.Max(1e-8, value*1e-8) &&
                Math.Abs(standard-value) <= standard*1e-3) return value;
        } catch (COMException) {
        } catch (InvalidCastException) {
        }
        return standard;
    }
}

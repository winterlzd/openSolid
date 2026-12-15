// Keep this adapter local to the fitter. Other consumers use the original
// evaluator, including all final error checks and STEP serialization.
const geometry = require("sldprt/src/geom/eval.js");
const { projectSpine, evaluateSpine } = require("./project.js");
module.exports = {
  ...geometry,
  curveProject: projectSpine,
  bsplineCurve: evaluateSpine,
  curvePoint(c,t) {
    return c.type === "bspline" ? evaluateSpine(c,t).p : geometry.curvePoint(c,t);
  },
  curveTangent(c,t) {
    return c.type === "bspline" ? evaluateSpine(c,t).d : geometry.curveTangent(c,t);
  },
};

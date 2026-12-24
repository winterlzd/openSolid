// Build an 8 x 8 test array from an unmodified CAx-IF AS1 sample. The source
// geometry and subassembly hierarchy are referenced, never tessellated here.
// See ASSEMBLY_PERFORMANCE.md for the pinned input. Only this layout is supported.
import { readFileSync, writeFileSync } from "node:fs";
import { createHash } from "node:crypto";

const [, , input, output] = process.argv;
if (!input || !output) throw new Error("bun scripts/bench-step-array.ts as1-oc-214.stp array.step");
const bytes = readFileSync(input);
if (createHash("sha256").update(bytes).digest("hex") !== "bc7964773fa00c1ddedc80b58930ae531f91cfc5f1f42d693f903b4dc88c21ca") {
  throw new Error("输入文件与基准样件不一致");
}
const source = bytes.toString("latin1");
const records: string[] = [];
let next = 100000;
function add(record: string) {
  const id = `#${next++}`;
  records.push(`${id} = ${record};`);
  return id;
}
const product = add("PRODUCT('AS1-array','AS1-array','',(#8))");
const form = add(`PRODUCT_DEFINITION_FORMATION('','',${product})`);
const root = add(`PRODUCT_DEFINITION('design','',${form},#9)`);
const shape = add(`PRODUCT_DEFINITION_SHAPE('','',${root})`);
const axes = ["#11"];
for (let i = 0; i < 64; ++i) {
  const point = add(`CARTESIAN_POINT('',(${(i%8)*300}.,${Math.floor(i/8)*300}.,0.))`);
  axes.push(add(`AXIS2_PLACEMENT_3D('',${point},#13,#14)`));
}
const rep = add(`SHAPE_REPRESENTATION('',(${axes.join(",")}),#31)`);
add(`SHAPE_DEFINITION_REPRESENTATION(${shape},${rep})`);
for (let i = 1; i < axes.length; ++i) {
  const use = add(`NEXT_ASSEMBLY_USAGE_OCCURRENCE('${100+i}','AS1-${i}','',${root},#5,$)`);
  const placement = add(`PRODUCT_DEFINITION_SHAPE('Placement','',${use})`);
  const transform = add(`ITEM_DEFINED_TRANSFORMATION('','',#11,${axes[i]})`);
  const relation = add(`( REPRESENTATION_RELATIONSHIP('','',#10,${rep}) REPRESENTATION_RELATIONSHIP_WITH_TRANSFORMATION(${transform}) SHAPE_REPRESENTATION_RELATIONSHIP() )`);
  add(`CONTEXT_DEPENDENT_SHAPE_REPRESENTATION(${relation},${placement})`);
}
const end = source.lastIndexOf("ENDSEC;");
writeFileSync(output, source.slice(0,end) + records.join("\n") + "\n" + source.slice(end), {encoding:"latin1", flag:"wx"});

import { Quaternion, Vector3 } from "three";
import { t } from "./i18n";

const axes = ["x", "y", "z"] as const;
const axisViews = {
  x: [["left", "左视"], ["right", "右视"]],
  y: [["bottom", "下视"], ["top", "上视"]],
  z: [["back", "后视"], ["front", "前视"]],
} as const;

// Vertices of the bevelled cube are permutations of (±1, ±.76, ±.45).
// The extreme vertices along any face, edge or corner direction form its facet.
const vertices = axes.flatMap(axis => axes.filter(other => other !== axis).flatMap(other => {
  const vertex = new Vector3().setScalar(.45);
  vertex[axis] = 1;
  vertex[other] = .76;
  return [-1, 1].flatMap(x => [-1, 1].flatMap(y => [-1, 1].map(z =>
    vertex.clone().multiply(new Vector3(x, y, z)))));
}));

const facets = [-1, 0, 1].flatMap(x => [-1, 0, 1].flatMap(y => [-1, 0, 1].map(z =>
  new Vector3(x, y, z)))).filter(dir => dir.lengthSq()).map(dir => {
  const normal = dir.clone().normalize();
  const u = new Vector3().crossVectors(normal, Math.abs(normal.y) < .9 ? new Vector3(0, 1, 0) : new Vector3(0, 0, 1)).normalize();
  const v = new Vector3().crossVectors(normal, u);
  const distance = Math.max(...vertices.map(p => p.dot(normal)));
  const points = vertices.filter(p => distance - p.dot(normal) < 1e-8)
    .sort((a, b) => Math.atan2(a.dot(v), a.dot(u)) - Math.atan2(b.dot(v), b.dot(u)));
  const directions = axes.filter(axis => dir[axis]).map(axis => axisViews[axis][dir[axis] > 0 ? 1 : 0]);
  return { normal, points, directions, iso: dir.x === 1 && dir.y === 1 && dir.z === 1 };
});

const svgNS = "http://www.w3.org/2000/svg";

export function orientationCube(
  rotation: Quaternion,
  onView: (view: string) => void,
  onDirection: (normal: Vector3) => void,
): SVGSVGElement {
  const svg = document.createElementNS(svgNS, "svg");
  svg.classList.add("orient-cube");
  svg.setAttribute("viewBox", "-175 -175 350 350");
  svg.setAttribute("role", "group");
  svg.setAttribute("aria-label", t("视图选择立方体"));
  const toCamera = rotation.clone().invert();
  for (const { normal, points, directions, iso } of facets) {
    const depth = normal.clone().applyQuaternion(toCamera).z;
    if (depth < .04) continue;
    const polygon = document.createElementNS(svgNS, "polygon");
    polygon.setAttribute("points", points.map(vertex => {
      const p = vertex.clone().applyQuaternion(toCamera);
      return `${p.x * 105},${-p.y * 105}`;
    }).join(" "));
    polygon.setAttribute("role", "button");
    polygon.setAttribute("tabindex", "0");
    const label = iso ? t("等轴测") : directions.map(([, label]) => t(label)).join(" · ");
    polygon.setAttribute("aria-label", label);
    polygon.setAttribute("class", directions.length === 1 ? "orient-cube-face" : "orient-cube-bevel");
    const title = document.createElementNS(svgNS, "title");
    title.textContent = label;
    polygon.append(title);
    const view = iso ? "iso" : directions.length === 1 ? directions[0]![0] : undefined;
    const select = () => view ? onView(view) : onDirection(normal);
    polygon.addEventListener("click", select);
    polygon.addEventListener("keydown", e => {
      if (e.key !== "Enter" && e.key !== " ") return;
      e.preventDefault();
      e.stopPropagation();
      if (!e.repeat) select();
    });
    svg.append(polygon);
  }
  return svg;
}

const cubeSides = {
  back: "11,2 25,2 25,16 11,16",
  bottom: "5,22 19,22 25,16 11,16",
  left: "5,8 11,2 11,16 5,22",
  top: "5,8 19,8 25,2 11,2",
  right: "19,8 25,2 25,16 19,22",
  front: "5,8 19,8 19,22 5,22",
};

export function orientationFaceIcon(view: keyof typeof cubeSides): string {
  return `<svg viewBox="0 0 30 24" aria-hidden="true"><path d="M5 8h14v14H5z M5 8l6-6h14v14l-6 6 M19 8l6-6" class="orient-icon-wire"/><path d="M5 22l6-6h14 M11 16V2" class="orient-icon-hidden"/><polygon points="${cubeSides[view]}" class="orient-icon-face"/></svg>`;
}

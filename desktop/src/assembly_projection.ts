import * as THREE from "three";
import { LineSegments2 } from "three/examples/jsm/lines/LineSegments2.js";
import type { ProjectionSource } from "./assembly_batches";

// SwiftShader and llvmpipe can spend seconds on the repeated screen-space
// quads in a large fastener pattern, even in a single instanced draw.
// In an orthographic view the colour and *relative depth* are invariant
// under translation. Render the real part and its real strokes once and
// composite them at each instance's depth, retaining bores and occlusion.
// The original geometry always owns the picks, planes and mates.
const maxFamilies = 4;
const maxSize = 768;
const maxInstances = 4096;

export function projectedSize(src: ProjectionSource, unitsPerPixel: number) {
  const { sample, count } = src;
  if (count < 16 || count > maxInstances || !(unitsPerPixel > 0)) return 0;
  const g = sample.mesh.geometry;
  const triangles = (g.index?.count ?? g.getAttribute("position").count) / 3;
  const segments = sample.edges?.visible ? (sample.localEdges?.length ?? 0) / 6 : 0;
  if (count * triangles < 120_000 && count * segments < 50_000) return 0;
  if (!g.boundingSphere) g.computeBoundingSphere();
  const diameter = 2*g.boundingSphere!.radius*sample.group.matrix.getMaxScaleOnAxis();
  // Leave room for the edges and round to reduce allocations while zooming.
  const size = Math.ceil((diameter / unitsPerPixel + 12)/16)*16;
  return size > 0 && size <= maxSize ? size : 0;
}

class Projection {
  private readonly target = new THREE.WebGLRenderTarget(1,1,{
    minFilter: THREE.NearestFilter, magFilter: THREE.NearestFilter,
    colorSpace: THREE.SRGBColorSpace,
    depthTexture: new THREE.DepthTexture(1,1,THREE.UnsignedIntType),
  });
  // With directional + hemisphere lights and no reflection map, the
  // standard material is affine in the per-component linear base colour.
  // Measure the constant term and the response at 50% grey. This retains
  // specular highlights and edge ink even for the eight default colours.
  private readonly base = new THREE.WebGLRenderTarget(1,1,{
    minFilter: THREE.NearestFilter, magFilter: THREE.NearestFilter,
    colorSpace: THREE.SRGBColorSpace,
  });
  private readonly camera = new THREE.OrthographicCamera();
  private readonly uniforms = {
    tile: { value: this.target.texture }, depths: { value: this.target.depthTexture },
    base: { value: this.base.texture }, palette: { value: false },
    center: { value: new THREE.Vector3() }, extent: { value: new THREE.Vector3() },
  };
  private readonly material = new THREE.ShaderMaterial({
    uniforms: this.uniforms,
    vertexShader: `
      uniform vec3 center, extent;
      varying vec2 tex;
      varying float zCenter;
      varying vec3 tint;
      void main() {
        tint = 2.*instanceColor;
        vec4 p = projectionMatrix * modelViewMatrix * instanceMatrix * vec4(center, 1.);
        p.xy += position.xy * extent.xy;
        zCenter = .5 + .5*p.z;
        p.z = clamp(p.z, -.999, .999);
        gl_Position = p;
        tex = uv;
      }`,
    fragmentShader: `
      uniform sampler2D tile, depths, base;
      uniform bool palette;
      varying vec3 tint;
      uniform vec3 extent;
      varying vec2 tex;
      varying float zCenter;
      void main() {
        vec4 c = texture2D(tile, tex);
        if (c.a < .01) discard;
        float z = zCenter + (texture2D(depths, tex).r - .5)*extent.z;
        if (z < 0. || z > 1.) discard;
        gl_FragDepth = z;
        if (palette) c.rgb = mix(texture2D(base,tex).rgb, c.rgb, tint);
        gl_FragColor = vec4(c.rgb / c.a, 1.);
        #include <colorspace_fragment>
      }`,
  });
  readonly copies = new THREE.InstancedMesh(new THREE.PlaneGeometry(), this.material, maxInstances);

  constructor() {
    this.copies.setColorAt(0,new THREE.Color());
    this.copies.frustumCulled = false;
    this.copies.name = "assembly-orthographic-copies";
  }

  prepare(renderer: THREE.WebGLRenderer, src: ProjectionSource, lights: THREE.Scene,
          view: THREE.OrthographicCamera, size: number, units: number) {
    const { group, mesh, edges } = src.sample;
    const camera = this.camera;
    const span = size*units;
    const center = mesh.geometry.boundingSphere!.center;
    camera.left = camera.bottom = -span/2;
    camera.right = camera.top = span/2;
    camera.near = 0;
    camera.far = span;
    camera.quaternion.copy(view.quaternion);
    camera.position.copy(center).applyMatrix4(group.matrix)
      .addScaledVector(new THREE.Vector3(0,0,1).applyQuaternion(view.quaternion), span/2);
    camera.updateProjectionMatrix();

    const part = new THREE.Mesh(mesh.geometry, mesh.material);
    part.matrixAutoUpdate = false;
    part.matrix.copy(group.matrix);
    const line = edges?.visible ? new LineSegments2(edges.geometry, edges.material) : null;
    if (line) {
      line.matrixAutoUpdate = false;
      line.matrix.copy(group.matrix);
      // A render target uses physical pixels. LineSegments2 otherwise
      // takes its resolution from the default framebuffer's CSS viewport.
      line.onBeforeRender = () => {};
      lights.add(line);
    }
    lights.add(part);
    const width = line?.material.linewidth;
    const resolution = line?.material.resolution.clone();
    const color = mesh.material.color.clone();
    const palette = !mesh.material.envMap;
    this.uniforms.palette.value = palette;
    try {
      if (line) {
        line.material.resolution.set(size,size);
        line.material.linewidth = width! * renderer.getPixelRatio();
      }
      if (palette) {
        this.base.setSize(size,size);
        renderer.setRenderTarget(this.base);
        renderer.clear(true,true,false);
        mesh.material.color.setRGB(0,0,0);
        renderer.render(lights, camera);
        mesh.material.color.setRGB(.5,.5,.5);
      }
      this.target.setSize(size,size);
      renderer.setRenderTarget(this.target);
      renderer.clear(true,true,false);
      renderer.render(lights, camera);
    } finally {
      mesh.material.color.copy(color);
      lights.remove(part);
      if (line) {
        lights.remove(line);
        line.material.resolution.copy(resolution!);
        line.material.linewidth = width!;
      }
    }

    const { width:w, height:h } = renderer.domElement;
    this.uniforms.extent.value.set(2*size/w, 2*size/h, span/(view.far-view.near));
    this.uniforms.center.value.copy(center);
    let offset = 0;
    for (const {solid} of src.draws) {
      this.copies.instanceMatrix.array.set(solid.instanceMatrix.array.subarray(0,solid.count*16),offset*16);
      this.copies.instanceColor!.array.set(solid.instanceColor!.array.subarray(0,solid.count*3),offset*3);
      offset += solid.count;
    }
    this.copies.count = src.count;
    this.copies.instanceMatrix.clearUpdateRanges();
    this.copies.instanceMatrix.addUpdateRange(0,offset*16);
    this.copies.instanceMatrix.needsUpdate = true;
    this.copies.instanceColor!.clearUpdateRanges();
    this.copies.instanceColor!.addUpdateRange(0,offset*3);
    this.copies.instanceColor!.needsUpdate = true;
  }

  dispose() {
    this.target.dispose();
    this.base.dispose();
    this.copies.dispose();
    this.copies.geometry.dispose();
    this.material.dispose();
  }
}

export class AssemblyProjection {
  private readonly slots: Projection[] = [];
  private readonly view = new THREE.Matrix4();
  private readonly clip = new THREE.Matrix4();
  private readonly box = new THREE.Box3();
  culled = 0;

  draw(renderer: THREE.WebGLRenderer, scene: THREE.Scene, camera: THREE.OrthographicCamera,
       sources: Map<string,ProjectionSource>, drawScene: () => void) {
    const {width, height} = renderer.domElement;
    const units = (camera.top-camera.bottom)/(camera.zoom*height);
    const pending: { source: ProjectionSource; size: number }[] = [];
    const subset: { source: ProjectionSource; visible: THREE.Group[] }[] = [];
    this.culled = 0;
    this.view.multiplyMatrices(camera.projectionMatrix,camera.matrixWorldInverse);
    // In a detail view the part can be larger than a whole target.
    // A single instanced draw (especially the fat lines) would still
    // transform every copy. Switch to the real, visible components for
    // this pass alone. Pad the clip box for antialiasing and edge width.
    const x=1+12/width, y=1+12/height;
    for (const source of sources.values()) {
      const size = projectedSize(source, units);
      if (size && pending.length<maxFamilies) {
        pending.push({source, size});
        continue;
      }
      if (source.count < 16) continue;
      const g = source.sample.mesh.geometry;
      if (!g.boundingBox) g.computeBoundingBox();
      const visible = source.groups.filter(group=>{
        this.clip.multiplyMatrices(this.view,group.matrix);
        const {min,max}=this.box.copy(g.boundingBox!).applyMatrix4(this.clip);
        return min.x<=x && max.x>=-x && min.y<=y && max.y>=-y && min.z<=1 && max.z>=-1;
      });
      if (visible.length*2<source.count) {
        this.culled += source.count-visible.length;
        subset.push({source, visible});
      }
    }
    if (!pending.length && !subset.length) { drawScene(); return 0; }
    if (pending.length) this.prepare(renderer,scene,camera,pending,units);
    const hidden: THREE.Object3D[] = [];
    const hide = (source:ProjectionSource) => {
      for (const {solid,lines} of source.draws) {
        if (solid.visible) { solid.visible=false; hidden.push(solid); }
        if (lines?.visible) { lines.visible=false; hidden.push(lines); }
      }
    };
    let count = 0;
    try {
      for (const {source,visible} of subset) {
        hide(source);
        for (const group of visible) group.visible=true;
      }
      for (const [i, {source}] of pending.entries()) {
        hide(source);
        scene.add(this.slots[i]!.copies);
        count += source.count;
      }
      drawScene();
    } finally {
      for (const {visible} of subset) for (const group of visible) group.visible=false;
      for (let i=0;i<pending.length;i++) scene.remove(this.slots[i]!.copies);
      for (const obj of hidden) obj.visible=true;
    }
    return count;
  }

  private prepare(renderer:THREE.WebGLRenderer, scene:THREE.Scene, camera:THREE.OrthographicCamera,
                  pending:{source:ProjectionSource;size:number}[], units:number) {
    const lights = new THREE.Scene();
    for (const child of scene.children) {
      if (child instanceof THREE.HemisphereLight || child instanceof THREE.DirectionalLight) {
        const copy = child.clone();
        copy.castShadow = false;
        lights.add(copy);
      }
    }
    const target = renderer.getRenderTarget();
    const alpha = renderer.getClearAlpha();
    try {
      renderer.setClearAlpha(0);
      for (const [i, {source,size}] of pending.entries()) {
        const slot = this.slots[i] ??= new Projection();
        slot.prepare(renderer,source,lights,camera,size,units);
      }
    } finally {
      renderer.setRenderTarget(target);
      renderer.setClearAlpha(alpha);
    }
  }

  dispose() {
    for (const slot of this.slots) slot.dispose();
    this.slots.length = 0;
  }
}

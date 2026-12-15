import * as THREE from "three";
import type { NavigationGesture } from "./navigation";

// Project the current depth sample into the last camera. This keeps the
// rotation pivot sharp and gives near and far faces different velocities.
export class MotionBlur {
  private target?: THREE.WebGLRenderTarget;
  private readonly scene = new THREE.Scene();
  private readonly camera = new THREE.Camera();
  private readonly current = new THREE.Matrix4();
  private readonly previous = new THREE.Matrix4();
  private readonly reprojection = new THREE.Matrix4();
  private readonly size = new THREE.Vector2();
  private readonly geometry = new THREE.PlaneGeometry(2, 2);
  private readonly material = new THREE.ShaderMaterial({
    depthTest: false, depthWrite: false,
    uniforms: {
      image: { value: null }, depthMap: { value: null },
      previousClip: { value: this.reprojection }, pixels: { value: this.size },
    },
    vertexShader: `
      varying vec2 vUv;
      void main() { vUv = uv; gl_Position = vec4(position.xy, 0., 1.); }
    `,
    fragmentShader: `
      varying vec2 vUv;
      uniform sampler2D image, depthMap;
      uniform mat4 previousClip;
      uniform vec2 pixels;
      void main() {
        float z = texture2D(depthMap, vUv).r;
        vec4 p = previousClip * vec4(vec3(vUv, z) * 2. - 1., 1.);
        vec4 c = texture2D(image, vUv);
        if (z < 1. && p.w > 0.) {
          vec2 delta = (p.xy / p.w * .5 + .5 - vUv) * pixels;
          // Half-frame exposure, capped at eight backing pixels. Weight the
          // current sample most heavily to retain thin structural edges.
          vec2 stepUV = delta * min(.5, 8. / max(length(delta), .001)) / (4. * pixels);
          c *= .4;
          for (int i = 1; i <= 4; i++) c += .15 * texture2D(image, vUv + float(i) * stepUV);
        }
        // The transparent WebView expects premultiplied sRGB. Unpremultiply
        // before the nonlinear transfer, then restore the original coverage.
        gl_FragColor = vec4(c.rgb / max(c.a, .0001), c.a);
        #include <colorspace_fragment>
        gl_FragColor.rgb *= c.a;
      }
    `,
  });
  poseChanged = false;
  private lastCamera?: THREE.Camera;
  private revision?: number;

  constructor() {
    const quad = new THREE.Mesh(this.geometry, this.material);
    quad.frustumCulled = false;
    this.scene.add(quad);
  }

  warmup(renderer: THREE.WebGLRenderer) {
    // Only warm the fullscreen program. The depth buffer is allocated lazily.
    void renderer.compileAsync(this.scene, this.camera);
  }

  prepare(camera: THREE.Camera, revision: number | undefined, gesture?: NavigationGesture) {
    this.current.multiplyMatrices(camera.projectionMatrix, camera.matrixWorldInverse);
    this.poseChanged = this.lastCamera === camera && this.revision === revision && !this.current.equals(this.previous);
    const active = this.poseChanged && !!gesture && gesture !== "zoom";
    if (active) this.reprojection.copy(this.current).invert().premultiply(this.previous);
    this.previous.copy(this.current);
    this.lastCamera = camera;
    this.revision = revision;
    return active;
  }

  draw(renderer: THREE.WebGLRenderer, drawScene: () => void) {
    renderer.getDrawingBufferSize(this.size);
    const { x: w, y: h } = this.size;
    if (!this.target) {
      const depth = new THREE.DepthTexture(w, h, THREE.UnsignedInt248Type);
      depth.format = THREE.DepthStencilFormat;
      this.target = new THREE.WebGLRenderTarget(w, h, { depthTexture: depth, stencilBuffer: true });
      this.material.uniforms.image!.value = this.target.texture;
      this.material.uniforms.depthMap!.value = depth;
    }
    this.target.setSize(w, h);
    const old = renderer.getRenderTarget();
    try {
      renderer.setRenderTarget(this.target);
      drawScene();
    } finally {
      renderer.setRenderTarget(old);
    }
    renderer.render(this.scene, this.camera);
  }

  releaseTarget() {
    this.target?.dispose();
    this.target = undefined;
    this.material.uniforms.image!.value = null;
    this.material.uniforms.depthMap!.value = null;
  }

  dispose() {
    this.releaseTarget();
    this.material.dispose();
    this.geometry.dispose();
  }
}

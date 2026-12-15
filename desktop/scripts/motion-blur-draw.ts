// Read a one-pixel strip across a white rectangle. Only the trailing edge
// should soften, reversing when camera motion reverses.
import * as THREE from "three";
import { MotionBlur } from "../src/motion_blur";

const renderer = new THREE.WebGLRenderer({ stencil: true });
renderer.setSize(64, 32);
const gl = renderer.getContext();
const camera = new THREE.OrthographicCamera(-32, 32, 16, -16, .1, 50);
const scene = new THREE.Scene();
scene.add(new THREE.Mesh(new THREE.PlaneGeometry(32, 16), new THREE.MeshBasicMaterial()));
const blur = new MotionBlur();
function draw(x: number, moving: boolean) {
  camera.position.set(x, 0, 10);
  camera.updateMatrixWorld();
  const render = () => renderer.render(scene, camera);
  if (blur.prepare(camera, 1, moving ? "pan" : undefined)) blur.draw(renderer, render);
  else render();
  const strip = new Uint8Array(64 * 4);
  gl.readPixels(0, 16, 64, 1, gl.RGBA, gl.UNSIGNED_BYTE, strip);
  const values = [16, 32, 47].map(i => strip[i * 4]);
  if (gl.getError() !== gl.NO_ERROR) throw Error("WebGL motion pass failed");
  return values;
}
draw(-12, false);
const left = draw(0, true);
const stopped = draw(0, true);
draw(12, false);
const right = draw(0, true);
const off = draw(-12, false);
Object.assign(window, { motionSamples: { left, stopped, right, off } });
blur.dispose();
renderer.dispose();

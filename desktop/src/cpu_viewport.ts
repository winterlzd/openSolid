import * as THREE from "three";

// Linux WebKit can run with both GL and EGL unavailable. Reuse the display
// meshes, camera and hit targets; never synthesize a second CAD document.
// This bounded preview blends the nearest transparent shell. Shaders,
// multiple overlapping transparent layers and stencil caps use WebGL.
// Precise captures use the Go software renderer.
type Ink = THREE.Material & {
  color?: THREE.Color; linewidth?: number; size?: number;
  uniforms?: Record<string,{value:unknown}>;
};
// Two views of the same allocation. A covered opaque pixel is one word
// store, while translucent overlays still use channel-by-channel blending.
// Pack through a clamped view so rounding and byte order match ImageData.
function surfaceBuffer(ctx:CanvasRenderingContext2D,w:number,h:number) {
  const image=ctx.createImageData(w,h);
  const data=image.data;
  return {image,data,rgba:new Uint32Array(data.buffer,data.byteOffset,w*h)};
}
type PixelBuffer=ReturnType<typeof surfaceBuffer>;
type FrameBuffer = {
  width:number; height:number;
  pixels:PixelBuffer; depth:Float32Array;
};
type ProjectedCopy = {
  pixels: PixelBuffer; depth: Float32Array;
  width: number; height: number;
  left: number; top: number; near: number;
};
type TranslucentLayer = { base:Uint8ClampedArray; depth:Float32Array };

// Selection overlays tint the final visible surface, even when the user
// has selected a transparent component.
function paintPass(mat:Ink) {
  if (!mat.transparent || mat.depthWrite || mat.opacity >= 1) return 0;
  return mat.polygonOffset && mat.polygonOffsetFactor < 0 ? 2 : 1;
}

type Drawable = THREE.Mesh | THREE.Line | THREE.Points;

const axes = [[0,1],[0,2],[0,4],[1,3],[1,5],[2,3],[2,6],[3,7],[4,5],[4,6],[5,7],[6,7]] as const;
const light = new THREE.Vector3(-.38,.62,.69).normalize();

export class CPUViewport {
  private pixels?: PixelBuffer;
  // One bounded pair per resolution. In CPU-only mode wheel input and
  // release regularly alternate these buffers. Keep coverage scratch
  // space separate, never carry old depth or colour between frames.
  private gestureFrame?:FrameBuffer;
  private idleFrame?:FrameBuffer;
  private translucent?:TranslucentLayer;
  private readonly packedBytes=new Uint8ClampedArray([0,0,0,255]);
  private readonly packedWord=new Uint32Array(this.packedBytes.buffer);
  private readonly shadeTable=new Uint32Array(256);
  private readonly tableColor=new THREE.Color(-1,-1,-1);

  private pack(r:number,g:number,b:number) {
    this.packedBytes[0]=r;
    this.packedBytes[1]=g;
    this.packedBytes[2]=b;
    return this.packedWord[0]!;
  }
  private gradient?: { top: THREE.Color; bottom: THREE.Color; bytes: Uint8ClampedArray };
  private depth: Float32Array = new Float32Array(0);
  private readonly view = new THREE.Matrix4();
  private readonly local = new THREE.Matrix4();
  private readonly matrix = new THREE.Matrix4();
  private readonly cameraSpace = new THREE.Matrix4();
  private readonly projected = new THREE.Box3();
  private readonly crop = new THREE.Matrix4();
  // One set of per-frame projections, shared across uniform-limited
  // batches. Only the backing arrays are reused between camera poses.
  private readonly stamps = new Map<string,ProjectedCopy>();
  private readonly buffers: ProjectedCopy[] = [];
  private available = 0;
  private readonly normal = new THREE.Vector3();
  private readonly delta = new THREE.Vector3();
  private readonly a = new THREE.Vector3();
  private readonly b = new THREE.Vector3();
  private readonly c = new THREE.Vector3();
  private readonly color = new THREE.Color();
  private readonly tint = new THREE.Color();
  private width = 0;
  private height = 0;
  private work = 0;
  private remaining = 0;
  private linePixels = 0;
  private coarse = false;
  private message="";

  constructor(private ctx: CanvasRenderingContext2D, private status: HTMLElement) {
    status.className = "cpu-preview";
    status.setAttribute("role", "status");
    status.title = "WebGL 2 不可用。使用简化着色，透明度、剖切和材质效果受限。";
    ctx.canvas.parentElement?.appendChild(status);
  }

  private resize(w: number, h: number, moving: boolean) {
    const scale = Math.min(moving ? 1 : globalThis.devicePixelRatio || 1, Math.sqrt((moving ? 410000 : 1550000) / (w*h)));
    const width = Math.max(1, Math.floor(w*scale)), height = Math.max(1, Math.floor(h*scale));
    if (width === this.width && height === this.height) return;
    this.width = this.ctx.canvas.width = width;
    this.height = this.ctx.canvas.height = height;
    let next=moving?this.gestureFrame:this.idleFrame;
    if(next?.width!==width || next.height!==height){
      next={width,height,pixels:surfaceBuffer(this.ctx,width,height),depth:new Float32Array(width*height)};
      if(moving)this.gestureFrame=next;
      else this.idleFrame=next;
    }
    this.pixels=next.pixels;
    this.gradient = undefined;
    this.depth=next.depth;
  }

  // The opaque Linux navigation layer replaces the WebGL canvas. Match
  // its studio shader so the background cannot flash on button down/up.
  // Reuse the scanlines until the viewport or scene preset changes.
  private clear(top?: THREE.Color, bottom?: THREE.Color) {
    const dst = this.pixels!.data;
    if (!top || !bottom) { dst.fill(0); return; }
    const cached = this.gradient;
    if (!cached || cached.bytes.length !== dst.length || !cached.top.equals(top) || !cached.bottom.equals(bottom)) {
      const bytes = new Uint8ClampedArray(dst.length);
      const rows = new Uint32Array(bytes.buffer);
      for (let y=0; y<this.height; ++y) {
        const u = (y+.5)/this.height;
        const c = this.color.copy(top).lerp(bottom, u*u*(3-2*u));
        const i = y*this.width;
        bytes[i*4]=c.r*255; bytes[i*4+1]=c.g*255; bytes[i*4+2]=c.b*255; bytes[i*4+3]=255;
        rows.fill(rows[i]!,i+1,i+this.width);
      }
      this.gradient = {top:top.clone(),bottom:bottom.clone(),bytes};
    }
    dst.set(this.gradient!.bytes);
  }

  draw(scene: THREE.Scene, camera: THREE.Camera, w: number, h: number, moving: boolean,
       top?: THREE.Color, bottom?: THREE.Color, reason="") {
    if (w <= 0 || h <= 0) return 0;
    let calls=0;
    this.resize(w,h,moving);
    this.depth.fill(Infinity);
    this.stamps.clear();
    this.available = moving ? 180000 : 380000;
    this.clear(top,bottom);
    this.work = this.width*this.height*(moving ? 6 : 14);
    this.linePixels = Math.max(50000,this.width*this.height*(moving ? 2 : 6));
    this.remaining = moving ? 24000 : 125000;
    this.coarse = false;
    this.view.multiplyMatrices(camera.projectionMatrix, camera.matrixWorldInverse);
    scene.updateMatrixWorld();
    // Draw faces before strokes so rear edges can be depth tested. Include
    // instanced assembly copies using their actual local-to-world matrices.
    const ortho = camera instanceof THREE.OrthographicCamera;
    const strokes: Drawable[] = [];
    const fills: THREE.Mesh[] = [];
    scene.traverseVisible(o => {
      if (!o.layers.test(camera.layers)) return;
      if (!(o instanceof THREE.Mesh || o instanceof THREE.Line || o instanceof THREE.Points)) return;
      const mat = o.material as Ink;
      if (!mat.visible || !mat.color || !mat.colorWrite || mat.stencilWrite || mat.opacity <= 0) return;
      const g = o.geometry;
      if (g.hasAttribute("instanceStart") || o instanceof THREE.Line || o instanceof THREE.Points) {
        strokes.push(o);
        return;
      }
      if (mat.opacity >= .25 && g.hasAttribute("position")) fills.push(o);
    });
    // An overlay often reuses the exact face vertices. Draw it after the
    // solid, with the same depth convention as the GL selection material.
    // Traversal order alone changes when an edit preview replaces a body.
    fills.sort((a,b) => paintPass(a.material as Ink) - paintPass(b.material as Ink) || a.renderOrder-b.renderOrder);
    let layer:TranslucentLayer|undefined;
    for (const o of fills) {
      const mat=o.material as Ink;
      const g=o.geometry;
      const pass=paintPass(mat);
      if (pass===1 && !layer) {
        // Allocate only for a translucent assembly or part. Blend each
        // nearest fragment against the original solid, not the preceding
        // back faces. Keep the opaque depth for picking out visible edges.
        const n=this.depth.length;
        if (!this.translucent || this.translucent.depth.length<n) {
          this.translucent={base:new Uint8ClampedArray(4*n),depth:new Float32Array(n)};
        }
        layer=this.translucent;
        layer.base.set(this.pixels!.data);
        layer.depth.set(this.depth);
      }
      calls++;
      const positions = g.getAttribute("position");
      const start = g.drawRange.start;
      const end = Math.min(g.index?.count ?? positions.count, start+g.drawRange.count);
      const copies = o instanceof THREE.InstancedMesh ? o.count : 1;
      const reuse = ortho && o instanceof THREE.InstancedMesh && copies > 1 && !mat.transparent &&
        mat.depthTest && mat.depthWrite && !mat.vertexColors && end-start>=192;
      for (let k = 0; k < copies; k++) {
        if (o instanceof THREE.InstancedMesh) {
          o.getMatrixAt(k, this.local);
          this.local.premultiply(o.matrixWorld);
        } else this.local.copy(o.matrixWorld);
        this.matrix.multiplyMatrices(this.view, this.local);
        if (reuse && this.work>0 && this.projectCopy(o,mat,k,start,end,camera)) continue;
        // Offscreen originals must not spend the frame's triangle budget
        // before the selected component in a zoomed assembly is reached.
        if (ortho && (copies>1 || end-start>=192)) {
          if (!g.boundingBox) g.computeBoundingBox();
          const {min,max}=this.projected.copy(g.boundingBox!).applyMatrix4(this.matrix);
          if (min.x>1 || max.x< -1 || min.y>1 || max.y< -1 || min.z>1 || max.z< -1) continue;
        }
        if ((end-start)/3 > this.remaining || this.work < 0) {
          this.coarse = true;
          if (!g.boundingBox) g.computeBoundingBox();
          if (g.boundingBox) this.box(g.boundingBox);
          continue;
        }
        this.cameraSpace.multiplyMatrices(camera.matrixWorldInverse, this.local);
        this.triangles(o,mat,k,start,end,pass?mat.opacity:1,pass===1?layer:undefined);
      }
    }
    let budget = moving ? 20000 : 100000;
    for (const o of strokes.sort((a,b)=>a.renderOrder-b.renderOrder)) {
      const g = o.geometry, mat = o.material as Ink;
      const from = g.getAttribute("instanceStart");
      const pts = from || g.getAttribute("position");
      if (!pts) continue;
      const point = o instanceof THREE.Points;
      const stride = o instanceof THREE.LineSegments ? 2 : 1;
      const loop = o instanceof THREE.LineLoop;
      const first = from ? 0 : g.drawRange.start;
      const count = from ? Math.min((g as THREE.InstancedBufferGeometry).instanceCount, pts.count)
        : Math.min(g.index?.count ?? pts.count, first+g.drawRange.count) - (point || loop ? 0 : 1);
      // Dense assembly strokes address per-copy transforms in a shader
      // uniform. Painting just the local reference would leave stray edges
      // at the model origin.
      const matrices = from && mat.uniforms?.copyTransforms?.value;
      const copies = matrices instanceof Float32Array ? Number(mat.uniforms?.copyCount?.value) : 1;
      if ((count-first)*copies > budget || this.linePixels <= 0) { this.coarse = true; continue; }
      calls++;
      budget -= Math.max(0,count-first)*copies;
      this.matrix.multiplyMatrices(this.view,o.matrixWorld);
      this.color.copy(mat.color!).convertLinearToSRGB();
      const end = g.getAttribute("instanceEnd");
      const radius = Math.min(5, Math.floor((point ? mat.size ?? 4 : mat.linewidth ?? 1)/2));
      for (let k=0; k<copies && this.linePixels>0; ++k) {
        if (matrices instanceof Float32Array) {
          this.local.fromArray(matrices,k*16).premultiply(o.matrixWorld);
          this.matrix.multiplyMatrices(this.view,this.local);
        }
        for (let i=first; i<count && this.linePixels>0; i+=stride) {
          this.a.fromBufferAttribute(pts, g.index && !from ? g.index.getX(i) : i);
          if (point) this.b.copy(this.a);
          else if (from) this.b.fromBufferAttribute(end,i);
          else {
            const next = loop && i+1 === count ? first : i+1;
            this.b.fromBufferAttribute(pts,g.index?.getX(next) ?? next);
          }
          this.stroke(mat.depthTest, radius);
        }
      }
    }
    this.ctx.putImageData(this.pixels!.image,0,0);
    const label = "CPU 预览"+(reason?" · "+reason:"")+(this.coarse?" · 已简化大型几何":"");
    if (this.message!==label) this.status.textContent=this.message=label;
    return calls;
  }

  private triangles(o:THREE.Mesh,mat:Ink,copy:number,start:number,end:number,opacity:number,layer?:TranslucentLayer) {
    const g=o.geometry;
    const positions=g.getAttribute("position"),colors=g.getAttribute("color");
    this.remaining -= (end-start)/3;
    const vertexTint=copy>=0 && mat.vertexColors && colors;
    if (copy<0) this.tint.setRGB(1,1,1);
    else if (o instanceof THREE.InstancedMesh && o.instanceColor) o.getColorAt(copy,this.tint);
    else this.tint.copy(mat.color!);
    // Flat-shaded coplanar triangles and surfaces turned away from the
    // studio light often share a colour. Avoid repeating sRGB conversion.
    let lastLight=-1,packed=0;
    for (let i=start; i+2<end; i+=3) {
      if (this.work<0) {this.coarse=true;break}
      const id=g.index?.getX(i) ?? i;
      this.a.fromBufferAttribute(positions,id);
      this.b.fromBufferAttribute(positions,g.index?.getX(i+1) ?? i+1);
      this.c.fromBufferAttribute(positions,g.index?.getX(i+2) ?? i+2);
      this.normal.subVectors(this.b,this.a).cross(this.delta.subVectors(this.c,this.a)).transformDirection(this.cameraSpace);
      this.project(this.a); this.project(this.b); this.project(this.c);
      const shade=Math.max(0,this.normal.dot(light));
      if (vertexTint || shade!==lastLight) {
        if (vertexTint) this.color.fromBufferAttribute(vertexTint,id);
        else this.color.copy(this.tint);
        this.color.multiplyScalar(.40+.60*shade).convertLinearToSRGB();
        packed=this.pack(this.color.r*255,this.color.g*255,this.color.b*255);
        lastLight=shade;
      }
      this.fill(mat.depthTest,opacity,packed,layer);
    }
  }

  // Under orthographic projection, translating an opaque part changes
  // every screen point by one constant XYZ delta. Rasterize the shape
  // once per orientation, then place its coverage and depth, rounded to
  // the nearest screen pixel. No texture or copy survives a camera change.
  private projectCopy(o:THREE.InstancedMesh,mat:Ink,k:number,start:number,end:number,camera:THREE.Camera) {
    const g=o.geometry;
    const e=this.local.elements;
    const key=`${g.id}:${e[0]},${e[1]},${e[2]},${e[4]},${e[5]},${e[6]},${e[8]},${e[9]},${e[10]}`;
    let tile=this.stamps.get(key);
    const m=this.matrix.elements;
    const tx=m[12]*this.width*.5,ty=-m[13]*this.height*.5,tz=m[14];
    if (!tile) {
      if (!g.boundingBox) g.computeBoundingBox();
      const box=this.projected.copy(g.boundingBox!).applyMatrix4(this.matrix);
      if (box.min.x>1 || box.max.x< -1 || box.min.y>1 || box.max.y< -1 || box.min.z>1 || box.max.z< -1) return true;
      if (this.stamps.size>=24 || (end-start)/3>this.remaining) return false;
      const w=this.width,h=this.height;
      const x=Math.floor((1+box.min.x)*w*.5)-1,y=Math.floor((1-box.max.y)*h*.5)-1;
      const tw=Math.ceil((1+box.max.x)*w*.5)-x+1,th=Math.ceil((1-box.min.y)*h*.5)-y+1;
      const count=tw*th;
      if (!Number.isFinite(count)||count<=0||count>Math.min(65536,this.available)||box.max.z-box.min.z>=2) return false;
      this.available-=count;
      const index=this.stamps.size;
      tile=this.buffers[index];
      if (!tile||tile.depth.length<count) {
        const capacity=Math.min(65536,2**Math.ceil(Math.log2(count)));
        tile=this.buffers[index]={width:0,height:0,left:0,top:0,near:0,
          pixels:surfaceBuffer(this.ctx,capacity,1),depth:new Float32Array(capacity)};
      }
      tile.width=tw;tile.height=th;tile.left=x-tx;tile.top=y-ty;
      const z=(box.min.z+box.max.z)*.5;
      tile.near=z-tz;
      tile.depth.fill(Infinity,0,count);
      this.stamps.set(key,tile);
      const pixels=this.pixels,depth=this.depth;
      this.width=tw;this.height=th;this.pixels=tile.pixels;this.depth=tile.depth;
      this.crop.set(w/tw,0,0,(w-2*x)/tw-1, 0,h/th,0,1-(h-2*y)/th, 0,0,1,-z, 0,0,0,1);
      this.matrix.premultiply(this.crop);
      this.cameraSpace.multiplyMatrices(camera.matrixWorldInverse,this.local);
      this.triangles(o,mat,-1,start,end,1);
      this.width=w;this.height=h;this.pixels=pixels;this.depth=depth;
      this.matrix.multiplyMatrices(this.view,this.local);
    }
    const x=Math.round(tx+tile.left),y=Math.round(ty+tile.top),z=tz+tile.near;
    const x0=Math.max(0,x),x1=Math.min(this.width,x+tile.width);
    const y0=Math.max(0,y),y1=Math.min(this.height,y+tile.height);
    if (x0>=x1||y0>=y1) return true;
    this.work-=(x1-x0)*(y1-y0);
    if(this.work<0){this.coarse=true;return false}
    if(o.instanceColor)o.getColorAt(k,this.color);
    else this.color.copy(mat.color!);
    const {r,g:green,b}=this.color.convertLinearToSRGB();
    const data=this.pixels!.rgba,source=tile.pixels.data;
    if(!this.tableColor.equals(this.color)) {
      this.tableColor.copy(this.color);
      for(let i=0;i<256;i++)this.shadeTable[i]=this.pack(r*i,green*i,b*i);
    }
    const depth=this.depth,local=tile.depth;
    for(let row=y0;row<y1;row++){
      let src=(row-y)*tile.width+(x0-x);
      for(let dst=row*this.width+x0,last=row*this.width+x1;dst<last;dst++,src++){
        const d=local[src]!+z;
        if (d>1||d< -1||d>depth[dst]!) continue;
        depth[dst]=d;
        data[dst]=this.shadeTable[source[src*4]!]!;
      }
    }
    return true;
  }

  private project(v: THREE.Vector3) {
    v.applyMatrix4(this.matrix);
    v.x = (v.x+1)*this.width*.5;
    v.y = (1-v.y)*this.height*.5;
  }

  private box(box: THREE.Box3) {
    if (this.linePixels<=0 || box.isEmpty()) return;
    const corner = (p:THREE.Vector3,i:number) => p.set((i&1 ? box.max : box.min).x,
      (i&2 ? box.max : box.min).y, (i&4 ? box.max : box.min).z);
    this.color.setRGB(.38,.51,.66);
    for (const [i,j] of axes) {
      corner(this.a,i); corner(this.b,j);
      this.stroke(true,0);
    }
  }

  private fill(depthTest: boolean, opacity: number, packed:number, layer?:TranslucentLayer) {
    const {a,b,c,width,height,depth,color} = this;
    const {data,rgba}=this.pixels!;
    // A long bend can have hundreds of narrow facets. Rasterizing each
    // triangle's bounding rectangle wastes most of the frame on empty
    // space. Walk covered scanlines only, using half-open pixel centres so
    // the two sides of a shared edge agree even on horizontal tangencies.
    let top=a, mid=b, bottom=c;
    if (top.y>mid.y) {const p=mid;mid=top;top=p;}
    if (mid.y>bottom.y) {const p=bottom;bottom=mid;mid=p;}
    if (top.y>mid.y) {const p=mid;mid=top;top=p;}
    const y0=Math.max(0,Math.ceil(top.y-.5)), y1=Math.min(height,Math.ceil(bottom.y-.5));
    if (y0>=y1 || Math.max(a.x,b.x,c.x)<0 || Math.min(a.x,b.x,c.x)>=width) return;
    const dx=b.x-a.x, dy=b.y-a.y, ex=c.x-a.x, ey=c.y-a.y;
    const det=dx*ey-dy*ex;
    if (Math.abs(det)<1e-8) return;
    const dzdx=((b.z-a.z)*ey-(c.z-a.z)*dy)/det;
    const dzdy=((c.z-a.z)*dx-(b.z-a.z)*ex)/det;
    const long=(bottom.x-top.x)/(bottom.y-top.y);
    const upper=(mid.x-top.x)/(mid.y-top.y), lower=(bottom.x-mid.x)/(bottom.y-mid.y);
    const r=color.r*255, g=color.g*255, blue=color.b*255;
    for (let y=y0; y<y1; y++) {
      const py=y+.5;
      const p=top.x+(py-top.y)*long;
      const q=py<mid.y ? top.x+(py-top.y)*upper : mid.x+(py-mid.y)*lower;
      const x0=Math.max(0,Math.ceil(Math.min(p,q)-.5));
      const x1=Math.min(width,Math.ceil(Math.max(p,q)-.5));
      // Count a small fixed cost for setup, even on subpixel triangles.
      this.work-=2+Math.max(0,x1-x0);
      if (this.work<0) {this.coarse=true;return;}
      let z=a.z+(x0+.5-a.x)*dzdx+(py-a.y)*dzdy;
      if (opacity<1) {
        // The comparison buffer stores float32, while the scanline is
        // evaluated as a double. Allow two ULPs without moving the face
        // or overwriting the depth used by later edge tests.
        const base=layer?.base ?? data,front=layer?.depth ?? depth;
        for (let index=y*width+x0,end=y*width+x1;index<end;index++,z+=dzdx) {
          if (Math.abs(z)>1 || (depthTest && z>front[index]!+2.4e-7)) continue;
          if (layer) front[index]=z;
          const f=index*4,out=opacity+(1-opacity)*base[f+3]!/255,alpha=opacity/out;
          data[f]=r*alpha+base[f]!*(1-alpha);
          data[f+1]=g*alpha+base[f+1]!*(1-alpha);
          data[f+2]=blue*alpha+base[f+2]!*(1-alpha);
          data[f+3]=out*255;
        }
        continue;
      }
      for (let index=y*width+x0,end=y*width+x1;index<end;index++,z+=dzdx) {
        if (Math.abs(z)>1 || (depthTest && z>depth[index]!)) continue;
        depth[index]=z;
        rgba[index]=packed;
      }
    }
  }

  private stroke(depthTest:boolean,radius:number) {
    const {a,b,width,height,depth,color} = this;
    this.project(a); this.project(b);
    if (Math.max(a.x,b.x)<0 || Math.max(a.y,b.y)<0 || Math.min(a.x,b.x)>=width || Math.min(a.y,b.y)>=height) return;
    const rgba=this.pixels!.rgba;
    const packed=this.pack(color.r*255,color.g*255,color.b*255);
    const n=Math.min(2*(width+height), Math.max(1,Math.ceil(Math.max(Math.abs(a.x-b.x),Math.abs(a.y-b.y)))));
    if (!Number.isFinite(n)) return;
    this.linePixels -= (n+1)*(2*radius+1)**2;
    if (this.linePixels<0) {this.coarse=true;return;}
    for(let k=0;k<=n;k++) {
      const x=Math.floor(a.x+(b.x-a.x)*k/n), y=Math.floor(a.y+(b.y-a.y)*k/n);
      const z=a.z+(b.z-a.z)*k/n;
      if (Math.abs(z)>1 || x<0 || x>=width || y<0 || y>=height || depthTest && z>depth[y*width+x]!+.0007) continue;
      for(let j=Math.max(0,y-radius);j<=Math.min(height-1,y+radius);j++) {
        for(let i=Math.max(0,x-radius);i<=Math.min(width-1,x+radius);i++) {
          rgba[j*width+i]=packed;
        }
      }
    }
  }
}

// llvmpipe and SwiftShader both queue expensive shader work even at 1x.
// Only on these drivers, present interactive frames on a separate canvas.
// The GL context, idle buffer, event target and picking coordinates stay put.
export class NavigationRaster {
  readonly surface:HTMLCanvasElement;
  private readonly status=document.createElement("div");
  private readonly raster:CPUViewport;

  static create(canvas:HTMLCanvasElement) {
    const surface=document.createElement("canvas");
    try {
      const ctx=surface.getContext("2d",{alpha:false,willReadFrequently:true});
      return ctx ? new NavigationRaster(canvas,ctx) : null;
    } catch {
      return null;
    }
  }

  private constructor(private source:HTMLCanvasElement, ctx:CanvasRenderingContext2D) {
    this.surface=ctx.canvas;
    this.surface.className="cpu-navigation";
    this.surface.setAttribute("aria-hidden","true");
    this.surface.hidden=true;
    this.source.after(this.surface);
    this.raster=new CPUViewport(ctx,this.status);
    this.status.hidden=true;
    this.status.removeAttribute("role");
    this.status.title="软件渲染下使用简化着色，停止拖动后恢复完整显示。";
  }

  get active(){return !this.surface.hidden;}

  // A WebGL canvas keeps its context type even if the device disappears.
  // The sibling owns the temporary image, never the input or selection.
  interrupted(value:boolean) {
    this.status.title=value
      ?"图形设备不可用，透明度、剖切和材质效果受限。恢复后自动切回完整视图。"
      :"软件渲染下使用简化着色，停止拖动后恢复完整显示。";
    if(value)this.status.setAttribute("role","status");
    else this.status.removeAttribute("role");
  }

  paint(scene:THREE.Scene,camera:THREE.Camera,w:number,h:number,background:THREE.ShaderMaterial,
      moving=true,reason="") {
    const calls=this.raster.draw(scene,camera,w,h,moving,background.uniforms.uTop!.value,background.uniforms.uBottom!.value,reason);
    if (!this.active) {
      this.surface.hidden=false;
      this.source.dataset.motionBackend="canvas2d";
    }
    const hide=this.status.textContent==="CPU 预览";
    if (this.status.hidden!==hide) this.status.hidden=hide;
    return calls;
  }

  restore() {
    if (!this.active) return;
    this.surface.hidden=this.status.hidden=true;
    delete this.source.dataset.motionBackend;
  }

  dispose() {
    this.restore();
    this.surface.remove();
    this.status.remove();
  }
}

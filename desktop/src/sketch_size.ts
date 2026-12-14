import type { Vec2 } from "./mygo";

const names = { length:"长度", angle:"角度", width:"宽", height:"高", diameter:"直径", radius:"半径" };
type Field = keyof typeof names;
type Unit = { label: string; mm: number };
export interface SizeBadge {
  label: string;
  value: string;
  active: boolean;
  locked: boolean;
}

export function sizeFields(tool: string, points: number, tangent: boolean): Field[] {
  if (points !== 1 || tangent) return [];
  switch (tool) {
    case "line": case "centerline": case "midpointLine": return ["length","angle"];
    case "circle": return ["diameter"];
    case "arc": return ["radius"];
    case "rect": case "centerRect": return ["width","height"];
    default: return [];
  }
}

// Only the currently typed field belongs to the display unit. Tab locks its
// millimetre value. It stays exact when a different field or quadrant is used.
export class SketchSize {
  private field = 0;
  private text = "";
  private locked: Partial<Record<Field, number>> = {};

  get editing() { return !!this.text || !!Object.keys(this.locked).length; }

  reset() {
    this.field = 0;
    this.text = "";
    this.locked = {};
  }

  private value(key: Field, fields: Field[], unit: Unit) {
    const v = this.field === fields.indexOf(key) && this.text ? Number(this.text)*(key==="angle" ? 1 : unit.mm) : this.locked[key];
    return v !== undefined && Number.isFinite(v) && (key==="angle" ? Math.abs(v)<=360 : v>1e-6) ? v : undefined;
  }

  hasAngle(fields: Field[], unit: Unit): boolean {
    return fields.includes("angle") && this.value("angle", fields, unit) !== undefined;
  }

  key(key: string, fields: Field[], unit: Unit, backwards: boolean) {
    const active = fields[this.field];
    if (!active) return;
    if (key==="-" && active==="angle" && !this.text) {
      this.text = "-";
      return "refresh";
    }
    if (/^[0-9.,]$/.test(key)) {
      if (key === ",") key = ".";
      if (this.text.length<15 && (key!=="." || !this.text.includes("."))) this.text+=key;
      return "refresh";
    }
    if (!this.editing && key!=="Tab") return;
    switch (key) {
      case "Backspace":
        if (this.text) this.text = this.text.slice(0,-1);
        else delete this.locked[active];
        break;
      case "Delete":
        this.text = "";
        delete this.locked[active];
        break;
      case "Escape":
        this.reset();
        break;
      case "Tab":
      case "Enter":
        if (this.text) {
          const v = this.value(active,fields,unit);
          if (v===undefined) return "invalid";
          this.locked[active] = v;
          this.text = "";
        }
        if (key==="Enter") return "accept";
        this.field = (this.field+(backwards ? fields.length-1 : 1)) % fields.length;
        break;
      default: return;
    }
    return "refresh";
  }

  // A mouse click can finish the gesture after Tab. Unconfirmed invalid
  // text must never fall back to an unrelated cursor measurement.
  accept(fields: Field[], unit: Unit) {
    return !this.text || this.key("Enter",fields,unit,false)==="accept";
  }

  dimensions(fields: Field[]) {
    return fields.filter(key => this.locked[key] !== undefined);
  }

  adjust(a: Vec2, p: Vec2, tool: string, fields: Field[], unit: Unit, square: boolean, fallbackDegrees = 0): Vec2 {
    const dx = p.x-a.x, dy = p.y-a.y;
    const multiplier = tool==="centerRect" || tool==="midpointLine" || tool==="circle" ? 2 : 1;
    const get = (k:Field) => this.value(k, fields, unit);
    if (fields[0]==="width") {
      let w = get("width"), h = get("height");
      if (square) {
        const side = get(fields[this.field]!) ?? w ?? h;
        w = h = side;
      }
      return {
        x:w===undefined ? p.x : a.x+Math.sign(dx || 1)*w/multiplier,
        y:h===undefined ? p.y : a.y+Math.sign(dy || 1)*h/multiplier,
      };
    }
    const target = get(fields[0]!);
    const degrees = fields.includes("angle") ? get("angle") : undefined;
    if (!target && degrees===undefined) return p;
    const ang = degrees!==undefined ? degrees*Math.PI/180 :
      (dx || dy) ? Math.atan2(dy,dx) : fallbackDegrees*Math.PI/180;
    const length = target ? target/multiplier : Math.hypot(dx,dy);
    return {x:a.x+length*Math.cos(ang), y:a.y+length*Math.sin(ang)};
  }

  badge(a:Vec2, p:Vec2, tool:string, fields:Field[], unit:Unit): SizeBadge[] {
    const dx = Math.abs(p.x-a.x), dy = Math.abs(p.y-a.y);
    const k = (tool==="centerRect" || tool==="midpointLine" || tool==="circle" ? 2 : 1) / unit.mm;
    return fields.map((key,i) => {
      const active = i===this.field;
      const amount = key==="angle" ? (Math.atan2(p.y-a.y,p.x-a.x)*180/Math.PI+360)%360 :
        (key==="width" ? dx : key==="height" ? dy : Math.hypot(dx,dy)) * k;
      const value = (active && this.text) || String(Number(amount.toFixed(5)));
      return {label:names[key], value:value+(key==="angle" ? "°" : " "+unit.label), active, locked:this.locked[key]!==undefined};
    });
  }
}

export interface LineSettings {
  lineOrientation?: "free" | "horizontal" | "vertical" | "angle";
  lineAngle?: number;
  lineLength?: number;
  lineDimensions?: boolean;
}

// Match the same full-length convention for a midpoint line and a line.
export function orientedLine(a:Vec2, p:Vec2, opts:LineSettings, midpoint:boolean): Vec2 {
  const dx=p.x-a.x, dy=p.y-a.y;
  const fixed = opts.lineLength ? opts.lineLength/(midpoint ? 2 : 1) : 0;
  switch (opts.lineOrientation) {
    case "horizontal": return {x:fixed ? a.x+Math.sign(dx || 1)*fixed : p.x, y:a.y};
    case "vertical": return {x:a.x, y:fixed ? a.y+Math.sign(dy || 1)*fixed : p.y};
    case "angle": {
      const phi = (opts.lineAngle ?? 45)*Math.PI/180;
      const length = fixed || Math.hypot(dx,dy);
      return {x:a.x+length*Math.cos(phi),y:a.y+length*Math.sin(phi)};
    }
    default: return p;
  }
}

// The desktop page owns the canvas controllers. Only semantic state crosses
// this boundary. Layout, hit testing, focus and control values belong to Go.
import { Solid, events } from "./mygo";

export const nativeCanvas = typeof document !== "undefined" && document.documentElement?.hasAttribute("data-native-canvas");
export function syncNative(channel: string, value: unknown = "") {
  return Solid.workspaceSync(channel, typeof value === "string" ? value : JSON.stringify(value));
}
type Reply = {id:string;value:string};
type Item = {id:string;label:string};
let pending: ((result:Reply)=>void)|undefined;
let seq = 0;
export function nativeDialog(title:string,text:string,choices:Item[] = [{id:"ok",label:"确定"}],value?:string) {
  pending?.({id:"",value:""});
  return new Promise<Reply>((resolve,reject)=>{
    pending=resolve;
    void syncNative("dialog",{id:++seq,title,text,choices,input:value!==undefined,value}).catch(reject);
  });
}
export interface NativeAction { kind:string; id:string; value:any }
export function listenNative(dispatch:(a:NativeAction)=>Promise<void>,fail:(e:unknown)=>void) {
  events.workspaceInput.on(raw=>{
    const a:NativeAction=JSON.parse(raw);
    if(a.kind==="toolbar"){const fn=toolbarAction;nativeToolbar([],()=>{});fn?.(a.id);return}
    if(a.kind==="reply"){
      if(a.value.ID===seq){pending?.({id:a.id,value:a.value.Value});pending=undefined}
    }else void dispatch(a).catch(fail);
  });
}

let toolbarAction: ((id:string)=>void)|undefined;
export function nativeToolbar(items:Item[],action:(id:string)=>void){
  if(!items.length&&!toolbarAction)return;
  toolbarAction=items.length?action:undefined;
  void syncNative("toolbar",items);
}

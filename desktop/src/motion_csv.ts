import type { MotionExport } from "./mygo";

// Native callers already wrote the file using the OS save dialog. In a
// browser, hand the exact same UTF-8 data to the user's download manager.
export function downloadMotionCSV(out:MotionExport) {
  if(!out.csv)return;
  const link=document.createElement("a");
  link.download=out.name;
  link.href=URL.createObjectURL(new Blob([out.csv],{type:"text/csv;charset=utf-8"}));
  link.click();
  window.setTimeout(()=>URL.revokeObjectURL(link.href),1000);
}

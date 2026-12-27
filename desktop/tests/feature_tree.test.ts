import { expect, test } from "bun:test";
import { groupSketches } from "../src/feature_tree";

test("sketches follow every consuming feature without adopting other references", () => {
  const { children, consumed } = groupSketches([
    { id: "boss", sketchId: "profile", parents: ["plane", "profile", "removed"] },
    { id: "sweep", sketchId: "profile", parents: ["boss", "rail", "profile"] },
    { id: "shell", sketchId: "", parents: ["boss"] },
  ], ["profile", "path3d", "rail", "unused"].map(id => ({ id })), [
    { id: "sweep", params: { pathSketchId: "path3d", profileSketchIds: ["profile"], guideSketchIds: ["rail"] } },
  ]);
  expect(children.get("boss")).toEqual(["profile"]);
  expect(children.get("sweep")).toEqual(["profile", "path3d", "rail"]);
  expect(children.has("shell")).toBe(false);
  expect([...consumed]).toEqual(["profile", "path3d", "rail"]);
});

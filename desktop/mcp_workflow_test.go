package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

type objMap = map[string]any

func toolCallErrorMessage(t *testing.T, c *mcpTestClient, name string, args objMap) string {
	t.Helper()
	res := c.rpc("tools/call", objMap{"name": name, "arguments": args})
	if res.Error != nil {
		return res.Error.Message
	}
	var tr struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(res.Result, &tr); err != nil {
		t.Fatal(err)
	}
	if tr.IsError && len(tr.Content) > 0 {
		return tr.Content[0].Text
	}
	return ""
}

func plateWithHolesViaMCP(t *testing.T, c *mcpTestClient) (docID, bodyID, holeID string, guard objMap) {
	t.Helper()
	build := c.mustTool("build_part", objMap{
		"newPart": true, "title": "安装板", "strict": true,
		"ops": []any{
			objMap{"type": "primitive", "params": objMap{"kind": "box", "plane": "top", "width": 80, "height": 50, "depth": 8, "name": "底板基体"}},
			objMap{"type": "feature", "params": objMap{"kind": "hole", "attach": "top", "diameter": 10, "points": [][]float64{{-25, 0}, {25, 0}}, "through": true, "name": "安装孔"}},
		},
	})
	if build["ok"] != true {
		t.Fatalf("plate build failed: %v", build)
	}
	ids := build["createdIds"].([]any)
	summary := build["summary"].(objMap)
	return str(summary, "docId"), ids[0].(string), ids[1].(string), objMap{"docId": summary["docId"], "ifRevision": summary["revision"]}
}

func parameterMap(state objMap) map[string]float64 {
	out := map[string]float64{}
	rows, _ := state["parameters"].([]any)
	for _, row := range rows {
		p := row.(objMap)
		out[str(p, "key")] = num(p, "value")
	}
	return out
}

func TestMCPDesignIntentAcceptancePersistence(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	_, bodyID, holeID, guard := plateWithHolesViaMCP(t, c)
	design := c.mustTool("inspect", objMap{"what": "design"})
	params := parameterMap(design)
	for key, want := range map[string]float64{
		bodyID + ".depth": 8, bodyID + ".width": 80, bodyID + ".height": 50,
		holeID + ".diameter": 10, holeID + ".pitch": 50,
	} {
		if math.Abs(params[key]-want) > 1e-6 {
			t.Fatalf("parameter %s: got %v, want %v (all=%v)", key, params[key], want, params)
		}
	}
	expectedVolume := 80*50*8 - 2*math.Pi*25*8
	acceptance := []objMap{
		{"name": "overall size", "kind": "size", "expected": []float64{80, 8, 50}, "tolerance": 0.001},
		{"name": "net volume", "kind": "volume", "expected": expectedVolume, "tolerance": 4},
		{"name": "single watertight solid", "kind": "watertight", "expected": true},
		{"name": "single body", "kind": "bodyCount", "expected": 1},
		{"name": "two holes", "kind": "holeCount", "expected": 2},
		{"name": "hole feature sites", "kind": "holeCount", "expected": 2, "featureId": holeID},
		{"name": "hole diameter", "kind": "holeDiameter", "expected": 10, "featureId": holeID, "tolerance": 0.001},
	}
	set := c.mustTool("workspace", objMap{
		"action": "design_intent", "docId": guard["docId"], "ifRevision": guard["ifRevision"],
		"params": objMap{
			"action": "set", "goal": "带两个安装孔的定位底板", "requirements": []string{"两孔对称分布于 80×50 底板中心"},
			"assumptions": []string{"默认材料为钢", "未注公差按 ±0.1 mm"}, "openQuestions": []string{"最终表面处理是什么？"},
			"variables":  objMap{"t": "8mm", "span": "50mm", "bore": "10mm", "W": "80mm", "H": "50mm"},
			"parameters": objMap{bodyID + ".depth": "t", bodyID + ".width": "W", bodyID + ".height": "H", holeID + ".diameter": "bore", holeID + ".pitch": "span"},
			"acceptance": acceptance,
		},
	})
	if set["changed"] != true || set["parametersChanged"] != true || num(set, "revision") <= num(guard, "ifRevision") {
		t.Fatalf("design intent set did not change formulas: %v", set)
	}
	intent := set["intent"].(objMap)
	if len(intent["requirements"].([]any)) != 1 || len(intent["assumptions"].([]any)) != 2 || len(intent["openQuestions"].([]any)) != 1 || len(intent["acceptance"].([]any)) != 7 {
		t.Fatalf("intent not saved: %v", intent)
	}
	rev := num(set, "revision")
	inspected := c.mustTool("inspect", objMap{"what": "design", "docId": guard["docId"], "ifRevision": rev})
	if inspected["intent"].(objMap)["goal"] != "带两个安装孔的定位底板" {
		t.Fatalf("inspect design missing intent: %v", inspected)
	}

	validated := c.mustTool("inspect", objMap{"what": "validate_part", "docId": guard["docId"], "ifRevision": rev})
	volumeBasis := "mesh"
	if validated["geometry"].(objMap)["source"] == "occt" {
		volumeBasis = "occt"
	}
	if validated["ok"] != true || len(validated["checks"].([]any)) != 7 || validated["volumeBasis"] != volumeBasis {
		t.Fatalf("valid part failed acceptance: %v", validated)
	}
	if warnings := stringSlice(validated["warnings"]); !containsSubstr(warnings, "unresolved question") {
		t.Fatalf("open questions not surfaced: %v", warnings)
	}
	if exchange.Available() {
		exact := c.mustTool("inspect", objMap{"what": "validate_part", "params": objMap{"requireExact": true}})
		if exact["ok"] != true || exact["volumeBasis"] != "occt" || exact["exact"].(objMap)["checked"] != true {
			t.Fatalf("exact acceptance validation failed: %v", exact)
		}
		volumeRow := exact["checks"].([]any)[1].(objMap)
		if math.Abs(num(volumeRow, "actual")-expectedVolume) > 1e-5 || volumeRow["passed"] != true {
			t.Fatalf("exact volume was not used: %v", volumeRow)
		}
	}

	// Template guard and atomicity: a bad formula must leave intent, revision and geometry unchanged.
	before := c.mustTool("inspect", objMap{"what": "summary"})
	if _, bad, raw := c.callTool("workspace", objMap{"action": "design_intent", "params": objMap{"action": "set", "variables": objMap{"bad": "2"}, "parameters": objMap{bodyID + ".depth": "bad - 10"}}}); !bad || !strings.Contains(raw, "大于 0") && !strings.Contains(raw, "failed") && !strings.Contains(raw, "失败") {
		t.Fatalf("invalid formula accepted or unclear: %v %s", bad, raw)
	}
	after := c.mustTool("inspect", objMap{"what": "summary"})
	if num(after, "revision") != num(before, "revision") || after["volume"] != before["volume"] {
		t.Fatalf("failed intent change mutated part: before=%v after=%v", before, after)
	}
	if got := c.mustTool("inspect", objMap{"what": "design"}); got["intent"].(objMap)["goal"] != "带两个安装孔的定位底板" || str(got["intent"].(objMap), "goal") == "" {
		t.Fatalf("failed update replaced intent: %v", got)
	}
	if _, bad, raw := c.callTool("workspace", objMap{"action": "design_intent", "docId": guard["docId"], "ifRevision": rev + 99, "params": objMap{"action": "set", "goal": "stale"}}); !bad || !strings.Contains(raw, "文档已更改") {
		t.Fatalf("stale intent guard ignored: %v %s", bad, raw)
	}

	// The new pitch parameter moves both hole centers and updates the feature rebuild.
	changed := c.mustTool("workspace", objMap{"action": "design_intent", "params": objMap{"action": "set", "variables": objMap{"span": "60mm"}}})
	rev = num(changed, "revision")
	h := c.mustTool("inspect", objMap{"what": "holes", "limit": 8})
	rows := h["holes"].([]any)
	if len(rows) != 2 || math.Abs(rows[0].(objMap)["uv"].([]any)[0].(float64)+30) > 1e-6 || math.Abs(rows[1].(objMap)["uv"].([]any)[0].(float64)-30) > 1e-6 {
		t.Fatalf("hole pitch did not update hole positions: %v", h)
	}
	if again := c.mustTool("inspect", objMap{"what": "validate_part"}); again["ok"] != true {
		t.Fatalf("acceptance failed after pitch change: %v", again)
	}

	// Width parameter changes the solid but contradicts the saved size acceptance check.
	c.mustTool("workspace", objMap{"action": "design_intent", "params": objMap{"action": "set", "variables": objMap{"W": "100mm"}}})
	broken := c.mustTool("inspect", objMap{"what": "validate_part"})
	if broken["ok"] != false {
		t.Fatalf("changed width still passed size acceptance: %v", broken)
	}
	foundSizeFailure := false
	for _, raw := range broken["issues"].([]any) {
		issue := raw.(objMap)
		if issue["code"] == "acceptance_failed" && issue["name"] == "overall size" {
			foundSizeFailure = true
		}
	}
	if !foundSizeFailure {
		t.Fatalf("missing structured acceptance failure: %v", broken["issues"])
	}
	for _, raw := range broken["checks"].([]any) {
		row := raw.(objMap)
		if row["name"] == "overall size" && row["passed"] == false {
			actual := row["actual"].([]any)
			if !arrayApprox(actual, []float64{100, 8, 50}) {
				t.Fatalf("unexpected width actual: %v", row)
			}
		}
	}

	// A file with intent uses v47 and restores its formula graph and acceptance checks.
	path := filepath.Join(t.TempDir(), "intent-plate.osd")
	c.mustTool("workspace", objMap{"action": "save", "path": path})
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), `"designIntent"`) || !strings.Contains(string(raw), `"version": 47`) {
		t.Fatalf("intent was not persisted as v47: %v %.200s", err, raw)
	}
	other := newSolid()
	if _, err := other.OpenPath(path); err != nil {
		t.Fatal(err)
	}
	loaded := other.ws.activeTab().partDoc
	if loaded.DesignIntent == nil || loaded.DesignIntent.Goal != "带两个安装孔的定位底板" || len(loaded.DesignIntent.Acceptance) != 7 || loaded.DesignState().Variables[0].Name == "" {
		t.Fatalf("loaded intent incomplete: %+v", loaded.DesignIntent)
	}
	if got := plateBoundsSize(loaded, other.ws.activeTab().partBuild); math.Abs(got[0]-100) > 1e-6 || math.Abs(got[2]-50) > 1e-6 {
		t.Fatalf("loaded design did not rebuild W=100: %v", got)
	}
	otherState := other.State()
	if _, err := other.UpdateDesignIntent(true, cad.DesignIntentPatch{}, otherState.DocID, otherState.Revision); err != nil {
		t.Fatal(err)
	}
	cleared := other.ws.activeTab().partDoc
	if cleared.DesignIntent != nil || cleared.DesignState().ActiveID != "default" || len(cleared.DesignState().Parameters) != 5 {
		t.Fatalf("clear removed formulas as well as intent: %+v params=%+v", cleared.DesignIntent, cleared.DesignState().Parameters)
	}
}

func arrayApprox(raw []any, want []float64) bool {
	if len(raw) != len(want) {
		return false
	}
	for i := range want {
		if math.Abs(num(map[string]any{"v": raw[i]}, "v")-want[i]) > 1e-6 {
			return false
		}
	}
	return true
}

func plateBoundsSize(doc *cad.Document, build *cad.BuildResult) []float64 {
	for _, b := range build.Bodies {
		if b != nil && len(b.Verts) > 0 {
			mn, mx := b.Bounds()
			return []float64{mx.X - mn.X, mx.Y - mn.Y, mx.Z - mn.Z}
		}
	}
	return nil
}

func TestMCPPrimitiveCircleDesignParameters(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	created := c.mustTool("create_primitive", objMap{"kind": "cylinder", "plane": "top", "radius": 4.9, "depth": 16})
	fid, docID, rev := str(created, "createdId"), str(created, "docId"), num(created, "revision")
	params := parameterMap(c.mustTool("inspect", objMap{"what": "design"}))
	if math.Abs(params[fid+".radius"]-4.9) > 1e-9 || math.Abs(params[fid+".diameter"]-9.8) > 1e-9 || params[fid+".depth"] != 16 {
		t.Fatalf("circle primitive parameters wrong: %v", params)
	}
	byDiameter := c.mustTool("workspace", objMap{"action": "configure", "docId": docID, "ifRevision": rev, "params": objMap{
		"action": "set", "variables": objMap{"pinD": "12mm"}, "parameters": objMap{fid + ".diameter": "pinD", fid + ".depth": "20"},
	}})
	checkCylinder := func(result objMap, radius float64) {
		t.Helper()
		want := math.Pi * radius * radius * 20
		if !exchange.Available() {
			// Without OCCT the reported volume is the inscribed prism's.
			// Use the reference radius, independently of the configured sketch.
			circle := cad.Entity{Kind: cad.EntityCircle, Pts: []cad.Vec2{{}}, Radius: radius}
			n := float64(len(circle.Polyline()))
			want = n * radius * radius * math.Sin(2*math.Pi/n) / 2 * 20
		}
		if got := num(result, "volume"); math.Abs(got-want) > 0.0001 {
			t.Fatalf("configured radius %g volume %v, want %.4f", radius, got, want)
		}
	}
	checkCylinder(byDiameter, 6)
	rev = num(byDiameter, "revision")
	byRadius := c.mustTool("workspace", objMap{"action": "configure", "docId": docID, "ifRevision": rev, "params": objMap{"action": "set", "parameters": objMap{fid + ".radius": "5mm"}}})
	checkCylinder(byRadius, 5)
	state := c.mustTool("inspect", objMap{"what": "design"})
	rows := parameterMap(state)
	if math.Abs(rows[fid+".radius"]-5) > 1e-9 || math.Abs(rows[fid+".diameter"]-10) > 1e-9 {
		t.Fatalf("radius/diameter not synchronized: %v", rows)
	}
	for _, row := range state["parameters"].([]any) {
		p := row.(objMap)
		if p["key"] == fid+".diameter" && (p["driven"] == true || p["expression"] != "10") {
			t.Fatalf("former diameter formula is still active: %v", p)
		}
	}
	if msg := toolCallErrorMessage(t, c, "workspace", objMap{"action": "configure", "params": objMap{"action": "set", "parameters": objMap{fid + ".diameter": "20", fid + ".radius": "9"}}}); !strings.Contains(msg, "半径") {
		t.Fatalf("conflicting aliases accepted: %s", msg)
	}
	path := filepath.Join(t.TempDir(), "pin.osd")
	c.mustTool("workspace", objMap{"action": "save", "path": path})
	c2 := referenceClient(t, newSolid())
	c2.mustTool("workspace", objMap{"action": "open", "path": path})
	c2.mustTool("workspace", objMap{"action": "configure", "params": objMap{"action": "set", "variables": objMap{"pinD": "15mm"}}})
	if got := parameterMap(c2.mustTool("inspect", objMap{"what": "design"})); got[fid+".radius"] != 5 || got[fid+".diameter"] != 10 {
		t.Fatalf("stale formula changed circle after reopening: %v", got)
	}
	if res := c.rpc("tools/call", objMap{"name": "workspace", "arguments": objMap{"action": "configure", "params": objMap{"action": "set", "parameters": objMap{fid + ".diameter": "-3"}}}}); res.Error == nil {
		// Domain validation is returned as a tool error result, not a JSON-RPC protocol error.
		var tr struct {
			IsError bool `json:"isError"`
		}
		if json.Unmarshal(res.Result, &tr) != nil || !tr.IsError {
			t.Fatal("negative diameter accepted")
		}
	}
}

func TestMCPIntentActivationAndValidationGuards(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	_, body, hole, guard := plateWithHolesViaMCP(t, c)
	s.mu.Lock()
	s.activatePart = func(context.Context, *cad.Document, *cad.BuildResult, *cad.BuildResult) error {
		return fmt.Errorf("failed trial activation")
	}
	s.mu.Unlock()
	msg := toolCallErrorMessage(t, c, "workspace", objMap{"action": "design_intent", "params": objMap{"goal": "activation trial", "parameters": objMap{body + ".width": "92"}}})
	if !strings.Contains(msg, "failed trial activation") {
		t.Fatal(msg)
	}
	if out := c.mustTool("workspace", objMap{"action": "design_intent"}); out["revision"] != guard["ifRevision"] || out["intent"] != nil || parameterMap(out["design"].(objMap))[body+".width"] != 80 {
		t.Fatalf("rejected trial leaked: %v", out)
	}
	if got := c.mustTool("inspect", objMap{"what": "validate_part", "checks": []objMap{{"name": "孔距", "kind": "holePitch", "featureId": hole, "expected": 50}}}); got["ok"] != true {
		t.Fatal(got)
	}
	for _, params := range []objMap{
		{"checks": nil}, {"check": []any{}},
		{"checks": []objMap{{"name": "x", "kind": "volume", "expected": nil}}},
		{"checks": []objMap{{"name": "x", "kind": "size", "expected": []any{80, nil, 50}}}},
		{"checks": []objMap{{"name": "x", "kind": "watertight", "expected": nil}}},
	} {
		if toolCallErrorMessage(t, c, "inspect", objMap{"what": "validate_part", "params": params}) == "" {
			t.Fatalf("invalid check accepted: %v", params)
		}
	}
	path := filepath.Join(t.TempDir(), "wrong.osd")
	if toolCallErrorMessage(t, c, "workspace", objMap{"action": "save", "docId": "wrong", "path": path}) == "" {
		t.Fatal("unguarded save")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("guard failure wrote a file")
	}
}

func TestMCPCompareUndoRevision(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	c := referenceClient(t, s)
	created := c.mustTool("create_primitive", objMap{"kind": "box", "plane": "top", "width": 80, "height": 50, "depth": 8})
	bodyID := str(created, "createdId")
	partID := str(created, "docId")
	rev := num(created, "revision")
	if _, bad, _ := c.callTool("inspect", objMap{"what": "compare", "params": objMap{"undoSteps": 2}}); !bad {
		t.Fatal("compare accepted an unavailable undo step")
	}
	if _, bad, _ := c.callTool("inspect", objMap{"what": "compare", "params": objMap{"undoSteps": 1, "referenceDocId": partID}}); !bad {
		t.Fatal("compare accepted both undoSteps and referenceDocId")
	}
	if _, bad, _ := c.callTool("inspect", objMap{"what": "compare"}); !bad {
		t.Fatal("compare with no reference should remain an error")
	}
	updated := c.mustTool("workspace", objMap{"action": "configure", "docId": partID, "ifRevision": rev, "params": objMap{"action": "set", "parameters": objMap{bodyID + ".width": "100"}}})
	if math.Abs(num(updated, "volume")-40000) > 1e-3 {
		t.Fatalf("width parameter did not rebuild volume: %v", updated)
	}
	rev = num(updated, "revision")
	undoLen := len(s.ws.activeTab().undo)
	got := c.mustTool("inspect", objMap{"what": "compare", "params": objMap{"undoSteps": 1, "docId": partID, "ifRevision": rev}})
	diff := got["comparison"].(objMap)
	if got["changed"] != true || diff["match"] != false || math.Abs(num(got, "extraVolume")-8000) > 1e-3 || num(got, "missingVolume") > 1e-3 {
		t.Fatalf("revision geometry difference wrong: %v", got)
	}
	if ref := got["reference"].(objMap); num(ref, "undoSteps") != 1 || str(ref, "label") == "" {
		t.Fatalf("missing undo reference metadata: %v", got)
	}
	if len(s.ws.activeTab().undo) != undoLen || math.Abs(s.State().Volume-40000) > 1e-3 {
		t.Fatal("compare changed the document or undo history")
	}
	if _, bad, raw := c.callTool("inspect", objMap{"what": "compare", "docId": partID, "ifRevision": rev + 1, "params": objMap{"undoSteps": 1}}); !bad {
		t.Fatalf("stale revision compare was accepted: %s", raw)
	}
	restored := c.mustTool("workspace", objMap{"action": "undo", "docId": partID, "ifRevision": rev})
	if math.Abs(num(restored, "volume")-32000) > 1e-3 {
		t.Fatalf("undo after compare did not restore previous model: %v", restored)
	}
}

func TestMCPRepairReferencesWorkflow(t *testing.T) {
	s, id, top := staleSupportFixture(t)
	c := referenceClient(t, s)
	list := c.mustTool("manage_feature", objMap{"action": "repair_references", "featureId": id})
	if num(list, "pendingCount") == 0 || len(list["bindings"].([]any)) == 0 {
		t.Fatalf("failed binding not listed: %v", list)
	}
	docID, rev := str(list, "docId"), num(list, "revision")
	from := list["bindings"].([]any)[0].(objMap)["from"].(string)
	targets := c.mustTool("manage_feature", objMap{"action": "repair_references", "featureId": id, "params": objMap{"docId": docID, "ifRevision": rev, "source": from, "limit": 2}})
	if len(targets["targets"].([]any)) == 0 || targets["truncated"] != true {
		t.Fatalf("target page missing: %v", targets)
	}
	req := objMap{"action": "repair_references", "featureId": id, "params": objMap{
		"docId": docID, "ifRevision": rev, "replacements": objMap{from: top}, "preview": true,
	}}
	preview := c.mustTool("manage_feature", req)
	if preview["committed"] != false || num(preview, "revision") != rev || s.State().Revision < int(rev) {
		t.Fatalf("preview mutated or did not report: %v", preview)
	}
	if afterPreview := c.mustTool("manage_feature", objMap{"action": "repair_references", "featureId": id}); num(afterPreview, "pendingCount") != num(list, "pendingCount") {
		t.Fatalf("preview changed references: %v", afterPreview)
	}
	req["params"].(objMap)["preview"] = false
	committed := c.mustTool("manage_feature", req)
	if committed["committed"] != true || num(committed, "revision") != rev+1 {
		t.Fatalf("commit failed: %v", committed)
	}
	again := c.mustTool("manage_feature", objMap{"action": "repair_references", "featureId": id})
	if num(again, "pendingCount") != 0 {
		t.Fatalf("references still failed: %v", again)
	}
	if _, bad, _ := c.callTool("manage_feature", req); !bad {
		t.Fatal("stale repair committed twice")
	}
	if res := c.rpc("tools/call", objMap{"name": "manage_feature", "arguments": objMap{"action": "repair_references", "params": objMap{"preview": false}}}); res.Error == nil {
		t.Fatal("preview:false without replacements accepted")
	}
}

func TestMCPManufacturabilityRules(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	_, _, holeID, guard := plateWithHolesViaMCP(t, c)
	ok := c.mustTool("inspect", objMap{"what": "manufacturability", "params": objMap{"minHoleDiameter": 8, "requireThroughHoles": true, "allowMultipleBodies": false}})
	if ok["ok"] != true || len(ok["checks"].([]any)) != 4 {
		t.Fatalf("valid DFM rules failed: %v", ok)
	}
	sawBoundary := false
	for _, rule := range ok["notChecked"].([]any) {
		if strings.Contains(strings.ToLower(rule.(string)), "wall thickness") {
			sawBoundary = true
		}
	}
	if !sawBoundary {
		t.Fatal("manufacturability omitted notChecked wall thickness boundary")
	}
	small := c.mustTool("inspect", objMap{"what": "manufacturability", "params": objMap{"minHoleDiameter": 12}})
	if small["ok"] != false || !strings.Contains(fmt.Sprint(small["issues"]), "minHoleDiameter") {
		t.Fatalf("undersized hole not rejected: %v", small)
	}
	if rows := small["holeFeatures"].([]any); len(rows) != 1 || math.Abs(num(rows[0].(objMap), "Diameter")-10) > 1e-6 || num(rows[0].(objMap), "Sites") != 2 {
		t.Fatalf("hole feature data wrong: %v", small["holeFeatures"])
	}
	if drift := c.mustTool("inspect", objMap{"what": "manufacturability", "params": objMap{"requiredDraftAngleDeg": 2}}); drift["ok"] != false {
		t.Fatalf("undrafted vertical walls passed draft rule: %v", drift)
	}
	if res := c.rpc("tools/call", objMap{"name": "inspect", "arguments": objMap{"what": "manufacturability", "params": objMap{"minWallThickness": 2}}}); res.Error == nil || !strings.Contains(res.Error.Message, "minWallThickness") || !strings.Contains(res.Error.Message, "supported rules") {
		t.Fatalf("unsupported DFM rule was ignored: %+v", res.Error)
	}
	if msg := toolCallErrorMessage(t, c, "inspect", objMap{"what": "manufacturability", "params": objMap{"minHoleDiameter": -1}}); msg == "" {
		t.Fatal("negative minHoleDiameter accepted")
	}
	_ = holeID
	_ = guard
}

func TestMCPAssemblyBOMInsertAndDrawingValidation(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	plateID, bodyID, holeID, guard := plateWithHolesViaMCP(t, c)
	c.mustTool("workspace", objMap{"action": "configure", "docId": plateID, "ifRevision": guard["ifRevision"], "params": objMap{"action": "set", "parameters": objMap{holeID + ".pitch": "50mm"}}})
	_ = bodyID
	c.mustTool("workspace", objMap{"action": "new", "docKind": "part", "title": "定位销"})
	pinBuild := c.mustTool("build_part", objMap{"ops": []any{objMap{"type": "primitive", "params": objMap{"kind": "cylinder", "plane": "top", "radius": 4.9, "depth": 16, "name": "定位销基体"}}}})
	pinID := str(pinBuild["summary"].(objMap), "docId")
	asm := c.mustTool("workspace", objMap{"action": "new", "docKind": "assembly", "title": "底板定位销装配"})
	asmID := str(asm, "docId")
	plateComp := c.mustTool("assembly", objMap{"action": "insert", "sourceDocId": plateID, "position": []float64{0, 0, 0}})
	if str(plateComp, "docId") != asmID {
		t.Fatalf("insert targeted wrong active doc: %v", plateComp)
	}
	if msg := toolCallErrorMessage(t, c, "assembly", objMap{"action": "insert", "sourceDocId": pinID, "ifRevision": asm["revision"]}); !strings.Contains(msg, "revision_conflict") {
		t.Fatalf("stale insert not rejected: %s", msg)
	}
	pinA := c.mustTool("assembly", objMap{"action": "insert", "params": objMap{"sourceDocId": pinID, "position": []float64{-25, 0, 0}}})
	if res := c.rpc("tools/call", objMap{"name": "assembly", "arguments": objMap{"action": "insert", "params": objMap{"sourceDocId": pinID, "translation": []float64{25, 0, 0}}}}); res.Error == nil || !strings.Contains(res.Error.Message, "translation") || !strings.Contains(res.Error.Message, "Use pos or position") {
		t.Fatalf("insert silently ignored unknown translation: %+v", res.Error)
	}
	pinB := c.mustTool("assembly", objMap{"action": "insert", "params": objMap{"sourceDocId": pinID, "pos": []float64{25, 0, 0}}})
	_ = pinA
	inspect := c.mustTool("assembly", objMap{"action": "inspect", "docId": asmID})
	comps := inspect["components"].([]any)
	if len(comps) != 3 {
		t.Fatalf("failed insert changed assembly: %v", comps)
	}
	posByID := map[string][]float64{}
	for _, raw := range comps {
		comp := raw.(objMap)
		var pos []float64
		for _, v := range comp["pos"].([]any) {
			pos = append(pos, v.(float64))
		}
		posByID[str(comp, "id")] = pos
	}
	if fmt.Sprint(posByID[str(plateComp, "createdId")]) != "[0 0 0]" || fmt.Sprint(posByID[str(pinA, "createdId")]) != "[-25 0 0]" || fmt.Sprint(posByID[str(pinB, "createdId")]) != "[25 0 0]" {
		t.Fatalf("insert positions wrong: %v", posByID)
	}
	if rows := inspect["components"].([]any); len(rows) != 3 {
		t.Fatal("component inspect changed")
	}

	bom := c.mustTool("assembly", objMap{"action": "generate_bom", "docId": asmID, "ifRevision": num(inspect, "revision")})
	rows := bom["rows"].([]any)
	if len(rows) != 2 || num(bom, "totalQuantity") != 3 || num(bom, "rowCount") != 2 {
		t.Fatalf("BOM rows wrong: %v", bom)
	}
	for i := range rows {
		page := c.mustTool("assembly", objMap{"action": "generate_bom", "params": objMap{"start": i, "limit": 1}})
		if num(page, "count") != 1 || page["truncated"] != (i == 0) || num(page, "rowCount") != 2 || num(page, "totalQuantity") != 3 || page["totalMassKg"] != bom["totalMassKg"] || page["rows"].([]any)[0].(objMap)["partName"] != rows[i].(objMap)["partName"] {
			t.Fatalf("BOM paged totals: %v", page)
		}
	}
	qty := map[string]float64{}
	for _, raw := range rows {
		row := raw.(objMap)
		qty[str(row, "partName")] = num(row, "quantity")
		if num(row, "totalKg") <= 0 || len(row["componentIds"].([]any)) == 0 {
			t.Fatalf("incomplete BOM row: %v", row)
		}
	}
	plateQty, pinQty := 0.0, 0.0
	for name, n := range qty {
		if strings.HasPrefix(name, "安装板") {
			plateQty = n
		}
		if strings.HasPrefix(name, "定位销") {
			pinQty = n
		}
	}
	if plateQty != 1 || pinQty != 2 {
		t.Fatalf("BOM aggregation wrong: %v", qty)
	}
	if _, bad, _ := c.callTool("assembly", objMap{"action": "generate_bom", "docId": pinID}); !bad {
		t.Fatal("generate_bom accepted mismatched docId")
	}

	drawing := c.mustTool("drawing", objMap{"action": "create_from_doc", "sourceDocId": asmID, "paperSize": "A4"})
	drwInfo := c.mustTool("drawing", objMap{"action": "inspect"})
	viewID := drwInfo["views"].([]any)[0].(objMap)["id"].(string)
	noBom := c.mustTool("drawing", objMap{"action": "validate_drawing"})
	if noBom["ok"] != true || len(noBom["issues"].([]any)) == 0 || noBom["issues"].([]any)[0].(objMap)["code"] != "bom_missing" || noBom["issues"].([]any)[0].(objMap)["severity"] != "warning" {
		t.Fatalf("missing BOM not warned: %v", noBom)
	}
	strict := c.mustTool("drawing", objMap{"action": "validate_drawing", "docId": str(drawing, "docId"), "params": objMap{"requireBom": true}})
	if strict["ok"] != false || strict["errorCount"].(float64) < 1 {
		t.Fatalf("requireBom did not make missing table an error: %v", strict)
	}
	c.mustTool("drawing", objMap{"action": "add_bom", "viewId": viewID})
	good := c.mustTool("drawing", objMap{"action": "validate_drawing", "params": objMap{"requireBom": true}})
	if good["ok"] != true || good["exportReady"] != true {
		t.Fatalf("valid assembly drawing rejected: %v", good)
	}
	// Corrupt only the stored sheet rows to model a stale saved drawing.
	s.mu.Lock()
	tab := s.ws.activeTab()
	tab.drwDoc.Sheets[0].BOMTables[0].Rows[0].Quantity = 9
	s.mu.Unlock()
	stale := c.mustTool("drawing", objMap{"action": "validate_drawing"})
	if stale["ok"] != false || !strings.Contains(fmt.Sprint(stale["issues"]), "bom_stale") {
		t.Fatalf("stale BOM not detected: %v", stale)
	}
	c.mustTool("workspace", objMap{"action": "force_rebuild"})
	if repaired := c.mustTool("drawing", objMap{"action": "validate_drawing", "params": objMap{"requireBom": true}}); repaired["ok"] != true {
		t.Fatalf("BOM did not recover after rebuild: %v", repaired)
	}
	// A sheet-local dimension is only a warning until explicitly disallowed.
	localRequest := objMap{"action": "add_dimension", "requireLinkedDimensions": true, "dimension": objMap{
		"viewId": viewID, "kind": "horizontal",
		"p1": objMap{"x": 12, "y": 30}, "p2": objMap{"x": 22, "y": 30}, "textPos": objMap{"x": 17, "y": 34},
	}}
	if msg := toolCallErrorMessage(t, c, "drawing", localRequest); msg == "" {
		t.Fatal("strict dimension insertion accepted an unlinked dimension")
	}
	if got := c.mustTool("drawing", objMap{"action": "inspect"}); num(got, "dimensionCount") != 0 {
		t.Fatal("rejected dimension left an annotation")
	}
	delete(localRequest, "requireLinkedDimensions")
	c.mustTool("drawing", localRequest)
	local := c.mustTool("drawing", objMap{"action": "validate_drawing"})
	if local["ok"] != true || !strings.Contains(fmt.Sprint(local["issues"]), "dimension_local") {
		t.Fatalf("local dimension warning missing: %v", local)
	}
	if strict := c.mustTool("drawing", objMap{"action": "validate_drawing", "params": objMap{"requireLinkedDimensions": true}}); strict["ok"] != false {
		t.Fatalf("requireLinkedDimensions accepted local dimension: %v", strict)
	}
}

func TestMCPDrawingHoleCenterDistanceFollowsDesign(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	docID, _, holeID, guard := plateWithHolesViaMCP(t, c)
	_ = docID
	drawing := c.mustTool("drawing", objMap{"action": "create_from_doc", "sourceDocId": guard["docId"], "paperSize": "A4"})
	var viewID string
	var first, second cad.Vec2
	s.mu.Lock()
	tab := s.ws.activeTab()
	sh := tab.drwDoc.Sheet(tab.activeSheetID)
	for _, v := range sh.Views {
		projected := tab.drwBuild.Views[v.ID]
		if projected == nil {
			continue
		}
		centers := []cad.Vec2{}
		seen := map[[2]int]bool{}
		for _, circle := range projected.Circles {
			if math.Abs(circle.ModelR-5) > 1e-3 {
				continue
			}
			key := [2]int{int(math.Round(circle.Center.X * 100)), int(math.Round(circle.Center.Y * 100))}
			if seen[key] {
				continue
			}
			seen[key] = true
			centers = append(centers, circle.Center)
		}
		if len(centers) == 2 {
			viewID = v.ID
			first, second = centers[0], centers[1]
			if first.X > second.X {
				first, second = second, first
			}
			break
		}
	}
	s.mu.Unlock()
	if viewID == "" {
		t.Fatal("no projected top view with two distinct hole-radius circles found")
	}
	page := c.mustTool("drawing", objMap{"action": "inspect", "viewId": viewID, "params": objMap{"limit": 1}})["circlePicks"].(objMap)
	if page["truncated"] != true || num(page, "total") != 2 {
		t.Fatalf("missing circle pick page: %v", page)
	}
	firstPick := page["circles"].([]any)[0].(objMap)
	secondPick := c.mustTool("drawing", objMap{"action": "inspect", "viewId": viewID, "params": objMap{"start": 1, "limit": 1}})["circlePicks"].(objMap)["circles"].([]any)[0].(objMap)
	if num(firstPick, "modelDiameter") != 10 || num(secondPick, "modelDiameter") != 10 {
		t.Fatalf("wrong model diameters: %v %v", firstPick, secondPick)
	}
	if math.Abs((second.X-first.X)/1-50) > 0.2 {
		// Scale may be below one on small paper; calculate using the view's projected circle centers in sheet mm.
		s.mu.Lock()
		scale := s.ws.activeTab().drwBuild.Views[viewID].Scale
		s.mu.Unlock()
		if math.Abs((second.X-first.X)/scale-50) > 1e-3 {
			t.Fatalf("projected center distance %.4f at scale %.4f does not represent 50 mm", second.X-first.X, scale)
		}
	}
	added := c.mustTool("drawing", objMap{"action": "add_dimension", "viewId": viewID, "requireLinkedDimensions": true, "dimension": objMap{
		"kind": "distance", "p1": firstPick["center"], "p2": secondPick["center"],
		"textPos": objMap{"x": (first.X + second.X) / 2, "y": first.Y - 12},
	}})
	dimID := str(added, "createdId")
	info := c.mustTool("drawing", objMap{"action": "inspect", "dimensionId": dimID})
	row := info["dimensions"].([]any)[0].(objMap)
	if row["status"] != "linked" || math.Abs(num(row, "value")-50) > 1e-3 {
		t.Fatalf("hole center distance was not linked: %v", row)
	}
	checked := c.mustTool("drawing", objMap{"action": "validate_drawing"})
	if checked["ok"] != true || strings.Contains(fmt.Sprint(checked["issues"]), "dimension_local") {
		t.Fatalf("clean center-linked drawing reported issues: %v", checked)
	}
	active := c.mustTool("workspace", objMap{"action": "switch", "docId": guard["docId"]})
	change := objMap{"action": "configure", "docId": guard["docId"], "ifRevision": guard["ifRevision"], "params": objMap{"action": "set", "parameters": objMap{holeID + ".pitch": "60mm"}}}
	if _, bad, _ := c.callTool("workspace", change); !bad {
		t.Fatal("configure accepted the stale pre-switch revision")
	}
	change["ifRevision"] = active["revision"]
	c.mustTool("workspace", change)
	c.mustTool("workspace", objMap{"action": "switch", "docId": str(drawing, "docId")})
	updated := c.mustTool("drawing", objMap{"action": "inspect", "dimensionId": dimID})
	urow := updated["dimensions"].([]any)[0].(objMap)
	if urow["status"] != "linked" || math.Abs(num(urow, "value")-60) > 1e-3 {
		t.Fatalf("center distance did not follow hole pitch: %v", urow)
	}
}

func TestMCPInspectDesignDocIDGuard(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	first := c.mustTool("workspace", objMap{"action": "new", "docKind": "part"})
	firstID := str(first, "docId")
	c.mustTool("create_primitive", objMap{"kind": "box", "width": 20, "height": 20, "depth": 5})
	second := c.mustTool("workspace", objMap{"action": "new", "docKind": "part"})
	secondID := str(second, "docId")
	c.mustTool("create_primitive", objMap{"kind": "cylinder", "radius": 5, "depth": 10})
	_, bad, raw := c.callTool("inspect", objMap{"what": "design", "docId": firstID})
	if !bad || !strings.Contains(raw, "revision_conflict") {
		t.Fatalf("inspect design with inactive docId returned data: %s", raw)
	}
	if _, bad, raw := c.callTool("inspect", objMap{"what": "design", "docId": secondID, "ifRevision": 99999}); !bad {
		t.Fatalf("stale design guard accepted: %s", raw)
	}
	// Export never selects an inactive tab through docId; mismatches fail before writing.
	path := filepath.Join(t.TempDir(), "must-not-exist.step")
	if _, bad, raw := c.callTool("export", objMap{"format": "step", "path": path, "docId": firstID}); !bad {
		t.Fatalf("export with inactive docId wrote a file: %s", raw)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("failed guarded export left or overwrote %s", path)
	}
}

func TestDesignIntentRejectsMalformedDocument(t *testing.T) {
	doc := cad.NewDocument()
	doc.DesignIntent = &cad.DesignIntent{Goal: "test", Acceptance: []cad.DesignCheck{{Name: "bad", Kind: "size", Expected: json.RawMessage(`[1,2]`)}}}
	doc.Version = 46
	if raw, err := json.Marshal(doc); err != nil {
		t.Fatal(err)
	} else if _, err := cad.UnmarshalDocument(raw); err == nil {
		t.Fatal("loaded design intent from v46")
	}
	doc.Version = 47
	if raw, err := json.Marshal(doc); err != nil {
		t.Fatal(err)
	} else if _, err := cad.UnmarshalDocument(raw); err == nil {
		t.Fatal("loaded malformed acceptance expected")
	}
	// Unknown expected types and duplicate names fail validation before storage.
	bad := &cad.DesignIntent{Goal: "test", Acceptance: []cad.DesignCheck{{Name: "x", Kind: "watertight", Expected: json.RawMessage(`"yes"`)}}}
	if err := cad.ValidateDesignIntent(bad); err == nil {
		t.Fatal("accepted non-boolean expected")
	}
}

func TestMCPExactBoundsAndMeshRay(t *testing.T) {
	if !exchange.Available() {
		t.Skip("OCCT worker required")
	}
	c := referenceClient(t, newSolid())
	check := func(lo, hi []float64) {
		t.Helper()
		size := []float64{hi[0] - lo[0], hi[1] - lo[1], hi[2] - lo[2]}
		checks := []objMap{}
		for name, vector := range map[string][]float64{"boundsMin": lo, "boundsMax": hi, "size": size} {
			checks = append(checks, objMap{"name": name, "kind": name, "expected": vector, "tolerance": 1e-6})
		}
		got := c.mustTool("inspect", objMap{"what": "validate_part", "params": objMap{"requireExact": true, "checks": checks}})
		if got["ok"] != true || got["boundsBasis"] != "occt" || len(got["checks"].([]any)) != 3 {
			t.Fatalf("exact bounds: %v", got)
		}
		for _, row := range got["checks"].([]any) {
			if row.(objMap)["basis"] != "occt" {
				t.Fatal(row)
			}
		}
	}
	c.mustTool("build_part", objMap{"newPart": true, "ops": []objMap{
		{"type": "primitive", "params": objMap{"kind": "cylinder", "plane": "top", "offset": -4, "diameter": 20, "depth": 44}},
		{"type": "primitive", "params": objMap{"kind": "cylinder", "plane": "top", "offset": 40, "diameter": 26, "depth": 8, "merge": true}},
	}})
	check([]float64{-13, -4, -13}, []float64{13, 48, 13})
	ray := objMap{"what": "ray", "origin": []int{0, 60, 0}, "direction": []int{0, -1, 0}}
	if c.mustTool("inspect", ray)["basis"] != "mesh" {
		t.Fatal("ray must disclose mesh precision")
	}
	ray["requireExact"] = true
	if msg := toolCallErrorMessage(t, c, "inspect", ray); !strings.Contains(msg, "measure") {
		t.Fatalf("exact ray did not direct to measure: %s", msg)
	}
	c.mustTool("workspace", objMap{"action": "new", "docKind": "part"})
	// The (3,4,0) axis gives X/Y radial extents of 4 and 3 at each end.
	c.mustTool("create_primitive", objMap{"kind": "cylinder", "radius": 5, "from": []int{7, -2, 31}, "to": []int{37, 38, 31}})
	check([]float64{3, -5, 26}, []float64{41, 41, 36})
}

func TestMCPExactDrawingRefresh(t *testing.T) {
	if !exchange.Available() {
		t.Skip("OCCT worker required")
	}
	c := referenceClient(t, newSolid())
	dir := t.TempDir()
	partPath, asmPath, sheetPath := filepath.Join(dir, "shaft.osd"), filepath.Join(dir, "pair.osa"), filepath.Join(dir, "sheet.osdrw")
	built := c.mustTool("create_primitive", objMap{"kind": "cylinder", "plane": "top", "diameter": 26, "depth": 8})
	save := c.mustTool("workspace", objMap{"action": "save", "path": partPath, "ifRevision": built["revision"]})
	if save["docId"] != built["docId"] || num(save, "revision") <= num(built, "revision") {
		t.Fatal(save)
	}
	asm := c.mustTool("workspace", objMap{"action": "new", "docKind": "assembly"})
	comp := c.mustTool("assembly", objMap{"action": "insert", "sourceDocId": save["docId"]})
	id := comp["createdId"]
	c.mustTool("assembly", objMap{"action": "properties", "componentId": id, "docId": asm["docId"], "revision": comp["revision"], "params": objMap{"density": 8800}})
	c.mustTool("workspace", objMap{"action": "save", "path": asmPath})
	bom := c.mustTool("assembly", objMap{"action": "generate_bom", "requireExact": true})
	wantMass := func(radius float64) float64 { return math.Pi * radius * radius * 8 * 8800e-9 }
	if bom["massBasis"] != "occt" || math.Abs(num(bom, "totalMassKg")-wantMass(13)) > 1e-10 {
		t.Fatal(bom)
	}
	c.mustTool("drawing", objMap{"action": "create_from_doc", "sourceDocId": asm["docId"], "paperSize": "A3", "scale": 0.5, "includeIso": false})
	inspect := objMap{"action": "inspect", "includeAnnotations": true}
	views := c.mustTool("drawing", inspect)["views"].([]any)
	var top any
	var center any
	for _, raw := range views {
		v := raw.(objMap)
		picks := c.mustTool("drawing", objMap{"action": "inspect", "viewId": v["id"]})["circlePicks"].(objMap)
		if num(picks, "total") == 0 {
			continue
		}
		pick := picks["circles"].([]any)[0].(objMap)
		if num(pick, "radius") != 6.5 || num(pick, "modelDiameter") != 26 || pick["componentId"] != id {
			t.Fatal(pick)
		}
		top, center = v["id"], pick["center"]
		break
	}
	if top == nil {
		t.Fatal("missing circular projection")
	}
	dim := objMap{"kind": "diameter", "center": center, "radius": 13, "textPos": []int{55, 234}}
	add := objMap{"action": "add_dimension", "viewId": top, "params": objMap{"dimension": dim}}
	if msg := toolCallErrorMessage(t, c, "drawing", add); !strings.Contains(msg, "modelDiameter") {
		t.Fatal(msg)
	}
	dim["modelDiameter"] = 26
	if msg := toolCallErrorMessage(t, c, "drawing", add); !strings.Contains(msg, "exactly one") {
		t.Fatal(msg)
	}
	delete(dim, "radius")
	dim["componentId"] = "missing"
	if msg := toolCallErrorMessage(t, c, "drawing", add); msg == "" {
		t.Fatal("bound wrong component")
	}
	dim["componentId"] = id
	c.mustTool("drawing", add)
	c.mustTool("drawing", objMap{"action": "auto_balloon", "requireExact": true})
	strict := objMap{"action": "validate_drawing", "requireExact": true, "requireBom": true, "requireInsideFrame": true, "requireLinkedDimensions": true}
	if valid := c.mustTool("drawing", strict); valid["ok"] != true {
		t.Fatal(valid)
	}
	c.mustTool("drawing", objMap{"action": "add_note", "note": objMap{"text": "越界", "pos": []int{14, 90}}})
	if got := c.mustTool("drawing", strict); got["ok"] != false || !strings.Contains(fmt.Sprint(got["issues"]), "note_outside_frame") {
		t.Fatal(got)
	}
	c.mustTool("workspace", objMap{"action": "undo"})
	c.mustTool("workspace", objMap{"action": "save", "path": sheetPath})
	for _, mode := range []string{"drawing", "assembly", "all"} {
		reopen := referenceClient(t, newSolid())
		open := func(path string) any {
			return reopen.mustTool("workspace", objMap{"action": "open", "path": path})["docId"]
		}
		var part, assembly any
		if mode == "all" {
			part = open(partPath)
		}
		if mode != "drawing" {
			assembly = open(asmPath)
		}
		drawing := open(sheetPath)
		if valid := reopen.mustTool("drawing", strict); valid["ok"] != true {
			t.Fatalf("open order %s: %v", mode, valid)
		}
		if mode != "all" {
			continue
		}
		info := reopen.mustTool("drawing", inspect)
		tableID := info["bom"].([]any)[0].(objMap)["id"]
		reopen.mustTool("drawing", objMap{"action": "edit_bom", "bom": objMap{"docId": drawing, "revision": info["revision"], "item": 1, "id": tableID, "description": "保留说明"}})
		reopen.mustTool("drawing", objMap{"action": "add_bom", "requireExact": true, "viewId": top, "pos": []int{250, 180}})
		switchTo := func(target any) { reopen.mustTool("workspace", objMap{"action": "switch", "docId": target}) }
		switchTo(part)
		reopen.mustTool("workspace", objMap{"action": "configure", "params": objMap{"action": "set", "parameters": objMap{str(built, "createdId") + ".diameter": "28mm"}}})
		reopen.mustTool("workspace", objMap{"action": "save", "path": partPath})
		switchTo(assembly)
		reopen.mustTool("workspace", objMap{"action": "save", "path": asmPath})
		switchTo(drawing)
		stale := reopen.mustTool("drawing", inspect)
		table := stale["bom"].([]any)[0].(objMap)
		if table["massBasis"] != "unavailable" || table["totalMassKg"] != nil || table["rows"].([]any)[0].(objMap)["description"] != "保留说明" {
			t.Fatal(table)
		}
		row := stale["dimensions"].([]any)[0].(objMap)
		if row["status"] != "linked" || row["componentIds"].([]any)[0] != id || num(row, "value") != 28 {
			t.Fatal(row)
		}
		if bad := reopen.mustTool("drawing", strict); bad["ok"] != false || bad["exportReady"] != false {
			t.Fatal(bad)
		}
		pdf := filepath.Join(dir, "blocked.pdf")
		if msg := toolCallErrorMessage(t, reopen, "export", objMap{"format": "pdf", "path": pdf}); !strings.Contains(msg, "明细表") {
			t.Fatal(msg)
		}
		if _, err := os.Stat(pdf); !os.IsNotExist(err) {
			t.Fatalf("failed export created %s", pdf)
		}
		refresh := objMap{"action": "refresh_bom", "id": tableID, "docId": drawing, "revision": stale["revision"]}
		reopen.mustTool("drawing", refresh)
		if msg := toolCallErrorMessage(t, reopen, "drawing", refresh); !strings.Contains(msg, "revision_conflict") {
			t.Fatal(msg)
		}
		current := reopen.mustTool("drawing", inspect)
		table = current["bom"].([]any)[0].(objMap)
		if math.Abs(num(table, "totalMassKg")-wantMass(14)) > 1e-10 || table["rows"].([]any)[0].(objMap)["description"] != "保留说明" || fmt.Sprint(current["annotations"]) != fmt.Sprint(stale["annotations"]) {
			t.Fatalf("refresh changed annotations or wrong mass: %v", current)
		}
		second := current["bom"].([]any)[1].(objMap)
		if second["massBasis"] != "unavailable" || second["totalMassKg"] != nil {
			t.Fatal(second)
		}
		refresh["id"], refresh["revision"] = second["id"], current["revision"]
		reopen.mustTool("drawing", refresh)
		if valid := reopen.mustTool("drawing", strict); valid["ok"] != true {
			t.Fatal(valid)
		}
		reopen.mustTool("workspace", objMap{"action": "save", "path": sheetPath})
		again := referenceClient(t, newSolid())
		again.mustTool("workspace", objMap{"action": "open", "path": sheetPath})
		if valid := again.mustTool("drawing", strict); valid["ok"] != true {
			t.Fatal(valid)
		}
		for i, entry := range again.mustTool("drawing", inspect)["bom"].([]any) {
			row := entry.(objMap)
			if math.Abs(num(row, "totalMassKg")-wantMass(14)) > 1e-10 || i == 0 && row["rows"].([]any)[0].(objMap)["description"] != "保留说明" {
				t.Fatal(row)
			}
		}
		again.mustTool("export", objMap{"format": "pdf", "path": pdf})
		if file, err := os.Stat(pdf); err != nil || file.Size() == 0 {
			t.Fatal("missing refreshed PDF", err)
		}
	}
}

func TestMCPDrawingBoltCircleFollowsCount(t *testing.T) {
	c := referenceClient(t, newSolid())
	b := c.mustTool("build_part", objMap{"ops": []objMap{
		{"type": "primitive", "params": objMap{"kind": "cylinder", "plane": "top", "diameter": 120, "depth": 12}},
		{"type": "feature", "params": objMap{"kind": "hole", "attach": "top", "points": [][]float64{{46, 0}}, "diameter": 8.5, "through": true}},
		{"type": "feature", "params": objMap{"kind": "circularPattern", "sourceFeature": "$op2", "axis": "y", "count": 6, "angle": 360}},
	}})
	part, pattern := b["summary"].(objMap)["docId"], b["createdIds"].([]any)[2].(string)
	drawing := c.mustTool("drawing", objMap{"action": "create_from_doc", "sourceDocId": part, "includeIso": false, "scale": 0.5})["docId"]
	inspect := objMap{"action": "inspect", "includeAnnotations": true}
	var top, other string
	for _, entry := range c.mustTool("drawing", inspect)["views"].([]any) {
		v := entry.(objMap)
		view := str(v, "id")
		info := c.mustTool("drawing", objMap{"action": "inspect", "viewId": view})
		if picks, ok := info["boltCirclePicks"].(objMap); ok {
			pick := picks["patterns"].([]any)[0].(objMap)
			if pick["componentId"] != "part" || pick["featureId"] != pattern || num(pick, "count") != 6 || math.Abs(num(pick, "modelDiameter")-92) > 1e-6 {
				t.Fatal(pick)
			}
			top = view
		} else {
			other = view
		}
	}
	if top == "" || other == "" {
		t.Fatal("expected exactly one face-on view of the bolt circle")
	}
	add := objMap{"action": "add_dimension", "viewId": other, "dimension": objMap{"kind": "linear", "boltCircleFeatureId": pattern, "textPos": []int{100, 155}}}
	if msg := toolCallErrorMessage(t, c, "drawing", add); !strings.Contains(msg, "boltCirclePicks") {
		t.Fatal(msg)
	}
	add["viewId"] = top
	dim := str(c.mustTool("drawing", add), "createdId")
	validate := func(expected float64) objMap {
		return c.mustTool("drawing", objMap{"action": "validate_drawing", "params": objMap{"expectedDimensions": objMap{dim: expected}}})
	}
	if ok := validate(92); ok["ok"] != true {
		t.Fatal(ok)
	}
	if missing := c.mustTool("drawing", objMap{"action": "validate_drawing", "expectedDimensions": objMap{"unknown": 96}}); missing["ok"] != false || !strings.Contains(fmt.Sprint(missing), "dimension_missing") {
		t.Fatal(missing)
	}
	change := func(count int) {
		c.mustTool("workspace", objMap{"action": "switch", "docId": part})
		c.mustTool("workspace", objMap{"action": "configure", "params": objMap{"action": "set", "parameters": objMap{pattern + ".count": fmt.Sprint(count), pattern + ".boltCircleDiameter": "96mm"}}})
		c.mustTool("workspace", objMap{"action": "switch", "docId": drawing})
	}
	change(8)
	if bad := validate(92); bad["ok"] != false || !strings.Contains(fmt.Sprint(bad), "dimension_mismatch") {
		t.Fatal(bad)
	}
	if ok := validate(96); ok["ok"] != true {
		t.Fatal(ok)
	}
	row := c.mustTool("drawing", inspect)["dimensions"].([]any)[0].(objMap)
	if row["boltCircleFeatureId"] != pattern || row["label"] != "Ø96" {
		t.Fatal(row)
	}
	note := c.mustTool("drawing", objMap{"action": "add_note", "note": objMap{"text": "6 holes", "pos": []int{50, 75}}})
	edit := objMap{"action": "update_note", "id": note["createdId"], "docId": drawing, "revision": note["revision"], "note": objMap{"text": "8 holes"}}
	c.mustTool("drawing", edit)
	if msg := toolCallErrorMessage(t, c, "drawing", edit); !strings.Contains(msg, "revision_conflict") {
		t.Fatal(msg)
	}
	if text := fmt.Sprint(c.mustTool("drawing", inspect)["annotations"]); !strings.Contains(text, "8 holes") || strings.Contains(text, "6 holes") {
		t.Fatal(text)
	}
	change(7)
	if bad := validate(96); bad["ok"] != false || bad["exportReady"] != false || !strings.Contains(fmt.Sprint(bad), "dimension_dangling") {
		t.Fatal(bad)
	}
	change(6)
	if ok := validate(96); ok["ok"] != true {
		t.Fatal(ok)
	}
}

func TestMCPPatternPitchAndAssemblyVectors(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	b := c.mustTool("build_part", objMap{"newPart": true, "ops": []objMap{
		{"type": "primitive", "params": objMap{"kind": "cylinder", "plane": "top", "diameter": 120, "depth": 12}},
		{"type": "primitive", "params": objMap{"kind": "cylinder", "attach": objMap{"face": "top", "featureId": "$op1"}, "diameter": 60, "depth": 24}},
		{"type": "feature", "params": objMap{"kind": "hole", "attach": objMap{"face": "top", "featureId": "$op1"}, "points": [][]float64{{46, 0}}, "diameter": 8.5, "through": true}},
		{"type": "feature", "params": objMap{"kind": "circularPattern", "sourceFeature": "$op3", "axis": "y", "angle": 360, "count": 6}},
	}})
	partID := b["summary"].(objMap)["docId"]
	pattern := b["createdIds"].([]any)[3].(string)
	checks := []objMap{
		{"name": "seed", "kind": "holeCount", "expected": 1},
		{"name": "count", "kind": "holeCount", "featureId": pattern, "expected": 6},
		{"name": "diameter", "kind": "holeDiameter", "featureId": pattern, "expected": 8.5},
		{"name": "PCD", "kind": "boltCircleDiameter", "featureId": pattern, "expected": 92},
		{"name": "through", "kind": "holeThrough", "featureId": pattern, "expected": true},
	}
	validate := objMap{"what": "validate_part", "checks": checks}
	if r := c.mustTool("inspect", validate); r["ok"] != true || r["checks"].([]any)[1].(objMap)["basis"] != "circularPattern" {
		t.Fatal(r)
	}
	c.mustTool("workspace", objMap{"action": "configure", "params": objMap{"action": "set", "parameters": objMap{pattern + ".count": "8", pattern + ".boltCircleDiameter": "96mm"}}})
	if r := c.mustTool("inspect", validate); num(r, "issueCount") != 2 {
		t.Fatal(r)
	}
	checks[1]["expected"], checks[3]["expected"] = 8, 96
	if r := c.mustTool("inspect", validate); r["ok"] != true {
		t.Fatal(r)
	}
	pin := c.mustTool("build_part", objMap{"newPart": true, "ops": []objMap{{"type": "primitive", "params": objMap{"kind": "cylinder", "plane": "top", "diameter": 8.3, "depth": 12}}}})
	asm := c.mustTool("workspace", objMap{"action": "new", "docKind": "assembly"})
	host := c.mustTool("assembly", objMap{"action": "insert", "sourceDocId": partID})
	seed := c.mustTool("assembly", objMap{"action": "insert", "sourceDocId": pin["summary"].(objMap)["docId"], "pos": []int{48, 0, 0}})
	pat := objMap{"kind": "circular", "sourceIds": []any{seed["createdId"]}, "count1": 8, "angleDeg": 360, "equalSpacing": true, "axisOrigin": []int{0, 0, 0}, "axisDir": []int{0, 1}}
	request := objMap{"action": "pattern", "docId": asm["docId"], "revision": seed["revision"], "params": objMap{"pattern": pat}}
	if msg := toolCallErrorMessage(t, c, "assembly", request); !strings.Contains(msg, "axisDir") {
		t.Fatal(msg)
	}
	pat["axisDir"] = []int{0, 1, 0}
	c.mustTool("assembly", request)
	if msg := toolCallErrorMessage(t, c, "assembly", request); !strings.Contains(msg, "revision_conflict") {
		t.Fatal(msg)
	}
	positions := func() []cad.Vec3 {
		t.Helper()
		s.mu.Lock()
		defer s.mu.Unlock()
		var out []cad.Vec3
		for _, rc := range s.ws.activeTab().asmBuild.Components {
			if rc.Comp.ID != host["createdId"] {
				out = append(out, rc.Comp.Pose.Pos)
			}
		}
		return out
	}
	for _, mode := range []string{"circular", "pattern_driven"} {
		if mode == "pattern_driven" {
			c.mustTool("workspace", objMap{"action": "undo"})
			c.mustTool("assembly", objMap{"action": "pattern", "pattern": objMap{"kind": mode, "sourceIds": pat["sourceIds"], "hostCompId": host["createdId"], "hostFeatureId": pattern}})
		}
		got := positions()
		if len(got) != 8 {
			t.Fatalf("%s: %v", mode, got)
		}
		for i, p := range got {
			a := float64(i) * math.Pi / 4
			if p.Sub(cad.V3(48*math.Cos(a), 0, -48*math.Sin(a))).Len() > 1e-6 {
				t.Fatalf("%s mismatched seed %d: %v", mode, i, p)
			}
		}
	}
}

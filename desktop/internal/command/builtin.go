package command

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// NewBuiltinRegistry builds a Registry populated with openSolid's built-in
// part, sketch, assembly, drawing, and evaluation commands.
func NewBuiltinRegistry() *Registry {
	r := NewRegistry()
	RegisterBuiltins(r)
	return r
}

// RegisterBuiltins registers all standard openSolid CAD commands into r.
func RegisterBuiltins(r *Registry) {
	registerPartCommands(r)
	registerSketchCommands(r)
	registerAssemblyCommands(r)
	registerDrawingCommands(r)
	registerEvaluateCommands(r)
}

func decodeParams[T any](raw json.RawMessage) (T, error) {
	var v T
	if len(raw) == 0 {
		return v, nil
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, err
	}
	return v, nil
}

func resolvePlane(name string, offset float64) (cad.Plane, string, string, error) {
	if strings.TrimSpace(name) == "" {
		name = "Front"
	}
	std, ok := cad.StandardPlane(name)
	if !ok {
		return cad.Plane{}, "", "", fmt.Errorf("未知基准面 %q（支持 Front/Top/Right/Left）", name)
	}
	p, id, label := std.Plane, std.ID, std.Label
	if offset != 0 {
		p.Origin = p.Origin.Add(p.Normal().Scale(offset))
	}
	return p, id, label, nil
}

func resolveSketch(state *State, sketchID string) (*cad.Sketch, error) {
	if state == nil || state.Part == nil {
		return nil, fmt.Errorf("当前没有活动零件文档")
	}
	id := strings.TrimSpace(sketchID)
	if id == "" {
		id = state.ActiveSketchID
	}
	if id == "" && len(state.Part.Sketches) > 0 {
		id = state.Part.Sketches[len(state.Part.Sketches)-1].ID
	}
	if id == "" {
		return nil, fmt.Errorf("请先创建或指定草图")
	}
	sk := state.Part.Sketch(id)
	if sk == nil {
		return nil, fmt.Errorf("未找到草图 %q", id)
	}
	return sk, nil
}

func rebuildPartState(state *State) {
	if state != nil && state.Part != nil {
		state.PartBuild = state.Part.RebuildFrom(state.PartBuild)
	}
}

func registerPartCommands(r *Registry) {
	partKinds := []DocKind{DocPart}
	planeEnum := []any{"Front", "Top", "Right", "Left", "front", "top", "right", "left"}
	unitEnum := []any{"mm", "cm", "m", "in"}

	r.MustRegister(CommandSpec{
		ID:          "part.new",
		Category:    CategoryPart,
		Title:       "新建零件",
		Description: "Create a new empty parametric part document.",
		ParamsSchema: ParamSchema{
			Type: "object",
			Properties: map[string]ParamProperty{
				"title": {Type: "string", Description: "Part document title"},
				"units": {Type: "string", Enum: unitEnum, Default: "mm", Description: "Length units"},
			},
		},
		Undo: UndoMeta{Undoable: false, Kind: UndoKindNonUndoable, Label: "新建零件", Scope: "workspace"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				Title string `json:"title"`
				Units string `json:"units"`
			}](raw)
			if err != nil {
				return nil, err
			}
			doc := cad.NewDocument()
			if strings.TrimSpace(p.Title) != "" {
				doc.Title = strings.TrimSpace(p.Title)
			}
			if strings.TrimSpace(p.Units) != "" {
				doc.Units = strings.TrimSpace(p.Units)
			}
			if state != nil {
				state.Kind = DocPart
				state.Part = doc
				state.PartBuild = doc.Rebuild()
				state.Assembly = nil
				state.AssemblyBuild = nil
				state.Drawing = nil
				state.DrawingBuild = nil
				state.ActiveSketchID = ""
				state.ActiveSheetID = ""
			}
			return &HandlerResult{
				Message: fmt.Sprintf("已新建零件 %s", doc.Title),
				Data:    map[string]any{"title": doc.Title, "units": doc.Units},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "part.rebuild",
		Category:    CategoryPart,
		Title:       "重建零件",
		Description: "Rebuild part feature history (incremental or forced).",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type: "object",
			Properties: map[string]ParamProperty{
				"force": {Type: "boolean", Default: false, Description: "Force full kernel rebuild"},
			},
		},
		Undo: UndoMeta{Undoable: false, Kind: UndoKindNone, Scope: "part"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				Force bool `json:"force"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if state == nil || state.Part == nil {
				return nil, fmt.Errorf("当前没有活动零件文档")
			}
			if p.Force {
				state.PartBuild = state.Part.Rebuild()
			} else {
				state.PartBuild = state.Part.RebuildFrom(state.PartBuild)
			}
			mutated := false
			return &HandlerResult{
				Message: fmt.Sprintf("重建完成：%d 个实体，体积 %.2f mm³", len(state.PartBuild.Bodies), state.PartBuild.Volume),
				Data: map[string]any{
					"bodyCount": len(state.PartBuild.Bodies),
					"volume":    state.PartBuild.Volume,
					"stats":     state.PartBuild.Stats,
					"error":     state.PartBuild.Error,
				},
				Mutated: &mutated,
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "part.set_units",
		Category:    CategoryPart,
		Title:       "设置单位",
		Description: "Change the active part document units.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"units"},
			Properties: map[string]ParamProperty{
				"units": {Type: "string", Enum: unitEnum, Description: "Target unit tag (mm, cm, m, in)"},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "修改单位", Scope: "document"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				Units string `json:"units"`
			}](raw)
			if err != nil {
				return nil, err
			}
			state.Part.Units = p.Units
			return &HandlerResult{
				Message: fmt.Sprintf("单位已设为 %s", p.Units),
				Data:    map[string]any{"units": state.Part.Units},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "part.set_parameter",
		Category:    CategoryPart,
		Title:       "修改参数",
		Description: "Update a design parameter or variable and rebuild the part.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"key", "value"},
			Properties: map[string]ParamProperty{
				"key":   {Type: "string", MinLength: intPtr(1), Description: "Parameter key (e.g. f16.depth) or variable name"},
				"value": {Type: "string", MinLength: intPtr(1), Description: "Numeric value or formula expression"},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "修改参数", Scope: "document"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				Key   string `json:"key"`
				Value string `json:"value"`
			}](raw)
			if err != nil {
				return nil, err
			}
			ds := state.Part.DesignState()
			change := cad.DesignChange{Action: "set"}
			matched := false
			for _, param := range ds.Parameters {
				if param.Key == p.Key {
					change.Parameters = map[string]string{p.Key: p.Value}
					matched = true
					break
				}
			}
			if !matched {
				for _, v := range ds.Variables {
					if v.Name == p.Key {
						change.Variables = map[string]string{p.Key: p.Value}
						matched = true
						break
					}
				}
			}
			if !matched {
				return nil, fmt.Errorf("未找到参数或变量 %q", p.Key)
			}
			nextDoc, nextBuild, err := state.Part.ApplyDesign(change)
			if err != nil {
				return nil, err
			}
			state.Part = nextDoc
			state.PartBuild = nextBuild
			return &HandlerResult{
				Message: fmt.Sprintf("已更新参数 %s = %s", p.Key, p.Value),
				Data:    map[string]any{"key": p.Key, "value": p.Value, "volume": nextBuild.Volume},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "part.activate_config",
		Category:    CategoryPart,
		Title:       "切换配置",
		Description: "Activate a configuration row in the part design table.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"config"},
			Properties: map[string]ParamProperty{
				"config": {Type: "string", MinLength: intPtr(1), Description: "Configuration ID or name"},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "切换配置", Scope: "document"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				Config string `json:"config"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if state.Part.Design == nil {
				return nil, fmt.Errorf("零件没有设计配置表")
			}
			targetID := ""
			for _, row := range state.Part.Design.Rows {
				if row != nil && (row.ID == p.Config || strings.EqualFold(row.Name, p.Config)) {
					targetID = row.ID
					break
				}
			}
			if targetID == "" {
				return nil, fmt.Errorf("未找到配置 %q", p.Config)
			}
			nextDoc, nextBuild, err := state.Part.ApplyDesign(cad.DesignChange{Action: "activate", ID: targetID})
			if err != nil {
				return nil, err
			}
			state.Part = nextDoc
			state.PartBuild = nextBuild
			return &HandlerResult{
				Message: fmt.Sprintf("已激活配置 %s", p.Config),
				Data:    map[string]any{"activeId": targetID, "volume": nextBuild.Volume},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "feature:extrude",
		Category:    CategoryPart,
		Title:       "拉伸凸台/基体",
		Description: "Extrude a closed sketch profile into a solid boss.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"depth"},
			Properties: map[string]ParamProperty{
				"sketchId":      {Type: "string", Description: "Source sketch ID (defaults to active/latest sketch)"},
				"depth":         {Type: "number", ExclusiveMinimum: floatPtr(0), Description: "Extrusion depth (mm)"},
				"depth2":        {Type: "number", Minimum: floatPtr(0), Description: "Second direction depth (mm)"},
				"reverse":       {Type: "boolean", Default: false},
				"midplane":      {Type: "boolean", Default: false},
				"both":          {Type: "boolean", Default: false},
				"thin":          {Type: "boolean", Default: false},
				"thinThickness": {Type: "number", Minimum: floatPtr(0)},
				"merge":         {Type: "boolean", Default: true},
				"name":          {Type: "string"},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "拉伸凸台/基体", Scope: "document"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			return execExtrude(state, raw, "boss")
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "feature:extrudeCut",
		Category:    CategoryPart,
		Title:       "拉伸切除",
		Description: "Cut solid geometry using an extruded sketch profile.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type: "object",
			Properties: map[string]ParamProperty{
				"sketchId": {Type: "string"},
				"depth":    {Type: "number", Minimum: floatPtr(0)},
				"through":  {Type: "boolean", Default: false},
				"reverse":  {Type: "boolean", Default: false},
				"midplane": {Type: "boolean", Default: false},
				"name":     {Type: "string"},
			},
		},
		Validator: func(raw json.RawMessage) error {
			p, err := decodeParams[struct {
				Depth   float64 `json:"depth"`
				Through bool    `json:"through"`
			}](raw)
			if err != nil {
				return err
			}
			if !p.Through && p.Depth <= 0 {
				return fmt.Errorf("extrudeCut requires depth > 0 or through=true")
			}
			return nil
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "拉伸切除", Scope: "document"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			return execExtrude(state, raw, "cut")
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "feature:revolve",
		Category:    CategoryPart,
		Title:       "旋转凸台/基体",
		Description: "Revolve a sketch profile around an axis into a solid boss.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type: "object",
			Properties: map[string]ParamProperty{
				"sketchId": {Type: "string"},
				"angle":    {Type: "number", ExclusiveMinimum: floatPtr(0), Maximum: floatPtr(360), Default: 360},
				"axis":     {Type: "string", Enum: []any{"x", "y", "z"}, Default: "y"},
				"both":     {Type: "boolean", Default: false},
				"merge":    {Type: "boolean", Default: true},
				"name":     {Type: "string"},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "旋转凸台/基体", Scope: "document"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			return execRevolve(state, raw, "boss")
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "feature:revolveCut",
		Category:    CategoryPart,
		Title:       "旋转切除",
		Description: "Revolve a sketch profile around an axis to cut solid material.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type: "object",
			Properties: map[string]ParamProperty{
				"sketchId": {Type: "string"},
				"angle":    {Type: "number", ExclusiveMinimum: floatPtr(0), Maximum: floatPtr(360), Default: 360},
				"axis":     {Type: "string", Enum: []any{"x", "y", "z"}, Default: "y"},
				"name":     {Type: "string"},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "旋转切除", Scope: "document"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			return execRevolve(state, raw, "cut")
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "feature:hole",
		Category:    CategoryPart,
		Title:       "异型孔向导",
		Description: "Create standard or custom drilled, counterbore, or countersink holes.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"diameter"},
			Properties: map[string]ParamProperty{
				"sketchId":         {Type: "string"},
				"diameter":         {Type: "number", ExclusiveMinimum: floatPtr(0)},
				"depth":            {Type: "number", Minimum: floatPtr(0)},
				"through":          {Type: "boolean", Default: false},
				"holeType":         {Type: "string", Enum: []any{"simple", "counterbore", "countersink"}, Default: "simple"},
				"counterbore":      {Type: "number", Minimum: floatPtr(0)},
				"counterboreDepth": {Type: "number", Minimum: floatPtr(0)},
				"countersink":      {Type: "number", Minimum: floatPtr(0)},
				"countersinkAngle": {Type: "number", Minimum: floatPtr(0), Maximum: floatPtr(179)},
				"name":             {Type: "string"},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "异型孔向导", Scope: "document"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				SketchID         string  `json:"sketchId"`
				Diameter         float64 `json:"diameter"`
				Depth            float64 `json:"depth"`
				Through          bool    `json:"through"`
				HoleType         string  `json:"holeType"`
				Counterbore      float64 `json:"counterbore"`
				CounterboreDepth float64 `json:"counterboreDepth"`
				Countersink      float64 `json:"countersink"`
				CountersinkAngle float64 `json:"countersinkAngle"`
				Name             string  `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			sk, err := resolveSketch(state, p.SketchID)
			if err != nil {
				return nil, err
			}
			if !p.Through && p.Depth <= 0 {
				p.Depth = 10
			}
			f := &cad.Feature{
				ID:               state.Part.NewID("f"),
				Name:             fallbackName(p.Name, fmt.Sprintf("异型孔%d", len(state.Part.Features)+1)),
				Kind:             cad.FeatHole,
				SketchID:         sk.ID,
				Op:               "cut",
				HoleDiameter:     p.Diameter,
				Depth:            p.Depth,
				Through:          p.Through,
				HoleType:         p.HoleType,
				Counterbore:      p.Counterbore,
				CounterboreDepth: p.CounterboreDepth,
				Countersink:      p.Countersink,
				CountersinkAngle: p.CountersinkAngle,
			}
			state.Part.Features = append(state.Part.Features, f)
			rebuildPartState(state)
			if f.Error != "" {
				return nil, fmt.Errorf("%s", f.Error)
			}
			return &HandlerResult{
				CreatedID: f.ID,
				Message:   fmt.Sprintf("已添加 %s", f.Name),
				Data:      map[string]any{"featureId": f.ID, "volume": state.PartBuild.Volume},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "feature:fillet",
		Category:    CategoryPart,
		Title:       "圆角",
		Description: "Add constant-radius edge fillets to solid edges.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"radius"},
			Properties: map[string]ParamProperty{
				"radius":      {Type: "number", ExclusiveMinimum: floatPtr(0)},
				"edgeTopoIds": {Type: "array", Items: &ParamProperty{Type: "string"}},
				"name":        {Type: "string"},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "圆角", Scope: "document"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				Radius      float64  `json:"radius"`
				EdgeTopoIDs []string `json:"edgeTopoIds"`
				Name        string   `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			edges, err := resolveEdgeRefsByID(state.PartBuild, p.EdgeTopoIDs)
			if err != nil {
				return nil, err
			}
			f := &cad.Feature{
				ID:     state.Part.NewID("f"),
				Name:   fallbackName(p.Name, fmt.Sprintf("圆角%d", len(state.Part.Features)+1)),
				Kind:   cad.FeatFillet,
				Radius: p.Radius,
				Edges:  edges,
			}
			state.Part.Features = append(state.Part.Features, f)
			rebuildPartState(state)
			if f.Error != "" {
				return nil, fmt.Errorf("%s", f.Error)
			}
			return &HandlerResult{
				CreatedID: f.ID,
				Message:   fmt.Sprintf("已添加 %s", f.Name),
				Data:      map[string]any{"featureId": f.ID, "volume": state.PartBuild.Volume},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "feature:chamfer",
		Category:    CategoryPart,
		Title:       "倒角",
		Description: "Add edge chamfers to solid edges.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"distance"},
			Properties: map[string]ParamProperty{
				"distance":     {Type: "number", ExclusiveMinimum: floatPtr(0)},
				"distance2":    {Type: "number", Minimum: floatPtr(0)},
				"chamferAngle": {Type: "number", Minimum: floatPtr(0), Maximum: floatPtr(89)},
				"edgeTopoIds":  {Type: "array", Items: &ParamProperty{Type: "string"}},
				"name":         {Type: "string"},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "倒角", Scope: "document"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				Distance     float64  `json:"distance"`
				Distance2    float64  `json:"distance2"`
				ChamferAngle float64  `json:"chamferAngle"`
				EdgeTopoIDs  []string `json:"edgeTopoIds"`
				Name         string   `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			edges, err := resolveEdgeRefsByID(state.PartBuild, p.EdgeTopoIDs)
			if err != nil {
				return nil, err
			}
			f := &cad.Feature{
				ID:           state.Part.NewID("f"),
				Name:         fallbackName(p.Name, fmt.Sprintf("倒角%d", len(state.Part.Features)+1)),
				Kind:         cad.FeatChamfer,
				Distance:     p.Distance,
				Distance2:    p.Distance2,
				ChamferAngle: p.ChamferAngle,
				Edges:        edges,
			}
			state.Part.Features = append(state.Part.Features, f)
			rebuildPartState(state)
			if f.Error != "" {
				return nil, fmt.Errorf("%s", f.Error)
			}
			return &HandlerResult{
				CreatedID: f.ID,
				Message:   fmt.Sprintf("已添加 %s", f.Name),
				Data:      map[string]any{"featureId": f.ID, "volume": state.PartBuild.Volume},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "feature:shell",
		Category:    CategoryPart,
		Title:       "抽壳",
		Description: "Hollow a solid body with uniform wall thickness and optional open faces.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"thickness"},
			Properties: map[string]ParamProperty{
				"thickness":   {Type: "number", ExclusiveMinimum: floatPtr(0)},
				"outward":     {Type: "boolean", Default: false},
				"faceTopoIds": {Type: "array", Items: &ParamProperty{Type: "string"}},
				"name":        {Type: "string"},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "抽壳", Scope: "document"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				Thickness   float64  `json:"thickness"`
				Outward     bool     `json:"outward"`
				FaceTopoIDs []string `json:"faceTopoIds"`
				Name        string   `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			faces, err := resolveFaceRefsByID(state.PartBuild, p.FaceTopoIDs)
			if err != nil {
				return nil, err
			}
			f := &cad.Feature{
				ID:           state.Part.NewID("f"),
				Name:         fallbackName(p.Name, fmt.Sprintf("抽壳%d", len(state.Part.Features)+1)),
				Kind:         cad.FeatShell,
				Thickness:    p.Thickness,
				ShellOutward: p.Outward,
				Faces:        faces,
			}
			state.Part.Features = append(state.Part.Features, f)
			rebuildPartState(state)
			if f.Error != "" {
				return nil, fmt.Errorf("%s", f.Error)
			}
			return &HandlerResult{
				CreatedID: f.ID,
				Message:   fmt.Sprintf("已添加 %s", f.Name),
				Data:      map[string]any{"featureId": f.ID, "volume": state.PartBuild.Volume},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "feature:pattern",
		Category:    CategoryPart,
		Title:       "线性阵列",
		Description: "Create a 1D or 2D linear pattern of an existing feature.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"sourceFeature", "count", "spacing"},
			Properties: map[string]ParamProperty{
				"sourceFeature": {Type: "string", MinLength: intPtr(1)},
				"count":         {Type: "integer", Minimum: floatPtr(2)},
				"spacing":       {Type: "array", MinItems: intPtr(3), Items: &ParamProperty{Type: "number"}},
				"count2":        {Type: "integer", Minimum: floatPtr(1)},
				"spacing2":      {Type: "array", Items: &ParamProperty{Type: "number"}},
				"name":          {Type: "string"},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "线性阵列", Scope: "document"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				SourceFeature string    `json:"sourceFeature"`
				Count         int       `json:"count"`
				Spacing       []float64 `json:"spacing"`
				Count2        int       `json:"count2"`
				Spacing2      []float64 `json:"spacing2"`
				Name          string    `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if state.Part.Feature(p.SourceFeature) == nil {
				return nil, fmt.Errorf("未找到源特征 %q", p.SourceFeature)
			}
			f := &cad.Feature{
				ID:            state.Part.NewID("f"),
				Name:          fallbackName(p.Name, fmt.Sprintf("线性阵列%d", len(state.Part.Features)+1)),
				Kind:          cad.FeatPattern,
				SourceFeature: p.SourceFeature,
				Count:         p.Count,
				Spacing:       vec3FromSlice(p.Spacing),
				Count2:        p.Count2,
				Spacing2:      vec3FromSlice(p.Spacing2),
			}
			state.Part.Features = append(state.Part.Features, f)
			rebuildPartState(state)
			if f.Error != "" {
				return nil, fmt.Errorf("%s", f.Error)
			}
			return &HandlerResult{
				CreatedID: f.ID,
				Message:   fmt.Sprintf("已添加 %s", f.Name),
				Data:      map[string]any{"featureId": f.ID, "volume": state.PartBuild.Volume},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "feature:circular",
		Category:    CategoryPart,
		Title:       "圆周阵列",
		Description: "Create a circular pattern of an existing feature around an axis.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"sourceFeature", "count"},
			Properties: map[string]ParamProperty{
				"sourceFeature": {Type: "string", MinLength: intPtr(1)},
				"count":         {Type: "integer", Minimum: floatPtr(2)},
				"angle":         {Type: "number", ExclusiveMinimum: floatPtr(0), Maximum: floatPtr(360), Default: 360},
				"axis":          {Type: "string", Default: "z"},
				"name":          {Type: "string"},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "圆周阵列", Scope: "document"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				SourceFeature string  `json:"sourceFeature"`
				Count         int     `json:"count"`
				Angle         float64 `json:"angle"`
				Axis          string  `json:"axis"`
				Name          string  `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if state.Part.Feature(p.SourceFeature) == nil {
				return nil, fmt.Errorf("未找到源特征 %q", p.SourceFeature)
			}
			ang := p.Angle
			if ang <= 0 {
				ang = 360
			}
			ax := strings.TrimSpace(p.Axis)
			if ax == "" {
				ax = "z"
			}
			f := &cad.Feature{
				ID:            state.Part.NewID("f"),
				Name:          fallbackName(p.Name, fmt.Sprintf("圆周阵列%d", len(state.Part.Features)+1)),
				Kind:          cad.FeatCircular,
				SourceFeature: p.SourceFeature,
				Count:         p.Count,
				Angle:         ang,
				Axis:          ax,
			}
			state.Part.Features = append(state.Part.Features, f)
			rebuildPartState(state)
			if f.Error != "" {
				return nil, fmt.Errorf("%s", f.Error)
			}
			return &HandlerResult{
				CreatedID: f.ID,
				Message:   fmt.Sprintf("已添加 %s", f.Name),
				Data:      map[string]any{"featureId": f.ID, "volume": state.PartBuild.Volume},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "feature:suppress",
		Category:    CategoryPart,
		Title:       "压缩/解除压缩特征",
		Description: "Toggle or explicitly set suppression on a feature in history.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"featureId"},
			Properties: map[string]ParamProperty{
				"featureId":  {Type: "string", MinLength: intPtr(1)},
				"suppressed": {Type: "boolean"},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "压缩特征", Scope: "document"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				FeatureID  string `json:"featureId"`
				Suppressed *bool  `json:"suppressed"`
			}](raw)
			if err != nil {
				return nil, err
			}
			f := state.Part.Feature(p.FeatureID)
			if f == nil {
				return nil, fmt.Errorf("未找到特征 %q", p.FeatureID)
			}
			if p.Suppressed != nil {
				f.Suppressed = *p.Suppressed
			} else {
				f.Suppressed = !f.Suppressed
			}
			state.Part.SyncDesign()
			rebuildPartState(state)
			return &HandlerResult{
				Message: fmt.Sprintf("特征 %s 压缩=%v", f.Name, f.Suppressed),
				Data:    map[string]any{"featureId": f.ID, "suppressed": f.Suppressed, "volume": state.PartBuild.Volume},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "feature:delete",
		Category:    CategoryPart,
		Title:       "删除特征",
		Description: "Delete a feature from the part history.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"featureId"},
			Properties: map[string]ParamProperty{
				"featureId": {Type: "string", MinLength: intPtr(1)},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "删除特征", Scope: "document"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				FeatureID string `json:"featureId"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if state.Part.Feature(p.FeatureID) == nil {
				return nil, fmt.Errorf("未找到特征 %q", p.FeatureID)
			}
			state.Part.RemoveFeature(p.FeatureID)
			state.Part.SyncDesign()
			rebuildPartState(state)
			return &HandlerResult{
				Message: fmt.Sprintf("已删除特征 %s", p.FeatureID),
				Data:    map[string]any{"featureId": p.FeatureID, "volume": state.PartBuild.Volume},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "feature:rename",
		Category:    CategoryPart,
		Title:       "重命名特征",
		Description: "Rename a feature in the part feature tree.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"featureId", "name"},
			Properties: map[string]ParamProperty{
				"featureId": {Type: "string", MinLength: intPtr(1)},
				"name":      {Type: "string", MinLength: intPtr(1)},
			},
		},
		Undo: UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "重命名特征", Scope: "document"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				FeatureID string `json:"featureId"`
				Name      string `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			f := state.Part.Feature(p.FeatureID)
			if f == nil {
				return nil, fmt.Errorf("未找到特征 %q", p.FeatureID)
			}
			f.Name = strings.TrimSpace(p.Name)
			return &HandlerResult{
				Message: fmt.Sprintf("已重命名为 %s", f.Name),
				Data:    map[string]any{"featureId": f.ID, "name": f.Name},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "feature:rollback",
		Category:    CategoryPart,
		Title:       "回退特征树",
		Description: "Set rollback bar after featureId (empty string rolls forward to end).",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type: "object",
			Properties: map[string]ParamProperty{
				"featureId": {Type: "string", Description: "Target feature ID or empty to clear rollback"},
			},
		},
		Undo: UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "移动回退栏", Scope: "document"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				FeatureID string `json:"featureId"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if p.FeatureID != "" && state.Part.Feature(p.FeatureID) == nil {
				return nil, fmt.Errorf("未找到特征 %q", p.FeatureID)
			}
			state.Part.RollbackAfter = p.FeatureID
			rebuildPartState(state)
			return &HandlerResult{
				Message: fmt.Sprintf("已设置回退栏 %q", p.FeatureID),
				Data:    map[string]any{"rollbackAfter": state.Part.RollbackAfter, "volume": state.PartBuild.Volume},
			}, nil
		},
	})

	_ = planeEnum
}

func execExtrude(state *State, raw json.RawMessage, op string) (*HandlerResult, error) {
	p, err := decodeParams[struct {
		SketchID      string  `json:"sketchId"`
		Depth         float64 `json:"depth"`
		Depth2        float64 `json:"depth2"`
		Reverse       bool    `json:"reverse"`
		Midplane      bool    `json:"midplane"`
		Both          bool    `json:"both"`
		Through       bool    `json:"through"`
		Thin          bool    `json:"thin"`
		ThinThickness float64 `json:"thinThickness"`
		Merge         *bool   `json:"merge"`
		Name          string  `json:"name"`
	}](raw)
	if err != nil {
		return nil, err
	}
	sk, err := resolveSketch(state, p.SketchID)
	if err != nil {
		return nil, err
	}
	merge := true
	if p.Merge != nil {
		merge = *p.Merge
	}
	defaultName := fmt.Sprintf("拉伸%d", len(state.Part.Features)+1)
	if op == "cut" {
		defaultName = fmt.Sprintf("切除-拉伸%d", len(state.Part.Features)+1)
	}
	f := &cad.Feature{
		ID:            state.Part.NewID("f"),
		Name:          fallbackName(p.Name, defaultName),
		Kind:          cad.FeatExtrude,
		SketchID:      sk.ID,
		Op:            op,
		Depth:         p.Depth,
		Depth2:        p.Depth2,
		Reverse:       p.Reverse,
		Midplane:      p.Midplane,
		Both:          p.Both,
		Through:       p.Through,
		Thin:          p.Thin,
		ThinThickness: p.ThinThickness,
		Merge:         merge,
	}
	state.Part.Features = append(state.Part.Features, f)
	state.Part.SyncDesign()
	rebuildPartState(state)
	if f.Error != "" {
		return nil, fmt.Errorf("%s", f.Error)
	}
	return &HandlerResult{
		CreatedID: f.ID,
		Message:   fmt.Sprintf("已创建 %s", f.Name),
		Data:      map[string]any{"featureId": f.ID, "volume": state.PartBuild.Volume},
	}, nil
}

func execRevolve(state *State, raw json.RawMessage, op string) (*HandlerResult, error) {
	p, err := decodeParams[struct {
		SketchID string  `json:"sketchId"`
		Angle    float64 `json:"angle"`
		Axis     string  `json:"axis"`
		Both     bool    `json:"both"`
		Merge    *bool   `json:"merge"`
		Name     string  `json:"name"`
	}](raw)
	if err != nil {
		return nil, err
	}
	sk, err := resolveSketch(state, p.SketchID)
	if err != nil {
		return nil, err
	}
	ang := p.Angle
	if ang <= 0 {
		ang = 360
	}
	axis := strings.TrimSpace(p.Axis)
	if axis == "" {
		axis = "y"
	}
	merge := true
	if p.Merge != nil {
		merge = *p.Merge
	}
	defaultName := fmt.Sprintf("旋转%d", len(state.Part.Features)+1)
	if op == "cut" {
		defaultName = fmt.Sprintf("切除-旋转%d", len(state.Part.Features)+1)
	}
	f := &cad.Feature{
		ID:       state.Part.NewID("f"),
		Name:     fallbackName(p.Name, defaultName),
		Kind:     cad.FeatRevolve,
		SketchID: sk.ID,
		Op:       op,
		Angle:    ang,
		Axis:     axis,
		Both:     p.Both,
		Merge:    merge,
	}
	state.Part.Features = append(state.Part.Features, f)
	state.Part.SyncDesign()
	rebuildPartState(state)
	if f.Error != "" {
		return nil, fmt.Errorf("%s", f.Error)
	}
	return &HandlerResult{
		CreatedID: f.ID,
		Message:   fmt.Sprintf("已创建 %s", f.Name),
		Data:      map[string]any{"featureId": f.ID, "volume": state.PartBuild.Volume},
	}, nil
}

func registerSketchCommands(r *Registry) {
	partKinds := []DocKind{DocPart}
	planeEnum := []any{"Front", "Top", "Right", "Left", "front", "top", "right", "left"}

	r.MustRegister(CommandSpec{
		ID:          "sketch:new",
		Category:    CategorySketch,
		Title:       "新建草图",
		Description: "Create a new 2D sketch on a standard reference plane and set it active.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type: "object",
			Properties: map[string]ParamProperty{
				"plane":  {Type: "string", Enum: planeEnum, Default: "Front"},
				"offset": {Type: "number", Default: 0},
				"name":   {Type: "string"},
			},
		},
		Undo: UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "新建草图", Scope: "sketch"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				Plane  string  `json:"plane"`
				Offset float64 `json:"offset"`
				Name   string  `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			pl, planeID, planeLabel, err := resolvePlane(p.Plane, p.Offset)
			if err != nil {
				return nil, err
			}
			sk := &cad.Sketch{
				ID:         state.Part.NewID("sk"),
				Name:       fallbackName(p.Name, fmt.Sprintf("草图%d", len(state.Part.Sketches)+1)),
				Support:    planeLabel,
				SupportRef: &cad.SupportRef{Kind: "standard", ID: planeID},
				Plane:      pl,
			}
			state.Part.Sketches = append(state.Part.Sketches, sk)
			state.ActiveSketchID = sk.ID
			return &HandlerResult{
				CreatedID: sk.ID,
				Message:   fmt.Sprintf("已创建草图 %s (%s)", sk.Name, planeID),
				Data:      map[string]any{"sketchId": sk.ID, "plane": planeID},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "sketch:finish",
		Category:    CategorySketch,
		Title:       "退出草图",
		Description: "Solve and exit the active 2D sketch, then rebuild the part.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type: "object",
			Properties: map[string]ParamProperty{
				"sketchId": {Type: "string"},
			},
		},
		Undo: UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "完成草图", Scope: "sketch"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				SketchID string `json:"sketchId"`
			}](raw)
			if err != nil {
				return nil, err
			}
			sk, err := resolveSketch(state, p.SketchID)
			if err != nil {
				return nil, err
			}
			solveRes := cad.Solve(sk, cad.SolveOptions{})
			if !solveRes.Solved {
				return nil, fmt.Errorf("草图求解失败：%s", solveRes.Message)
			}
			if state.ActiveSketchID == sk.ID {
				state.ActiveSketchID = ""
			}
			rebuildPartState(state)
			return &HandlerResult{
				Message: fmt.Sprintf("已完成草图 %s", sk.Name),
				Data:    map[string]any{"sketchId": sk.ID, "solved": solveRes.Solved, "dof": solveRes.DOF},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "sketch:line",
		Category:    CategorySketch,
		Title:       "绘制直线",
		Description: "Add a 2D line segment to the active sketch.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"x1", "y1", "x2", "y2"},
			Properties: map[string]ParamProperty{
				"sketchId":     {Type: "string"},
				"x1":           {Type: "number"},
				"y1":           {Type: "number"},
				"x2":           {Type: "number"},
				"y2":           {Type: "number"},
				"construction": {Type: "boolean", Default: false},
			},
		},
		Validator: func(raw json.RawMessage) error {
			p, err := decodeParams[struct {
				X1 float64 `json:"x1"`
				Y1 float64 `json:"y1"`
				X2 float64 `json:"x2"`
				Y2 float64 `json:"y2"`
			}](raw)
			if err != nil {
				return err
			}
			if math.Hypot(p.X2-p.X1, p.Y2-p.Y1) < 1e-6 {
				return fmt.Errorf("line endpoints must not coincide")
			}
			return nil
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "绘制直线", Scope: "sketch"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				SketchID     string  `json:"sketchId"`
				X1           float64 `json:"x1"`
				Y1           float64 `json:"y1"`
				X2           float64 `json:"x2"`
				Y2           float64 `json:"y2"`
				Construction bool    `json:"construction"`
			}](raw)
			if err != nil {
				return nil, err
			}
			sk, err := resolveSketch(state, p.SketchID)
			if err != nil {
				return nil, err
			}
			e := &cad.Entity{
				ID:           state.Part.NewID("e"),
				Kind:         cad.EntityLine,
				Pts:          []cad.Vec2{cad.V2(p.X1, p.Y1), cad.V2(p.X2, p.Y2)},
				Construction: p.Construction,
			}
			sk.Entities = append(sk.Entities, e)
			res := cad.Solve(sk, cad.SolveOptions{})
			return &HandlerResult{
				CreatedID: e.ID,
				Message:   fmt.Sprintf("已添加直线 %s", e.ID),
				Data:      map[string]any{"entityId": e.ID, "dof": res.DOF},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "sketch:rect",
		Category:    CategorySketch,
		Title:       "绘制矩形",
		Description: "Add a corner or center rectangle with perpendicular/parallel relations.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"x1", "y1", "x2", "y2"},
			Properties: map[string]ParamProperty{
				"sketchId":     {Type: "string"},
				"mode":         {Type: "string", Enum: []any{"corner", "center"}, Default: "corner"},
				"x1":           {Type: "number"},
				"y1":           {Type: "number"},
				"x2":           {Type: "number"},
				"y2":           {Type: "number"},
				"construction": {Type: "boolean", Default: false},
			},
		},
		Validator: func(raw json.RawMessage) error {
			p, err := decodeParams[struct {
				X1 float64 `json:"x1"`
				Y1 float64 `json:"y1"`
				X2 float64 `json:"x2"`
				Y2 float64 `json:"y2"`
			}](raw)
			if err != nil {
				return err
			}
			if math.Abs(p.X2-p.X1) < 1e-6 || math.Abs(p.Y2-p.Y1) < 1e-6 {
				return fmt.Errorf("rectangle width and height must be non-zero")
			}
			return nil
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "绘制矩形", Scope: "sketch"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				SketchID     string  `json:"sketchId"`
				Mode         string  `json:"mode"`
				X1           float64 `json:"x1"`
				Y1           float64 `json:"y1"`
				X2           float64 `json:"x2"`
				Y2           float64 `json:"y2"`
				Construction bool    `json:"construction"`
			}](raw)
			if err != nil {
				return nil, err
			}
			sk, err := resolveSketch(state, p.SketchID)
			if err != nil {
				return nil, err
			}
			var ents []*cad.Entity
			var cons []*cad.Constraint
			if strings.EqualFold(p.Mode, "center") {
				ents, cons = cad.BuildCenterRectangle(state.Part.NewID, cad.V2(p.X1, p.Y1), cad.V2(p.X2, p.Y2), p.Construction)
			} else {
				ents, cons = cad.BuildCornerRectangle(state.Part.NewID, cad.V2(p.X1, p.Y1), cad.V2(p.X2, p.Y2), p.Construction)
			}
			sk.Entities = append(sk.Entities, ents...)
			sk.Constraints = append(sk.Constraints, cons...)
			res := cad.Solve(sk, cad.SolveOptions{})
			created := ""
			if len(ents) > 0 {
				created = ents[0].ID
			}
			return &HandlerResult{
				CreatedID: created,
				Message:   "已绘制矩形",
				Data:      map[string]any{"entityCount": len(ents), "dof": res.DOF},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "sketch:circle",
		Category:    CategorySketch,
		Title:       "绘制圆",
		Description: "Add a 2D circle to the active sketch.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"radius"},
			Properties: map[string]ParamProperty{
				"sketchId":     {Type: "string"},
				"cx":           {Type: "number", Default: 0},
				"cy":           {Type: "number", Default: 0},
				"radius":       {Type: "number", ExclusiveMinimum: floatPtr(0)},
				"construction": {Type: "boolean", Default: false},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "绘制圆", Scope: "sketch"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				SketchID     string  `json:"sketchId"`
				CX           float64 `json:"cx"`
				CY           float64 `json:"cy"`
				Radius       float64 `json:"radius"`
				Construction bool    `json:"construction"`
			}](raw)
			if err != nil {
				return nil, err
			}
			sk, err := resolveSketch(state, p.SketchID)
			if err != nil {
				return nil, err
			}
			e := &cad.Entity{
				ID:           state.Part.NewID("e"),
				Kind:         cad.EntityCircle,
				Pts:          []cad.Vec2{cad.V2(p.CX, p.CY)},
				Radius:       p.Radius,
				Construction: p.Construction,
			}
			sk.Entities = append(sk.Entities, e)
			res := cad.Solve(sk, cad.SolveOptions{})
			return &HandlerResult{
				CreatedID: e.ID,
				Message:   fmt.Sprintf("已绘制圆 R=%.2f", p.Radius),
				Data:      map[string]any{"entityId": e.ID, "dof": res.DOF},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "sketch:polygon",
		Category:    CategorySketch,
		Title:       "绘制多边形",
		Description: "Add a regular polygon (3-40 sides) to the active sketch.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"radius", "sides"},
			Properties: map[string]ParamProperty{
				"sketchId":     {Type: "string"},
				"cx":           {Type: "number", Default: 0},
				"cy":           {Type: "number", Default: 0},
				"radius":       {Type: "number", ExclusiveMinimum: floatPtr(0)},
				"sides":        {Type: "integer", Minimum: floatPtr(3), Maximum: floatPtr(40)},
				"inscribed":    {Type: "boolean", Default: true},
				"construction": {Type: "boolean", Default: false},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "绘制多边形", Scope: "sketch"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				SketchID     string  `json:"sketchId"`
				CX           float64 `json:"cx"`
				CY           float64 `json:"cy"`
				Radius       float64 `json:"radius"`
				Sides        int     `json:"sides"`
				Inscribed    *bool   `json:"inscribed"`
				Construction bool    `json:"construction"`
			}](raw)
			if err != nil {
				return nil, err
			}
			sk, err := resolveSketch(state, p.SketchID)
			if err != nil {
				return nil, err
			}
			ins := true
			if p.Inscribed != nil {
				ins = *p.Inscribed
			}
			ents, cons := cad.BuildPolygon(state.Part.NewID, cad.V2(p.CX, p.CY), p.Radius, p.Sides, ins, p.Construction)
			sk.Entities = append(sk.Entities, ents...)
			sk.Constraints = append(sk.Constraints, cons...)
			res := cad.Solve(sk, cad.SolveOptions{})
			created := ""
			if len(ents) > 0 {
				created = ents[0].ID
			}
			return &HandlerResult{
				CreatedID: created,
				Message:   fmt.Sprintf("已绘制 %d 边形", p.Sides),
				Data:      map[string]any{"entityCount": len(ents), "dof": res.DOF},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "sketch:slot",
		Category:    CategorySketch,
		Title:       "绘制直槽口",
		Description: "Add a straight slot profile to the active sketch.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"x1", "y1", "x2", "y2", "width"},
			Properties: map[string]ParamProperty{
				"sketchId":     {Type: "string"},
				"x1":           {Type: "number"},
				"y1":           {Type: "number"},
				"x2":           {Type: "number"},
				"y2":           {Type: "number"},
				"width":        {Type: "number", ExclusiveMinimum: floatPtr(0)},
				"construction": {Type: "boolean", Default: false},
			},
		},
		Validator: func(raw json.RawMessage) error {
			p, err := decodeParams[struct {
				X1 float64 `json:"x1"`
				Y1 float64 `json:"y1"`
				X2 float64 `json:"x2"`
				Y2 float64 `json:"y2"`
			}](raw)
			if err != nil {
				return err
			}
			if math.Hypot(p.X2-p.X1, p.Y2-p.Y1) < 1e-6 {
				return fmt.Errorf("slot endpoints must not coincide")
			}
			return nil
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "绘制槽口", Scope: "sketch"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				SketchID     string  `json:"sketchId"`
				X1           float64 `json:"x1"`
				Y1           float64 `json:"y1"`
				X2           float64 `json:"x2"`
				Y2           float64 `json:"y2"`
				Width        float64 `json:"width"`
				Construction bool    `json:"construction"`
			}](raw)
			if err != nil {
				return nil, err
			}
			sk, err := resolveSketch(state, p.SketchID)
			if err != nil {
				return nil, err
			}
			ents, cons := cad.BuildStraightSlot(state.Part.NewID, cad.V2(p.X1, p.Y1), cad.V2(p.X2, p.Y2), p.Width, p.Construction)
			sk.Entities = append(sk.Entities, ents...)
			sk.Constraints = append(sk.Constraints, cons...)
			res := cad.Solve(sk, cad.SolveOptions{})
			created := ""
			if len(ents) > 0 {
				created = ents[0].ID
			}
			return &HandlerResult{
				CreatedID: created,
				Message:   "已绘制直槽口",
				Data:      map[string]any{"entityCount": len(ents), "dof": res.DOF},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "sketch:add_relation",
		Category:    CategorySketch,
		Title:       "添加几何关系",
		Description: "Add a geometric constraint between sketch entities or points.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"kind"},
			Properties: map[string]ParamProperty{
				"sketchId": {Type: "string"},
				"kind":     {Type: "string", Enum: []any{"horizontal", "vertical", "fixed", "coincident", "parallel", "perpendicular", "collinear", "equal", "tangent", "concentric", "midpoint", "onEntity"}},
				"refs":     {Type: "array", Items: &ParamProperty{Type: "string"}},
			},
		},
		Undo: UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "添加关系", Scope: "sketch"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				SketchID string       `json:"sketchId"`
				Kind     string       `json:"kind"`
				Refs     []string     `json:"refs"`
				A        cad.PointRef `json:"a"`
				B        cad.PointRef `json:"b"`
			}](raw)
			if err != nil {
				return nil, err
			}
			sk, err := resolveSketch(state, p.SketchID)
			if err != nil {
				return nil, err
			}
			k := &cad.Constraint{
				ID:      state.Part.NewID("k"),
				Kind:    cad.ConstraintKind(p.Kind),
				Refs:    p.Refs,
				A:       p.A,
				B:       p.B,
				Driving: true,
			}
			sk.Constraints = append(sk.Constraints, k)
			res := cad.Solve(sk, cad.SolveOptions{})
			if !res.Solved {
				return nil, fmt.Errorf("约束冲突：%s", res.Message)
			}
			return &HandlerResult{
				CreatedID: k.ID,
				Message:   fmt.Sprintf("已添加关系 %s", p.Kind),
				Data:      map[string]any{"constraintId": k.ID, "dof": res.DOF},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "sketch:add_dimension",
		Category:    CategorySketch,
		Title:       "添加智能尺寸",
		Description: "Add a driving or reference dimension constraint to a sketch.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"kind", "value"},
			Properties: map[string]ParamProperty{
				"sketchId":  {Type: "string"},
				"kind":      {Type: "string", Enum: []any{"distance", "radius", "diameter", "angle"}},
				"refs":      {Type: "array", Items: &ParamProperty{Type: "string"}},
				"value":     {Type: "number", ExclusiveMinimum: floatPtr(0)},
				"dir":       {Type: "string", Enum: []any{"", "auto", "horizontal", "vertical"}},
				"reference": {Type: "boolean", Default: false},
			},
		},
		Undo: UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "添加尺寸", Scope: "sketch"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				SketchID  string       `json:"sketchId"`
				Kind      string       `json:"kind"`
				Refs      []string     `json:"refs"`
				A         cad.PointRef `json:"a"`
				B         cad.PointRef `json:"b"`
				Value     float64      `json:"value"`
				Dir       string       `json:"dir"`
				Reference bool         `json:"reference"`
			}](raw)
			if err != nil {
				return nil, err
			}
			sk, err := resolveSketch(state, p.SketchID)
			if err != nil {
				return nil, err
			}
			k := &cad.Constraint{
				ID:      state.Part.NewID("d"),
				Kind:    cad.ConstraintKind(p.Kind),
				Refs:    p.Refs,
				A:       p.A,
				B:       p.B,
				Value:   p.Value,
				Dir:     p.Dir,
				Driving: !p.Reference,
			}
			sk.Constraints = append(sk.Constraints, k)
			res := cad.Solve(sk, cad.SolveOptions{})
			if !res.Solved {
				return nil, fmt.Errorf("尺寸求解失败：%s", res.Message)
			}
			return &HandlerResult{
				CreatedID: k.ID,
				Message:   fmt.Sprintf("已添加尺寸 %.2f", p.Value),
				Data:      map[string]any{"constraintId": k.ID, "dof": res.DOF},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "sketch:checkProfile",
		Category:    CategorySketch,
		Title:       "检查草图轮廓",
		Description: "Check whether a sketch forms valid closed regions without self-intersections.",
		DocKinds:    partKinds,
		ParamsSchema: ParamSchema{
			Type: "object",
			Properties: map[string]ParamProperty{
				"sketchId": {Type: "string"},
			},
		},
		Undo: UndoMeta{Undoable: false, Kind: UndoKindNone, Scope: "sketch"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				SketchID string `json:"sketchId"`
			}](raw)
			if err != nil {
				return nil, err
			}
			sk, err := resolveSketch(state, p.SketchID)
			if err != nil {
				return nil, err
			}
			regions, rErr := sk.Region()
			mutated := false
			return &HandlerResult{
				Message: fmt.Sprintf("轮廓检查：%d 个闭合区域", len(regions)),
				Data: map[string]any{
					"sketchId":    sk.ID,
					"valid":       rErr == nil && len(regions) > 0,
					"regionCount": len(regions),
					"error":       errString(rErr),
				},
				Mutated: &mutated,
			}, nil
		},
	})
}

func registerAssemblyCommands(r *Registry) {
	asmKinds := []DocKind{DocAssembly}

	r.MustRegister(CommandSpec{
		ID:          "assembly.new",
		Category:    CategoryAssembly,
		Title:       "新建装配体",
		Description: "Create a new empty assembly document.",
		ParamsSchema: ParamSchema{
			Type: "object",
			Properties: map[string]ParamProperty{
				"title": {Type: "string"},
			},
		},
		Undo: UndoMeta{Undoable: false, Kind: UndoKindNonUndoable, Label: "新建装配体", Scope: "workspace"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				Title string `json:"title"`
			}](raw)
			if err != nil {
				return nil, err
			}
			title := strings.TrimSpace(p.Title)
			if title == "" {
				title = "装配体1"
			}
			asm := cad.NewAssemblyDoc(title)
			if state != nil {
				state.Kind = DocAssembly
				state.Assembly = asm
				state.AssemblyBuild = asm.Rebuild(state.Resolver)
				state.Part = nil
				state.PartBuild = nil
				state.Drawing = nil
				state.DrawingBuild = nil
				state.ActiveSketchID = ""
				state.ActiveSheetID = ""
			}
			return &HandlerResult{
				Message: fmt.Sprintf("已新建装配体 %s", asm.Title),
				Data:    map[string]any{"title": asm.Title},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "assembly.rebuild",
		Category:    CategoryAssembly,
		Title:       "重建装配体",
		Description: "Resolve component parts, solve assembly mates, and update transforms.",
		DocKinds:    asmKinds,
		ParamsSchema: ParamSchema{
			Type: "object",
		},
		Undo: UndoMeta{Undoable: false, Kind: UndoKindNone, Scope: "assembly"},
		Execute: func(_ context.Context, state *State, _ json.RawMessage) (*HandlerResult, error) {
			if state == nil || state.Assembly == nil {
				return nil, fmt.Errorf("当前没有活动装配体文档")
			}
			state.AssemblyBuild = state.Assembly.Rebuild(state.Resolver)
			mutated := false
			return &HandlerResult{
				Message: fmt.Sprintf("装配体已重建：%d 个实例，状态 %s", len(state.AssemblyBuild.Components), state.AssemblyBuild.Solve.Status),
				Data: map[string]any{
					"componentCount": len(state.AssemblyBuild.Components),
					"solverStatus":   state.AssemblyBuild.Solve.Status,
					"totalDof":       state.AssemblyBuild.Solve.TotalDOF,
				},
				Mutated: &mutated,
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "asm:insert",
		Category:    CategoryAssembly,
		Title:       "插入零部件",
		Description: "Insert a part component into the active assembly.",
		DocKinds:    asmKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"sourcePath"},
			Properties: map[string]ParamProperty{
				"sourcePath":      {Type: "string", MinLength: intPtr(1)},
				"name":            {Type: "string"},
				"pos":             {Type: "array", Items: &ParamProperty{Type: "number"}},
				"fixed":           {Type: "boolean", Default: false},
				"configurationId": {Type: "string"},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "插入零部件", Scope: "assembly"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				SourcePath      string    `json:"sourcePath"`
				Name            string    `json:"name"`
				Pos             []float64 `json:"pos"`
				Fixed           bool      `json:"fixed"`
				ConfigurationID string    `json:"configurationId"`
			}](raw)
			if err != nil {
				return nil, err
			}
			pose := cad.IdentityPose()
			if len(p.Pos) == 3 {
				pose.Pos = cad.V3(p.Pos[0], p.Pos[1], p.Pos[2])
			}
			id := state.Assembly.NewID("c")
			comp := &cad.AssemblyComponent{
				ID:              id,
				Name:            fallbackName(p.Name, id),
				PartName:        fallbackName(p.Name, id),
				InstanceNum:     len(state.Assembly.Components) + 1,
				SourcePath:      p.SourcePath,
				ConfigurationID: p.ConfigurationID,
				Pose:            pose,
				Fixed:           p.Fixed || len(state.Assembly.Components) == 0,
			}
			state.Assembly.Components = append(state.Assembly.Components, comp)
			state.AssemblyBuild = state.Assembly.Rebuild(state.Resolver)
			return &HandlerResult{
				CreatedID: comp.ID,
				Message:   fmt.Sprintf("已插入零部件 %s", comp.Name),
				Data:      map[string]any{"componentId": comp.ID},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "asm:mate",
		Category:    CategoryAssembly,
		Title:       "添加配合",
		Description: "Add a geometric or mechanical mate between two assembly components.",
		DocKinds:    asmKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"kind", "compA", "compB"},
			Properties: map[string]ParamProperty{
				"kind":      {Type: "string", Enum: []any{"coincident", "concentric", "parallel", "perpendicular", "tangent", "distance", "angle", "lock"}},
				"compA":     {Type: "string", MinLength: intPtr(1)},
				"compB":     {Type: "string", MinLength: intPtr(1)},
				"value":     {Type: "number", Default: 0},
				"alignment": {Type: "string", Enum: []any{"", "aligned", "anti"}},
				"flip":      {Type: "boolean", Default: false},
				"name":      {Type: "string"},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "添加配合", Scope: "assembly"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				Kind      string  `json:"kind"`
				CompA     string  `json:"compA"`
				CompB     string  `json:"compB"`
				Value     float64 `json:"value"`
				Alignment string  `json:"alignment"`
				Flip      bool    `json:"flip"`
				Name      string  `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if state.Assembly.Component(p.CompA) == nil || state.Assembly.Component(p.CompB) == nil {
				return nil, fmt.Errorf("找不到配合引用的零部件")
			}
			m := &cad.Mate{
				ID:        state.Assembly.NewID("m"),
				Name:      fallbackName(p.Name, fmt.Sprintf("配合%d", len(state.Assembly.Mates)+1)),
				Kind:      cad.MateKind(p.Kind),
				RefA:      cad.MateRef{ComponentID: p.CompA},
				RefB:      cad.MateRef{ComponentID: p.CompB},
				Value:     p.Value,
				Alignment: p.Alignment,
				Flip:      p.Flip,
			}
			state.Assembly.Mates = append(state.Assembly.Mates, m)
			state.AssemblyBuild = state.Assembly.Rebuild(state.Resolver)
			return &HandlerResult{
				CreatedID: m.ID,
				Message:   fmt.Sprintf("已添加配合 %s", m.Name),
				Data:      map[string]any{"mateId": m.ID, "solverStatus": state.AssemblyBuild.Solve.Status},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "asm:suppress",
		Category:    CategoryAssembly,
		Title:       "压缩零部件",
		Description: "Toggle or set suppression state on an assembly component.",
		DocKinds:    asmKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"componentId"},
			Properties: map[string]ParamProperty{
				"componentId": {Type: "string", MinLength: intPtr(1)},
				"suppressed":  {Type: "boolean"},
			},
		},
		Undo: UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "压缩零部件", Scope: "assembly"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				ComponentID string `json:"componentId"`
				Suppressed  *bool  `json:"suppressed"`
			}](raw)
			if err != nil {
				return nil, err
			}
			comp := state.Assembly.Component(p.ComponentID)
			if comp == nil {
				return nil, fmt.Errorf("未找到零部件 %q", p.ComponentID)
			}
			if p.Suppressed != nil {
				comp.Suppressed = *p.Suppressed
			} else {
				comp.Suppressed = !comp.Suppressed
			}
			state.AssemblyBuild = state.Assembly.Rebuild(state.Resolver)
			return &HandlerResult{
				Message: fmt.Sprintf("零部件 %s 压缩=%v", comp.Name, comp.Suppressed),
				Data:    map[string]any{"componentId": comp.ID, "suppressed": comp.Suppressed},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "asm:fix",
		Category:    CategoryAssembly,
		Title:       "固定/浮动零部件",
		Description: "Set whether an assembly component is fixed in world space or floating.",
		DocKinds:    asmKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"componentId", "fixed"},
			Properties: map[string]ParamProperty{
				"componentId": {Type: "string", MinLength: intPtr(1)},
				"fixed":       {Type: "boolean"},
			},
		},
		Undo: UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "固定/浮动零部件", Scope: "assembly"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				ComponentID string `json:"componentId"`
				Fixed       bool   `json:"fixed"`
			}](raw)
			if err != nil {
				return nil, err
			}
			comp := state.Assembly.Component(p.ComponentID)
			if comp == nil {
				return nil, fmt.Errorf("未找到零部件 %q", p.ComponentID)
			}
			comp.Fixed = p.Fixed
			state.AssemblyBuild = state.Assembly.Rebuild(state.Resolver)
			return &HandlerResult{
				Message: fmt.Sprintf("零部件 %s 固定=%v", comp.Name, comp.Fixed),
				Data:    map[string]any{"componentId": comp.ID, "fixed": comp.Fixed, "totalDof": state.AssemblyBuild.Solve.TotalDOF},
			}, nil
		},
	})
}

func registerDrawingCommands(r *Registry) {
	drwKinds := []DocKind{DocDrawing}
	var paperEnum []any
	for _, size := range cad.PaperSizes() {
		paperEnum = append(paperEnum, size)
	}
	orientEnum := []any{"landscape", "portrait"}

	r.MustRegister(CommandSpec{
		ID:          "drawing.new",
		Category:    CategoryDrawing,
		Title:       "新建工程图",
		Description: "Create a new engineering drawing document.",
		ParamsSchema: ParamSchema{
			Type: "object",
			Properties: map[string]ParamProperty{
				"title":       {Type: "string"},
				"paperSize":   {Type: "string", Enum: paperEnum, Default: "A3"},
				"orientation": {Type: "string", Enum: orientEnum, Default: "landscape"},
			},
		},
		Undo: UndoMeta{Undoable: false, Kind: UndoKindNonUndoable, Label: "新建工程图", Scope: "workspace"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				Title       string `json:"title"`
				PaperSize   string `json:"paperSize"`
				Orientation string `json:"orientation"`
			}](raw)
			if err != nil {
				return nil, err
			}
			drw := cad.NewDrawingDoc(p.Title, p.PaperSize, p.Orientation)
			if state != nil {
				state.Kind = DocDrawing
				state.Drawing = drw
				state.ActiveSheetID = drw.ActiveSheetID
				state.DrawingBuild = drw.Rebuild(state.ActiveSheetID, state.Resolver)
				state.Part = nil
				state.PartBuild = nil
				state.Assembly = nil
				state.AssemblyBuild = nil
				state.ActiveSketchID = ""
			}
			return &HandlerResult{
				Message: fmt.Sprintf("已新建工程图 %s", drw.Title),
				Data:    map[string]any{"title": drw.Title, "activeSheetId": drw.ActiveSheetID},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "drawing.rebuild",
		Category:    CategoryDrawing,
		Title:       "重建工程图",
		Description: "Rebuild all projected views and annotations on the active or named sheet.",
		DocKinds:    drwKinds,
		ParamsSchema: ParamSchema{
			Type: "object",
			Properties: map[string]ParamProperty{
				"sheetId": {Type: "string"},
			},
		},
		Undo: UndoMeta{Undoable: false, Kind: UndoKindNone, Scope: "drawing"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				SheetID string `json:"sheetId"`
			}](raw)
			if err != nil {
				return nil, err
			}
			shID := p.SheetID
			if shID == "" {
				shID = state.ActiveSheetID
			}
			sh := state.Drawing.Sheet(shID)
			if sh == nil {
				sh = state.Drawing.ActiveSheet()
			}
			if sh == nil {
				return nil, fmt.Errorf("未找到图纸")
			}
			state.DrawingBuild = state.Drawing.Rebuild(sh.ID, state.Resolver)
			mutated := false
			return &HandlerResult{
				Message: fmt.Sprintf("工程图 %s 已重建：%d 个视图", sh.Name, len(sh.Views)),
				Data:    map[string]any{"sheetId": sh.ID, "viewCount": len(sh.Views)},
				Mutated: &mutated,
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "drw:addSheet",
		Category:    CategoryDrawing,
		Title:       "添加图纸",
		Description: "Add a new sheet to the active drawing document and activate it.",
		DocKinds:    drwKinds,
		ParamsSchema: ParamSchema{
			Type: "object",
			Properties: map[string]ParamProperty{
				"name":        {Type: "string"},
				"paperSize":   {Type: "string", Enum: paperEnum, Default: "A3"},
				"orientation": {Type: "string", Enum: orientEnum, Default: "landscape"},
				"scale":       {Type: "number", ExclusiveMinimum: floatPtr(0), Default: 1.0},
			},
		},
		Undo: UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "添加图纸", Scope: "drawing"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				Name        string  `json:"name"`
				PaperSize   string  `json:"paperSize"`
				Orientation string  `json:"orientation"`
				Scale       float64 `json:"scale"`
			}](raw)
			if err != nil {
				return nil, err
			}
			paper := p.PaperSize
			if paper == "" {
				paper = "A3"
			}
			orient := p.Orientation
			if orient == "" {
				orient = "landscape"
			}
			scale := p.Scale
			if scale <= 0 {
				scale = 1.0
			}
			sh := &cad.DrawingSheet{
				ID:               state.Drawing.NewID("sh"),
				Name:             fallbackName(p.Name, fmt.Sprintf("图纸%d", len(state.Drawing.Sheets)+1)),
				PaperSize:        strings.ToUpper(paper),
				Orientation:      orient,
				Scale:            scale,
				Standard:         "GB",
				ProjectionMethod: "firstAngle",
				TitleBlock: cad.TitleBlock{
					Title:            state.Drawing.Title,
					Scale:            cad.FormatScaleLabel(scale),
					Standard:         "GB",
					ProjectionMethod: "firstAngle",
				},
			}
			state.Drawing.Sheets = append(state.Drawing.Sheets, sh)
			state.Drawing.ActiveSheetID = sh.ID
			state.ActiveSheetID = sh.ID
			state.DrawingBuild = state.Drawing.Rebuild(sh.ID, state.Resolver)
			return &HandlerResult{
				CreatedID: sh.ID,
				Message:   fmt.Sprintf("已添加图纸 %s", sh.Name),
				Data:      map[string]any{"sheetId": sh.ID},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "drw:standard3",
		Category:    CategoryDrawing,
		Title:       "标准三视图",
		Description: "Create standard 3 orthographic views (and optional iso) on the active sheet.",
		DocKinds:    drwKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"sourceKind", "sourcePath"},
			Properties: map[string]ParamProperty{
				"sourceKind": {Type: "string", Enum: []any{"part", "assembly"}},
				"sourcePath": {Type: "string", MinLength: intPtr(1)},
				"includeIso": {Type: "boolean", Default: true},
			},
		},
		Undo: UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "标准三视图", Scope: "drawing"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				SourceKind string `json:"sourceKind"`
				SourcePath string `json:"sourcePath"`
				IncludeIso *bool  `json:"includeIso"`
			}](raw)
			if err != nil {
				return nil, err
			}
			sh := state.Drawing.Sheet(state.ActiveSheetID)
			if sh == nil {
				sh = state.Drawing.ActiveSheet()
			}
			if sh == nil {
				return nil, fmt.Errorf("未找到图纸")
			}
			incIso := true
			if p.IncludeIso != nil {
				incIso = *p.IncludeIso
			}
			views := cad.CreateStandard3Views(state.Drawing, sh, p.SourceKind, "", p.SourcePath, nil, nil, incIso)
			state.DrawingBuild = state.Drawing.Rebuild(sh.ID, state.Resolver)
			return &HandlerResult{
				Message: fmt.Sprintf("已生成 %d 个标准视图", len(views)),
				Data:    map[string]any{"viewCount": len(views)},
			}, nil
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "drw:note",
		Category:    CategoryDrawing,
		Title:       "添加工程图注释",
		Description: "Place a text note on the active drawing sheet.",
		DocKinds:    drwKinds,
		ParamsSchema: ParamSchema{
			Type:     "object",
			Required: []string{"text", "x", "y"},
			Properties: map[string]ParamProperty{
				"text":     {Type: "string", MinLength: intPtr(1)},
				"x":        {Type: "number"},
				"y":        {Type: "number"},
				"fontSize": {Type: "number", ExclusiveMinimum: floatPtr(0), Default: 3.5},
				"bold":     {Type: "boolean", Default: false},
			},
		},
		Undo:            UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "添加注释", Scope: "drawing"},
		SupportsPreview: true,
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				Text     string  `json:"text"`
				X        float64 `json:"x"`
				Y        float64 `json:"y"`
				FontSize float64 `json:"fontSize"`
				Bold     bool    `json:"bold"`
			}](raw)
			if err != nil {
				return nil, err
			}
			sh := state.Drawing.Sheet(state.ActiveSheetID)
			if sh == nil {
				sh = state.Drawing.ActiveSheet()
			}
			if sh == nil {
				return nil, fmt.Errorf("未找到图纸")
			}
			fs := p.FontSize
			if fs <= 0 {
				fs = 3.5
			}
			note := &cad.DrawingNote{
				ID:       state.Drawing.NewID("note"),
				Pos:      cad.V2(p.X, p.Y),
				Text:     p.Text,
				FontSize: fs,
				Bold:     p.Bold,
			}
			sh.Notes = append(sh.Notes, note)
			return &HandlerResult{
				CreatedID: note.ID,
				Message:   "已添加工程图注释",
				Data:      map[string]any{"noteId": note.ID},
			}, nil
		},
	})
}

func registerEvaluateCommands(r *Registry) {
	r.MustRegister(CommandSpec{
		ID:          "evaluate:check",
		Category:    CategoryEvaluate,
		Title:       "检查几何体",
		Description: "Run watertightness, open-edge, and rebuild health checks on the active document.",
		ParamsSchema: ParamSchema{
			Type: "object",
			Properties: map[string]ParamProperty{
				"strictExact": {Type: "boolean", Default: false},
			},
		},
		Undo: UndoMeta{Undoable: false, Kind: UndoKindNone, Scope: "evaluate"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				StrictExact bool `json:"strictExact"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if state == nil {
				return nil, fmt.Errorf("当前没有活动文档")
			}
			mutated := false
			switch state.Kind {
			case DocPart:
				if state.PartBuild == nil {
					state.PartBuild = state.Part.Rebuild()
				}
				ready, _ := state.Part.ExactReadiness(state.PartBuild)
				var openEdges, inverted int
				var minVol float64
				for i, b := range state.PartBuild.Bodies {
					if b == nil {
						continue
					}
					d := b.Diagnose()
					openEdges += d.OpenEdges
					if d.Inverted {
						inverted++
					}
					if i == 0 || d.Volume < minVol {
						minVol = d.Volume
					}
				}
				watertight := len(state.PartBuild.Bodies) > 0 && openEdges == 0 && inverted == 0 && minVol > 1e-6
				valid := watertight && state.Part.CheckModel(state.PartBuild) == nil
				if p.StrictExact && !ready.Ready {
					valid = false
				}
				return &HandlerResult{
					Message: fmt.Sprintf("检查完成：valid=%v watertight=%v exactReady=%v", valid, watertight, ready.Ready),
					Data: map[string]any{
						"valid":          valid,
						"watertight":     watertight,
						"bodyCount":      len(state.PartBuild.Bodies),
						"openEdges":      openEdges,
						"exactReadiness": ready,
					},
					Mutated: &mutated,
				}, nil
			case DocAssembly:
				if state.AssemblyBuild == nil {
					state.AssemblyBuild = state.Assembly.Rebuild(state.Resolver)
				}
				ready, _ := state.Assembly.ExactReadiness(state.AssemblyBuild)
				modelErr := state.Assembly.CheckModel(state.AssemblyBuild)
				valid := modelErr == nil
				if p.StrictExact && !ready.Ready {
					valid = false
				}
				return &HandlerResult{
					Message: fmt.Sprintf("装配检查完成：valid=%v exactReady=%v", valid, ready.Ready),
					Data: map[string]any{
						"valid":          valid,
						"error":          errString(modelErr),
						"exactReadiness": ready,
					},
					Mutated: &mutated,
				}, nil
			default:
				return nil, fmt.Errorf("不支持检查文档类型 %q", state.Kind)
			}
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "evaluate:mass",
		Category:    CategoryEvaluate,
		Title:       "质量属性",
		Description: "Calculate volume, surface area, mass, center of mass, and inertia.",
		ParamsSchema: ParamSchema{
			Type: "object",
			Properties: map[string]ParamProperty{
				"density": {Type: "number", Minimum: floatPtr(0), Default: 0, Description: "Density override in kg/m^3 (0 uses material)"},
			},
		},
		Undo: UndoMeta{Undoable: false, Kind: UndoKindNone, Scope: "evaluate"},
		Execute: func(_ context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				Density float64 `json:"density"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if state == nil {
				return nil, fmt.Errorf("当前没有活动文档")
			}
			mutated := false
			switch state.Kind {
			case DocPart:
				if state.PartBuild == nil {
					state.PartBuild = state.Part.Rebuild()
				}
				mp := cad.ComputeDocumentMassProperties(state.Part, state.PartBuild.Bodies, p.Density)
				return &HandlerResult{
					Message: fmt.Sprintf("体积 %.2f mm³ · 质量 %.4f kg", mp.Volume, mp.Mass),
					Data:    mp,
					Mutated: &mutated,
				}, nil
			case DocAssembly:
				if state.AssemblyBuild == nil {
					state.AssemblyBuild = state.Assembly.Rebuild(state.Resolver)
				}
				mp := cad.ComputeAssemblyMassProperties(state.Assembly, state.AssemblyBuild)
				return &HandlerResult{
					Message: fmt.Sprintf("装配总体积 %.2f mm³ · 总质量 %.4f kg", mp.Volume, mp.Mass),
					Data:    mp,
					Mutated: &mutated,
				}, nil
			default:
				return nil, fmt.Errorf("质量属性仅适用于零件或装配体")
			}
		},
	})

	r.MustRegister(CommandSpec{
		ID:          "evaluate:exact",
		Category:    CategoryEvaluate,
		Title:       "精确几何评估",
		Description: "Evaluate OCCT exact B-Rep readiness and optionally inspect exact B-Rep via OCCT worker.",
		ParamsSchema: ParamSchema{
			Type: "object",
			Properties: map[string]ParamProperty{
				"density": {Type: "number", Minimum: floatPtr(0), Default: 0},
			},
		},
		Undo: UndoMeta{Undoable: false, Kind: UndoKindNone, Scope: "evaluate"},
		Execute: func(ctx context.Context, state *State, raw json.RawMessage) (*HandlerResult, error) {
			p, err := decodeParams[struct {
				Density float64 `json:"density"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if state == nil || state.Kind != DocPart || state.Part == nil {
				return nil, fmt.Errorf("精确几何评估需要活动零件文档")
			}
			if state.PartBuild == nil {
				state.PartBuild = state.Part.Rebuild()
			}
			if err := exchange.ResolveScaleCenters(ctx, state.Part, state.PartBuild); err != nil {
				return nil, err
			}
			summary, _ := state.Part.ExactReadiness(state.PartBuild)
			if !summary.Ready {
				return nil, fmt.Errorf("%s", summary.Warning)
			}
			plan, err := state.Part.ExactHistory(state.PartBuild)
			if err != nil {
				return nil, err
			}
			report, err := exchange.InspectPart(plan, p.Density)
			if err != nil {
				return nil, err
			}
			mutated := false
			return &HandlerResult{
				Message: fmt.Sprintf("OCCT 精确评估完成：体积 %.2f mm³", report.Model.Volume),
				Data:    report,
				Mutated: &mutated,
			}, nil
		},
	})
}

func resolveEdgeRefsByID(build *cad.BuildResult, ids []string) ([]cad.EdgeRef, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if build == nil {
		return nil, fmt.Errorf("缺少重建结果，无法解析边线")
	}
	byID := map[string]cad.EdgeGroup{}
	for _, ts := range build.BodyTess {
		if ts == nil {
			continue
		}
		for _, eg := range ts.EdgeGroups {
			byID[string(eg.ID)] = eg
		}
	}
	refs := make([]cad.EdgeRef, 0, len(ids))
	for _, id := range ids {
		eg, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("未找到边线 %q", id)
		}
		refs = append(refs, cad.EdgeRef{
			TopoID: eg.ID,
			A:      eg.Start,
			B:      eg.End,
		})
	}
	return refs, nil
}

func resolveFaceRefsByID(build *cad.BuildResult, ids []string) ([]cad.FaceRef, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if build == nil {
		return nil, fmt.Errorf("缺少重建结果，无法解析面")
	}
	byID := map[string]cad.FaceGroup{}
	for _, ts := range build.BodyTess {
		if ts == nil {
			continue
		}
		for _, fg := range ts.FaceGroups {
			byID[string(fg.ID)] = fg
		}
	}
	refs := make([]cad.FaceRef, 0, len(ids))
	for _, id := range ids {
		fg, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("未找到面 %q", id)
		}
		refs = append(refs, cad.FaceRef{
			TopoID:      fg.ID,
			SurfaceKind: fg.SurfaceKind,
			Point:       fg.Origin,
			Normal:      fg.Normal,
		})
	}
	return refs, nil
}

func vec3FromSlice(v []float64) cad.Vec3 {
	if len(v) < 3 {
		return cad.Vec3{}
	}
	return cad.V3(v[0], v[1], v[2])
}

func fallbackName(name, def string) string {
	if strings.TrimSpace(name) != "" {
		return strings.TrimSpace(name)
	}
	return def
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

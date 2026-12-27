package exchange

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"math"
	"path"
	"strconv"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Saved instance graphs describe configurations of files (models) separately
// from occurrences (references). A model can have many different parents.
type swAssemblyTree struct {
	XMLName xml.Name                   `xml:"swSolidWorks"`
	Version string                     `xml:"swVersion,attr"`
	Files   []swSourceFile             `xml:"swHeader>swFile"`
	Models  []swAssemblyModel          `xml:"swModelList>swModel"`
	Configs []SolidWorksAssemblyConfig `xml:"swConfigurationList>swConfiguration"`

	files  map[string]*swSourceFile
	models map[string]*swAssemblyModel
}
type swSourceFile struct {
	ID      string `xml:"id,attr"`
	Kind    string `xml:"swDocType,attr"`
	Path    string `xml:"swPath,attr"`
	Created string `xml:"swCreationTime,attr"`
}
type swAssemblyModel struct {
	ID       string            `xml:"id,attr"`
	FileID   string            `xml:"swFileRef,attr"`
	Name     string            `xml:"swName,attr"`
	Config   string            `xml:"swConfigurationName,attr"`
	ConfigID string            `xml:"swConfigurationId,attr"`
	Modified string            `xml:"swLastModifiedStamp,attr,omitempty"`
	Affected string            `xml:"swAssemblyFeatureEffectedComponents,attr"`
	Refs     []swOccurrence    `xml:"swReference"`
	Users    []swUserComponent `xml:"swUserComponentList>swUserComponent"`
}
type swUserComponent struct {
	Reference string `xml:"swReference,attr"`
	Value     string `xml:"swValue,attr"`
	Streams   string `xml:"swBodyStreamNames,attr,omitempty"`
	Transform string `xml:"swBodyXform,attr"`
}
type swOccurrence struct {
	Name       string `xml:"swName,attr"`
	Number     string `xml:"swReferenceNumber,attr"`
	ID         string `xml:"swID,attr"`
	Ref        string `xml:"swModelRef,attr"`
	Config     string `xml:"swConfigurationName,attr"`
	ConfigID   string `xml:"swConfigurationId,attr"`
	Transform  string `xml:"swTransform,attr"`
	Suppressed swFlag `xml:"swSuppressed,attr"`
	Hidden     swFlag `xml:"swHidden,attr"`
	Virtual    swFlag `xml:"swIsVirtualComponent,attr"`
	Flexible   swFlag `xml:"swFlexible,attr"`
	Exclude    swFlag `xml:"swExcludeFromBOM,attr"`
}

type swFlag bool

func (f *swFlag) UnmarshalText(value []byte) error {
	switch strings.ToUpper(strings.TrimSpace(string(value))) {
	case "YES", "1", "TRUE":
		*f = true
	case "NO", "0", "FALSE", "":
		*f = false
	default:
		return fmt.Errorf("无法识别 SOLIDWORKS 实例标记")
	}
	return nil
}

type SolidWorksAssemblyConfig struct {
	ID     string `xml:"swID,attr" json:"id"`
	Name   string `xml:"swName,attr" json:"name"`
	Recent swFlag `xml:"swMostRecentConfiguration,attr" json:"recent,omitempty"`
	Stale  swFlag `xml:"swConfigurationNeedsUpdate,attr" json:"needsUpdate,omitempty"`
	Model  string `xml:"swModelRef,attr" json:"-"`
}

func readSWTree(c swContainer) (*swAssemblyTree, error) {
	data := c.read("swXmlContents/COMPINSTANCETREE", 8<<20)
	if len(data) == 0 {
		return nil, fmt.Errorf("SLDASM 没有可验证的已保存实例树，请在源软件中重建并保存装配或导出 STEP")
	}
	var t swAssemblyTree
	data = bytes.TrimPrefix(data, []byte{0x86})
	if err := xml.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &t); err != nil {
		return nil, fmt.Errorf("SLDASM 实例树格式无效，%w", err)
	}
	if len(t.Files) == 0 || len(t.Files) > 8192 || len(t.Models) == 0 || len(t.Models) > 16384 || len(t.Configs) == 0 || len(t.Configs) > 512 || len(t.Version) > 32 {
		return nil, fmt.Errorf("SLDASM 文件、模型或配置目录为空或过大")
	}
	t.files = make(map[string]*swSourceFile, len(t.Files))
	t.models = make(map[string]*swAssemblyModel, len(t.Models))
	for i := range t.Files {
		f := &t.Files[i]
		if !swConfigID(f.ID) || t.files[f.ID] != nil || len(f.Path) > 4096 || len(f.Created) > 32 {
			return nil, fmt.Errorf("SLDASM 文件索引无效或重复")
		}
		f.Kind = strings.ToUpper(f.Kind)
		t.files[f.ID] = f
	}
	for i := range t.Models {
		m := &t.Models[i]
		if !swConfigID(m.ID) || t.models[m.ID] != nil || !validSWLabel(m.Name) || len(m.Refs) > 4096 || len(m.Config) > 192 {
			return nil, fmt.Errorf("SLDASM 模型索引无效或重复")
		}
		t.models[m.ID] = m
	}
	seen := map[string]bool{}
	for _, cfg := range t.Configs {
		if !swConfigID(cfg.ID) || seen[cfg.ID] || !validSWLabel(cfg.Name) {
			return nil, fmt.Errorf("SLDASM 配置编号或名称无效")
		}
		seen[cfg.ID] = true
	}
	return &t, nil
}

// Pick a unique saved configuration. Do not infer an active row from its
// position in the source file or relabel another row when one is missing.
func (t *swAssemblyTree) selectModel(id, name string) (*swAssemblyModel, *SolidWorksAssemblyConfig, error) {
	var picked *SolidWorksAssemblyConfig
	for i := range t.Configs {
		c := &t.Configs[i]
		if id != "" && c.ID != id || name != "" && !strings.EqualFold(name, c.Name) || id == "" && name == "" && len(t.Configs) > 1 && !bool(c.Recent) {
			continue
		}
		if picked != nil {
			return nil, nil, fmt.Errorf("SLDASM 有多个匹配配置，请指定配置编号")
		}
		picked = c
	}
	if picked == nil {
		return nil, nil, fmt.Errorf("找不到唯一的已保存装配配置，请指定有效的 configurationId")
	}
	m := t.models[picked.Model]
	if m == nil || t.files[m.FileID] == nil || t.files[m.FileID].Kind != "ASSEMBLY" || m.ConfigID != "" && m.ConfigID != picked.ID {
		return nil, nil, fmt.Errorf("装配配置 %s 缺少一致的根模型", picked.Name)
	}
	return m, picked, nil
}

const invalidSWPose = "实例变换包含缩放、镜像或无效的刚体矩阵"

func swPose(raw string) (cad.Pose, error) {
	if len(raw) > 1024 {
		return cad.Pose{}, fmt.Errorf(invalidSWPose)
	}
	fields := strings.Fields(raw)
	if len(fields) != 16 {
		return cad.Pose{}, fmt.Errorf("缺少 4×4 实例变换")
	}
	// Both formats store the rotation columns first. Component translation
	// uses metres in the XML and millimetres in the desktop document.
	var mat cad.Mat4
	for i, s := range fields {
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return cad.Pose{}, fmt.Errorf(invalidSWPose)
		}
		mat.M[i] = v
	}
	return swRigidPose(mat)
}

func swRigidPose(mat cad.Mat4) (cad.Pose, error) {
	for i, v := range mat.M {
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e6 {
			return cad.Pose{}, fmt.Errorf(invalidSWPose)
		}
		if i >= 12 && i < 15 {
			mat.M[i] *= 1000
		}
	}
	p := cad.PoseFromMat4(mat)
	// Round-trip every matrix element. Quaternion normalization on its own
	// could silently turn shear or a left-handed basis into a rotation.
	for i, v := range p.ToMat4().M {
		if math.IsNaN(v) || math.Abs(v-mat.M[i]) > 1e-7 {
			return cad.Pose{}, fmt.Errorf(invalidSWPose)
		}
	}
	return p, nil
}

func swFileBase(raw string) string {
	name := path.Base(strings.ReplaceAll(raw, "\\", "/"))
	if !validSWLabel(name) || strings.ContainsAny(name, ":/\\") || name == "." || name == ".." {
		return ""
	}
	return name
}

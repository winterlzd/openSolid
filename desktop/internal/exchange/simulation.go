package exchange

import (
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type urdfBox struct {
	Size string `xml:"size,attr"`
}
type JointDrive struct {
	Damping  float64 `json:"damping"`
	Friction float64 `json:"friction"`
	Mimic    string  `json:"mimic,omitempty"`
	Ratio    float64 `json:"ratio,omitempty"`
	Offset   float64 `json:"offset,omitempty"`
}
type simulation struct {
	urdfRobot
	links    map[string]urdfLink
	children map[string][]urdfJoint
	parent   map[string]urdfJoint
	root     string
	drives   map[string]JointDrive
}

func SimulationFormat(f string) bool { return f == "mjcf" || f == "sdf" || f == "usda" }

// Use one kinematic tree, SI units and link frames for all backends.
func ExportSimulation(asm *cad.AssemblyDoc, b *cad.AssemblyBuildResult, format string, drives map[string]JointDrive) (*URDFBundle, error) {
	bundle, err := ExportAssemblyURDF(asm, b, URDFExportOptions{BoxCollision: true})
	if err != nil {
		return nil, err
	}
	s := simulation{links: map[string]urdfLink{}, children: map[string][]urdfJoint{}, parent: map[string]urdfJoint{}, drives: drives}
	if err = xml.Unmarshal(bundle.URDFXML, &s.urdfRobot); err != nil {
		return nil, err
	}
	kinds := map[string]string{}
	for _, j := range s.Joints {
		s.children[j.Parent.Link] = append(s.children[j.Parent.Link], j)
		s.parent[j.Child.Link] = j
		kinds[j.Name] = j.Type
	}
	for _, l := range s.Links {
		s.links[l.Name] = l
		if s.parent[l.Name].Name == "" {
			s.root = l.Name
		}
	}
	for name, d := range drives {
		if kinds[name] == "" || kinds[name] == "fixed" || format == "usda" || d.Damping < 0 || d.Friction < 0 || !isFiniteFloat64(d.Damping+d.Friction+d.Ratio+d.Offset) {
			return nil, fmt.Errorf("无效或不支持的动力学参数 %s", name)
		}
		if d.Mimic != "" {
			if format != "mjcf" || d.Ratio == 0 || kinds[d.Mimic] == "" || kinds[d.Mimic] == "fixed" || (kinds[name] == "prismatic") != (kinds[d.Mimic] == "prismatic") {
				return nil, fmt.Errorf("MJCF 耦合需要同类活动关节及非零传动比")
			}
			for n, i := name, 0; n != ""; i++ {
				if i > len(drives) {
					return nil, fmt.Errorf("关节耦合循环")
				}
				n = drives[n].Mimic
			}
		} else if d.Ratio != 0 || d.Offset != 0 {
			return nil, fmt.Errorf("缺少耦合目标")
		}
	}
	switch format {
	case "mjcf":
		bundle.URDFXML = []byte(s.mjcf())
	case "sdf":
		bundle.URDFXML = []byte(s.sdf())
	case "usda":
		bundle.URDFXML = []byte(s.usda())
		bundle.Meshes = nil
	default:
		return nil, fmt.Errorf("未知仿真格式 %s", format)
	}
	return bundle, nil
}

func simVec(v string) (a cad.Vec3) { fmt.Sscan(v, &a.X, &a.Y, &a.Z); return }

func simPose(o urdfOrigin) cad.Pose {
	r := simVec(o.RPY)
	return cad.Pose{Pos: simVec(o.XYZ), Rot: cad.QuatFromAxisAngle(cad.V3(0, 0, 1), r.Z).Mul(cad.QuatFromAxisAngle(cad.V3(0, 1, 0), r.Y)).Mul(cad.QuatFromAxisAngle(cad.V3(1, 0, 0), r.X))}
}

func (s simulation) mjcf() string {
	var out strings.Builder
	w := func(f string, a ...any) { fmt.Fprintf(&out, f+"\n", a...) }
	w(`<mujoco model="%s"><compiler angle="radian" inertiafromgeom="false"/><asset>`, s.Name)
	for _, l := range s.Links {
		if l.Visual != nil {
			w(`<mesh name="%s" file="%s"/>`, l.Name, l.Visual.Geometry.Mesh.Filename)
		}
	}
	w("</asset><worldbody>")
	var visit func(string)
	visit = func(name string) {
		l, j := s.links[name], s.parent[name]
		q := simPose(j.Origin).Rot
		w(`<body name="%s" pos="%s" quat="%g %g %g %g">`, name, formatVec3(simVec(j.Origin.XYZ)), q.W, q.X, q.Y, q.Z)
		if j.Name != "" && j.Type != "fixed" {
			typ := "hinge"
			if j.Type == "prismatic" {
				typ = "slide"
			}
			limits := ""
			if v := j.Limit; v != nil {
				limits = fmt.Sprintf(` limited="true" range="%s %s"`, v.Lower, v.Upper)
			}
			d := s.drives[j.Name]
			w(`<joint name="%s" type="%s" axis="%s" damping="%g" frictionloss="%g"%s/>`, j.Name, typ, j.Axis.XYZ, d.Damping, d.Friction, limits)
		}
		if i := l.Inertial; i != nil {
			v := i.Inertia
			w(`<inertial pos="%s" mass="%s" fullinertia="%s %s %s %s %s %s"/>`, i.Origin.XYZ, i.Mass.Value, v.Ixx, v.Iyy, v.Izz, v.Ixy, v.Ixz, v.Iyz)
		}
		if v := l.Visual; v != nil {
			c := l.Collision
			w(`<geom type="mesh" mesh="%s" pos="%s" rgba="%s" contype="0" conaffinity="0"/>`, name, v.Origin.XYZ, v.Material.Color.RGBA)
			w(`<geom type="box" pos="%s" size="%s" rgba="0 0 0 0" group="3"/>`, c.Origin.XYZ, formatVec3(simVec(c.Geometry.Box.Size).Scale(.5)))
		}
		for _, child := range s.children[name] {
			visit(child.Child.Link)
		}
		w("</body>")
	}
	visit(s.root)
	w("</worldbody><equality>")
	for _, j := range s.Joints {
		if d := s.drives[j.Name]; d.Mimic != "" {
			w(`<joint joint1="%s" joint2="%s" polycoef="%g %g 0 0 0"/>`, j.Name, d.Mimic, d.Offset, d.Ratio)
		}
	}
	w("</equality></mujoco>")
	return out.String()
}

func (s simulation) sdf() string {
	var out strings.Builder
	w := func(f string, a ...any) { fmt.Fprintf(&out, f+"\n", a...) }
	w(`<sdf version="1.9"><model name="%s">`, s.Name)
	for _, l := range s.Links {
		w(`<link name="%s">`, l.Name)
		if j, ok := s.parent[l.Name]; ok {
			w(`<pose relative_to="%s">%s %s</pose>`, j.Parent.Link, j.Origin.XYZ, j.Origin.RPY)
		}
		if i := l.Inertial; i != nil {
			v := i.Inertia
			w(`<inertial><pose>%s 0 0 0</pose><mass>%s</mass><inertia><ixx>%s</ixx><iyy>%s</iyy><izz>%s</izz><ixy>%s</ixy><ixz>%s</ixz><iyz>%s</iyz></inertia></inertial>`, i.Origin.XYZ, i.Mass.Value, v.Ixx, v.Iyy, v.Izz, v.Ixy, v.Ixz, v.Iyz)
		}
		if v := l.Visual; v != nil {
			c := l.Collision
			w(`<visual name="visual"><pose>%s 0 0 0</pose><geometry><mesh><uri>%s</uri></mesh></geometry></visual>`, v.Origin.XYZ, v.Geometry.Mesh.Filename)
			w(`<collision name="collision"><pose>%s 0 0 0</pose><geometry><box><size>%s</size></box></geometry></collision>`, c.Origin.XYZ, c.Geometry.Box.Size)
		}
		w("</link>")
	}
	w(`<joint name="anchor_%s" type="fixed"><parent>world</parent><child>%s</child></joint>`, s.root, s.root)
	for _, j := range s.Joints {
		typ := j.Type
		if typ == "continuous" {
			typ = "revolute"
		}
		w(`<joint name="joint_%s" type="%s"><parent>%s</parent><child>%s</child>`, j.Name, typ, j.Parent.Link, j.Child.Link)
		if j.Axis != nil && typ != "fixed" {
			w("<axis><xyz>%s</xyz>", j.Axis.XYZ)
			if v := j.Limit; v != nil {
				w("<limit><lower>%s</lower><upper>%s</upper><effort>%s</effort><velocity>%s</velocity></limit>", v.Lower, v.Upper, v.Effort, v.Velocity)
			}
			d := s.drives[j.Name]
			w("<dynamics><damping>%g</damping><friction>%g</friction></dynamics></axis>", d.Damping, d.Friction)
		}
		w("</joint>")
	}
	w("</model></sdf>")
	return out.String()
}

func usdVec(v cad.Vec3) string { return fmt.Sprintf("(%g, %g, %g)", v.X, v.Y, v.Z) }

func usdQuat(q cad.Quat) string { return fmt.Sprintf("(%g, %g, %g, %g)", q.W, q.X, q.Y, q.Z) }

func (s simulation) usda() string {
	var out strings.Builder
	w := func(f string, a ...any) { fmt.Fprintf(&out, f+"\n", a...) }
	w(`#usda 1.0
(
 defaultPrim = "Robot"
 metersPerUnit = 1
 kilogramsPerUnit = 1
 upAxis = "Z"
)
def Xform "Robot" (prepend apiSchemas = ["PhysicsArticulationRootAPI"]) {`)
	names := map[string]string{}
	for n, l := range s.Links {
		names[l.Name] = fmt.Sprintf("link_%d_%s", n, strings.ReplaceAll(l.Name, "-", "_"))
	}
	var visit func(string, cad.Pose)
	visit = func(name string, p cad.Pose) {
		l := s.links[name]
		w(`def Xform "%s" (prepend apiSchemas = ["PhysicsRigidBodyAPI","PhysicsMassAPI"]) {`, names[name])
		w(`double3 xformOp:translate = %s
 quatf xformOp:orient = %s
 uniform token[] xformOpOrder = ["xformOp:translate","xformOp:orient"]`, usdVec(p.Pos), usdQuat(p.Rot))
		if i := l.Inertial; i != nil {
			w("float physics:mass = %s\npoint3f physics:centerOfMass = %s", i.Mass.Value, usdVec(simVec(i.Origin.XYZ)))
		}
		if c := l.Collision; c != nil {
			w(`def Cube "collision" (prepend apiSchemas = ["PhysicsCollisionAPI"]) {
 double size = 1
 double3 xformOp:translate = %s
 double3 xformOp:scale = %s
 uniform token[] xformOpOrder = ["xformOp:translate","xformOp:scale"]
 }`, usdVec(simVec(c.Origin.XYZ)), usdVec(simVec(c.Geometry.Box.Size)))
		}
		w("}")
		for _, j := range s.children[name] {
			visit(j.Child.Link, p.Mul(simPose(j.Origin)))
		}
	}
	visit(s.root, cad.IdentityPose())
	w(`def PhysicsFixedJoint "anchor" {
 rel physics:body1 = </Robot/%s>
 }`, names[s.root])
	for n, j := range s.Joints {
		typ := "Fixed"
		scale := 1.0
		if j.Type == "prismatic" {
			typ = "Prismatic"
		} else if j.Type != "fixed" {
			typ = "Revolute"
			scale = 180 / math.Pi
		}
		w(`def Physics%sJoint "joint_%d" {`, typ, n)
		w("rel physics:body0 = </Robot/%s>\nrel physics:body1 = </Robot/%s>", names[j.Parent.Link], names[j.Child.Link])
		p := simPose(j.Origin)
		q := cad.IdentityQuat()
		if j.Axis != nil && typ != "Fixed" {
			a := simVec(j.Axis.XYZ).Unit()
			q = cad.Quat{X: 0, Y: -a.Z, Z: a.Y, W: 1 + a.X}.Normalize()
			if a.X < -1+1e-12 {
				q = cad.Quat{Y: 1}
			}
			w(`uniform token physics:axis = "X"`)
		}
		w("point3f physics:localPos0 = %s\nquatf physics:localRot0 = %s\nquatf physics:localRot1 = %s", usdVec(p.Pos), usdQuat(p.Rot.Mul(q)), usdQuat(q))
		if v := j.Limit; v != nil {
			var lo, hi float64
			fmt.Sscan(v.Lower, &lo)
			fmt.Sscan(v.Upper, &hi)
			w("float physics:lowerLimit = %g\nfloat physics:upperLimit = %g", lo*scale, hi*scale)
		}
		w("}")
	}
	w("}")
	return out.String()
}

// Publish the description last. Content-addressed assets keep previous
// descriptions valid if a later write fails or another model shares a folder.
func (b *URDFBundle) WriteSimulation(path, format string, write func(string, func(*os.File) error) error) (int64, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if !SimulationFormat(format) || ext != "."+format && !(format == "mjcf" && ext == ".xml") {
		return 0, fmt.Errorf("仿真文件扩展名与 %s 不符", format)
	}
	total := int64(0)
	doc := string(b.URDFXML)
	written := map[string]bool{}
	for rel, payload := range b.Meshes {
		digest := sha256.Sum256(payload)
		asset := fmt.Sprintf("meshes/%x.stl", digest)
		doc = strings.ReplaceAll(doc, rel, asset)
		if written[asset] {
			continue
		}
		written[asset] = true
		dst := filepath.Join(filepath.Dir(path), filepath.FromSlash(asset))
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return 0, err
		}
		if st, e := os.Lstat(filepath.Dir(dst)); e != nil || !st.IsDir() {
			return 0, fmt.Errorf("无效网格目录")
		}
		if err := write(dst, func(f *os.File) error { _, err := f.Write(payload); return err }); err != nil {
			return 0, err
		}
		total += int64(len(payload))
	}
	err := write(path, func(f *os.File) error { _, err := f.WriteString(doc); return err })
	return total + int64(len(doc)), err
}

package cad

import "strings"

// NamedPlane keeps the view basis and the support ID together. Left and
// Right share a geometric plane but have opposite sketch U and extrusion axes.
// A saved support must never change when the user changes view preferences.
type NamedPlane struct {
	Plane
	ID, Label string
}

func PlaneLeft() Plane { return Plane{Vec3{}, V3(0, 0, 1), V3(0, 1, 0)} }

func StandardPlane(name string) (NamedPlane, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "front", "xy", "前视基准面":
		return NamedPlane{PlaneXY(), "Front", "前视基准面"}, true
	case "top", "xz", "上视基准面":
		return NamedPlane{PlaneXZ(), "Top", "上视基准面"}, true
	case "right", "yz", "右视基准面":
		return NamedPlane{PlaneYZ(), "Right", "右视基准面"}, true
	case "left", "左视基准面":
		return NamedPlane{PlaneLeft(), "Left", "左视基准面"}, true
	}
	return NamedPlane{}, false
}

// IsStandardPlaneID is deliberately strict for document references.
func IsStandardPlaneID(id string) bool {
	return id == "Front" || id == "Top" || id == "Right" || id == "Left"
}

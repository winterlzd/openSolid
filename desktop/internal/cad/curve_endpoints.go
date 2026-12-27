package cad

import "fmt"

// QuadraticEndpoints evaluates a bounded conic directly in sketch space.
// Inline profiles use the same endpoints as the actual B-Rep chord.
func (e *Entity) QuadraticEndpoints() (Vec2, Vec2, error) {
	if e == nil {
		return Vec2{}, Vec2{}, fmt.Errorf("缺少二次曲线")
	}
	if e.Kind == EntityEllipse && !e.IsClosed() {
		arc := *e
		arc.Kind = EntityPartialEllipse
		e = &arc
	}
	spans, err := sketchQuadratics(e)
	if err != nil {
		return Vec2{}, Vec2{}, err
	}
	a, b := spans[0].start, spans[len(spans)-1].end
	if !isFiniteVec2(a) || !isFiniteVec2(b) {
		return Vec2{}, Vec2{}, fmt.Errorf("二次曲线端点无效")
	}
	return a, b, nil
}

package exchange

import (
	"bytes"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The document content manager has a second, counted table of mate classes.
// Only the single active configuration and its root node are supported. The
// stored path identifies the root in the XML tree and is never opened.
func verifySWMateCatalog(b swRecord, root *swSourceFile, model *swAssemblyModel, records []swMateRecord) bool {
	consume := func(prefix []byte) bool {
		if !bytes.HasPrefix(b, prefix) {
			return false
		}
		b = b[len(prefix):]
		return true
	}
	class := func(name string) bool {
		if !b.definesClass(name) {
			return false
		}
		b = b[6+len(name):]
		return true
	}
	text := func(value string) bool { return consume(swString(value)) }
	if len(records) == 0 || root == nil || root.Path == "" || model == nil || model.Config == "" || model.Name == "" || !class("moBCModeInfo_c") ||
		!text(root.Path) || len(b) < 4 || !swStampMatches(root.Created, b.long(0)) {
		return false
	}
	b = b[4:]
	if !text(model.Name) || !consume([]byte{0, 0, 0, 0, 1, 0}) || !class("moBCConfigurationInfo_c") ||
		!text(model.Config) || !text("ACTIVE") || !consume(make([]byte, 8)) || !class("moBCConfigObjMapInfo_c") ||
		len(b) < 2 || b.word(0) != len(model.Refs)+1 {
		return false
	}
	b = b[2:]
	if !class("moBCNode_c") || !consume(make([]byte, 12)) || !consume([]byte{5, 0, 0, 0}) || !text(model.Name) ||
		!consume([]byte{2, 0, 0, 0}) || !text(model.Config) || !text(root.Path) || len(b) < 42 || b.long(0) != 1 ||
		b[4] != 0 || !swMatchesCompactPose(b[4:37], cad.IdentityPose()) || b[37] != 0 || b.word(38) != 0 || b.word(40) != len(records) {
		return false
	}
	b = b[42:]
	// Each entry must match both the numeric type and the actual class name.
	// The human-readable label is an identity check only.
	types := map[string]uint32{"moMateCoincident": 0, "moMateConcentric": 1, "moMateParallel": 3, "moMateWidth": 11}
	slots := make(map[string]int)
	owners := make(map[int]string)
	classes := make([]string, len(records))
	for i, r := range records {
		// Four class/object pairs precede the first moBCMate_c declaration.
		if i == 0 && !class("moBCMate_c") || i > 0 && !consume([]byte{9, 128}) {
			return false
		}
		if !text(model.Config) || !consume(make([]byte, 4)) || !text(r.name) || len(b) < 8 || b.long(0) != 2 {
			return false
		}
		name, n := swUnicode(b[8:])
		kind, known := types[name]
		if !known || b.long(4) != kind {
			return false
		}
		b = b[8+n:]
		description, n := swUnicode(b)
		if !strings.HasPrefix(description, r.name+" (") || !strings.HasSuffix(description, ")") || len(b) < n+8 || b.long(n) != 0 || b.long(n+4) != r.id {
			return false
		}
		b = b[n+8:]
		slot, declared := slots[name]
		if r.declaration != "" {
			if declared || r.declaration != name || r.classTag != 0 {
				return false
			}
			slots[name] = 0
		} else {
			if !declared || r.classTag <= 0x8000 || r.classTag == 0xffff || slot != 0 && slot != r.classTag || owners[r.classTag] != "" && owners[r.classTag] != name {
				return false
			}
			slots[name], owners[r.classTag] = r.classTag, name
		}
		classes[i] = name
	}
	// Publish only after verifying the entire table. A cylinder still needs
	// its independently validated nested classes in layout 16000.
	for i, name := range classes {
		r := &records[i]
		r.catalog = true
		if name == "moMateWidth" && r.layout == 16000 {
			r.kind = cad.MateWidth
		} else if name == "moMateCoincident" && r.layout == 14000 {
			r.kind = cad.MateCoincident
		}
	}
	return true
}

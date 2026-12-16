package exchange

import "bytes"

// v4700 relations store two more flag bytes before the handles and
// use 8-byte handles. Only transfer supported, active line and point
// equations. Geometry, tag and solver checks are shared with newer parts.
func swLegacyRelations(data swRecord) []swAttribute {
	var rels []swAttribute
	header := []byte{2, 0, 0, 0, 0, 0, 0, 0, 0xfe, 0xff, 0, 0}
	handle := func(pos int) swHandle {
		if pos+8 <= len(data) && data.word(pos) > 0x8000 && data.word(pos) < 0xffff && data.long(pos+4) == 0xffffffff {
			return swHandle{data.word(pos), data.word(pos + 2)}
		}
		return swHandle{}
	}
	for pos := 4; pos+20 <= len(data); {
		i := bytes.Index(data[pos:], header)
		if i < 0 {
			break
		}
		pos += i
		kind := int(data.long(pos - 4))
		pos += len(header)
		r := swAttribute{kind: kind, a: handle(pos), b: handle(pos + 8)}
		if r.a.tag == 0 {
			continue
		}
		switch r.kind {
		case 4, 5:
		case 7, 8, 9, 14:
			if r.b.tag == 0 || r.a.tag != r.b.tag {
				continue
			}
		default:
			continue
		}
		if len(rels) >= 512 {
			return nil
		}
		rels = append(rels, r)
	}
	return rels
}

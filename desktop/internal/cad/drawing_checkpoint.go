package cad

// DrawingCheckpoint is in-memory only. The validated, read-only imported
// archive is shared between views and undo frames. Its digest and all editable
// metadata stay in the JSON. Saving and recovery still use MarshalDrawing.
type DrawingCheckpoint struct {
	JSON     string
	archives map[string][]byte
}

func (d *DrawingDoc) Checkpoint() (*DrawingCheckpoint, error) {
	for _, sh := range d.Sheets {
		if sh == nil {
			continue
		}
		for _, v := range sh.Views {
			if v == nil || v.EmbeddedPart == nil || v.EmbeddedPart.Imported == nil {
				continue
			}
			archives := make(map[string][]byte)
			raw, err := marshalDrawing(d, archives)
			if err != nil {
				return nil, err
			}
			return &DrawingCheckpoint{JSON: string(raw), archives: archives}, nil
		}
	}
	return nil, nil
}

func (cp *DrawingCheckpoint) Restore() (*DrawingDoc, error) {
	return unmarshalDrawing([]byte(cp.JSON), cp.archives)
}

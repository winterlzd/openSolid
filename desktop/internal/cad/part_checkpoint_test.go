package cad

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestPartCheckpointSharesOnlyValidatedArchive(t *testing.T) {
	d := NewDocument()
	d.Imported = makeSolidOSM1ImportedBody(t, "source.step", 20, 15, 5, bytes.Repeat([]byte{1}, 1<<20))
	d.SourceDensity = 7000
	before, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	cp, err := d.Checkpoint()
	if err != nil || len(cp.JSON) > 4096 || &cp.archive[0] != &d.Imported.Archive[0] {
		t.Fatal("archive copied into undo state", err)
	}
	d.Imported.Name, d.SourceDensity = "changed", 7500
	restored, err := cp.Restore()
	if err != nil || restored.Imported == d.Imported || &restored.Imported.Archive[0] != &d.Imported.Archive[0] || restored.Version != 45 {
		t.Fatal("metadata isolation or archive identity lost", err)
	}
	got, err := restored.Marshal()
	if err != nil || !bytes.Equal(got, before) {
		t.Fatal("checkpoint lost saved fields", err)
	}
	if _, err := UnmarshalDocument([]byte(cp.JSON)); err == nil {
		t.Fatal("accepted checkpoint without archive as a part file")
	}
	var backup bytes.Buffer
	if err := cp.WriteBackup(&backup); err != nil {
		t.Fatal(err)
	}
	independent, err := UnmarshalDocument(backup.Bytes())
	if err != nil || independent.Imported.Name != "source.step" || independent.SourceDensity != 7000 || !bytes.Equal(independent.Imported.Archive, cp.archive) {
		t.Fatal("backup lost original metadata or archive", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if doc, b, err := cp.RestoreAndRebuild(ctx, nil, func(*Document) { cancel() }); !errors.Is(err, context.Canceled) || doc != nil || b != nil {
		t.Fatal("cancelled restore published a model", err)
	}
	for i := range 100 {
		d.Title = string(rune('a' + i))
		frame, err := d.Checkpoint()
		if err != nil || &frame.archive[0] != &cp.archive[0] || len(frame.JSON) > 4096 {
			t.Fatal("history duplicated archive", i, err)
		}
	}
	cp.archive[len(cp.archive)-1] ^= 1
	if _, err := cp.Restore(); err == nil || cp.WriteBackup(&backup) == nil || bytes.Equal(independent.Imported.Archive, cp.archive) {
		t.Fatal("restored damaged archive or corrupted independent backup")
	}
}

// Encoding cost only. The small box carries an 8 MiB synthetic payload to
// exercise the base64/archive cost independently of geometric complexity.
func BenchmarkPartHistoryEncoding(b *testing.B) {
	d := NewDocument()
	d.Imported = makeSolidOSM1ImportedBody(b, "sample.step", 20, 15, 5, make([]byte, 8<<20))
	b.Run("full", func(b *testing.B) {
		for b.Loop() {
			data, err := d.Marshal()
			if err != nil || len(data) < len(d.Imported.Archive) {
				b.Fatal(err)
			}
		}
	})
	b.Run("checkpoint", func(b *testing.B) {
		for b.Loop() {
			cp, err := d.Checkpoint()
			if err != nil || len(cp.JSON) > 4096 {
				b.Fatal(err)
			}
		}
	})
}

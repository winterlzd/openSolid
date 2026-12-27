package exchange

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestSWRenamedRevision(t *testing.T) {
	const cfg = `<Configuration id="3" Name="Rev A"/>`
	file := swSourceFile{Path: `C:\Parts\part5.SLDPRT`, Created: "1789965546"}
	model := swAssemblyModel{Name: "Part5", Modified: "106", ConfigID: "3", Config: "Rev A"}
	want := swRecordedPart(&file, &model)
	if want.created == 0 {
		t.Fatal("missing identity")
	}
	var stamp [12]byte
	binary.LittleEndian.PutUint32(stamp[:], want.created)
	binary.LittleEndian.PutUint32(stamp[4:], want.modified)
	doc := func(header, cfgs string) swContainer {
		data := swRecord("\x86<Keywords " + header + ">" + cfgs + "</Keywords>")
		return swContainer{
			"ModelStamps":                 func(int) swRecord { return stamp[:] },
			"swXmlContents/KeyWords":      func(int) swRecord { return data },
			"Contents/Config-3-Partition": func(int) swRecord { return swRecord{1} },
		}
	}
	const header = `id="1789965546" Name="Part5"`
	good := doc(header, cfg)
	key := swPartKey{renamed: want}
	if err := key.checkRenamed(good); err != nil {
		t.Fatal(err)
	}
	missingPartition := doc(header, cfg)
	delete(missingPartition, "Contents/Config-3-Partition")
	for _, bad := range []swContainer{
		nil, missingPartition, doc(`id="1789965545" Name="Part5"`, cfg),
		doc(`id="1789965546" Name="Part6"`, cfg),
		doc(header+` Name="Part5"`, cfg), doc(header, cfg+cfg),
		doc(header, cfg+`<Configuration id="4" Name="rev a"/>`),
		doc(header, cfg+`<Configuration id="3" Name="Other"/>`),
		doc(header, `<Configuration id="3" Name="Rev B"/>`),
		doc(header, `<Configuration id="4" Name="Rev A"/>`),
	} {
		if key.checkRenamed(bad) == nil {
			t.Fatal("reused incompatible identity")
		}
	}
	for _, mod := range []string{"", "0", "-1", "4294967296", "106x"} {
		model.Modified = mod
		if swRecordedPart(&file, &model).created != 0 {
			t.Fatal("invalid revision", mod)
		}
	}
	model.Modified = "106"
	model.Name = "Other"
	if swRecordedPart(&file, &model).created != 0 {
		t.Fatal("model and recorded name disagree")
	}
	stamp[4]++
	if key.checkRenamed(good) == nil {
		t.Fatal("stale revision")
	}
}

func TestSWRenamedSearchScope(t *testing.T) {
	file := filepath.Join(t.TempDir(), "fixture.sldasm")
	sample := filepath.Join("..", "..", "node_modules", "sldprt", "samples", "sw2022", "C00_cube_10mm.SLDPRT")
	data, err := os.ReadFile(sample)
	if err != nil {
		t.Fatal(err)
	}
	locate := func(ctx context.Context, dirs ...string) (swLocation, error) {
		s, err := newSWSearch(file, dirs)
		if err != nil {
			t.Fatal(err)
		}
		defer s.close()
		key := swPartIdentity{1789965546, 106, "part5", "0", "Default"}
		return s.renamedPart(ctx, key)
	}
	write := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(name, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	parent := filepath.Dir(file)
	here := filepath.Join(parent, "local.SLDPRT")
	write(here, data)
	if _, err := locate(t.Context()); !errors.Is(err, errSWReferenceMissing) {
		t.Fatal("implicit scan", err)
	}
	if loc, err := locate(t.Context(), parent); err != nil || loc.rel != "local.SLDPRT" {
		t.Fatal("explicit assembly folder", loc, err)
	}
	extra := t.TempDir()
	child := filepath.Join(extra, "sub")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(child, "nested.SLDPRT"), data)
	write(filepath.Join(extra, "~$locked.SLDPRT"), data)
	write(filepath.Join(extra, "other.sldasm"), data)
	write(filepath.Join(extra, "junk.SLDPRT"), make([]byte, 512))
	if err := os.Symlink(here, filepath.Join(extra, "link.SLDPRT")); err != nil {
		t.Log("symlink unavailable", err)
	}
	if _, err := locate(t.Context(), extra); !errors.Is(err, errSWReferenceMissing) {
		t.Fatal("inspected implicit or nested reference", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := locate(ctx, extra); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancel", err)
	}
	write(filepath.Join(extra, "renamed.SLDPRT"), data)
	for i := 0; i < 255; i++ {
		write(filepath.Join(extra, strconv.Itoa(i)+".sldprt"), make([]byte, 512))
	}
	if _, err := locate(t.Context(), extra); err == nil || errors.Is(err, errSWReferenceMissing) {
		t.Fatal("used an incomplete index", err)
	}
}

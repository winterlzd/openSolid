package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// A box and a second placement sharing its numbered v2 face stream. An older
// generation is present even in the cases where the current one is damaged.
func swSplitFixture() map[string][]byte {
	const tree = `<swSolidWorks swVersion="16000"><swHeader>
<swFile id="1" swDocType="ASSEMBLY" swPath="fixture.SLDASM"/>
<swFile id="2" swDocType="PART" swPath="pin.SLDPRT" swCreationTime="401"/></swHeader><swModelList>
<swModel id="1" swFileRef="1" swName="fixture" swLastModifiedStamp="42">
<swReference swName="pin" swReferenceNumber="1" swID="1" swModelRef="2" swTransform="1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1"/>
<swReference swName="pin" swReferenceNumber="2" swID="2" swModelRef="2" swTransform="1 0 0 0 0 1 0 0 0 0 1 0 0 0 0.03 1"/></swModel>
<swModel id="2" swFileRef="2" swName="pin" swConfigurationName="Default" swConfigurationId="0" swLastModifiedStamp="51"/>
</swModelList><swConfigurationList><swConfiguration swID="0" swName="Default" swModelRef="1"/></swConfigurationList></swSolidWorks>`
	words := func(values ...uint32) []byte {
		var b []byte
		for _, v := range values {
			b = binary.LittleEndian.AppendUint32(b, v)
		}
		return b
	}
	var display, dir, data bytes.Buffer
	dir.Write(words(2, 7, 2))
	data.Write(words(0, 123, 456, 6))
	for i, name := range []string{"pin-1@fixture", "pin-2@fixture"} {
		dir.Write(words(uint32(i + 1)))
		dir.Write(swDisplayName(name))
		dir.Write(words(51, 0, 0))
		if i == 0 {
			dir.Write(words(0, 0, 123, 456))
			dir.Write(swDisplayName("000-000-007"))
			dir.Write(words(0))
		} else {
			dir.Write(words(123, 456, 321, 654))
			dir.Write(swDisplayName(""))
			dir.Write(words(0xffffffff))
		}
		dir.Write(words(1, 101, 80, 6))
		display.Write(swDisplayName(name))
		header := make([]byte, 116)
		binary.LittleEndian.PutUint64(header[17:], math.Float64bits(.03*float64(i)))
		binary.LittleEndian.PutUint64(header[25:], math.Float64bits(1))
		display.Write(header)
		display.Write(swDisplayName("Default"))
		display.Write(words(0, 51, 401))
		display.Write(swDisplayName("pin"))
		display.Write(words(1, 101, 80, 6))
		if i != 0 {
			continue
		}
		strips := swBoxStrips(4)
		for j := range 6 {
			label := swDisplayName(fmt.Sprintf("moFromSktEntSurfIdRep_c,48,%d, \n", j))
			display.Write(label)
			data.Write(words(2, 2))
			data.Write(strips[j*200 : (j+1)*200])
			data.Write(words(4, 8, 2, 0, 1, 101, 0))
			data.Write(label)
			data.Write(make([]byte, 10+16))
		}
	}
	return map[string][]byte{
		"swXmlContents/COMPINSTANCETREE": []byte(tree), "Contents/DisplayLists": display.Bytes(),
		"_DL_VERSION_16000/DLUpdateStamp": {42, 0, 0, 0, 0, 0}, "FaceTessellations/Directory": dir.Bytes(),
		"FaceTessellations/000-000-007": data.Bytes(), "FaceTessellations/000-000-005": bytes.Clone(data.Bytes()),
	}
}

func TestSWSplitDisplayIntegrity(t *testing.T) {
	const dir, current, display = "FaceTessellations/Directory", "FaceTessellations/000-000-007", "Contents/DisplayLists"
	for _, tc := range []struct {
		name   string
		change func(map[string][]byte)
	}{
		{"missing generation", func(s map[string][]byte) { delete(s, current) }},
		{"stale assembly", func(s map[string][]byte) { s["_DL_VERSION_16000/DLUpdateStamp"][0]++ }},
		{"stale part", func(s map[string][]byte) { s[dir][16+len(swDisplayName("pin-1@fixture"))]++ }},
		{"wrong location", func(s map[string][]byte) { s[display][len(swDisplayName("pin-1@fixture"))+24] = 63 }},
		{"wrong path", func(s map[string][]byte) { s[dir][20]++ }},
		{"dangling reference", func(s map[string][]byte) { s[dir][len(s[dir])-40]++ }},
		{"duplicate key", func(s map[string][]byte) { b := s[dir]; copy(b[len(b)-32:], b[len(b)-40:len(b)-32]) }},
		{"wrong stream key", func(s map[string][]byte) { s[current][4]++ }},
		{"wrong face count", func(s map[string][]byte) { s[current][12]-- }},
		{"wrong strip count", func(s map[string][]byte) { s[current][20]++ }},
		{"wrong triangle count", func(s map[string][]byte) { s[current][16]++ }},
		{"wrong face identity", func(s map[string][]byte) { s[current][bytes.Index(s[current], []byte{'m', 0, 'o', 0})+2]++ }},
		{"truncated directory", func(s map[string][]byte) { s[dir] = s[dir][:len(s[dir])-1] }},
		{"truncated final face", func(s map[string][]byte) { s[current] = s[current][:len(s[current])-1] }},
		{"unclaimed geometry", func(s map[string][]byte) { s[current] = append(s[current], 0) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			streams := swSplitFixture()
			tc.change(streams)
			path := swAssemblyFixture(t, t.TempDir(), streams)
			_, r, err := exchange.ImportSolidWorksAssembly(context.Background(), path, exchange.SolidWorksAssemblyOptions{ReportOnly: true})
			if err != nil || r.Missing != 2 || r.CachedInstances != 0 || r.CacheSource != "" {
				t.Fatal(err, r)
			}
		})
	}
}

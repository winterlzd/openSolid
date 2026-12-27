package exchange

import (
	"strings"
	"testing"
)

// A configuration with the smallest ID is not necessarily the saved one.
// Use two non-zero IDs and a derived sheet metal configuration.
func TestSolidWorksSavedPartConfiguration(t *testing.T) {
	k := `<Keywords id="35"><Configuration id="2" Name="展开"/><Configuration id="9" Name="折弯"/></Keywords>`
	f := `<swSolidWorks xmlns="http://www.solidworks.com/sw2003/schema">
 <swHeader><swFile id="3" swCreationTime="35" swDocType="PART"/></swHeader>
 <swModelList>
 <swModel id="1" swFileRef="3" swConfigurationId="2" swConfigurationName="展开"/>
 <swModel id="4" swFileRef="3" swConfigurationId="9" swConfigurationName="折弯"/>
 </swModelList><swConfigurationList>
 <swConfiguration swID="2" swName="展开" swMostRecentConfiguration="NO" swConfigurationNeedsUpdate="NO" swModelRef="1"/>
 <swConfiguration swID="9" swName="折弯" swMostRecentConfiguration="YES" swConfigurationNeedsUpdate="NO" swModelRef="4"/>
 </swConfigurationList></swSolidWorks>`
	index := func(data string) swContainer {
		stream := func(s string) func(int) swRecord { return func(int) swRecord { return swRecord(s) } }
		return swContainer{
			"Contents/Config-2-Partition": stream("1"),
			"Contents/Config-9-Partition": stream("2"),
			"swXmlContents/KeyWords":      stream("\x86" + k),
			"swXmlContents/Features":      stream(data),
		}
	}
	c := index(f)
	if got := swSavedPartConfiguration(c); got != "9" {
		t.Fatalf("active config %q", got)
	}
	rows, err := swPartConfigurations(c)
	if err != nil || len(rows) != 2 || rows[0].Recent || !rows[1].Recent || rows[1].ID != "9" {
		t.Fatal(rows, err)
	}
	for _, bad := range []string{
		strings.Replace(f, `RecentConfiguration="NO"`, `RecentConfiguration="YES"`, 1),
		strings.Replace(f, "YES", "NO", 1),
		strings.Replace(f, `YES" swConfigurationNeedsUpdate="NO`, `YES" swConfigurationNeedsUpdate="YES`, 1),
		strings.Replace(f, `swID="9"`, `swID="2"`, 1),
		strings.Replace(f, `swID="9"`, `swID="9" swID="9"`, 1),
		strings.Replace(f, "折弯", "展开", 1),
		strings.Replace(f, `swModelRef="4"`, `swModelRef="1"`, 1),
		strings.Replace(f, `swFileRef="3"`, `swFileRef="7"`, 1),
		strings.Replace(f, "35", "36", 1),
		strings.Replace(f, "sw2003", "foreign", 1),
		strings.Replace(f, `id="4"`, `id="1"`, 1),
		strings.Replace(f, `swID="9"`, `xmlns:x="other" x:swID="9"`, 1),
		f + f, f[:len(f)-1],
	} {
		if got := swSavedPartConfiguration(index(bad)); got != "" {
			t.Fatalf("inconsistent configuration accepted: %s", bad)
		}
	}
	delete(c, "Contents/Config-9-Partition")
	c["Contents/Config-5-Partition"] = c["Contents/Config-2-Partition"]
	if swSavedPartConfiguration(c) != "" {
		t.Fatal("saved config has no partition")
	}
}

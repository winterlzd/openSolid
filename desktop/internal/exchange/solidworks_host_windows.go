package exchange

import "golang.org/x/sys/windows/registry"

// Prefer the installed writer. A failed host conversion must be reported,
// never silently retried with a different file representation.
func useSolidWorksHost() bool {
	key, err := registry.OpenKey(registry.CLASSES_ROOT, `SldWorks.Application\CLSID`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	id, _, err := key.GetStringValue("")
	return err == nil && id != ""
}

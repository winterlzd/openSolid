package exchange

import (
	"syscall"
	"unsafe"
)

var globalMemoryStatus = syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

// Each translation has its own JS heap followed by a geometry process.
// Check both available physical memory and the Windows commit limit before
// overlapping two of them. Failure to query memory keeps imports serial.
func swWorkerHeadroom() bool {
	var m struct {
		length, load                                     uint32
		totalPhys, availPhys                             uint64
		totalPageFile, availPageFile                     uint64
		totalVirtual, availVirtual, availExtendedVirtual uint64
	}
	m.length = uint32(unsafe.Sizeof(m))
	ok, _, _ := globalMemoryStatus.Call(uintptr(unsafe.Pointer(&m)))
	return ok != 0 && m.availPhys >= 1<<30 && m.availPageFile >= 1536<<20
}

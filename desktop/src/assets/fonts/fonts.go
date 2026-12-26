// Package fonts shares the bundled typeface between the UI and sheet export.
package fonts

import _ "embed"

//go:embed ZhuqueFangsong-Regular.ttf
var FangSong []byte

const DrawingName = "OpenSolidDrawingGB"
const DrawingFilename = DrawingName + ".ttf"
const DrawingFamily = "openSolid Drawing GB"

//go:embed OpenSolidDrawingGB.ttf
var Drawing []byte

//go:embed OpenSolidDrawingGB.woff2
var DrawingWeb []byte

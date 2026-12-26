# Offline document layouts

The three ZIPs contain fixed settings and pieces of serialized records used by
the openSolid writer. Paths beginning with `@/` are construction data, never
stream names in an exported document. The writer builds the variable-length
object tables, references, geometry, sheet annotations and placements from
the current openSolid document. There are no source model bodies, drawing
images, linked component files or user templates to install.

| Resource | MIT source at the pinned commit | Original file | Notice |
| --- | --- | --- | --- |
| `part.zip` | [Packaging machine](https://github.com/Hassan-Moqbel/auger-filler-vffs-packaging-machine/tree/9d88a479aea3da57f3bd56324d5c3b3eb83c0ec6) | `cad/parts/collar-assembly_asm.SLDPRT` | [LICENSE.machine](LICENSE.machine) |
| `assembly.zip` | [Eurobot slide](https://github.com/Eurobot-2026-CAD-departement/slide/tree/511f9b1067367f76877f96f5130a734f7a735f81) | `piece util/sb108825_emergency stop button.SLDASM` | [LICENSE.slide](LICENSE.slide) |
| `drawing.zip` | [GB drawing templates](https://github.com/123ww-wq/SW_GB_Drawing_Templates/tree/bd90aa85e760194fa7990af8542d2a02c20b5250) | `GB-A3.DRWDOT` | [LICENSE.gb](LICENSE.gb) |

The v4 container prefix and three record signatures in
[`solidworks_write.go`](../solidworks_write.go) come from
`piece util/6- SERVO ARM servo head.SLDPRT` in the same Eurobot revision.
The file SHA-256 is `675cebc129fb41ed38b258b1f9fca533337b4df964fa61202abebfd8366f9c75`.
No model data from that part is included.

## Rebuilding the resources

Use Python 3.10 or later from `desktop/` with local checkouts of the three
revisions. The [extraction script](../../../scripts/sw-layouts.py) checks
each input's SHA-256 before using the version-specific offsets. Run without
Python's optimization flags so the record assertions are enabled.

```sh
python3 scripts/sw-layouts.py \
  --part "$MACHINE/cad/parts/collar-assembly_asm.SLDPRT" \
  --assembly "$SLIDE/piece util/sb108825_emergency stop button.SLDASM" \
  --drawing "$GB/GB-A3.DRWDOT"
go test -count=1 -run '^TestSW' ./internal/exchange
```

The packaged helper includes the three copyright notices. Neither regeneration
nor export calls SOLIDWORKS. The separate [Windows compatibility check](../../../GUIDE.md#实验性导出-solidworks-文件)
uses a running session solely to inspect staged files and discards changes.

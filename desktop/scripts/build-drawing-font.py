"""Build the drawing font from the bundled Zhuque TTF and upstream NormStroke.svg.

Usage: uv run --with 'fonttools[woff]' --with svgpathtools --with shapely \
    python desktop/scripts/build-drawing-font.py /path/to/NormStroke.svg
"""

import math
import sys
import xml.etree.ElementTree as ET
from pathlib import Path

from fontTools.pens.recordingPen import DecomposingRecordingPen
from fontTools.pens.transformPen import TransformPen
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.ttLib import TTFont
from shapely import LineString, union_all
from shapely.geometry.polygon import orient
from svgpathtools import Line, parse_path


directory = Path(__file__).resolve().parents[1] / "src/assets/fonts"
font = TTFont(directory / "ZhuqueFangsong-Regular.ttf", recalcTimestamp=False)
cmap = font.getBestCmap()
glyph_set = font.getGlyphSet()
glyphs = font["glyf"]
metrics = font["hmtx"]

# Record the originals before modifying components shared by multiple Han glyphs.
han = {}
for code, name in cmap.items():
    if not (0x3400 <= code <= 0x9FFF or 0xF900 <= code <= 0xFAFF or 0x20000 <= code <= 0x323AF):
        continue
    if name not in han:
        pen = DecomposingRecordingPen(glyph_set)
        glyph_set[name].draw(pen)
        han[name] = pen

for name, source in han.items():
    pen = TTGlyphPen(None)
    # A nominal character cell has width h/√2. Align the Han face to the
    # engineering alphabet's baseline and 1000-unit nominal letter height.
    source.replay(TransformPen(pen, (1 / math.sqrt(2), 0, 0, 1.11, 0, 122)))
    glyph = pen.glyph(round=round)
    glyph.recalcBounds(glyphs)
    glyphs[name] = glyph
    metrics[name] = (707, getattr(glyph, "xMin", 0))

order = font.getGlyphOrder()
for element in ET.parse(sys.argv[1]).iter("{http://www.w3.org/2000/svg}glyph"):
    char = element.get("unicode", "")
    if len(char) != 1:
        continue
    code = ord(char)
    name = f"drawing{code:04X}"
    pen = TTGlyphPen(None)
    strokes = []
    for path in parse_path(element.get("d", "")).continuous_subpaths():
        if not path:
            continue
        points = []
        for segment in path:
            steps = 1 if isinstance(segment, Line) else max(4, math.ceil(segment.length() / 12))
            points.extend(segment.point(i / steps) for i in range(steps))
        points.append(path[-1].end)
        if len(set(points)) > 1:
            # NormStroke's nominal height is 800. Stroke radius 40 yields
            # a final B-type stroke width of h/10 after scaling by 1.25.
            strokes.append(LineString([(p.real, p.imag) for p in points]).buffer(40, quad_segs=6))
    if strokes:
        outline = union_all(strokes)
        for polygon in (outline.geoms if outline.geom_type == "MultiPolygon" else [outline]):
            polygon = orient(polygon, sign=-1)
            for ring in [polygon.exterior, *polygon.interiors]:
                points = [(round(x * 1.25), round(y * 1.25)) for x, y in list(ring.coords)[:-1]]
                pen.moveTo(points[0])
                for point in points[1:]:
                    pen.lineTo(point)
                pen.closePath()
    glyph = pen.glyph()
    glyph.recalcBounds(glyphs)
    order.append(name)
    glyphs[name] = glyph
    metrics[name] = (round(float(element.get("horiz-adv-x", "350")) * 1.25), getattr(glyph, "xMin", 0))
    for table in font["cmap"].tables:
        if table.isUnicode() and table.format in (4, 12) and (code <= 0xFFFF or table.format == 12):
            table.cmap[code] = name

font.setGlyphOrder(order)
for table in ("DSIG", "GDEF", "GPOS", "GSUB"):
    del font[table]

for record in font["name"].names:
    name = {
        1: "openSolid Drawing GB", 2: "Regular", 3: "openSolid Drawing GB Regular 1.0",
        4: "openSolid Drawing GB", 5: "Version 1.0", 6: "OpenSolidDrawingGB",
        16: "openSolid Drawing GB", 17: "Regular", 21: "openSolid Drawing GB", 22: "Regular",
    }.get(record.nameID)
    if name is not None:
        record.string = name

font["OS/2"].sCapHeight = 1000
font["OS/2"].sxHeight = 700
font["hhea"].ascent = 1300
font["hhea"].descent = -380
font["OS/2"].sTypoAscender = 1300
font["OS/2"].sTypoDescender = -380
font["OS/2"].usWinAscent = 1450
font["OS/2"].usWinDescent = 450
font.save(directory / "OpenSolidDrawingGB.ttf")
font.flavor = "woff2"
font.save(directory / "OpenSolidDrawingGB.woff2")

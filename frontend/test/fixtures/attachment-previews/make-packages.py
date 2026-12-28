"""Generate small deterministic format fixtures (Python 3 standard library)."""
from pathlib import Path
from struct import pack
from zipfile import ZipFile, ZipInfo, ZIP_DEFLATED
import gzip
import json
import plistlib
import zlib

ROOT = Path(__file__).resolve().parent


def archive(name, entries):
    with ZipFile(ROOT / name, "w") as output:
        for path, data in entries.items():
            info = ZipInfo(path, (2000, 1, 1, 0, 0, 0))
            info.compress_type = ZIP_DEFLATED if path != "mimetype" else 0
            output.writestr(info, data)


CONTENT = """<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>"""
archive("office.docx", {
    "[Content_Types].xml": CONTENT,
    "docProps/core.xml": '<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>Fixture Office title</dc:title><dc:creator>Fixture Office author</dc:creator></cp:coreProperties>',
    "word/document.xml": '<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Fixture paragraph</w:t></w:r></w:p></w:body></w:document>',
})
archive("office.pptx", {
    "[Content_Types].xml": CONTENT,
    "ppt/presentation.xml": '<p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><p:sldIdLst><p:sldId id="256" r:id="rId1"/></p:sldIdLst></p:presentation>',
    "ppt/_rels/presentation.xml.rels": '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Target="slides/slide1.xml" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide"/></Relationships>',
    "ppt/slides/slide1.xml": '<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>Fixture slide</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>',
})
ODF = '<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:draw="urn:oasis:names:tc:opendocument:xmlns:drawing:1.0"><office:body>{}</office:body></office:document-content>'
archive("office.odt", {
    "mimetype": "application/vnd.oasis.opendocument.text",
    "meta.xml": '<office:document-meta xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:meta="urn:oasis:names:tc:opendocument:xmlns:meta:1.0" xmlns:dc="http://purl.org/dc/elements/1.1/"><office:meta><dc:title>Fixture OpenDocument title</dc:title><meta:initial-creator>Fixture original author</meta:initial-creator><dc:creator>Fixture editor</dc:creator></office:meta></office:document-meta>',
    "content.xml": ODF.format("<office:text><text:p>Fixture paragraph</text:p></office:text>"),
})
archive("office.odp", {
    "mimetype": "application/vnd.oasis.opendocument.presentation",
    "content.xml": ODF.format('<office:presentation><draw:page draw:name="Fixture slide"><draw:frame><draw:text-box><text:p>Page body</text:p></draw:text-box></draw:frame></draw:page></office:presentation>'),
})
archive("book.epub", {
    "mimetype": "application/epub+zip",
    "META-INF/container.xml": '<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="book/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>',
    "book/content.opf": '<package xmlns="http://www.idpf.org/2007/opf" unique-identifier="id" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>Fixture EPUB title</dc:title><dc:identifier id="id">urn:fixture:epub</dc:identifier><dc:publisher>Fixture EPUB publisher</dc:publisher></metadata><manifest><item id="chapter" href="chapter.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="chapter"/></spine></package>',
    "book/chapter.xhtml": '<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Fixture</title></head><body><h1>Chapter one</h1><p>Local book fixture</p></body></html>',
})
archive("triangle.3mf", {
    "[Content_Types].xml": CONTENT,
    "3D/3dmodel.model": '<model xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02" unit="millimeter"><metadata name="Title">Fixture 3MF title</metadata><metadata name="Designer">Fixture 3MF designer</metadata><resources><object id="1" type="model"><mesh><vertices><vertex x="0" y="0" z="0"/><vertex x="1" y="0" z="0"/><vertex x="0" y="1" z="0"/></vertices><triangles><triangle v1="0" v2="1" v3="2"/></triangles></mesh></object></resources><build><item objectid="1"/></build></model>',
})
archive("listing.zip", {"folder/first.txt": "Fixture entry", "folder/second.txt": "Another file"})

(ROOT / "triangle.stl").write_text(
    "solid triangle\n facet normal 0 0 1\n  outer loop\n   vertex 0 0 0\n   vertex 1 0 0\n   vertex 0 1 0\n  endloop\n endfacet\nendsolid triangle\n"
)
(ROOT / "triangle.obj").write_text("v 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n")
model = json.dumps({
    "asset": {"version": "2.0"},
    "buffers": [{"byteLength": 36}],
    "bufferViews": [{"buffer": 0, "byteOffset": 0, "byteLength": 36}],
    "accessors": [{"bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC3", "min": [0, 0, 0], "max": [1, 1, 0]}],
    "meshes": [{"primitives": [{"attributes": {"POSITION": 0}}]}],
    "nodes": [{"mesh": 0}],
    "scenes": [{"nodes": [0]}],
    "scene": 0,
}, separators=(",", ":")).encode()
model += b" " * (-len(model) % 4)
vertices = pack("<9f", 0, 0, 0, 1, 0, 0, 0, 1, 0)
(ROOT / "triangle.glb").write_bytes(
    pack("<4sII", b"glTF", 2, 28 + len(model) + len(vertices)) +
    pack("<I4s", len(model), b"JSON") + model + pack("<I4s", len(vertices), b"BIN\0") + vertices
)
(ROOT / "plot.gbr").write_text("%FSLAX24Y24*%\n%MOMM*%\n%ADD10C,0.6*%\nD10*\nX000000Y000000D02*\nX100000Y100000D01*\nX100000Y000000D03*\nM02*\n")
(ROOT / "hole.drl").write_text("M48\nMETRIC,LZ\nT01C0.8\n%\nT01\nX3.5Y5.5\nX7.5Y5.5\nM30\n")
(ROOT / "route.gpx").write_text('<gpx version="1.1" xmlns="http://www.topografix.com/GPX/1/1"><trk><trkseg><trkpt lat="42" lon="-87"/><trkpt lat="42.01" lon="-87.03"/></trkseg></trk></gpx>')
(ROOT / "route.kml").write_text('<kml xmlns="http://www.opengis.net/kml/2.2"><Placemark><LineString><coordinates>-87,42,0 -87.03,42.01,0</coordinates></LineString></Placemark></kml>')
(ROOT / "values.plist").write_bytes(plistlib.dumps({"title": "Fixture plist", "values": [1, True, "two"]}, fmt=plistlib.FMT_BINARY))
(ROOT / "firmware.hex").write_text(":0400000001020304F2\n:00000001FF\n")
(ROOT / "firmware.uf2").write_bytes(pack("<IIIIIIII", 0x0A324655, 0x9E5D5157, 0x2000, 0x10000000, 4, 0, 1, 0xE48BFF56) + b"\1\2\3\4" + bytes(472) + pack("<I", 0x0AB16F30))
packet = bytes.fromhex("00000000000100000000000208004500001c0000000040110000c0000201c6336401c000003500080000")
(ROOT / "packet.pcap").write_bytes(
    pack("<IHHIIII", 0xA1B2C3D4, 2, 4, 0, 0, 65535, 1) +
    pack("<IIII", 1700000000, 500, len(packet), len(packet)) + packet
)
pkg_info = b'<pkg-info identifier="invalid.example.fixture" version="2.3"/>'
distribution = b'<installer-gui-script><title>Fixture macOS installer</title><allowed-os-versions><os-version min="13.0"/></allowed-os-versions></installer-gui-script>'
heap = bytearray()
entries = []
for name, metadata in [("PackageInfo", pkg_info), ("Distribution", distribution)]:
    payload = zlib.compress(metadata)
    entries.append(f'<file><name>{name}</name><type>file</type><data><offset>{len(heap)}</offset><length>{len(payload)}</length><size>{len(metadata)}</size><encoding style="application/x-gzip"/></data></file>')
    heap.extend(payload)
index = ("<xar><toc>" + "".join(entries) + "</toc></xar>").encode()
compressed = zlib.compress(index)
(ROOT / "index.pkg").write_bytes(pack(">4sHHQQI", b"xar!", 28, 1, len(compressed), len(index), 0) + compressed + heap)


def pcapng_block(kind, body):
    length = len(body) + 12
    return pack("<II", kind, length) + body + pack("<I", length)


(ROOT / "packet.pcapng").write_bytes(
    pcapng_block(0x0A0D0D0A, pack("<IHHq", 0x1A2B3C4D, 1, 0, -1)) +
    pcapng_block(1, pack("<HHI", 1, 0, 65535)) +
    pcapng_block(6, pack("<IIIII", 0, 0, 4000, len(packet), len(packet)) + packet + bytes(-len(packet) % 4))
)

# Printable one-page fixture for the existing PDF viewer.
commands = b"BT /F1 18 Tf 20 90 Td (HomeBox PDF fixture) Tj ET"
objects = [
    b"<< /Type /Catalog /Pages 2 0 R >>",
    b"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
    b"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 150] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
    b"<< /Length " + str(len(commands)).encode() + b" >>\nstream\n" + commands + b"\nendstream",
    b"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
    b"<< /Title (Fixture PDF title) /Author (Fixture PDF author) >>",
]
def write_pdf(name, entries):
    pdf = bytearray(b"%PDF-1.4\n")
    offsets = []
    for index, obj in enumerate(entries, 1):
        offsets.append(len(pdf))
        pdf.extend(f"{index} 0 obj\n".encode() + obj + b"\nendobj\n")
    xref = len(pdf)
    pdf.extend(f"xref\n0 {len(entries) + 1}\n0000000000 65535 f \n".encode())
    for offset in offsets:
        pdf.extend(f"{offset:010} 00000 n \n".encode())
    pdf.extend(f"trailer\n<< /Size {len(entries)+1} /Root 1 0 R /Info 6 0 R >>\nstartxref\n{xref}\n%%EOF\n".encode())
    (ROOT / name).write_bytes(pdf)


write_pdf("document.pdf", objects)
xmp = b"""<x:xmpmeta xmlns:x="adobe:ns:meta/">
<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
<rdf:Description xmlns:dc="http://purl.org/dc/elements/1.1/" rdf:about="">
<dc:creator><rdf:Seq><rdf:li>Fixture XMP first author</rdf:li><rdf:li>Fixture XMP second author</rdf:li></rdf:Seq></dc:creator>
</rdf:Description></rdf:RDF></x:xmpmeta>"""
xmp_objects = objects.copy()
xmp_objects[0] = b"<< /Type /Catalog /Pages 2 0 R /Metadata 7 0 R >>"
xmp_objects[5] = b"<< /Title (Fixture PDF title) /Author (Fixture Info fallback) /CreationDate (D:20250102030405Z) >>"
xmp_objects.append(b"<< /Type /Metadata /Subtype /XML /Length " + str(len(xmp)).encode() + b" >>\nstream\n" + xmp + b"\nendstream")
write_pdf("document-xmp.pdf", xmp_objects)


# Place an external component before the OPC root, as slicers commonly do.
component_vertices = "".join(
    f'<vertex x="{index % 226}" y="{index // 226}" z="0"/>'
    for index in range(226 * 114)
)
component_triangles = "".join(
    f'<triangle v1="{vertex}" v2="{vertex + 1}" v3="{vertex + 226}"/>'
    f'<triangle v1="{vertex + 1}" v2="{vertex + 227}" v3="{vertex + 226}"/>'
    for y in range(113)
    for x in range(225)
    for vertex in [y * 226 + x]
)
archive("slicer-components.3mf", {
    "[Content_Types].xml": CONTENT,
    "3D/Objects/grid.model": (
        '<model><resources><object id="12"><mesh><vertices>' + component_vertices +
        '</vertices><triangles>' + component_triangles + '</triangles></mesh></object></resources></model>'
    ),
    "_rels/.rels": '<Relationships><Relationship Id="r1" Type="http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel" Target="/3D/3dmodel.model"/></Relationships>',
    "3D/3dmodel.model": '<model xmlns:p="http://schemas.microsoft.com/3dmanufacturing/production/2015/06"><resources><object id="1"><components><component objectid="12" p:path="/3D/Objects/grid.model"/></components></object></resources><build><item objectid="1"/></build></model>',
})

archive("structured-review.docx", {
    "[Content_Types].xml": CONTENT,
    "word/document.xml": '<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Technical data</w:t></w:r></w:p><w:p><w:pPr><w:tabs><w:tab w:val="left" w:pos="180"/><w:tab w:val="right" w:pos="360"/></w:tabs></w:pPr><w:r><w:t>Torque</w:t><w:tab/><w:t>12 Nm</w:t><w:br/><w:t>Next</w:t></w:r></w:p></w:body></w:document>',
})
archive("headings-review.odt", {
    "mimetype": "application/vnd.oasis.opendocument.text",
    "content.xml": ODF.format('<office:text><text:h text:outline-level="1">Technical data</text:h><text:p>Fixture details</text:p></office:text>'),
})
with ZipFile(ROOT / "book.epub") as existing_book:
    long_book = {entry.filename: existing_book.read(entry) for entry in existing_book.infolist()}
long_book["book/chapter.xhtml"] = b"<html><body><h1>Chapter one</h1>" + "".join(
    f"<p>Glossary term {index:04d} has its own paragraph and reference number.</p>"
    for index in range(9000)
).encode() + b"</body></html>"
archive("large-chapter.epub", long_book)

(ROOT / "two-hour-track.gpx.gz").write_bytes(gzip.compress((
    '<gpx version="1.1" xmlns:gpxtr="http://www.garmin.com/xmlschemas/TrackPointExtension/v1">\n  <wpt lat="45" lon="-120"/>\n  <trk><trkseg>\n' +
    "".join(
        f'    <trkpt lat="{45 + index / 10000000:.7f}" lon="{-120 + index / 10000000:.7f}">\n'
        f'      <ele>{200 + index % 30}</ele><time>2030-01-02T{index // 3600:02d}:{index // 60 % 60:02d}:{index % 60:02d}Z</time>\n'
        f'      <extensions><gpxtr:TrackPointExtension><gpxtr:hr>{110 + index % 30}</gpxtr:hr>'
        f'<gpxtr:cad>76</gpxtr:cad><gpxtr:atemp>17</gpxtr:atemp></gpxtr:TrackPointExtension></extensions>\n    </trkpt>\n'
        for index in range(7201)
    ) + "</trkseg></trk></gpx>"
).encode(), mtime=0))

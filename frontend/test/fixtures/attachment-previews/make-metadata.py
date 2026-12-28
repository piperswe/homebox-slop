"""Generate synthetic attachment metadata; no runnable code or media are added."""
from pathlib import Path
from struct import pack, pack_into

ROOT = Path(__file__).resolve().parent


def align(data):
    return data + bytes(-len(data) % 4)


def version_block(key, kind, value=b"", children=b""):
    encoded = (key + "\0").encode("utf-16le")
    body = align(bytes(6) + encoded)
    body = align(body + value) + children
    return pack("<HHH", len(body), len(value) // (2 if kind else 1), kind) + body[6:]


for bits in (32, 64):
    tags = {"FileDescription": "Fixture Windows app", "CompanyName": "Fixture company", "OriginalFilename": "fixture.exe"}
    strings = b"".join(version_block(key, 1, (value + "\0").encode("utf-16le")) for key, value in tags.items())
    table = version_block("040904B0", 1, children=strings)
    fixed = pack("<13I", 0xFEEF04BD, 0x10000, 0x00010002, 0x00030004, 0x00050006, 0, *[0] * 7)
    resource = version_block("VS_VERSION_INFO", 0, fixed, version_block("StringFileInfo", 1, children=table))
    tree = bytearray(88)
    for directory, value, target in ((0, 16, 0x80000018), (24, 1, 0x80000030), (48, 0x409, 72)):
        pack_into("<HHII", tree, directory + 12, 0, 1, value, target)
    pack_into("<IIHHI", tree, 72, 0x1000 + len(tree), len(resource), 0, 0, 0)
    header = bytearray(512)
    header[:2] = b"MZ"
    pack_into("<I", header, 60, 0x80)
    header[0x80:0x84] = b"PE\0\0"
    optsize = 240 if bits == 64 else 224
    pack_into("<HHIIIHH", header, 0x84, 0x8664 if bits == 64 else 0x14c, 1, 0, 0, 0, optsize, 2)
    optional = 0x98
    pack_into("<H", header, optional, 0x20B if bits == 64 else 0x10B)
    directory = optional + (112 if bits == 64 else 96)
    pack_into("<I", header, directory - 4, 16)
    pack_into("<II", header, directory + 16, 0x1000, len(tree) + len(resource))
    section = optional + optsize
    pack_into("<8sIIII", header, section, b".rsrc", len(tree) + len(resource), 0x1000, 512, 512)
    image = header + tree + resource
    (ROOT / f"version-pe{bits}.exe").write_bytes(image + bytes(1024 - len(image)))


def rpm_header(tags):
    indexes = bytearray()
    data = bytearray()
    for tag, value in tags.items():
        pack_type = 4 if isinstance(value, int) else 6
        if pack_type == 4:
            data.extend(bytes(-len(data) % 4))
        indexes.extend(pack(">IIII", tag, pack_type, len(data), 1))
        data.extend(pack(">I", value) if pack_type == 4 else value.encode() + b"\0")
    return pack(">IIII", 0x8EADE801, 0, len(tags), len(data)) + indexes + data


lead = bytes.fromhex("edabeedb0300") + bytes(90)
signature = rpm_header({})
main = rpm_header({1000: "fixture-rpm", 1001: "3.4", 1002: "7", 1003: 2, 1004: "Fixture RPM package",
                   1011: "Fixture vendor", 1014: "MIT", 1022: "x86_64"})
(ROOT / "metadata.rpm").write_bytes(lead + signature + bytes(-len(signature) % 8) + main)

# ID3 title and artist followed by the existing synthetic test signal.
def syncsafe(size):
    return bytes((size >> shift) & 127 for shift in (21, 14, 7, 0))


frames = bytearray()
for tag, value in ((b"TIT2", b"Fixture audio title"), (b"TPE1", b"Fixture audio artist")):
    frames.extend(tag + pack(">I", len(value) + 1) + bytes(3) + value)
audio = (ROOT / "test-tone.mp3").read_bytes()
if audio.startswith(b"ID3"):
    length = sum(byte << shift for byte, shift in zip(audio[6:10], (21, 14, 7, 0)))
    audio = audio[10 + length:]
(ROOT / "tagged-tone.mp3").write_bytes(b"ID3\x03\0\0" + syncsafe(len(frames)) + frames + audio)

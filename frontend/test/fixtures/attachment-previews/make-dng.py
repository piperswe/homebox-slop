"""Generate deterministic, uncompressed 16-bit DNG test images."""
from pathlib import Path
from struct import pack
import argparse


def generate(path, width, height, linear):
    def shorts(*values):
        return pack("<" + "H" * len(values), *values)

    def longs(*values):
        return pack("<" + "I" * len(values), *values)

    channels = 3 if linear else 1
    row_bytes = width * channels * 2
    matrix = b"".join(pack("<ii", value, 1) for value in (1, 0, 0, 0, 1, 0, 0, 0, 1))
    fields = {
        256: (4, longs(width)),
        257: (4, longs(height)),
        258: (3, shorts(*([16] * channels))),
        259: (3, shorts(1)),
        262: (3, shorts(34892 if linear else 32803)),
        271: (2, b"HomeBox\0"),
        272: (2, b"Preview fixture\0"),
        273: (4, longs(0)),
        274: (3, shorts(1)),
        277: (3, shorts(channels)),
        278: (4, longs(height)),
        279: (4, longs(row_bytes * height)),
        284: (3, shorts(1)),
        50706: (1, bytes((1, 4, 0, 0))),
        50707: (1, bytes((1, 1, 0, 0))),
        50708: (2, b"HomeBox Preview Fixture\0"),
        50717: (4, longs(*([65535] * channels))),
        50721: (10, matrix),
        50728: (5, longs(1, 1, 1, 1, 1, 1)),
        50778: (3, shorts(21)),
    }
    if not linear:
        fields[33421] = (3, shorts(2, 2))
        fields[33422] = (1, bytes((0, 1, 1, 2)))
        fields[50710] = (1, bytes((0, 1, 2)))

    value_sizes = {1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 10: 8}
    extras = bytearray()
    offset = 14 + 12 * len(fields)
    pixels = offset + sum((len(data) + 1) & ~1 for _, data in fields.values() if len(data) > 4)
    fields[273] = (4, longs(pixels))
    with path.open("wb") as file:
        file.write(b"II" + shorts(42) + longs(8) + shorts(len(fields)))
        for tag, (kind, data) in sorted(fields.items()):
            file.write(shorts(tag, kind) + longs(len(data) // value_sizes[kind]))
            if len(data) <= 4:
                file.write(data.ljust(4, b"\0"))
            else:
                file.write(longs(offset + len(extras)))
                extras.extend(data)
                if len(data) % 2:
                    extras.append(0)
        file.write(longs(0))
        file.write(extras)
        row = shorts(*(8192 + (49151 * x // width) for x in range(width) for _ in range(channels)))
        for _ in range(height):
            file.write(row)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("path", type=Path)
    parser.add_argument("--width", type=int, default=128)
    parser.add_argument("--height", type=int, default=96)
    parser.add_argument("--linear", action="store_true")
    args = parser.parse_args()
    generate(args.path, args.width, args.height, args.linear)

"""HEIC/HEIF worker. Only length-prefixed image bytes cross the pipes."""

import io
import struct
import sys
import warnings

if sys.platform == "linux":
    import resource

    soft, hard = resource.getrlimit(resource.RLIMIT_AS)
    limit = 1536 << 20
    if soft == resource.RLIM_INFINITY or soft > limit:
        resource.setrlimit(resource.RLIMIT_AS, (limit, hard))

try:
    from PIL import Image, ImageOps
    from pillow_heif import register_heif_opener
except ImportError:
    sys.exit(2)

register_heif_opener(thumbnails=False, depth_images=False, aux_images=False, decode_threads=2)
Image.MAX_IMAGE_PIXELS = 25_000_000
warnings.simplefilter("error", Image.DecompressionBombWarning)
MAX_BYTES = 64 << 20
FORMATS = ("JPEG", "PNG", "GIF", "WEBP", "BMP", "HEIF")


def convert(body, target):
    codec = "HEIF" if target == "heic" else target.upper()
    if codec not in FORMATS:
        return b""
    with Image.open(io.BytesIO(body), formats=FORMATS) as src:
        if codec != "HEIF" and src.format != "HEIF":
            return b""
        # Skip a separate APNG poster and select frame zero for HEIF collections.
        src.seek(1 if src.format == "PNG" and src.info.get("default_image") else 0)
        if src.width * src.height > Image.MAX_IMAGE_PIXELS:
            return b""
        if src.format == "HEIF" and codec == "HEIF" and src.n_frames == 1:
            if body[8:12] == (b"heic" if target == "heic" else b"mif1"):
                src.load()
                return body
        ImageOps.exif_transpose(src, in_place=True)
        image = src.convert("RGBA" if src.has_transparency_data else "RGB")

    if codec in ("JPEG", "BMP") and image.mode == "RGBA":
        background = Image.new("RGB", image.size, "white")
        background.paste(image, mask=image.getchannel("A"))
        image = background
    image.info.clear()

    output = io.BytesIO()
    if codec == "HEIF":
        image.save(output, format=codec, quality=90,
                   enc_params={"x265:pools": "1", "x265:frame-threads": "1"})
        if target == "heif":
            # Switch to the generic HEIF brand only when declared compatible.
            data = output.getbuffer()
            end = int.from_bytes(data[:4], "big")
            if data[4:12] != b"ftypheic" or not any(
                data[i:i + 4] == b"mif1" for i in range(16, end, 4)
            ):
                return b""
            data[8:12] = b"mif1"
    else:
        image.save(output, format=codec, quality=90)
    return output.getbuffer()


def serve_image(header):
    target, size = struct.unpack(">4sI", header)
    if not 0 < size <= MAX_BYTES:
        sys.exit(1)
    body = sys.stdin.buffer.read(size)
    if len(body) != size:
        sys.exit(1)
    try:
        result = convert(body, target.rstrip(b"\0").decode("ascii"))
    except (OSError, ValueError, SyntaxError, EOFError, Image.DecompressionBombWarning,
            Image.DecompressionBombError):
        result = b""
    if len(result) > MAX_BYTES:
        result = b""
    sys.stdout.buffer.write(struct.pack(">I", len(result)))
    sys.stdout.buffer.write(result)
    sys.stdout.buffer.flush()


while header := sys.stdin.buffer.read(8):
    serve_image(header)

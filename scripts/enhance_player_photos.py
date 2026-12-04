from pathlib import Path
from PIL import Image, ImageOps, ImageEnhance, ImageFilter
import argparse

def enhance_image(img, target_long_edge=640):
    img = ImageOps.exif_transpose(img)

    alpha = None
    if "A" in img.getbands():
        alpha = img.getchannel("A")
        base = img.convert("RGB")
    else:
        base = img.convert("RGB")

    w, h = base.size
    long_edge = max(w, h)

    if long_edge < target_long_edge:
        scale = target_long_edge / long_edge
        nw = max(1, round(w * scale))
        nh = max(1, round(h * scale))
        base = base.resize((nw, nh), Image.Resampling.LANCZOS)
        if alpha is not None:
            alpha = alpha.resize((nw, nh), Image.Resampling.LANCZOS)

    base = ImageOps.autocontrast(base, cutoff=0.5)
    base = ImageEnhance.Contrast(base).enhance(1.06)
    base = ImageEnhance.Color(base).enhance(1.02)
    base = base.filter(ImageFilter.UnsharpMask(radius=1.8, percent=170, threshold=2))
    base = ImageEnhance.Sharpness(base).enhance(1.12)

    if alpha is not None:
        out = base.convert("RGBA")
        out.putalpha(alpha)
        return out

    return base

def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--input", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--target-long-edge", type=int, default=640)
    parser.add_argument("--overwrite", action="store_true")
    args = parser.parse_args()

    src_dir = Path(args.input)
    out_dir = Path(args.output)
    out_dir.mkdir(parents=True, exist_ok=True)

    processed = 0
    skipped = 0
    failed = 0

    for src in sorted(src_dir.glob("*.webp")):
        dst = out_dir / src.name

        if dst.exists() and not args.overwrite:
            skipped += 1
            continue

        try:
            with Image.open(src) as img:
                enhanced = enhance_image(img, target_long_edge=args.target_long_edge)
                enhanced.save(
                    dst,
                    "WEBP",
                    quality=95,
                    method=6
                )
            processed += 1
            print(f"OK  {src.name}")
        except Exception as e:
            failed += 1
            print(f"ERR {src.name}: {e}")

    print("\nDone")
    print(f"Processed: {processed}")
    print(f"Skipped:   {skipped}")
    print(f"Failed:    {failed}")

if __name__ == "__main__":
    main()

#!/usr/bin/env python3
"""Optional display-only portrait cutouts; never changes original backend files.
Conservatively remove light, nearly uniform, edge-connected backgrounds.
If background is complex or uncertain, retain the original served image.
"""
from pathlib import Path
from PIL import Image, ImageChops, ImageDraw, ImageFilter, ImageStat
import re, sys
root=Path(__file__).resolve().parents[2]
src=root/'backend/assets/players'
dst=root/'frontend-arena/assets/portraits'
dst.mkdir(parents=True,exist_ok=True)
if not src.is_dir(): sys.exit(f'Player directory unavailable: {src}')
def cutout(im):
    im=im.convert('RGBA'); im.thumbnail((600,600)); w,h=im.size
    rgb=im.convert('RGB'); n=max(3,min(w,h)//22)
    a=ImageStat.Stat(rgb.crop((0,0,n,n))).median
    b=ImageStat.Stat(rgb.crop((w-n,0,w,n))).median
    if min(a+b)<185 or max(a)-min(a)>35 or max(b)-min(b)>35 or max(abs(x-y) for x,y in zip(a,b))>24:
        return None
    ref=Image.new('RGB',rgb.size,tuple(round((x+y)/2) for x,y in zip(a,b)))
    d=ImageChops.difference(rgb,ref); r,g,b=d.split(); d=ImageChops.lighter(ImageChops.lighter(r,g),b)
    mask=d.point(lambda v: 255 if v<=23 else 0)
    # Only background regions reachable from the edge are eligible.
    for x,y in [(x,0) for x in range(w)]+[(x,h-1) for x in range(w)]+[(0,y) for y in range(h)]+[(w-1,y) for y in range(h)]:
        if mask.getpixel((x,y))==255: ImageDraw.floodfill(mask,(x,y),128)
    removed=mask.point(lambda v: 255 if v==128 else 0)
    frac=ImageStat.Stat(removed).mean[0]/255
    if not .08<frac<.70: return None
    alpha=ImageChops.multiply(im.getchannel('A'),ImageChops.invert(removed).filter(ImageFilter.GaussianBlur(.5)))
    im.putalpha(alpha); return im
made=skipped=existing=0
for f in sorted(src.glob('*.webp')):
    if f.name=='default-avatar.webp' or not re.fullmatch(r'[a-z0-9-]+\.webp',f.name):continue
    out=dst/f.name
    if out.exists():existing+=1;continue
    try:
        with Image.open(f) as im: result=cutout(im)
        if result is None:skipped+=1;continue
        result.save(out,'WEBP',quality=94,method=4);made+=1
    except Exception as err:print(f'{f.name}: {err}');skipped+=1
print(f'Created {made} display-only cutouts; existing {existing}; original portraits used for {skipped}. Originals unchanged.')

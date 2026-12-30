#!/usr/bin/env python3
"""Makes the files the viewers are measured with: photos, videos, sound and documents.

    python3 ci/view/samples.py DIR [name part]

Needs ffmpeg with x264, x265, SVT-AV1, vpx, jxl and webp, and Pillow. pillow-heif, py7zr,
python-docx, openpyxl, python-pptx and LibreOffice add the kinds they are for; without one
its files are left out, and the script says which. Nothing here is anyone's own file.
"""
import io, os, struct, subprocess, sys, zipfile, tarfile, wave, random, shutil, tempfile
from PIL import Image, ImageDraw, ImageFont, ImageOps

out = sys.argv[1]
part = sys.argv[2] if len(sys.argv) > 2 else ''
os.makedirs(out, exist_ok=True)
random.seed(7)
left = []


def sample(name):
    def deco(f):
        p = os.path.join(out, name)
        os.makedirs(os.path.dirname(p), exist_ok=True)
        if part in name and not os.path.exists(p):
            try:
                f(p)
                print(f'{os.path.getsize(p):>12,}  {name}')
            except Exception as e:
                left.append(f'{name}: {str(e).splitlines()[-1][:160] if str(e) else type(e).__name__}')
                if os.path.exists(p):
                    os.remove(p)
        return f
    return deco


def ff(*a, to):
    r = subprocess.run(['ffmpeg', '-hide_banner', '-loglevel', 'error', '-y', *map(str, a), to], capture_output=True, text=True)
    if r.returncode:
        raise RuntimeError(r.stderr or 'ffmpeg failed')


# ---- photos ----
_scene = {}


def scene(w, h):
    """A picture with detail, color, and a mark that shows which way is up."""
    if (w, h) not in _scene:
        with tempfile.TemporaryDirectory() as d:
            ff('-f', 'lavfi', '-i', f'mandelbrot=size={w}x{h}:start_scale=0.9:end_scale=0.4', '-frames:v', 1, to=d + '/m.png')
            im = Image.open(d + '/m.png').convert('RGB')
        g = Image.linear_gradient('L').resize((w, h))
        im = Image.composite(im, Image.merge('RGB', (g, ImageOps.invert(g), Image.new('L', (w, h), 120))), Image.new('L', (w, h), 190))
        d, s = ImageDraw.Draw(im), h // 12
        d.rectangle((s, s, 5 * s, 3 * s), fill=(200, 30, 30))
        d.text((s * 1.3, s * 1.2), 'TOP', fill='white', font=ImageFont.load_default(s * 1.3))
        _scene[w, h] = im
    return _scene[w, h].copy()


TURN = {1: None, 2: Image.Transpose.FLIP_LEFT_RIGHT, 3: Image.Transpose.ROTATE_180, 4: Image.Transpose.FLIP_TOP_BOTTOM,
        5: Image.Transpose.TRANSPOSE, 6: Image.Transpose.ROTATE_90, 7: Image.Transpose.TRANSVERSE, 8: Image.Transpose.ROTATE_270}


def exif(o):
    e = Image.Exif()
    e[0x0112], e[0x010F], e[0x0132] = o, 'Sample', '2026:06:01 10:00:00'
    return e.tobytes()


for o in range(1, 9):
    @sample(f'photos/exif-{o}.jpg')
    def _(p, o=o):
        im = scene(1600, 1200)
        (im if TURN[o] is None else im.transpose(TURN[o])).save(p, quality=90, exif=exif(o))


@sample('photos/camera-12mp.jpg')
def _(p): scene(4032, 3024).save(p, quality=95, exif=exif(1))
@sample('photos/progressive.jpg')
def _(p): scene(4032, 3024).save(p, quality=88, progressive=True)
@sample('photos/cmyk.jpg')
def _(p): scene(1200, 900).convert('CMYK').save(p, quality=90)
@sample('photos/gray.jpg')
def _(p): scene(1200, 900).convert('L').save(p, quality=90)


@sample('photos/wide-color.jpg')
def _(p):
    # Display P3: the profile is written here, so the file needs nothing from anywhere
    def s15(x): return struct.pack('>i', round(x * 65536))
    def xyz(*v): return b'XYZ \0\0\0\0' + b''.join(map(s15, v))
    curve = b'para\0\0\0\0' + struct.pack('>HH', 3, 0) + b''.join(map(s15, (2.4, 1 / 1.055, .055 / 1.055, 1 / 12.92, .04045)))
    text = lambda t: b'mluc\0\0\0\0' + struct.pack('>II2s2sII', 1, 12, b'en', b'US', len(t) * 2, 28) + t.encode('utf-16-be')
    tags = {b'desc': text('Display P3'), b'cprt': text('No copyright'), b'wtpt': xyz(.96420, 1, .82491), b'rXYZ': xyz(.51512, .24120, -.00105), b'gXYZ': xyz(.29198, .69225, .04189), b'bXYZ': xyz(.15710, .06657, .78407), b'rTRC': curve, b'gTRC': curve, b'bTRC': curve}
    table, data = b'', b''
    for k, v in tags.items():
        v += b'\0' * (-len(v) % 4)
        table += k + struct.pack('>II', 132 + 12 * len(tags) + len(data), len(v))
        data += v
    size = 132 + len(table) + len(data)
    head = struct.pack('>I4sI4s4s4s6H4s4sIIIQ', size, b'\0\0\0\0', 0x04000000, b'mntr', b'RGB ', b'XYZ ', 2026, 1, 1, 0, 0, 0, b'acsp', b'\0\0\0\0', 0, 0, 0, 0) + s15(.9642) + s15(1) + s15(.82491)
    im = scene(1600, 1200)
    ImageDraw.Draw(im).rectangle((900, 700, 1500, 1100), fill=(255, 0, 0))
    im.save(p, quality=92, icc_profile=head.ljust(128, b'\0') + struct.pack('>I', len(tags)) + table + data)


@sample('photos/panorama.jpg')
def _(p): scene(4000, 600).resize((16000, 2400), Image.Resampling.BICUBIC).save(p, quality=85)
@sample('photos/huge-100mp.jpg')
def _(p): scene(2912, 2184).resize((11648, 8736), Image.Resampling.BICUBIC).save(p, quality=85)
@sample('photos/huge-100mp.png')
def _(p): scene(2912, 2184).resize((11648, 8736), Image.Resampling.NEAREST).save(p, compress_level=1)
@sample('photos/broken-cut.jpg')
def _(p):
    b = io.BytesIO(); scene(4032, 3024).save(b, 'JPEG', quality=90)
    open(p, 'wb').write(b.getvalue()[:len(b.getvalue()) // 3])
@sample('photos/broken-noise.jpg')
def _(p): open(p, 'wb').write(b'\xff\xd8\xff\xe0' + random.randbytes(40000))
@sample('photos/bomb.png')
def _(p):  # says it is 60000 x 60000
    import zlib
    c = lambda k, d: struct.pack('>I', len(d)) + k + d + struct.pack('>I', zlib.crc32(k + d))
    open(p, 'wb').write(b'\x89PNG\r\n\x1a\n' + c(b'IHDR', struct.pack('>IIBBBBB', 60000, 60000, 8, 6, 0, 0, 0)) + c(b'IDAT', zlib.compress(b'\0' * 100000)) + c(b'IEND', b''))
@sample('photos/screen.png')
def _(p): scene(2560, 1440).save(p)
@sample('photos/see-through.png')
def _(p):
    im = Image.new('RGBA', (800, 600), (0, 0, 0, 0)); ImageDraw.Draw(im).ellipse((100, 100, 700, 500), fill=(30, 120, 220, 200)); im.save(p)
@sample('photos/16bit.png')
def _(p): ff('-f', 'lavfi', '-i', 'testsrc2=size=1200x900', '-frames:v', 1, '-pix_fmt', 'rgb48be', to=p)


def anim(p, **k):
    fs = []
    for i in range(12):
        im = scene(480, 360); ImageDraw.Draw(im).ellipse((30 * i + 40, 180, 30 * i + 100, 240), fill='yellow'); fs.append(im)
    fs[0].save(p, save_all=True, append_images=fs[1:], duration=80, loop=0, **k)


for n in ('moves.gif', 'moves.webp', 'moves.png', 'moves.avif'):
    sample('photos/' + n)(anim)


@sample('photos/still.webp')
def _(p): scene(2400, 1600).save(p, quality=85)
@sample('photos/still.avif')
def _(p): scene(2400, 1600).save(p, quality=70)
@sample('photos/still.jxl')
def _(p):
    b = tempfile.mktemp('.png'); scene(4032, 3024).save(b); ff('-i', b, '-c:v', 'libjxl', '-distance', 1.2, to=p); os.remove(b)
@sample('photos/still.bmp')
def _(p): scene(1600, 1200).save(p)
@sample('photos/still.ico')
def _(p): scene(256, 256).save(p, sizes=[(16, 16), (48, 48), (256, 256)])
@sample('photos/scan-lzw.tif')
def _(p): scene(2480, 1754).save(p, compression='tiff_lzw')
@sample('photos/scan-fax.tiff')
def _(p): scene(2480, 1754).convert('1').save(p, compression='group4')
@sample('photos/scan-jpeg.tif')
def _(p): scene(2480, 1754).save(p, compression='jpeg')
@sample('photos/drawing.svg')
def _(p): open(p, 'w').write('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 300"><rect width="400" height="300" fill="#dfe8f5"/><circle cx="200" cy="150" r="90" fill="#4a73bb"/><script>document.title="ran"</script><image href="https://example.com/outside.png" width="9" height="9"/></svg>')


@sample('photos/phone.heic')
def _(p):  # as a phone makes it: tiles, a small picture beside it, turned by the file
    import pillow_heif
    pillow_heif.from_pillow(scene(4032, 3024)).save(p, quality=70)
@sample('photos/phone-turned.heic')
def _(p):
    import pillow_heif
    im = scene(3024, 4032).transpose(TURN[6])
    pillow_heif.from_pillow(im).save(p, quality=70, exif=exif(6))
@sample('photos/live.heic')
def _(p):
    import pillow_heif
    pillow_heif.from_pillow(scene(4032, 3024)).save(p, quality=60)


@sample('photos/layers.psd')
def _(p):  # RLE, with the whole picture that every program writes at the end
    im = scene(1600, 1200)
    def row(b):
        o, i = bytearray(), 0
        while i < len(b):
            n = 1
            while n < 128 and i + n < len(b) and b[i + n] == b[i]: n += 1
            if n > 2: o += bytes((257 - n, b[i])); i += n
            else:
                k = min(128, len(b) - i); o += bytes((k - 1,)) + b[i:i + k]; i += k
        return bytes(o)
    rows = [row(c.crop((0, y, 1600, y + 1)).tobytes()) for c in im.split() for y in range(1200)]
    open(p, 'wb').write(b'8BPS' + struct.pack('>H6xHIIHH', 1, 3, 1200, 1600, 8, 3) + struct.pack('>III', 0, 0, 0) + struct.pack('>H', 1) + b''.join(struct.pack('>H', len(r)) for r in rows) + b''.join(rows))


def tiff(path, ifds, magic=42, start=b''):
    """ifds: [{tag: (type, values)}]; a value that is a list of dicts is sub-IFDs, bytes at 'data' tags are placed and pointed to."""
    body, at = bytearray(), 8 + len(start)
    def put(b):
        nonlocal body
        pos = at + len(body); body += b + b'\0' * (len(b) % 2); return pos
    fmt = {2: 's', 3: 'H', 4: 'I', 7: 's'}
    def ifd(d, nxt=0):
        es = b''
        for t in sorted(d):
            ty, v = d[t]
            if ty == 'data': ty, v = 4, [put(v)]
            if ty == 'sub': ty, v = 4, [ifd(x) for x in v]
            raw = v if isinstance(v, bytes) else struct.pack('<%d%s' % (len(v), fmt[ty]), *v)
            es += struct.pack('<HHI', t, ty, len(v)) + (raw.ljust(4, b'\0') if len(raw) <= 4 else struct.pack('<I', put(raw)))
        return put(struct.pack('<H', len(d)) + es + struct.pack('<I', nxt))
    nxt = 0
    for d in reversed(ifds): nxt = ifd(d, nxt)
    open(path, 'wb').write(struct.pack('<2sHI', b'II', magic, nxt) + start + body)


def jpg(w, h, q=88):
    b = io.BytesIO(); scene(w, h).save(b, 'JPEG', quality=q); return b.getvalue()


@sample('photos/raw.dng')
def _(p):
    small, full, sensor = scene(256, 192).tobytes(), jpg(4032, 3024), random.randbytes(1 << 20)
    tiff(p, [{254: (4, [1]), 256: (4, [256]), 257: (4, [192]), 258: (3, [8, 8, 8]), 259: (3, [1]), 262: (3, [2]), 271: (2, b'Sample\0'), 273: ('data', small), 274: (3, [1]), 277: (3, [3]), 278: (4, [192]), 279: (4, [len(small)]), 50706: (7, b'\1\4\0\0'),
              330: ('sub', [{254: (4, [0]), 256: (4, [1024]), 257: (4, [512]), 258: (3, [16]), 259: (3, [1]), 262: (3, [32803]), 273: ('data', sensor), 277: (3, [1]), 278: (4, [512]), 279: (4, [len(sensor)])},
                            {254: (4, [1]), 256: (4, [4032]), 257: (4, [3024]), 258: (3, [8, 8, 8]), 259: (3, [7]), 262: (3, [6]), 273: ('data', full), 277: (3, [3]), 278: (4, [3024]), 279: (4, [len(full)])}])}])
@sample('photos/raw.cr2')
def _(p):
    full, small = jpg(5472, 3648), jpg(160, 120)
    tiff(p, [{256: (3, [5472]), 257: (3, [3648]), 258: (3, [8, 8, 8]), 259: (3, [6]), 271: (2, b'Sample\0'), 273: ('data', full), 274: (3, [1]), 279: (4, [len(full)])}, {513: ('data', small), 514: (4, [len(small)])}])
@sample('photos/raw-turned.nef')
def _(p):
    b = io.BytesIO(); scene(3000, 4000).transpose(TURN[6]).save(b, 'JPEG', quality=88); full = b.getvalue()
    tiff(p, [{254: (4, [1]), 271: (2, b'Sample\0'), 274: (3, [6]), 330: ('sub', [{254: (4, [1]), 259: (3, [6]), 513: ('data', full), 514: (4, [len(full)])}])}])


# ---- videos ----
def src(secs=12, size='1280x720', rate=30, tone=440, more=()):
    return ['-f', 'lavfi', '-i', f'testsrc2=size={size}:rate={rate}:duration={secs}', '-f', 'lavfi', '-i', f'aevalsrc=.3*sin(2*PI*({tone}/2+40*mod(t\\,25))*t)*(.4+.6*gt(mod(t\\,1)\\,.5)):s=48000:d={secs}', *more]


H264 = ['-c:v', 'libx264', '-preset', 'veryfast', '-pix_fmt', 'yuv420p', '-g', 60]
HEVC = ['-c:v', 'libx265', '-preset', 'ultrafast', '-x265-params', 'log-level=error:keyint=60', '-tag:v', 'hvc1']
AAC, ST = ['-c:a', 'aac', '-b:a', '128k'], ['-ac', 2]


def video(name, *enc, secs=12, size='1280x720', rate=30, more=()):
    @sample('videos/' + name)
    def _(p): ff(*src(secs, size, rate, more=more), *enc, to=p)


video('h264-aac.mp4', *H264, *AAC, *ST, '-movflags', '+faststart')
video('h264-aac.mov', *H264, *AAC, *ST)
video('h264-index-last.mp4', *H264, *AAC, *ST, secs=120)
video('h264-1080p60.mp4', *H264, '-b:v', '12M', *AAC, *ST, '-movflags', '+faststart', size='1920x1080', rate=60)
video('h264-4k.mp4', *H264, '-b:v', '40M', *AAC, *ST, size='3840x2160', secs=8)
video('h264-10bit.mp4', '-c:v', 'libx264', '-preset', 'veryfast', '-pix_fmt', 'yuv420p10le', *AAC)
video('h264-pcm.mov', *H264, '-c:a', 'pcm_s16le', *ST)
video('h264-ac3.mp4', *H264, '-c:a', 'ac3', *ST)
video('h264-fragmented.mp4', *H264, *AAC, '-movflags', 'frag_keyframe+empty_moov')
video('hevc-8bit.mp4', *HEVC, '-pix_fmt', 'yuv420p', *AAC)
video('hevc-10bit.mov', *HEVC, '-pix_fmt', 'yuv420p10le', *AAC)
video('hevc-hdr10.mp4', '-c:v', 'libx265', '-preset', 'ultrafast', '-tag:v', 'hvc1', '-pix_fmt', 'yuv420p10le', '-color_primaries', 'bt2020', '-color_trc', 'smpte2084', '-colorspace', 'bt2020nc', '-x265-params', 'log-level=error:hdr10=1:repeat-headers=1:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc:master-display=G(13250,34500)B(7500,3000)R(34000,16000)WP(15635,16450)L(10000000,1):max-cll=1000,400', *AAC)
video('hevc-hlg.mov', '-c:v', 'libx265', '-preset', 'ultrafast', '-tag:v', 'hvc1', '-pix_fmt', 'yuv420p10le', '-color_primaries', 'bt2020', '-color_trc', 'arib-std-b67', '-colorspace', 'bt2020nc', '-x265-params', 'log-level=error', *AAC)
video('hevc-ac3.mkv', *HEVC, '-pix_fmt', 'yuv420p10le', '-c:a', 'ac3', '-ac', 6)
video('av1-opus.webm', '-c:v', 'libsvtav1', '-preset', 10, '-svtav1-params', 'keyint=60', '-c:a', 'libopus')
video('av1-aac.mp4', '-c:v', 'libsvtav1', '-preset', 10, *AAC)
video('vp9-opus.webm', '-c:v', 'libvpx-vp9', '-deadline', 'realtime', '-cpu-used', 8, '-b:v', '2M', '-c:a', 'libopus')
video('vp8-vorbis.webm', '-c:v', 'libvpx', '-deadline', 'realtime', '-cpu-used', 8, '-b:v', '2M', '-c:a', 'libvorbis')
video('h264-aac.mkv', *H264, *AAC, *ST)
video('h264-eac3.mkv', *H264, '-c:a', 'eac3', '-ac', 6)
video('h264-dts.mkv', *H264, '-c:a', 'dca', '-strict', -2, *ST)
video('h264-flac.mkv', *H264, '-c:a', 'flac')
video('h264-opus.mkv', *H264, '-c:a', 'libopus')
video('h264-mp3.avi', *H264, '-bf', 0, '-c:a', 'libmp3lame', *ST)
video('camera.mts', *H264, '-c:a', 'ac3', *ST, '-f', 'mpegts', '-mpegts_m2ts_mode', 1, size='1920x1080')
video('tv.ts', *H264, *AAC, *ST, secs=60)
video('tv-mpeg2.ts', '-c:v', 'mpeg2video', '-b:v', '5M', '-c:a', 'mp2')
video('dvd.mpg', '-c:v', 'mpeg2video', '-b:v', '5M', '-c:a', 'mp2', size='720x576', rate=25)
video('old-divx.avi', '-c:v', 'mpeg4', '-vtag', 'DIVX', '-b:v', '1500k', '-c:a', 'libmp3lame', *ST, size='640x480')
video('old-camera-mjpeg.avi', '-c:v', 'mjpeg', '-q:v', 4, '-pix_fmt', 'yuvj420p', '-c:a', 'pcm_s16le', size='640x480')
video('cut-prores.mov', '-c:v', 'prores_ks', '-profile:v', 1, '-c:a', 'pcm_s16le', secs=4)
video('windows.wmv', '-c:v', 'wmv2', '-b:v', '2M', '-c:a', 'wmav2', size='640x480')
video('flash.flv', *H264, *AAC, '-ar', 44100, *ST)
video('phone.3gp', *H264, '-profile:v', 'baseline', *AAC, *ST, size='640x480')
video('phone-h263.3gp', '-c:v', 'h263', *AAC, size='352x288')


@sample('videos/turned.mp4')
def _(p):
    t = tempfile.mktemp('.mp4'); ff(*src(8), *H264, *AAC, to=t); ff('-display_rotation', 90, '-i', t, '-c', 'copy', to=p); os.remove(t)


SRT = ''.join(f'{i + 1}\n00:00:{i * 2:02d},000 --> 00:00:{i * 2 + 1:02d},800\nLine {i + 1} {{}}\n\n' for i in range(6))


@sample('videos/film.mkv')
def _(p):  # two sound tracks, two languages of text
    d = tempfile.mkdtemp()
    for l, w in (('en', 'in <i>English</i>'), ('de', 'auf Deutsch, für alle')): open(f'{d}/{l}.srt', 'w').write(SRT.replace('{}', w))
    ff(*src(60, more=['-f', 'lavfi', '-i', 'sine=frequency=880:sample_rate=48000:duration=60', '-i', d + '/en.srt', '-i', d + '/de.srt']), '-map', 0, '-map', 1, '-map', 2, '-map', 3, '-map', 4, *H264, '-c:a:0', 'ac3', '-ac:a:0', 6, '-c:a:1', 'aac', '-c:s', 'srt',
       '-metadata:s:a:0', 'language=eng', '-metadata:s:a:1', 'language=ger', '-metadata:s:a:1', 'title=Commentary', '-metadata:s:s:0', 'language=eng', '-metadata:s:s:1', 'language=ger', to=p)
@sample('videos/two-sounds.mp4')
def _(p): ff(*src(20, more=['-f', 'lavfi', '-i', 'sine=frequency=880:duration=20']), '-map', 0, '-map', 1, '-map', 2, *H264, *AAC, '-metadata:s:a:0', 'language=eng', '-metadata:s:a:1', 'language=ger', to=p)
@sample('videos/beside.mp4')
def _(p):
    ff(*src(12), *H264, *AAC, to=p); open(p[:-4] + '.en.srt', 'w').write(SRT.replace('{}', 'from the file beside it'))
@sample('videos/hours.mkv')
def _(p):  # three hours, made by repeating a minute
    t = tempfile.mktemp('.mkv'); ff(*src(60, '1280x720', 24), *H264, '-b:v', '2500k', '-c:a', 'ac3', to=t); ff('-stream_loop', 179, '-i', t, '-c', 'copy', to=p); os.remove(t)
@sample('videos/hours.mp4')
def _(p):
    t = tempfile.mktemp('.mp4'); ff(*src(60, '1280x720', 24), *H264, '-b:v', '2500k', *AAC, to=t); ff('-stream_loop', 179, '-i', t, '-c', 'copy', to=p); os.remove(t)
@sample('videos/live.mov')
def _(p): ff(*src(3, '1440x1080'), *HEVC, '-pix_fmt', 'yuv420p', *AAC, to=p)
def cut(name, of, share):
    @sample('videos/' + name)
    def _(p):
        b = open(os.path.join(out, 'videos', of), 'rb').read(); open(p, 'wb').write(b[:int(len(b) * share)])
cut('broken-cut.mp4', 'h264-index-last.mp4', .5)
cut('broken-cut-late.mp4', 'h264-aac.mp4', .5)
cut('broken-cut.mkv', 'h264-aac.mkv', .5)
@sample('videos/broken-empty.mp4')
def _(p): open(p, 'w').close()


# ---- sound ----
def sound(name, *enc, cover=False):
    @sample('sound/' + name)
    def _(p):
        a = ['-f', 'lavfi', '-i', 'sine=frequency=330:beep_factor=4:sample_rate=44100:duration=40']
        if cover:
            c = tempfile.mktemp('.jpg'); scene(600, 600).save(c)
            ff(*a, '-i', c, '-map', 0, '-map', 1, '-c:v', 'copy', '-disposition:v', 'attached_pic', *enc, to=p); os.remove(c)
        else: ff(*a, *enc, to=p)
META = ['-metadata', 'title=Morning', '-metadata', 'artist=Sample Artist', '-metadata', 'album=Samples']
sound('cover.mp3', '-c:a', 'libmp3lame', *ST, '-id3v2_version', 3, *META, cover=True)
sound('cover.m4a', *AAC, *ST, *META, cover=True)
sound('cover.flac', '-c:a', 'flac', *META, cover=True)
sound('lossless-alac.m4a', '-c:a', 'alac', *ST, *META)
sound('lossless-alac-24.m4a', '-c:a', 'alac', '-sample_fmt', 's32p', *ST)
sound('vorbis.ogg', '-c:a', 'libvorbis', *META)
sound('voice.opus', '-c:a', 'libopus', *META)
sound('plain.wav', *ST)
sound('24bit.wav', '-c:a', 'pcm_s24le')
sound('float.wav', '-c:a', 'pcm_f32le')
sound('plain.aiff', *ST)
sound('24bit.aif', '-c:a', 'pcm_s24be')
sound('windows.wma', '-c:a', 'wmav2')
sound('voice.amr', '-ar', 8000, '-ac', 1, '-c:a', 'libopencore_amrnb')
sound('film.ac3', '-c:a', 'ac3')
sound('stream.aac', *AAC)


# ---- documents ----
WORDS = 'The garden lies behind the house and gets the sun until late in the evening. We planted beans, squash and a row of late apples there. '


@sample('documents/plan.docx')
def _(p):
    import docx
    d = docx.Document(); d.add_heading('Garden plan', 0)
    pic = tempfile.mktemp('.jpg'); scene(800, 600).save(pic)
    for i in range(6):
        d.add_heading(f'Bed {i + 1}', 1); q = d.add_paragraph(WORDS * 3); q.add_run('Water it daily. ').bold = True; q.add_run('Not at noon.').italic = True
        d.add_paragraph('Beans', style='List Bullet'); d.add_paragraph('Squash', style='List Bullet')
    d.add_picture(pic, width=docx.shared.Inches(4)); os.remove(pic)
    t = d.add_table(3, 3)
    for r in range(3):
        for c in range(3): t.cell(r, c).text = f'{"ABC"[c]}{r + 1}'
    d.save(p)
@sample('documents/costs.xlsx')
def _(p):
    import openpyxl, datetime
    w = openpyxl.Workbook(); s = w.active; s.title = 'Costs'; s.append(['Date', 'What', 'Amount', 'Share'])
    for i in range(3000):
        s.append([datetime.date(2026, 1, 1) + datetime.timedelta(days=i % 300), f'Item {i}', round(i * 1.37, 2), .25])
        s.cell(s.max_row, 3).number_format = '#,##0.00'; s.cell(s.max_row, 4).number_format = '0%'
    w.create_sheet('Notes').append(['Nothing yet']); w.save(p)
@sample('documents/talk.pptx')
def _(p):
    import pptx
    d = pptx.Presentation(); pic = tempfile.mktemp('.jpg'); scene(1200, 900).save(pic)
    for i in range(5):
        s = d.slides.add_slide(d.slide_layouts[1]); s.shapes.title.text = f'Part {i + 1}'; s.placeholders[1].text = 'First point\nSecond point\n' + WORDS
    s = d.slides.add_slide(d.slide_layouts[6]); s.shapes.add_picture(pic, 0, 0, d.slide_width); d.save(p); os.remove(pic)


def office(name, of):
    @sample('documents/' + name)
    def _(p):
        d = tempfile.mkdtemp(); e = name.rsplit('.', 1)[1]
        subprocess.run(['soffice', '--headless', '--convert-to', e, '--outdir', d, os.path.join(out, 'documents', of)], check=True, capture_output=True, timeout=180)
        shutil.move(os.path.join(d, of.rsplit('.', 1)[0] + '.' + e), p)
office('plan.pdf', 'plan.docx')
office('plan.odt', 'plan.docx')
office('plan.rtf', 'plan.docx')
office('plan.doc', 'plan.docx')
office('costs.ods', 'costs.xlsx')
office('costs.xls', 'costs.xlsx')
office('talk.odp', 'talk.pptx')


@sample('documents/scan-large.pdf')
def _(p): pages = [scene(1700, 2200) for _ in range(60)]; pages[0].save(p, save_all=True, append_images=pages[1:], resolution=200)
@sample('documents/locked.pdf')
def _(p):
    from pypdf import PdfReader, PdfWriter
    w = PdfWriter(clone_from=PdfReader(os.path.join(out, 'documents/plan.pdf'))); w.encrypt('garden'); w.write(p)


def zipped(p, files, stored=()):
    with zipfile.ZipFile(p, 'w', zipfile.ZIP_DEFLATED) as z:
        for k in stored: z.writestr(k, files.pop(k), zipfile.ZIP_STORED)
        for k, v in files.items(): z.writestr(k, v)


@sample('documents/book.epub')
def _(p):
    x = lambda t, b: f'<?xml version="1.0"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>{t}</title><script>document.title="ran"</script><style>p{{color:red}}</style></head><body><h1>{t}</h1>{b}</body></html>'
    f = {'mimetype': 'application/epub+zip', 'META-INF/container.xml': '<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="OEBPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>',
         'OEBPS/book.opf': '<package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>The Garden</dc:title><dc:creator>A. Sample</dc:creator></metadata><manifest><item id="cover" href="cover.jpg" media-type="image/jpeg" properties="cover-image"/>' + ''.join(f'<item id="c{i}" href="c{i}.xhtml" media-type="application/xhtml+xml"/>' for i in range(1, 9)) + '</manifest><spine>' + ''.join(f'<itemref idref="c{i}"/>' for i in range(1, 9)) + '</spine></package>',
         'OEBPS/cover.jpg': jpg(600, 900)}
    for i in range(1, 9): f[f'OEBPS/c{i}.xhtml'] = x(f'Chapter {i}', f'<p>{WORDS * 5}</p><p onclick="x()">It was <em>quiet</em> and <strong>warm</strong>.</p><img src="cover.jpg" alt="The garden"/><img src="https://example.com/outside.png"/>' + f'<p>{WORDS * 9}</p>' * 6)
    zipped(p, f, ['mimetype'])
for n, prev in (('letter.pages', 'preview.jpg'), ('sums.numbers', 'preview.jpg'), ('talk.key', 'preview.jpg')):
    @sample('documents/' + n)
    def _(p, prev=prev): zipped(p, {prev: jpg(1200, 1600), 'preview-micro.jpg': jpg(60, 80), 'Index/Document.iwa': b'\0' * 100})
@sample('documents/readme.md')
def _(p): open(p, 'w').write('# Garden\n\nA list of what grows **where**, and *when*.\n\n- Beans\n- Squash\n  - Yellow\n\n1. Dig\n2. Plant\n\n> Water it daily.\n\n```js\nconst a = 1; // a note\n```\n\n| Bed | What |\n|---|---|\n| 1 | Beans |\n\n[A page](https://example.com) and [a trap](javascript:alert(1)) <script>document.title="ran"</script> ![pic](https://example.com/outside.png)\n\n' + (WORDS + '\n\n') * 20)
@sample('documents/table.csv')
def _(p): open(p, 'w').write('Date,What,Amount\n' + ''.join(f'2026-01-{i % 28 + 1:02d},"Item {i}, large",{i * 1.5}\n' for i in range(5000)))
@sample('documents/table-semicolon.csv')
def _(p): open(p, 'wb').write(('Datum;Was;Betrag\n' + ''.join(f'0{i % 9 + 1}.01.2026;Größe {i};{i},50\n' for i in range(50))).encode('latin-1'))
@sample('documents/utf16.txt')
def _(p): open(p, 'w', encoding='utf-16').write('Zürich, Kraków, 東京\n' + WORDS * 20)
@sample('documents/latin1.txt')
def _(p): open(p, 'wb').write(('Größe, Café, Málaga\n' + WORDS * 20).encode('latin-1'))
@sample('documents/utf8.txt')
def _(p): open(p, 'w').write('Zürich, Kraków, 東京 🙂\n' + WORDS * 20)
@sample('documents/large.log')
def _(p):
    with open(p, 'w') as f:
        for i in range(2_100_000): f.write(f'2026-06-01T10:{i // 60 % 60:02d}:{i % 60:02d} INFO request {i} answered in {i % 91} ms, all of it from the cache\n')
@sample('documents/program.py')
def _(p): shutil.copy(__file__, p)
@sample('documents/page.html')
def _(p): open(p, 'w').write('<h1>Hello</h1><script>document.title="ran"</script><img src="https://example.com/outside.png">')
@sample('documents/settings.json')
def _(p): open(p, 'w').write('{"name": "garden", "beds": [1, 2, 3], "sun": true}\n')
@sample('documents/no-ending')
def _(p): open(p, 'w').write('Text in a file whose name says nothing.\n')
@sample('documents/typeface.ttf')
def _(p): shutil.copy('/usr/share/fonts/truetype/dejavu/DejaVuSerif-Bold.ttf', p)
@sample('documents/typeface.otf')
def _(p): shutil.copy('/usr/share/fonts/opentype/inter/InterDisplay-MediumItalic.otf', p)


FILES = {'garden/readme.txt': b'Hello\n', 'garden/pictures/one.jpg': b'x' * 5000, 'garden/pictures/tw\xc3\xb6.jpg'.encode('latin-1').decode('utf-8'): b'y' * 900, 'notes.txt': b'n' * 100}
@sample('archives/things.zip')
def _(p): zipped(p, dict(FILES))
@sample('archives/many.zip')
def _(p): zipped(p, {f'd{i // 500}/f{i}.txt': str(i) for i in range(20000)})
def tar(p, mode):
    with tarfile.open(p, mode) as t:
        for k, v in FILES.items(): i = tarfile.TarInfo(k); i.size = len(v); i.mtime = 1780000000; t.addfile(i, io.BytesIO(v))
@sample('archives/things.tar')
def _(p): tar(p, 'w')
@sample('archives/things.tar.gz')
def _(p): tar(p, 'w:gz')
@sample('archives/things.tgz')
def _(p): tar(p, 'w:gz')
@sample('archives/things.tar.xz')
def _(p): tar(p, 'w:xz')
@sample('archives/things.tar.bz2')
def _(p): tar(p, 'w:bz2')
@sample('archives/things.7z')
def _(p):
    import py7zr
    with py7zr.SevenZipFile(p, 'w') as z:
        for k, v in FILES.items(): z.writestr(v, k)
@sample('archives/things.rar')
def _(p):  # RAR 5, stored: what is in it is packed as it is
    import zlib
    def v(n):
        o = b''
        while True:
            o += bytes((n & 127 | (128 if n > 127 else 0),)); n >>= 7
            if not n: return o
    def head(b): b = v(len(b)) + b; return struct.pack('<I', zlib.crc32(b)) + b
    o = b'Rar!\x1a\x07\x01\0' + head(v(1) + v(0) + v(0))
    for k, d in FILES.items():
        n = k.encode(); o += head(v(2) + v(2) + v(len(d)) + v(4) + v(len(d)) + v(0x20) + struct.pack('<I', zlib.crc32(d)) + v(0) + v(1) + v(len(n)) + n) + d
    open(p, 'wb').write(o + head(v(5) + v(0) + v(0)))


# ---- 3D ----
def cube(): # a stepped pyramid: enough sides to see light on
    t = []
    for k in range(8):
        a, b, z, y = k * 5, 100 - k * 5, k * 6, k * 6 + 6
        q = lambda *c: t.extend([(c[0], c[1], c[2]), (c[0], c[2], c[3])])
        q((a, a, y), (b, a, y), (b, b, y), (a, b, y)); q((a, b, z), (b, b, z), (b, a, z), (a, a, z))
        for (x1, y1), (x2, y2) in (((a, a), (b, a)), ((b, a), (b, b)), ((b, b), (a, b)), ((a, b), (a, a))): q((x1, y1, z), (x2, y2, z), (x2, y2, y), (x1, y1, y))
    return t
@sample('3d/part.stl')
def _(p):
    t = cube(); open(p, 'wb').write(b'sample'.ljust(80, b'\0') + struct.pack('<I', len(t)) + b''.join(struct.pack('<12fH', 0, 0, 0, *a, *b, *c, 0) for a, b, c in t))
@sample('3d/part-text.stl')
def _(p): open(p, 'w').write('solid part\n' + ''.join('facet normal 0 0 0\nouter loop\n' + ''.join('vertex %g %g %g\n' % v for v in f) + 'endloop\nendfacet\n' for f in cube()) + 'endsolid\n')
@sample('3d/part.obj')
def _(p):
    t = cube(); open(p, 'w').write(''.join('v %g %g %g\n' % v for f in t for v in f) + ''.join(f'f {i * 3 + 1} {i * 3 + 2} {i * 3 + 3}\n' for i in range(len(t))))
@sample('3d/part.3mf')
def _(p):
    t = cube()
    zipped(p, {'3D/3dmodel.model': '<?xml version="1.0"?><model unit="millimeter" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02"><resources><object id="1" type="model"><mesh><vertices>' + ''.join('<vertex x="%g" y="%g" z="%g"/>' % v for f in t for v in f) + '</vertices><triangles>' + ''.join(f'<triangle v1="{i * 3}" v2="{i * 3 + 1}" v3="{i * 3 + 2}"/>' for i in range(len(t))) + '</triangles></mesh></object></resources><build><item objectid="1"/></build></model>',
               '[Content_Types].xml': '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>'})

for l in left: print('left out  ' + l)

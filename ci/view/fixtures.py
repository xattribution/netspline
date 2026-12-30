#!/usr/bin/env python3
"""Makes the small files the tests of internal/media, internal/picture, internal/paper and the
viewers use (their testdata folders). They are checked in, so this only runs when one is added.

    python3 ci/view/fixtures.py            needs what samples.py needs
"""
import os, shutil, sys, tempfile
here = os.path.dirname(os.path.abspath(__file__))
root = os.path.join(here, '..', '..', 'internal')
tmp = tempfile.mkdtemp()
code = open(os.path.join(here, 'samples.py')).read()
# the same recipes, but smaller
for a, b in (("secs=12, size='1280x720', rate=30", "secs=9, size='160x90', rate=10"), ("'-g', 60]", "'-g', 20, '-crf', 34]"), ("keyint=60", "keyint=20:crf=34"), ("'128k'", "'32k'"), ("src(60, more", "src(9, '160x90', 10, more"), ("duration=60", "duration=9"), ("size='1920x1080')", "size='160x90')"), ("size='640x480')", "size='160x120')"), ("'1500k'", "'60k'"), ("'2M'", "'60k'"),
             ("(4032, 3024)", "(400, 300)"), ("(3024, 4032)", "(300, 400)"), ("(1600, 1200)", "(320, 240)"), ("1600", "320"), ("1200", "240"), ("(2480, 1754)", "(320, 226)"), ("duration=40", "duration=3"), ("1 << 20", "1 << 12"), ("range(3000)", "range(30)"), ("range(20000)", "range(300)"), ("256: (4, [4032]), 257: (4, [3024])", "256: (4, [400]), 257: (4, [300])"), ("278: (4, [3024])", "278: (4, [300])"), ("(900, 700, 1500, 1100)", "(180, 140, 300, 220)")):
    code = code.replace(a, b)
want = {'media': 'videos/film.mkv videos/camera.mts videos/old-divx.avi videos/h264-mp3.avi videos/hevc-10bit.mov videos/vp9-opus.webm videos/flash.flv videos/h264-aac.mp4 sound/lossless-alac.m4a sound/film.ac3 sound/cover.mp3 sound/cover.flac sound/cover.m4a'.split(),
        'picture': ['photos/exif-%d.jpg' % i for i in range(1, 9)] + 'photos/phone-turned.heic photos/still.jxl photos/layers.psd photos/scan-jpeg.tif photos/moves.webp photos/raw.dng photos/wide-color.jpg photos/bomb.png 3d/part.stl 3d/part.3mf'.split(),
        'paper': 'documents/plan.docx documents/plan.odt documents/plan.rtf documents/costs.xlsx documents/costs.ods documents/talk.pptx documents/book.epub documents/readme.md archives/things.zip archives/things.7z archives/things.rar archives/things.tar.xz archives/things.tgz'.split()}
for k, names in want.items():
    d = os.path.join(root, k, 'testdata')
    os.makedirs(d, exist_ok=True)
    for n in names:
        to = os.path.join(d, os.path.basename(n))
        if not os.path.exists(to):
            sys.argv = ['samples.py', tmp, n]
            for need in ('documents/plan.docx', 'documents/costs.xlsx') if n.startswith('documents') else ():
                sys.argv[2] = need; exec(compile(code, 'samples.py', 'exec'), {'__file__': __file__, '__name__': 'x'})
            sys.argv[2] = n
            exec(compile(code, 'samples.py', 'exec'), {'__file__': __file__, '__name__': 'x'})
            shutil.copy(os.path.join(tmp, n), to)
shutil.rmtree(tmp)

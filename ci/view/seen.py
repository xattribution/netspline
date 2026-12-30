# Compares what an app showed of each file with what it has to: apple/see.sh and the test on
# Android's emulator (SeeTest) print one line for each.
#   python3 ci/view/seen.py SAID mac|"iPhone 18 Pro"|android
import re, sys
said, on = sys.argv[1:]
on = on if on in ('mac', 'android') else 'phone'
WAYS = {'photo': r'photo|quick look|picture', 'film': r'plays \d', 'sound': r'plays sound', 'paper': r'quick look|page|text|pdf', 'no': r'says|card|handed', 'any': r'.'}
want = {}
for n in 'exif-6.jpg phone-turned.heic still.jxl layers.psd scan-jpeg.tif moves.webp raw.dng wide-color.jpg'.split(): want[n] = 'photo'
for n in 'film.mkv camera.mts h264-mp3.avi hevc-10bit.mov flash.flv h264-aac.mp4'.split(): want[n] = 'film'
for n in 'cover.flac cover.m4a cover.mp3 film.ac3 lossless-alac.m4a'.split(): want[n] = 'sound'
for n in 'book.epub costs.ods costs.xlsx plan.docx plan.odt plan.rtf talk.pptx readme.md things.7z things.rar things.tar.xz things.tgz things.zip'.split(): want[n] = 'paper'
want['bomb.png'] = 'no'
if on == 'android': want['hevc-10bit.mov'] = 'any'; want['bomb.png'] = 'any' # an emulator has no decoder for ten bits, and Android makes an empty picture of the bomb
got = {}
for l in open(said, errors='replace'):
    m = re.match(r'.*SEE ([^|]+) \| ([^|]+) \| ([^|]+) \|', l)
    if m: got[m[1].split('/')[-1]] = m[3].strip()
bad = [f'{n}: {got.get(n, "not opened")}' for n, w in want.items() if not re.match(WAYS[w], got.get(n, ''))]
bad += [f'{n}: {g}' for n, g in got.items() if g == 'nothing' or 'no sound' in g and not re.search('broken|hurt|cut', n) or 'silent' in g and n in want]
print(f'{len(got)} files, {len(bad)} not as they should be')
sys.exit('\n'.join(bad) if bad else 0)

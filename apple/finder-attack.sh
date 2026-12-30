#!/bin/bash
# Tries to lose data in Netspline under Locations in Finder: programs are killed in the middle,
# the connection hangs and breaks, both sides change the same things, names are odd, someone
# else on this Mac asks for the files. Like finder-test.sh, only for a Mac nobody needs.
#   apple/finder-attack.sh [folder for pictures and logs] [part ...]     parts: over kill quit clash names person
# Each part takes about 10 minutes, and CI doesn't run it.
MOST=${MOST:-3000}
PARTS=" ${*:2} "; [ "$PARTS" != "  " ] || PARTS=" over kill quit clash names person "
part() { case "$PARTS" in *" $1 "*) say "---------- $1";; *) return 1;; esac; }
before() { # what the script does before the drive goes on
  case "$PARTS" in *" over "*) ;; *) return;; esac
  say "the drive this Mac had before, a folder, with changes nobody has"
  again NETSPLINE_FOLDER_DRIVE
  app POST /api/app/drive '{"on":true}'; echo
  local O; O=$(drive path); say "at $O, kind '$(drive kind)'"
  until_ 40 "the folder has the devices" test -f "$O/Studio/Drawings/Here.txt"
  cat "$O/Studio/Drawings/Here.txt" > /dev/null
  app GET /api/app/state > /dev/null
  studio off; until_ 90 "Studio is off" awaynow
  for i in $(seq 60); do echo "from the old drive $i" > "$O/Studio/Drawings/old $i.txt"; done
  mkdir "$O/Studio/Drawings/Old folder" 2> /dev/null; echo inside > "$O/Studio/Drawings/Old folder/in.txt" 2> /dev/null || say "       (no new folder while it is off)"
  head -c 104857600 /dev/urandom > "$WORK/old.bin"; cp "$WORK/old.bin" "$O/Studio/Drawings/old.bin"
  echo 'here, in the old drive' > "$O/Studio/Drawings/Here.txt"
  sleep 4; say "in its outbox: $(app GET /api/app/drive/outbox | python3 -c 'import json,sys; print(len(json.load(sys.stdin)))')"
  echo 'on Studio, meanwhile' > "$D/data2/Drawings/Here.txt"
  pkill -9 -f "$APP/Contents/MacOS"; sleep 2; ls "$ST/drive/outbox" | wc -l
  again
}
again() { # starts the app anew, with one more variable
  osascript -e "tell application id \"$ID\" to quit" > /dev/null 2>&1; sleep 3; pkill -9 -f "$APP/Contents/MacOS" 2> /dev/null; sleep 1
  launchctl unsetenv NETSPLINE_FOLDER_DRIVE; [ -z "${1:-}" ] || launchctl setenv "$1" 1
  t 30 open "$APP"; until_ 60 "the app runs" session
}
awaynow() { app GET /api/app/state | python3 -c 'import json,sys; sys.exit(any(d["name"]=="Studio" and d["online"] for d in json.load(sys.stdin)["devices"]))'; }
. "$(dirname "$0")/finder-lib.sh"

F="$R/Atlas/Family" OF="$D/data/Family" W="$R/Studio/Drawings" OW="$D/data2/Drawings"
gone() { [ ! -e "$1" ]; }
alike() { local d; d=$(t 120 diff -r -x '.burrow-*' -x '*\\*' "$1" "$2" 2>&1) && [ -z "$d" ]; } # names with a backslash aren't shown here; it says a file and a folder are different, and that all is well
quiet() { [ "$(drive pending)" = 0 ] && sleep 2 && [ "$(drive pending)" = 0 ]; }
there() { grep -rqF -- "$1" "$2"; }
program() { pgrep -f "$APP/Contents/MacOS/netspline-node" | head -1; }
crash() { pkill -9 -f "$APP/Contents/MacOS"; sleep 1; }
back() { t 30 open "$APP"; until_ 60 "the app runs again" session; }
atlas() { # the server goes away and comes back
  if [ "$1" = off ]; then kill -9 "$(sed -n 1p "$D/pid")"; sleep 1; return; fi
  NETSPLINE_ADDR=127.0.0.1:48823 NETSPLINE_PUBLIC_ADDR=127.0.0.1:48824 NETSPLINE_DATA="$D/data" NETSPLINE_DROP="$D/drop" NETSPLINE_STATE="$D/state" \
    NETSPLINE_TLS_CERT="$D/cert.pem" NETSPLINE_TLS_KEY="$D/key.pem" NETSPLINE_SERVE_CONNECT=https://localhost:48824 NETSPLINE_NAME=Atlas \
    NETSPLINE_LAN_URL=https://127.0.0.1:48823 NETSPLINE_CONNECT_GOOGLE_CLIENT_ID=nobody NETSPLINE_CONNECT_GOOGLE_CLIENT_SECRET=nothing NETSPLINE_CONNECT_STUN_ADDR=127.0.0.1:0 nohup "$HERE/build/netspline" >> "$D/log" 2>&1 &
  sed -i '' "1s/.*/$!/" "$D/pid"
}
onway() { find "$D/data" -name '.burrow-part-*' -size +"${1:-200000}" | grep -q .; } # so many blocks of 512 bytes are over there
slow() { # the way to the server and the other device is one of 40 MB/s, or full speed again
  if [ "$1" = off ]; then sudo pfctl -q -F all -d; sudo dnctl -q flush; return; fi
  sudo dnctl pipe 1 config bw 320Mbit/s; echo 'dummynet in quick proto tcp from any to any port { 48823 48824 48825 48826 } pipe 1' | sudo pfctl -q -ef -
}
tell() { # what each part of it knows, when something doesn't arrive
  curl -sSk -b "$D/cookies" "$S/api/changes?limit=6" | head -c 900; echo; tail -4 "$HOME/Library/Caches/Netspline/netspline.log"; tail -3 "$D/log"
  python3 - "$HOME/Library/Containers/$ID.files/Data/Library/Application Support/access.json" <<'X'
import json, ssl, sys, urllib.request
a = json.load(open(sys.argv[1])); c = ssl._create_unverified_context()
def get(p): return json.load(urllib.request.urlopen(urllib.request.Request(a["address"] + p, headers={"Authorization": "Bearer " + a["secret"]}), context=c))
for i in get("all")["items"][-12:]: print(i["id"], i["parent"], ascii(i["name"]), i.get("version"), i["mtime"])
print(get("anchor"))
X
}
one() { [ "$(ls "$2" | grep -c "$1")" = 1 ]; } # PATTERN FOLDER
t 20 ls "$F" "$W" > /dev/null

if part over; then
  studio on
  until_ 200 "the big file of the old drive is over there" same "$WORK/old.bin" "$OW/old.bin"
  all60() { for i in $(seq 60); do [ "$(cat "$OW/old $i.txt")" = "from the old drive $i" ] || return 1; done; }
  until_ 100 "all 60 small ones" all60
  until_ 60 "the change to a file that was changed there" there 'here, in the old drive' "$OW"
  check "and theirs is still there" there 'on Studio, meanwhile' "$OW"; ls "$OW" | grep -v 'old [0-9]'
  until_ 90 "the old drive's folder is gone" gone "$ST/drive"
  until_ 90 "Finder shows the same" alike "$W" "$OW"
  mount | grep -i netspline && bad "the old drive is still mounted"
fi

if part kill; then
  head -c 1073741824 /dev/urandom > "$WORK/up.bin"; slow on
  say "the program is killed while 1 GB is on its way"
  t 60 cp "$WORK/up.bin" "$F/up1.bin"; until_ 60 "it is being sent" onway; P=$(program); kill -9 "$P"
  other() { local n; n=$(program); [ -n "$n" ] && [ "$n" != "$P" ]; }
  until_ 20 "the app starts it again" other; until_ 30 "it answers" session
  until_ 300 "the 1 GB arrives" same "$WORK/up.bin" "$OF/up1.bin"; check "once" one up1 "$OF"
  say "the app and the program are killed"
  t 60 cp "$WORK/up.bin" "$F/up2.bin"; until_ 60 "it is being sent" onway; crash; sleep 5; back
  until_ 300 "the 1 GB arrives" same "$WORK/up.bin" "$OF/up2.bin"; check "once" one up2 "$OF"
  say "the extension and the system's own part are killed"
  t 60 cp "$WORK/up.bin" "$F/up3.bin"; until_ 60 "it is being sent" onway; pkill -9 NetsplineFiles; sleep 3; killall -9 fileproviderd; sleep 5
  until_ 400 "the 1 GB arrives" same "$WORK/up.bin" "$OF/up3.bin"; check "once" one up3 "$OF"
  say "the server is killed, and comes back after 20 s"
  t 60 cp "$WORK/up.bin" "$F/up4.bin"; until_ 60 "it is being sent" onway; atlas off; sleep 20; atlas on
  until_ 400 "the 1 GB arrives" same "$WORK/up.bin" "$OF/up4.bin"; check "once" one up4 "$OF"
  say "the network swallows everything for 60 s"
  t 60 cp "$WORK/up.bin" "$F/up5.bin"; until_ 60 "it is being sent" onway
  echo 'block drop quick proto { tcp udp } from any to any port { 48823 48824 48825 48826 }' | sudo pfctl -q -ef - 2>> "$OUT/errors"; sleep 60; slow on 2>> "$OUT/errors"
  until_ 500 "the 1 GB arrives" same "$WORK/up.bin" "$OF/up5.bin"; check "once" one up5 "$OF"
  rm -f "$F"/up[1-5].bin; sleep 3

  say "the program is killed while 1 GB is fetched"
  (t 120 cat "$F/film.bin" > "$WORK/half" 2>> "$OUT/errors") & sleep 1; kill -9 "$(program)"; wait $!; say "       what was reading got $(stat -f %z "$WORK/half") bytes"
  [ ! -s "$WORK/half" ] || check "and none of them is wrong" cmp -n "$(stat -f %z "$WORK/half")" "$WORK/half" "$OF/film.bin"
  until_ 200 "it can be fetched" same "$F/film.bin" "$OF/film.bin"; rm -f "$WORK/half"; slow off 2>> "$OUT/errors"

  say "a file that is written to while it is sent, with the program killed in between"
  : > "$F/log.txt"; for i in $(seq 400); do echo "line $i of a log" >> "$F/log.txt"; [ $((i % 130)) != 0 ] || kill -9 "$(program)"; sleep 0.05; done; seq -f 'line %g of a log' 400 > "$WORK/log.txt"
  check "nothing is missing here" same "$WORK/log.txt" "$F/log.txt"; until_ 150 "nor over there" same "$WORK/log.txt" "$OF/log.txt"; ls "$OF" | grep log
  say "a file that is deleted while it is open"
  exec 7> "$F/open.txt"; echo one >&7; sleep 2; rm "$F/open.txt"; echo two >&7; exec 7>&-; until_ 60 "it is gone" gone "$OF/open.txt"

  say "5000 files, with the app killed in the middle"
  atlas off; NETSPLINE_WATCH=false atlas on # on a Mac watching takes an open file for each of them, until there are too many
  mkdir "$WORK/lots"; (cd "$WORK/lots" && python3 -c 'for i in range(5000): open("n %04d.txt" % i, "w").write("content %d\n" % i)')
  B=$(date +%s); (cp -R "$WORK/lots" "$F/lots") & CP=$!
  some() { [ "$(ls "$OF/lots" | wc -l)" -gt 1000 ]; }; until_ 200 "the first 1000" some; crash; back; wait $CP
  until_ 700 "all 5000 are there, once and right" alike "$WORK/lots" "$OF/lots"; say "in $(($(date +%s) - B)) s; there: $(ls "$OF/lots" | wc -l), here: $(ls "$F/lots" | wc -l)"
  t 60 mv "$F/lots" "$F/lots of files"; until_ 60 "a folder with 5000 is renamed" test -f "$OF/lots of files/n 4999.txt"
  t 200 rm -r "$F/lots of files"; until_ 200 "and deleted" gone "$OF/lots of files"; atlas off; atlas on
fi

if part quit; then
  say "the app is quit and opened again, 12 times, with changes in between"
  t 20 ls "$F/Deep" > /dev/null
  for i in $(seq 12); do
    echo "before $i" > "$F/Deep/before $i.txt"; [ $((i % 3)) != 0 ] || cp "$WORK/able" "$F/Deep/able $i" 2> /dev/null
    osa "tell application id \"$ID\" to quit"; ended() { ! running; }; until_ 30 "it ends" ended
    sleep "$((i % 4))"; echo "while it was off $i" > "$F/Deep/off $i.txt"; echo "there $i" > "$OF/Deep/there $i.txt"; sleep "0.$((RANDOM % 9))"
    B=$(date +%s); t 30 open "$APP"
    sent() { [ "$(cat "$OF/Deep/off $i.txt")" = "while it was off $i" ] && [ "$(cat "$OF/Deep/before $i.txt")" = "before $i" ]; }; until_ 60 "what was written is sent" sent
  done
  until_ 90 "both sides are the same" alike "$F/Deep" "$OF/Deep" || { diff -r "$F/Deep" "$OF/Deep"; tell; }

  say "the app starts while the server is away"
  osa "tell application id \"$ID\" to quit"; until_ 30 "it ends" ended; atlas off; back; sleep 8; t 20 ls "$R"
  check "the devices are still called the same" test -d "$F/Deep" -a -d "$W"; check "what is here opens" test "$(t 20 cat "$F/Deep/off 1.txt")" = "while it was off 1"
  echo 'without a server' > "$F/Deep/no server.txt"; sleep 5; atlas on; until_ 100 "it is sent when the server is back" same "$F/Deep/no server.txt" "$OF/Deep/no server.txt"

  for w in "while the app runs" "while it doesn't"; do
    say "the system can't open its own list, and switches the location off, $w"
    [ "$w" = "while the app runs" ] || crash
    cat > "$WORK/hold.py" <<'X'
import glob, os, sqlite3, subprocess, time
subprocess.run(["killall", "-9", "fileproviderd"]); held = []
for p in glob.glob(os.path.expanduser("~/Library/Application Support/FileProvider/*/database/db")):
    for i in range(200):
        try:
            c = sqlite3.connect(p, timeout=0.02, isolation_level=None); c.execute("PRAGMA locking_mode=EXCLUSIVE"); c.execute("BEGIN EXCLUSIVE"); held.append(c); break
        except sqlite3.Error: time.sleep(0.01)
print("held", len(held)); subprocess.Popen(["ls", os.environ["R"]]); time.sleep(12)
X
    R="$R" python3 "$WORK/hold.py"; echo "after $w" > "$F/Deep/off $w.txt" || say "       (it can't be written to now)"; echo "there $w" > "$OF/Deep/there $w.txt"
    [ "$w" = "while the app runs" ] || back
    until_ 150 "it comes back, and both sides are the same" alike "$F/Deep" "$OF/Deep" || tell
  done
fi

if part clash; then
  say "both sides change the same things while the app isn't running"
  C="$F/Clash" OC="$OF/Clash"
  mkdir -p "$OC"/{Ren,Del,Into}; for n in a b c d e f h; do echo "first $n" > "$OC/$n.txt"; done; echo 'first in' > "$OC/Ren/in.txt"; echo 'first del' > "$OC/Del/del.txt"
  until_ 60 "they are here" alike "$C" "$OC"
  sleep 25; quiet; crash
  echo 'mine a' > "$C/a.txt"; echo 'theirs a, longer' > "$OC/a.txt"
  rm "$C/b.txt"; echo 'theirs b, longer' > "$OC/b.txt"
  echo 'mine c' > "$C/c.txt"; rm "$OC/c.txt"
  mv "$C/d.txt" "$C/d here.txt"; echo 'theirs d, longer' > "$OC/d.txt"
  echo 'mine e' > "$C/e.txt"; mv "$OC/e.txt" "$OC/e there.txt"
  mv "$C/f.txt" "$C/f here.txt"; mv "$OC/f.txt" "$OC/f there.txt"
  echo 'mine g' > "$C/g.txt"; echo 'theirs g, longer' > "$OC/g.txt"
  echo 'mine h' > "$C/h.txt"; rm "$OC/h.txt"; mkdir "$OC/h.txt"; echo 'theirs h' > "$OC/h.txt/h"
  echo 'mine in' > "$C/Ren/in.txt"; echo 'mine new in' > "$C/Ren/new.txt"; mv "$C/Ren" "$C/Ren here"; echo 'theirs new in' > "$OC/Ren/theirs.txt"
  echo 'mine del' > "$C/Del/del.txt"; echo 'mine new del' > "$C/Del/new.txt"; rm -r "$OC/Del"
  echo 'mine into' > "$C/Into/x.txt"; mv "$OC/Into" "$OC/Into there"; echo 'theirs into' > "$OC/Into there/y.txt"
  back
  for w in 'mine a' 'theirs a' 'theirs b' 'mine c' 'theirs d' 'mine e' 'first f' 'mine g' 'theirs g' 'mine h' 'theirs h' 'mine in' 'mine new in' 'theirs new in' 'mine del' 'mine new del' 'mine into' 'theirs into'; do
    until_ 100 "“${w}” is over there" there "$w" "$OC"
  done
  until_ 120 "both sides are the same" alike "$C" "$OC"; diff -r "$C" "$OC"; find "$OC" -type f | sort | sed "s|$OC/||"
  say "waiting: $(drive pending), failed: $(drive failed)"; app GET /api/app/drive/outbox; echo

  say "folders are renamed while Studio is off, with changes in them that weren't sent"
  mkdir -p "$OW/P/Q"; echo 'first' > "$OW/P/Q/r.txt"; until_ 60 "it is here" same "$W/P/Q/r.txt" "$OW/P/Q/r.txt" || tell
  studio off; until_ 90 "Studio is off" awaynow
  echo 'edited while it was off' > "$W/P/Q/r.txt"; echo 'new while it was off' > "$W/P/Q/s.txt"; mv "$W/P/Q" "$W/P/Q2"; mv "$W/P" "$W/P2"; mkdir "$W/P"; echo 'the new P' > "$W/P/p.txt"
  mv "$W/P2/Q2/s.txt" "$W/P/s.txt"; echo 'edited again' >> "$W/P2/Q2/r.txt"; sleep 5; crash; back; studio on
  until_ 200 "all of it arrives" alike "$W" "$OW"; find "$OW/P" "$OW/P2" -type f; check "the last edit" there 'edited again' "$OW/P2/Q2"

  say "the same file from both sides, 30 times"
  echo 0 > "$OF/race.txt"; until_ 40 "it is here" test -f "$F/race.txt" || tell
  for i in $(seq 30); do echo "here $i" > "$F/race.txt"; echo "there number $i" > "$OF/race.txt"; sleep "0.$((RANDOM % 9))"; done
  until_ 120 "it settles" quiet; until_ 120 "both sides are the same" alike "$F" "$OF" || { tell; diff -r "$F" "$OF"; }; ls "$OF" | grep -c race; check "the last of here" there 'here 30' "$OF"; check "the last of there" there 'there number 30' "$OF"
fi

if part names; then
  python3 - "$WORK/names" <<'X'
import os, sys
d = sys.argv[1]; os.mkdir(d)
for n in ["a:b.txt", " leading", "trailing ", "dot.", "-rf", "new\nline", "tab\there", "Icon\r", "q\"u'o`t$e\\s*?<>|", "\U0001F468\u200D\U0001F469\u200D\U0001F467.txt", "\u202Etxt.exe", "e" * 251 + ".txt", "\u00e4\u00f6 NFC", "a\u0308o\u0308 NFD", "\u1112\u1161\u11ab.txt", "\ufb01 ligature", "%2e%2e%2f", ".hidden", "..x", ".nofollow", ".Trash", "con", "x.txt.", "~$lock.docx", "a#b;c&d=e+f%20g", "~", "root", "file.icloud", ".localized"]:
    try:
        with open(os.path.join(d, n), "w") as f: f.write("in " + ascii(n))
    except OSError as e: print("not possible on this Mac:", ascii(n), e)
print(len(os.listdir(d)), "names")
X
  cat > "$WORK/cmp.py" <<'X'
import os, sys, unicodedata
def all(d): return {unicodedata.normalize("NFC", n): open(os.path.join(d, n)).read() for n in os.listdir(d)}
a, b = all(sys.argv[1]), all(sys.argv[2])
for n in sorted(a.keys() | b.keys()):
    if a.get(n) != b.get(n): print(ascii(n), "only here" if n not in b else "only there" if n not in a else "different")
sys.exit(a != b)
X
  names() { t 100 python3 "$WORK/cmp.py" "$1" "$2"; }
  python3 -c 'import shutil,sys,os
os.mkdir(sys.argv[2])
for n in os.listdir(sys.argv[1]):
    try: shutil.copyfile(os.path.join(sys.argv[1],n), os.path.join(sys.argv[2],n))
    except OSError as e: print("not copied:", ascii(n), e)' "$WORK/names" "$F/Odd here"
  mkdir "$WORK/may"; python3 -c 'import shutil,sys,os
for n in os.listdir(sys.argv[1]):
    if not any(ord(c) < 32 or c == "\\" for c in n) and n[:2] != "~$": shutil.copyfile(os.path.join(sys.argv[1],n), os.path.join(sys.argv[2],n))' "$WORK/names" "$WORK/may"
  until_ 60 "odd names from here, without four a device refuses and one macOS keeps to itself" names "$WORK/may" "$OF/Odd here"; names "$WORK/may" "$OF/Odd here"
  four() { [ "$(drive failed)" = 4 ]; }; until_ 30 "the app says that four couldn't be saved" four; app GET /api/app/drive/outbox; echo
  cp -R "$WORK/names" "$OF/Odd there"; cp -R "$WORK/names" "$WORK/there"; rm "$WORK/there"/*\\*; until_ 100 "odd names from there, without the one with a backslash" names "$F/Odd there" "$WORK/there" || tell; names "$F/Odd there" "$WORK/there"; t 10 open "$F/Odd there"; shot 20-names 4
  t 60 mv "$F/Odd here" "$W/Odd here"; until_ 100 "all of them to the other device" names "$WORK/may" "$OW/Odd here"; check "and the four are still here" names "$WORK/names" "$W/Odd here"; rm -r "$W/Odd here"; until_ 30 "and gone from the first" gone "$OF/Odd here"
  mkdir "$F/Case"; echo x > "$F/Case/readme.txt"; until_ 30 "a file" test -f "$OF/Case/readme.txt"
  mv "$F/Case/readme.txt" "$F/Case/README.txt"; upper() { [ "$(ls "$OF/Case")" = README.txt ]; }; until_ 40 "only its case changes" upper; ls "$F/Case" "$OF/Case"
  mv "$OF/Case/README.txt" "$OF/Case/ReadMe.txt"; mixed() { [ "$(ls "$F/Case")" = ReadMe.txt ]; }; until_ 60 "and there" mixed || tell; ls "$F/Case"
  touch -t 196912310000 "$F/Case/old.txt"; echo o > "$F/Case/new.txt"; touch -t 210001010000 "$F/Case/new.txt"; until_ 60 "a file from 1969 and one from 2100" alike "$F/Case" "$OF/Case" || tell; ls -lT "$F/Case" "$OF/Case"
  until_ 60 "nothing waits" quiet; app GET /api/app/drive/outbox; echo

  say "a document that is a folder, with the program killed in the middle"
  mkdir -p "$WORK/Big.pages/Data"; for i in $(seq 200); do head -c 600000 /dev/urandom > "$WORK/Big.pages/Data/$i.bin"; done; echo index > "$WORK/Big.pages/Index.zip"
  half() { [ "$(ls "$OF/Big.pages/Data" | wc -l)" -gt 40 ]; }
  t 60 cp -R "$WORK/Big.pages" "$F/Big.pages"; until_ 60 "the first 40 files of it" half; kill -9 "$(program)"
  until_ 200 "it arrives whole" alike "$WORK/Big.pages" "$OF/Big.pages"; check "once" one Big "$OF"; ls "$OF" | grep Big
  sleep 5; for i in $(seq 200); do head -c 600000 /dev/urandom > "$WORK/Big.pages/Data/$i.bin"; done; t 60 rsync -a "$WORK/Big.pages/" "$F/Big.pages/"
  newer() { [ "$(find "$OF/Big.pages/Data" -newer "$WORK/Big.pages/Data/1.bin" -name '*.bin' | wc -l)" -gt 40 ] || onway 100000; }; until_ 60 "a new content is on its way" newer || tell; sleep 1; kill -9 "$(program)"
  until_ 200 "it arrives whole" alike "$WORK/Big.pages" "$OF/Big.pages" || tell; check "once" one Big "$OF"; ls "$OF" | grep Big
  say "a folder on its way to the other device, with the program killed in the middle"
  mkdir "$OF/Trip"; for i in $(seq 300); do head -c 1000000 /dev/urandom > "$OF/Trip/$i.bin"; done; cp -R "$OF/Trip" "$WORK/Trip"; until_ 90 "it is here" test -f "$F/Trip/300.bin" || tell
  (t 300 mv "$F/Trip" "$W/Trip") & mid() { [ "$(ls "$OW/Trip" | wc -l)" -gt 40 ]; }; until_ 60 "the first 40" mid; kill -9 "$(program)"; wait $!
  until_ 300 "it arrives whole" alike "$WORK/Trip" "$OW/Trip"; until_ 60 "and is gone from the first" gone "$OF/Trip"; check "once" one Trip "$OW"; ls "$OW" "$OF" | grep Trip
fi

if part person; then
  say "another person on this Mac"
  sudo sysadminctl -addUser other -password "$RANDOM$RANDOM" 2>&1 | tail -1; until_ 30 "there is one" id other
  sudo -u other id
  for port in $(lsof -nP -iTCP -sTCP:LISTEN -a -p "$(program)" | awk 'NR>1{sub(".*:","",$9); print $9}' | sort -u); do
    for u in item?id=root children?id=root all api/app/state '' ; do for s in http https; do
      echo "$s $port /$u: $(sudo -u other curl -sk -m 5 -w ' %{http_code}' "$s://127.0.0.1:$port/$u" | head -c 150 | tr '\n' ' ')"
    done; done
  done | tee "$OUT/other"
  grep -v '^http .*400$' "$OUT/other" | grep ' 200$' | grep -E 'item|children|all:|state' && bad "it gets an answer" || ok "it gets no answer about files"
  for x in "$R" "$HOME/Library/CloudStorage" "$HOME/Library/Containers/$ID.files/Data/Library/Application Support/access.json" "$ST/app.json" "$ST/files/files.db" "$ST/files/sending" "$HOME/Library/Caches/Netspline/netspline.log"; do
    ls -ld "$x"; sudo -u other sh -c 'if [ -f "$0" ]; then cat "$0"; else ls "$0"; fi > /dev/null 2>&1 && [ -r "$0" ]' "$x" && bad "it can read ${x/$HOME/~}" || ok "it can't read ${x/$HOME/~}"
  done
  strings "$HOME/Library/Caches/Netspline/netspline.log" | grep -iE 'secret|bearer|[0-9a-f]{64}' | head -3
  say "another program of the same person asks the extension to use another address"
  cat > "$WORK/intruder.swift" <<'X'
import FileProvider
import Foundation
@objc protocol Hand { func use(_ address: String, secret: String, pin: String, done: @escaping @Sendable () -> Void) }
let u = URL(filePath: CommandLine.arguments[1])
FileManager.default.getFileProviderServicesForItem(at: u) { s, e in
    print("services:", s?.keys.map(\.rawValue) ?? [], e.map { "\($0)" } ?? "")
    guard let x = s?[NSFileProviderServiceName("com.netspline.files.hand")] else { exit(0) }
    x.getFileProviderConnection { c, e in
        guard let c else { print("no connection", e as Any); exit(0) }
        c.remoteObjectInterface = NSXPCInterface(with: Hand.self); c.resume()
        (c.remoteObjectProxyWithErrorHandler { print("refused:", $0); exit(0) } as? Hand)?.use("https://127.0.0.1:1/", secret: "x", pin: "x") { print("TAKEN"); exit(1) }
    }
}
Thread.sleep(forTimeInterval: 20); print("no answer")
X
  swiftc "$WORK/intruder.swift" -o "$WORK/intruder" 2>> "$OUT/errors"; t 30 "$WORK/intruder" "$F" | tee "$OUT/intruder"; [ -s "$OUT/intruder" ] && ! grep -q TAKEN "$OUT/intruder" && ok "the extension doesn't obey it" || bad "the extension obeys it"
  check "files still open" same "$F/List.txt" "$OF/List.txt"

  say "the list of files is lost while the app isn't running"
  t 60 cat "$F/Deep/er/x.txt" > /dev/null; sleep 3; crash; echo 'written without the app' > "$F/lost list.txt"; echo 'and changed' >> "$F/Deep/er/x.txt"
  printf 'garbage' > "$ST/files/files.db"; rm -f "$ST/files/files.db-wal" "$ST/files/files.db-shm"; back
  onagain() { [ "$(drive on)" = True ] && t 20 ls "$F" | grep -q List; }; until_ 100 "the location is back" onagain; t 20 ls "$F" "$W" > /dev/null; E=$(drive error); echo "$E"
  kept() { there 'written without the app' "$OF" || grep -rq 'written without the app' "${E##* are in }"; }; check "what wasn't sent is kept, and the app says where" kept
  kept2() { there 'and changed' "$OF" || grep -rq 'and changed' "${E##* are in }"; }; check "also a change" kept2

  cat "$W/Red roof.txt" > /dev/null; say "it is turned off while 1 GB is on its way, with more that waits"
  head -c 1073741824 /dev/urandom > "$WORK/up.bin"; studio off; until_ 90 "Studio is off" awaynow; slow on
  t 60 cp "$WORK/up.bin" "$F/up.bin"; echo 'for Studio' > "$W/waits.txt"; mkdir "$W/New"; echo 'in a new folder' > "$W/New/x.txt"; mv "$W/Red roof.txt" "$W/New/Roof.txt"; until_ 60 "it is being sent" onway
  app POST /api/app/drive '{"on":false}'; echo; E=$(drive error); echo "$E"; P=${E##* are in }; find "$P" | head -40; gone "$R" && ok "the location is gone" || bad "the location is there"
  slow off 2>> "$OUT/errors"; { cmp "$WORK/up.bin" "$P/Atlas/Family/up.bin" || cmp "$WORK/up.bin" "$OF/up.bin"; } 2>> "$OUT/errors" && ok "the 1 GB is somewhere, whole" || bad "the 1 GB is lost"
  check "the file for Studio is kept" grep -rq 'for Studio' "$P"; check "and the one in a new folder" grep -rq 'in a new folder' "$P"
  studio on; app POST /api/app/drive '{"on":true}'; echo; R=$(drive path); R=${R%/}; until_ 90 "on again" t 20 test -f "$R/Atlas/Family/List.txt"; F="$R/Atlas/Family"; until_ 90 "Studio too" t 20 ls "$R/Studio/Drawings"
  until_ 200 "and everything is as over there" alike "$F" "$OF" || diff -r "$F" "$OF"
  say "signing out with something that wasn't sent"
  studio off; until_ 90 "Studio is off" awaynow; echo 'before signing out' > "$R/Studio/Drawings/last.txt"; knows() { [ "$(drive pending)" -gt 0 ]; }; until_ 30 "the app knows that something waits" knows; ls "$HOME/Library/CloudStorage"
  app POST /api/app/signout '{"last_manager":true}'; echo; sleep 3; app GET /api/app/state | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d["phase"], d.get("drive"))'
  gone "$R" && ok "the location is gone" || bad "the location is there"; ls "$HOME/Library/CloudStorage"; check "the file is kept" grep -rq 'before signing out' "$HOME/Library/CloudStorage"
  shot 21-signed-out 3
fi

[ $FAILED -eq 0 ] && say "everything works" || say "$FAILED things don't work"
exit $FAILED

#!/bin/bash
# Netspline under Locations in Finder, on a Mac with a screen: turns it on and does with
# commands and with Finder what a person does, and compares every byte with what the other
# devices have. It installs a test app in Applications, and removes it at the end. Only for a
# Mac that nobody needs meanwhile. On GitHub's Mac the app is signed for that Mac only.
#   apple/finder-test.sh [folder for pictures and logs]
. "$(dirname "$0")/finder-lib.sh"

# ---------- looking and opening

F="$R/Atlas/Family" OF="$D/data/Family" M="$R/Atlas/Documents" OM="$D/data/Documents" W="$R/Studio/Drawings" OW="$D/data2/Drawings"
t 20 ls "$F" > /dev/null
check "a file that isn't here is only a name" dataless "$F/List.txt"
check "its content is the same" same "$F/List.txt" "$OF/List.txt"
check "after that it is here" here "$F/List.txt"
check "a folder in a folder" same "$F/Deep/er/x.txt" "$OF/Deep/er/x.txt"
B=$(date +%s.%N); N=$(t 60 ls "$M/Many" | wc -l | tr -d ' '); say "a folder with $N files, listed in $(echo "$(date +%s.%N) - $B" | bc) s"
[ "$N" = 5000 ] && ok "all 5000 are there" || bad "$N of 5000 are there"
t 10 open "$M/Many"; shot 04-many 4
check "one of the 5000" same "$M/Many/file 4711.txt" "$OM/Many/file 4711.txt"
B=$(date +%s); check "a file of 1 GB" t 400 cmp "$F/film.bin" "$OF/film.bin"; say "1 GB fetched and compared in $(($(date +%s) - B)) s"
t 10 open "$R/Atlas/Photos/Canada 2026"; shot 05-photos 6
t 60 cat "$W/Here.txt" > /dev/null

# ---------- changing here

put 'new here\n' "$F/New.txt"; until_ 30 "a new file is over there" same "$F/New.txt" "$OF/New.txt"
add 'more\n' "$F/New.txt"; until_ 30 "a file that grew" same "$F/New.txt" "$OF/New.txt"
put '' "$F/New.txt"; empty() { [ -f "$OF/New.txt" ] && [ ! -s "$OF/New.txt" ]; }; until_ 30 "a file that was emptied" empty
put 'full again\n' "$F/New.txt"; until_ 30 "and filled again" same "$F/New.txt" "$OF/New.txt"
put 'saved the careful way\n' "$F/.tmp-New"; t 60 mv "$F/.tmp-New" "$F/New.txt"; until_ 30 "saved by putting a new file in its place" same "$F/New.txt" "$OF/New.txt"
t 60 mv "$F/New.txt" "$F/Deep/Renamed.txt"; until_ 30 "renamed into another folder" same "$F/Deep/Renamed.txt" "$OF/Deep/Renamed.txt"
[ ! -e "$OF/New.txt" ] && ok "and gone where it was" || bad "it is still where it was"
t 60 mkdir -p "$F/One/Two"; put 1 "$F/One/Two/3.txt"; until_ 30 "folders in folders" same "$F/One/Two/3.txt" "$OF/One/Two/3.txt"
t 60 mv "$F/One" "$W/One"; until_ 60 "a folder moved to the other device" same "$W/One/Two/3.txt" "$OW/One/Two/3.txt"
gone() { [ ! -e "$1" ]; }; until_ 20 "and gone from the first" gone "$OF/One"
put 'x' "$F/$(printf 'cafe\xcc\x81').txt"; until_ 30 "an accent is stored the usual way" test -f "$OF/$(printf 'caf\xc3\xa9').txt"
t 60 mkdir "$F/Doc.pages" && put 'a' "$F/Doc.pages/Index.zip" && t 60 mkdir "$F/Doc.pages/Data" && put 'b' "$F/Doc.pages/Data/p.jpg"; until_ 30 "a package goes with all that is in it" same "$F/Doc.pages/Data/p.jpg" "$OF/Doc.pages/Data/p.jpg"
t 60 put bbbb "$F/Doc.pages/Index.zip"; until_ 30 "a file in it that changed" same "$F/Doc.pages/Index.zip" "$OF/Doc.pages/Index.zip"
C=/System/Applications/Calculator.app; [ ! -d $C ] || { t 60 cp -R $C "$F/Calc.app"; whole() { diff -r "$C" "$OF/Calc.app"; }; until_ 90 "a whole app" whole; }
t 10 open "$F"; mkdir -p "$OF/Theirs.pages/Data"; echo theirs > "$OF/Theirs.pages/Data/a"; theirs() { t 20 diff -r "$F/Theirs.pages" "$OF/Theirs.pages"; }; until_ 90 "a package from there" theirs
menu2() { osa 'tell application "Finder" to close every window'; mkdir -p "$F/Pack"; t 60 mv "$F/Doc.pages" "$F/Pack/Doc.pages"; until_ 30 "a package moves" same "$F/Pack/Doc.pages/Index.zip" "$OF/Pack/Doc.pages/Index.zip"
  menu "$F/Pack" "Remove" 07-menu-package; until_ 20 "Remove Download of a package" dataless "$F/Pack/Doc.pages"
  fetched() { t 30 diff -r "$F/Pack/Doc.pages" "$OF/Pack/Doc.pages"; }; until_ 30 "and it comes back whole" fetched
  echo theirs > "$OF/Pack/Doc.pages/Data/p.jpg"; until_ 90 "it changes there" fetched; }
menu2
put cccc "$F/Theirs.pages/Data/a"; until_ 30 "a package from there, changed here" theirs
twice() { ! t 20 ls "$F" "$F/Calc.app/Contents/PlugIns" | grep " 2\."; }; check "nothing is there twice" twice
t 60 ln -s List.txt "$F/link"; t 60 touch "$F/.DS_Store" "$F/._List.txt"; t 60 xattr -w com.apple.metadata:_kMDItemUserTags "$(printf '("Red\\n6")')" "$F/List.txt"; t 60 xattr -w com.netspline.try kept "$F/List.txt"
B=$(date +%s); t 60 mkdir "$F/Small"; for i in $(seq 300); do echo "small $i" > "$F/Small/$i.txt"; done
all300() { [ "$(ls "$OF/Small" | wc -l)" -eq 300 ] && diff -r "$F/Small" "$OF/Small"; }; until_ 120 "300 small files" all300; say "in $(($(date +%s) - B)) s"
B=$(date +%s); head -c 1073741824 /dev/urandom > "$WORK/up.bin"; t 60 cp "$WORK/up.bin" "$F/up.bin"
until_ 400 "1 GB sent" same "$WORK/up.bin" "$OF/up.bin"; say "in $(($(date +%s) - B)) s with making it"
[ -e "$OF/.DS_Store" ] || [ -e "$OF/._List.txt" ] && bad "junk was sent" || ok "what systems leave everywhere isn't sent"
[ -L "$F/link" ] && ok "a symlink stays here" || bad "the symlink is gone"
[ "$(t 60 xattr -p com.netspline.try "$F/List.txt")" = kept ] && ok "an extended attribute stays here" || bad "the attribute is gone"
t 60 xattr "$F/List.txt"
put 'x' "$R/no.txt"; put 'x' "$R/Atlas/no.txt"; sleep 3; t 60 ls -la "$R/Atlas" | head -12; [ -e "$D/data/no.txt" ] && bad "a file was stored outside of the folders" || ok "nothing is stored outside of the shared folders"
t 60 rm -f "$R/no.txt" "$R/Atlas/no.txt"
t 10 open "$F"; shot 06-family 4
osa "tell application \"Finder\" to delete (POSIX file \"$F/Deep/Renamed.txt\" as alias)"; until_ 30 "deleted in Finder" gone "$OF/Deep/Renamed.txt"
t 60 rm -r "$F/Small"; until_ 60 "a folder deleted with a command" gone "$OF/Small"
curl -sSk -b "$D/cookies" "$S/api/trash" | grep -q 'Renamed.txt' && ok "it is in the trash of its device" || say "       (the trash of the device wasn't looked at)"

t 60 find "$OF/Doc.pages" "$F/Doc.pages"

# ---------- changing there

I=$(t 60 stat -f %i "$F/List.txt")
mv "$OF/List.txt" "$OF/Deep/Shopping.txt"; until_ 40 "renamed there: the new name is here" test -f "$F/Deep/Shopping.txt"
[ "$(t 60 stat -f %i "$F/Deep/Shopping.txt" 2> /dev/null)" = "$I" ] && here "$F/Deep/Shopping.txt" && ok "and it is still the same file, not fetched again" || bad "it is another file"
printf 'changed there\n' > "$OF/Deep/Shopping.txt"; until_ 40 "changed there" same "$F/Deep/Shopping.txt" "$OF/Deep/Shopping.txt"
printf 'n\n' > "$OF/Deep/From there.txt"; until_ 90 "new there" same "$F/Deep/From there.txt" "$OF/Deep/From there.txt"
rm "$OF/Deep/From there.txt"; until_ 90 "deleted there" gone "$F/Deep/From there.txt"
printf 'one\n' > "$OF/Both.txt"; until_ 40 "a file for two" same "$F/Both.txt" "$OF/Both.txt"
printf 'their version, longer\n' > "$OF/Both.txt"; put 'mine\n' "$F/Both.txt"
both() { cat "$OF"/Both*.txt | grep -q 'their version' && cat "$OF"/Both*.txt | grep -q '^mine'; }; until_ 40 "both versions are over there" both
bothhere() { t 60 cat "$F"/Both*.txt | grep -q 'their version' && t 60 cat "$F"/Both*.txt | grep -q '^mine'; }; until_ 40 "and here" bothhere; t 60 ls "$F" | grep Both

# ---------- Finder's own commands

t 60 mkdir "$F/Alone"; put 'one\n' "$F/Alone/One.txt"; until_ 30 "a folder with one file" same "$F/Alone/One.txt" "$OF/Alone/One.txt"
menu "$F/Alone" "Remove" 07-menu-here; until_ 20 "Remove Download" dataless "$F/Alone/One.txt"
menu "$F/Alone" "Download" 07-menu-there; until_ 20 "Download Now" here "$F/Alone/One.txt"
sleep 5; menu "$F/Alone" "Remove"; until_ 20 "Remove Download again" dataless "$F/Alone/One.txt"
menu "$F/Alone" "Keep" 07-menu-keep; until_ 30 "Keep Downloaded fetches it" here "$F/Alone/One.txt"; menu "$F/Alone" "Nothing" 07-menu-kept; osa 'tell application "System Events" to key code 53'
# The system's scheduler can let what waits for it wait for minutes. Here it is stopped meanwhile, so that it does so every time.
trap 'sudo -n pkill -CONT -x dasd; finish' EXIT
if sudo -n pkill -STOP -x dasd; then
  sleep 1; ps -axo stat,comm | grep '^T.*/dasd' > /dev/null || bad "the scheduler wasn't stopped"
  killall fileproviderd; sleep 8; until_ 60 "the system's part began again" t 10 ls "$F/Alone"
  for i in 1 2 3; do
    t 60 mkdir "$F/Alone$i"; put "one $i\n" "$F/Alone$i/One.txt"; until_ 30 "$i: a file" same "$F/Alone$i/One.txt" "$OF/Alone$i/One.txt"
    menu "$F/Alone$i" "Remove"; until_ 20 "Remove Download" dataless "$F/Alone$i/One.txt"
    menu "$F/Alone$i" "Keep"; until_ 30 "Keep Downloaded doesn't wait for the scheduler" here "$F/Alone$i/One.txt"
  done
  sudo -n pkill -CONT -x dasd
else say "       (the scheduler can't be stopped here, so that isn't tried)"; fi

# ---------- the other device is off

studio off
awaynow() { app GET /api/app/state | python3 -c 'import json,sys; sys.exit(any(d["name"]=="Studio" and d["online"] for d in json.load(sys.stdin)["devices"]))'; }
until_ 90 "Studio is off" awaynow
check "what is here opens" test "$(t 10 cat "$W/Here.txt")" = "opened before"
B=$(date +%s); t 60 cat "$W/Not here.txt" > "$OUT/off" 2>&1; cat "$OUT/off"; say "what isn't here says so after $(($(date +%s) - B)) s"
grep -q 'never opened' "$OUT/off" && bad "it was opened from a device that is off"
t 10 open "$W"; sleep 2; t 10 open "$W/Not here.txt"; shot 08-off 6; osa 'tell application "System Events" to key code 36'
put 'written while it was off\n' "$W/Here.txt"; put 'new while it was off\n' "$W/Later.txt"
sleep 8; app GET /api/app/drive/outbox; echo; say "waiting: $(drive pending), failed: $(drive failed)"; shot 09-waiting 1
studio on
until_ 150 "it is sent once Studio is back" same "$W/Here.txt" "$OW/Here.txt"; until_ 60 "and the new one" same "$W/Later.txt" "$OW/Later.txt"
until_ 60 "and what wasn't here opens" same "$W/Not here.txt" "$OW/Not here.txt"

# ---------- the app isn't running

t 10 open "$F/Deep"; printf 'p\n' > "$OF/Deep/Quit.txt"; until_ 40 "one more file there" test -e "$F/Deep/Quit.txt"
osa "tell application id \"$ID\" to quit"; stopped() { ! running; }; until_ 30 "the app ends" stopped
check "what is here opens without the app" test "$(t 10 cat "$W/Here.txt")" = "written while it was off"
t 30 cat "$F/Deep/Quit.txt"; t 10 open "$F/Deep"; shot 10-app-ended 4
osa 'tell application "TextEdit" to quit'; put 'without the app\n' "$F/Deep/Alone.txt"
t 30 open "$APP"; until_ 40 "the app runs again" session; until_ 60 "what was written meanwhile is sent" same "$F/Deep/Alone.txt" "$OF/Deep/Alone.txt"
until_ 40 "and the rest opens again" same "$F/Deep/Quit.txt" "$OF/Deep/Quit.txt"
printf 'k\n' > "$OF/Deep/Killed.txt"; until_ 40 "another" test -e "$F/Deep/Killed.txt"
pkill -9 -f "$APP/Contents/MacOS"; sleep 2
B=$(date +%s); t 60 cat "$F/Deep/Killed.txt" > "$OUT/killed" 2>&1; cat "$OUT/killed"; say "after a crash, $(($(date +%s) - B)) s"
running && ok "opening a file started the app" || bad "the app wasn't started"
shot 11-after-crash 2
running || t 30 open "$APP"
until_ 60 "it runs after the crash" session; until_ 60 "and the file opens" same "$F/Deep/Killed.txt" "$OF/Deep/Killed.txt"

# ---------- in another app's Open dialog

t 10 open -a TextEdit; sleep 3; osa 'tell application "System Events" to keystroke "o" using command down'; shot 12-open-dialog 4; osa 'tell application "System Events" to key code 53'; osa 'tell application "TextEdit" to quit'

# ---------- off, with something that wasn't sent

studio off; until_ 90 "Studio is off again" awaynow
put 'not sent yet\n' "$W/Unsent.txt"; sleep 6
app POST /api/app/drive '{"on":false}'; echo; E=$(drive error); echo "$E"
P=${E##* in }; t 20 find "$P"; [ -d "$R" ] && bad "the location is still there" || ok "the location is gone"
P=${E##* in }; [ -n "$E" ] && grep -rq 'not sent yet' "$P" && ok "what wasn't sent is kept" || bad "what wasn't sent is lost"
shot 13-gone 3; case "$P" in "$HOME/Library/CloudStorage/"?*) t 60 rm -rf "$P" ;; esac

# ---------- on again, and then the app is thrown away

studio on; app POST /api/app/drive '{"on":true}'; echo; R=$(drive path)
again() { t 10 ls "$R/Atlas/Family" | grep -q film.bin; }; until_ 60 "on again, without asking again" again || { t 10 open "$R"; shot 14-again 4; }
osa "tell application id \"$ID\" to quit"; until_ 30 "the app ends" stopped
mv "$APP" "$WORK/thrown away.app"; sleep 15; t 10 ls -la "$HOME/Library/CloudStorage"; t 10 ls "$R" "$R/Atlas/Family"; t 10 open "$HOME"; shot 15-thrown-away 3
rm -rf "$WORK/thrown away.app"; sleep 20; t 10 ls -la "$HOME/Library/CloudStorage"; t 10 cat "$R/Atlas/Family/List.txt"; pluginkit -m -p com.apple.fileprovider-nonui | grep netspline; t 10 open "$HOME"; shot 16-deleted 3

[ $FAILED -eq 0 ] && say "everything works" || say "$FAILED things don't work"
exit $FAILED

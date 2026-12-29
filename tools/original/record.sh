#!/bin/bash
# Records what the original C++ core does into internal/sim/testdata.
# Needs the original sources in ../tzod.
# Usage: tools/original/record.sh build             (once, into bin/)
#        tools/original/record.sh collisions
#        tools/original/record.sh drive <map> <tanks> <seed> <default|heavy>
#        tools/original/record.sh range <weapon or turret class> <boosted: 0, 1> <seed>
#        tools/original/record.sh match <map> <players> <bot: 0 none, 1 medium, 2 hard> <seed> <ticks>
set -euo pipefail
cd "$(dirname "$0")/../.."
src=${TZOD_SRC:-../tzod}
out=internal/sim/testdata
bin=bin/record

build() {
  local tmp files=()
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  mkdir -p bin
  cp -R "$src/game" "$tmp/game"
  # The port counts time in double precision: float is too rough for a server.
  sed -i.bak -e 's/float _time;/double _time;/' -e 's/float GetTime()/double GetTime()/' \
    -e 's/float time;/double time;/' -e 's/obj_, float time_/obj_, double time_/' "$tmp/game/gc/inc/gc/World.h"
  sed -i.bak -e 's/float nextTime/double nextTime/' "$tmp/game/gc/World.cpp"
  sed -i.bak -e 's/std::max(\(_heat[^,]*\), 0.0f)/std::max((float)(\1), 0.0f)/' "$tmp/game/gc/Weapons.cpp"
  sed -i.bak -E 's/float ((GetTimeAttached|GetTimeDisappeared|GetDetachedTime|GetLastShotTime)\(\)|_timeLastStateChange|_detachedTime|_lastShotTime|_lastProgressTime|_timeHit)/double \1/' \
    "$tmp"/game/gc/inc/gc/{Pickup,WeaponBase}.h "$tmp/game/ai/DrivingAgent.h"
  # The port tries to respawn again when all spawn points are occupied.
  sed -i.bak -e 's/^\/\/[[:space:]]*char buf\[64\];/world.Timeout(*this, PLAYER_RESPAWN_DELAY);/' "$tmp/game/gc/Player.cpp"
  # A new tank of a bot does not follow the path of the old one.
  sed -i.bak -e 's/^\([[:space:]]*\)SelectFavoriteWeapon(world);/\1OnDie(); SelectFavoriteWeapon(world);/' "$tmp/game/ai/ai.cpp"
  for lib in gc ai; do
    while read -r f; do files+=("$tmp/game/$lib/$f"); done \
      < <(grep -oE '^[[:space:]]+[A-Za-z]+\.cpp' "$tmp/game/$lib/CMakeLists.txt" | tr -d '[:blank:]')
  done
  files+=("$tmp/game/mf/MapFile.cpp" "$tmp/game/ctx/AIManager.cpp" "$tmp/game/ctx/WorldController.cpp" "$src"/engine/fs/*.cpp)
  local flags=(-std=c++17 -O1 -w -DNDEBUG -I"$tmp/game/gc/inc" -I"$tmp/game/mf/inc" -I"$tmp/game/ai/inc" -I"$tmp/game/ctx/inc" -I"$src/engine/fs/inc" -I"$src/engine/math/inc")
  local i=0
  for f in "${files[@]}" tools/original/record.cpp; do
    i=$((i + 1))
    clang++ "${flags[@]}" -c "$f" -o "$tmp/$i.o" &
    if (( i % 6 == 0 )); then wait; fi
  done
  wait
  clang++ "$tmp"/*.o -o "$bin"
}

case "$1" in
build) build ;;
collisions) "$bin" 1 > "$out/collisions.txt" ;;
drive)
  map=$(mktemp)
  python3 -I tools/original/strip.py "data/maps/$2.tzod" "$map"
  "$bin" "$map" "$3" "$4" 400 "$5" > "$out/original/$2,$3,$4,$5.txt"
  rm "$map"
  ;;
range) "$bin" "$2" "$3" "$4" range > "$out/range/$2,$3,$4.txt" ;;
match) "$bin" "data/maps/$2.tzod" "$3" "$4" "$5" "$6" match > "$out/match/$2,$3,$4,$5.txt" ;;
esac

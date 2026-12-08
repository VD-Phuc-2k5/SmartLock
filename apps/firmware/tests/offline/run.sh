#!/usr/bin/env bash
set -euo pipefail
firmware_dir="$(cd "$(dirname "$0")/../.." && pwd)"
build_dir="$(mktemp -d /tmp/smartlock-offline-tests.XXXXXX)"
json_dir="$firmware_dir/managed_components/espressif__cjson/cJSON"
if [[ ! -f "$json_dir/cJSON.c" ]]; then
    json_dir="$IDF_PATH/components/json/cJSON"
fi
cc -c "$json_dir/cJSON.c" -o "$build_dir/cJSON.o"
c++ -std=c++17 -Wall -Wextra -Werror -I"$firmware_dir/tests/offline/stubs" -I"$firmware_dir/src" -I"$json_dir" \
    "$firmware_dir/tests/offline/test.cpp" "$firmware_dir/src/log/AccessLogger.cpp" \
    "$firmware_dir/src/rfid/CardCache.cpp" "$build_dir/cJSON.o" -o "$build_dir/test"
"$build_dir/test"

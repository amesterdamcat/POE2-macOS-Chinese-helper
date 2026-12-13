#!/bin/bash
# 编译并打包「流亡黯道2繁中助手.app」到 app/build/
set -e; cd "$(dirname "$0")"
[ -f ../lib/libooz.dylib ] || ../ooz/build.sh
V="${POE2ZH_VERSION:-$(/usr/libexec/PlistBuddy -c "Print CFBundleShortVersionString" Info.plist)}"
go build -trimpath -ldflags "-s -w -X main.version=$V" -o build/poe2zh .
A="build/流亡黯道2繁中助手.app"
rm -rf "$A"; mkdir -p "$A/Contents/MacOS" "$A/Contents/Resources/tools" "$A/Contents/Resources/lib"
cp Info.plist "$A/Contents/Info.plist"
cp build/poe2zh "$A/Contents/MacOS/poe2zh"
cp AppIcon.icns "$A/Contents/Resources/"
cp ../tools/*.py "$A/Contents/Resources/tools/"; cp ../lib/libooz.dylib "$A/Contents/Resources/lib/"
codesign --force --deep -s - "$A"
echo "OK: app/$A"

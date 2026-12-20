#!/bin/bash
# 编译并打包「流亡黯道2繁中助手.app」到 app/build/
set -e; cd "$(dirname "$0")"
# 最低支持的系统版本（与游戏本体一致）。不指定的话，编译器会用本机的系统版本，旧系统的用户就打不开。
MIN=13.0
export MACOSX_DEPLOYMENT_TARGET=$MIN GOARCH=arm64 CGO_ENABLED=1
export CGO_CFLAGS="-O2 -mmacosx-version-min=$MIN" CGO_CXXFLAGS="-O2 -mmacosx-version-min=$MIN" CGO_LDFLAGS="-mmacosx-version-min=$MIN"
../ooz/build.sh
V="${POE2ZH_VERSION:-$(/usr/libexec/PlistBuddy -c "Print CFBundleShortVersionString" Info.plist)}"
go build -trimpath -ldflags "-s -w -X main.version=$V" -o build/poe2zh .
A="build/流亡黯道2繁中助手.app"
rm -rf "$A"; mkdir -p "$A/Contents/MacOS" "$A/Contents/Resources/tools" "$A/Contents/Resources/lib"
cp Info.plist "$A/Contents/Info.plist"
cp build/poe2zh "$A/Contents/MacOS/poe2zh"
cp AppIcon.icns "$A/Contents/Resources/"
cp ../tools/*.py "$A/Contents/Resources/tools/"; cp ../lib/libooz.dylib "$A/Contents/Resources/lib/"
for f in "$A/Contents/MacOS/poe2zh" "$A/Contents/Resources/lib/libooz.dylib"; do
  v=$(otool -l "$f" | awk '/minos/{print $2; exit}')
  [ "$v" = "$MIN" ] || { echo "错误：$f 最低系统版本是 $v，应为 $MIN"; exit 1; }
done
codesign --force --deep -s - "$A"
echo "OK: app/$A"

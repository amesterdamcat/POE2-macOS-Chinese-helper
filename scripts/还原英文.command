#!/bin/bash
# 一键还原成官方英文原版（用保存的英文原版副本）。
G="$HOME/Library/Application Support/Path of Exile 2"
T="$(cd "$(dirname "$0")/../tools" && pwd)"
if pgrep -f "Path of Exile 2.app/Contents/MacOS" >/dev/null; then
  echo "请先完全退出游戏和启动器。"; read -r -p "按回车关闭窗口" _; exit 1
fi
STATE=$(python3 -I "$T/state.py" "$G/Content.ggpk" 2>/dev/null)
if [ "$STATE" = "EN" ]; then
  echo "当前已经是英文原版，不需要还原。"; read -r -p "按回车关闭窗口" _; exit 0
fi
[ -f "$G/Content.ggpk.official" ] || { echo "找不到英文原版副本 Content.ggpk.official，无法还原。"; read -r -p "按回车关闭窗口" _; exit 1; }
rm -f "$G/Content.ggpk.restore.tmp"
cp -c "$G/Content.ggpk.official" "$G/Content.ggpk.restore.tmp" && mv -f "$G/Content.ggpk.restore.tmp" "$G/Content.ggpk" \
  && echo "✅ 已还原为英文原版。之后可以正常使用官方启动器。" || echo "❌ 还原失败，原文件未改动。"
read -r -p "按回车关闭窗口" _

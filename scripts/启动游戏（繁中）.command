#!/bin/bash
# 跳过启动器的文件核对启动游戏，汉化不会被覆盖。启动后显示 Connecting… 时，点右下角 Launch 进入游戏。
G="$HOME/Library/Application Support/Path of Exile 2"
T="$(cd "$(dirname "$0")/../tools" && pwd)"
if pgrep -f "Path of Exile 2.app/Contents/MacOS" >/dev/null; then
  echo "游戏或启动器已经在运行。"; read -r -p "按回车关闭窗口" _; exit 0
fi
STATE=$(python3 -I "$T/state.py" "$G/Content.ggpk" 2>/dev/null)
if [ "$STATE" != "ZH" ]; then
  echo "当前不是繁中（可能刚被启动器更新还原了）。"
  echo "请先双击「一键汉化.command」，再用本脚本启动。"
  read -r -p "按回车关闭窗口" _; exit 1
fi
echo "正在启动（繁中）……出现 Connecting… 时点右下角 Launch。这个窗口可以最小化，不要关闭。"
exec "$G/Path of Exile 2.app/Contents/MacOS/Path of Exile 2" --nopatch

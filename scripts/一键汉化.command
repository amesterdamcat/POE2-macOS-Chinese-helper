#!/bin/bash
# 一键把流亡黯道2（Mac 官网版）切换成繁体中文。启动器更新后再双击一次即可。
G="$HOME/Library/Application Support/Path of Exile 2"
T="$(cd "$(dirname "$0")/../tools" && pwd)"
mkdir -p "$HOME/Library/Logs/PoE2-zh-helper"; LOG="$HOME/Library/Logs/PoE2-zh-helper/最近一次汉化.log"
fail() { echo; echo "❌ $1"; echo "（游戏文件没有被改动。日志：$LOG）"; read -r -p "按回车关闭窗口" _; exit 1; }

echo "== 流亡黯道2 繁中汉化 =="
if pgrep -f "Path of Exile 2.app/Contents/MacOS" >/dev/null; then
  fail "请先完全退出游戏和启动器，再双击运行。"
fi
[ -f "$G/Content.ggpk" ] || fail "找不到 $G/Content.ggpk"

echo "检查当前状态……"
STATE=$(python3 -I "$T/state.py" "$G/Content.ggpk" 2>>"$LOG") || fail "读取 Content.ggpk 失败"
if [ "$STATE" = "EN" ]; then
  echo "当前是英文（官方原版），先保存一份英文原版副本（APFS 克隆，几乎不占空间）……"
  rm -f "$G/Content.ggpk.official.tmp"
  cp -c "$G/Content.ggpk" "$G/Content.ggpk.official.tmp" || fail "克隆英文原版失败"
  mv -f "$G/Content.ggpk.official.tmp" "$G/Content.ggpk.official"
else
  [ -f "$G/Content.ggpk.official" ] || fail "当前已经是繁中，但找不到英文原版副本 Content.ggpk.official"
  echo "当前已经是繁中，将基于英文原版副本重新生成一次。"
fi

echo "生成繁中测试副本并打补丁……（约 1 分钟）"
rm -f "$G/Content.ggpk.patchtest"
cp -c "$G/Content.ggpk.official" "$G/Content.ggpk.patchtest" || fail "克隆测试副本失败"
if ! python3 -I "$T/patch_tw.py" "$G/Content.ggpk.patchtest" >"$LOG" 2>&1; then
  rm -f "$G/Content.ggpk.patchtest"; fail "打补丁失败（可能是游戏大改版，需要更新汉化工具）"
fi
echo "核对补丁……"
if ! python3 -I "$T/verify_tw.py" "$G/Content.ggpk.patchtest" "$G/Content.ggpk.official" >>"$LOG" 2>&1 \
   || ! grep -q "OVERALL: PASS" "$LOG"; then
  rm -f "$G/Content.ggpk.patchtest"; fail "核对没通过，已放弃这次补丁"
fi
mv -f "$G/Content.ggpk.patchtest" "$G/Content.ggpk" || fail "替换 Content.ggpk 失败"
echo
echo "✅ 已切换为繁体中文。"
echo "   请用「启动游戏（繁中）.command」启动，不要用官方启动器（它会把汉化还原）。"
read -r -p "按回车关闭窗口" _

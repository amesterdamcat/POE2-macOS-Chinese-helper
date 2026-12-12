# 流亡黯道2 繁中助手（macOS）

把 **Mac 版《流亡黯道2》（Path of Exile 2，GGG 官网独立客户端）** 的文字换成 **PC 版官方繁体中文的 1:1 译文**，并提供一键汉化、一键还原英文、一键启动。

Mac 版游戏的资源包里其实带着完整的官方繁中翻译，只是程序不让你选。本工具把这些官方译文换到英文的位置上，所以文字和 PC 繁中版一致，不是机翻。

![汉化效果](docs/showcase.png)

## 功能

- **一键汉化**：自动识别游戏目录，大约 1 分钟完成，核对全部通过才替换游戏文件。
- **一键还原英文**：用汉化前自动保存的英文原版副本还原，随时可以切回去。
- **进入游戏**：带 `--nopatch` 参数启动，跳过启动器的文件核对，避免汉化被还原。
- **安全**：所有修改先在测试副本上进行，任何一步失败都不会动正式文件。副本用 APFS 克隆，几乎不占硬盘空间。
- 界面使用游戏原版的美术、字体和音效，有背景音乐和按键音效，可以在右上角关闭。

| 主界面 | 汉化进行中 | 汉化完成 | 说明与免责 |
|---|---|---|---|
| ![](docs/screenshots/1-main.png) | ![](docs/screenshots/2-patching.png) | ![](docs/screenshots/3-done.png) | ![](docs/screenshots/4-help.png) |

## 安装

1. 到 [Releases](../../releases) 下载最新的 `POE2-zh-helper-*.dmg`。
2. 双击打开，把「流亡黯道2繁中助手」拖进「应用程序」文件夹。
3. 第一次打开时，macOS 会提示"Apple 无法验证……是否包含恶意软件"。这是因为本软件没有付费做苹果公证，**请点「完成」，不要点「移到废纸篓」**，然后任选一种方法放行（只需要做一次）：
   - **系统设置**：打开「系统设置」→「隐私与安全性」，往下拉到「安全性」，在"已阻止打开'流亡黯道2繁中助手'"旁边点 **「仍要打开」**，输入开机密码，再点「打开」。
   - **终端命令**：运行 `xattr -dr com.apple.quarantine "/Applications/流亡黯道2繁中助手.app"`，然后正常双击打开。
4. 需要 macOS 自带的 `python3`。如果弹出"安装命令行开发者工具"，点安装即可。

系统要求：Apple Silicon Mac，macOS 12 或更高版本，已安装 GGG 官网版《流亡黯道2》。Steam 版的目录结构不同，未测试。

## 使用

1. **完全退出游戏和官方启动器。**
2. 打开助手，点 **一鍵漢化**。日志里出现 ✅ 就完成了。
3. 点 **進入遊戲**。启动器显示 `Connecting…` 时，直接点右下角的 **Launch**。

**游戏更新后**：官方启动器更新时会把文字还原成英文。这时先在助手里点「還原英文」，再用官方启动器更新，最后点一次「一鍵漢化」。

**登录界面的语言请保持 English**，汉化替换的正是英文这一套文字。

## 原理

1. 游戏的所有文字都在 `Content.ggpk` 资源包里（约 147 GB）。Mac 版和 PC 版用的是同一套资料，其中 `data/balance/traditional chinese/` 下有 474 张完整的官方繁中文本表。
2. 汉化前，先用 APFS 克隆把英文原版保存为 `Content.ggpk.official`，再克隆一份测试副本 `Content.ggpk.patchtest`。
3. 在测试副本上做这几件事：
   - 把英文文本表换成繁中版本。
   - 按官方繁中模式的 `uisettings` 一比一合并界面字体配置。
   - 替换技能和属性描述文件里的文字。
   - 修正紧跟在英文字母后面的全角标点。Mac 版只能以英文模式运行，英文字体里没有全角标点，不改会显示成方框。
4. 改过的数据用 Oodle Kraken 重新打包，追加写进资源包末尾，再更新索引和目录哈希。
5. `verify_tw.py` 做全面核对：文件数量和路径、文本内容、字体配置是否会导致闪退，以及没改动的文件是否和原版逐字节一致。全部通过后，才用测试副本替换 `Content.ggpk`。

本工具不修改游戏程序本身，代码签名不受影响，也不联网、不收集任何数据。

## 已知限制

- **商城商品名称保持英文**：商品名称由服务器按客户端语言下发，Mac 版只能使用 `language=en`，所以服务器发来的是英文。商城的分类、按钮、折扣标签等界面文字是中文。
- **不能直接切换游戏语言**：Mac 版程序会拒绝 `--language zh-TW`（报错 `Failed to set language to "zh-TW"`），法语等其他语言可以正常切换。这个限制写在程序里，语言表 `languages.dat` 里繁中是启用状态。
- 用 `--nopatch` 启动时，启动器会停在 `Connecting…`，需要手动点 Launch。这样不会还原汉化（已实测）。

## 从源码构建

需要 Xcode 命令行工具（clang）和 Go 1.27 或更高版本。

```bash
git clone https://github.com/amesterdamcat/POE2-macOS-Chinese-helper.git
cd POE2-macOS-Chinese-helper
./app/build.sh       # 编译 ooz 解压库和 .app → app/build/
./app/make_dmg.sh    # 编译并打包 DMG → dist/
```

如果不需要图形界面，也可以直接双击 `scripts/` 下的 `.command` 脚本：一键汉化、启动游戏（繁中）、还原英文。

## 目录结构

```
app/            图形界面（Go + mygo WebView）
  main.go       自动识别路径、汉化、还原、启动
  web/          界面 HTML，以及取自游戏的美术、字体、音效
tools/          Python 补丁工具（只用标准库）
  patch_tw.py   在 .patchtest 副本上打繁中补丁
  verify_tw.py  核对补丁结果
  poeidx.py     读取 ggpk 和 bundle 索引
  uimerge.py    合并官方繁中 uisettings
ooz/            Oodle Kraken 解压源码（ooz，GPL-3.0）和构建脚本
scripts/        无图形界面的一键脚本
docs/           截图
```

## 致谢

- [ooz](https://github.com/powzix/ooz)（Powzix，GPL-3.0）：Oodle Kraken 解压实现。必须用 `-O0` 编译，开启优化后会静默解出错误数据。
- [mygo](https://github.com/egoist/mygo)：Go 桌面 WebView 框架。

## 免责声明

本项目是玩家个人制作的非官方工具，与 Grinding Gear Games（GGG）及其代理商无任何关联，也未经其认可。

- 修改游戏文件可能违反游戏服务条款。使用者须自行判断并承担一切风险，包括但不限于账号处分、游戏异常和数据损失。
- 本软件按"现状"提供，不作任何明示或暗示的保证。作者不对因使用或无法使用本软件造成的任何直接或间接损失负责。
- 界面中的美术、字体、音效和游戏译文版权归 GGG 及其他原权利人所有。如果权利人要求移除，请提 Issue 联系。

## 许可证

代码以 [GPL-3.0](LICENSE) 发布（因为包含 GPL-3.0 的 ooz）。游戏素材不在此许可证范围内。

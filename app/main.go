// 流亡黯道2 繁中助手：自动识别游戏路径、一键汉化、一键还原英文、一键启动。
package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/egoist/mygo"
)

//go:embed all:web
var webFS embed.FS

const appExe = "Path of Exile 2.app/Contents/MacOS/Path of Exile 2"

// version 由 build.sh 从 Info.plist 注入（-X main.version=…）。
var version = "dev"

const repo = "amesterdamcat/POE2-macOS-Chinese-helper"

type Info struct {
	Path        string `json:"path"`
	Valid       bool   `json:"valid"`
	State       string `json:"state"`    // ZH / EN / ?
	StateErr    string `json:"stateErr"` // State 为 ? 时的具体原因
	Version     string `json:"version"`
	HasOfficial bool   `json:"hasOfficial"`
	HasV1       bool   `json:"hasV1"`
	Running     bool   `json:"running"`
	Busy        bool   `json:"busy"`
	ToolsOK     bool   `json:"toolsOK"`
	ToolsDir    string `json:"toolsDir"`
	AutoDND     bool   `json:"autoDND"` // 进入游戏后自动开启勿扰模式
	DNDPerm     bool   `json:"dndPerm"` // 已获得「辅助功能」权限
	DNDMsg      string `json:"dndMsg"`  // 自动勿扰最近一次的结果
}

type Progress struct {
	Busy  bool     `json:"busy"`
	Task  string   `json:"task"`
	Lines []string `json:"lines"`
	OK    *bool    `json:"ok"`
	Pct   float64  `json:"pct"` // 0–100；0 表示没有具体进度（只显示动画）
}

type Svc struct {
	mu       sync.Mutex
	path     string
	state    string
	stateErr string
	prog     Progress
	lockf    *os.File // 游戏目录下的任务锁，子进程继承，助手被关掉也不会并发
	srvVer   string   // 补丁服务器上的最新游戏版本（缓存）
	srvAt    time.Time
	autoDND  bool
	dndMsg   string
	win      *mygo.Window
}

func home() string { h, _ := os.UserHomeDir(); return h }

func cfgFile() string {
	return filepath.Join(home(), "Library/Application Support/PoE2-zh-helper/config.json")
}

// toolsRoot 找到 tools/ 与 lib/：优先 .app 内 Resources，其次 ~/PoE2-zh。
func toolsRoot() string {
	var cands []string
	if exe, err := os.Executable(); err == nil {
		exe, _ = filepath.EvalSymlinks(exe)
		cands = append(cands, filepath.Join(filepath.Dir(exe), "../Resources"), filepath.Dir(exe))
	}
	if p, err := mygo.App.Path(mygo.PathResources); err == nil {
		cands = append(cands, p)
	}
	cands = append(cands, filepath.Join(home(), "PoE2-zh"))
	for _, c := range cands {
		if fileExists(filepath.Join(c, "tools/patch_tw.py")) && fileExists(filepath.Join(c, "lib/libooz.dylib")) {
			return filepath.Clean(c)
		}
	}
	return ""
}

func fileExists(p string) bool { st, err := os.Stat(p); return err == nil && !st.IsDir() }

func validGame(dir string) bool {
	return fileExists(filepath.Join(dir, "Content.ggpk")) && fileExists(filepath.Join(dir, appExe))
}

// Cfg 是助手自己的设置（游戏目录、自动勿扰开关）。
type Cfg struct {
	Path    string
	AutoDND bool `json:",omitempty"`
}

func loadCfg() Cfg {
	var c Cfg
	if b, err := os.ReadFile(cfgFile()); err == nil {
		json.Unmarshal(b, &c)
	}
	return c
}

func writeCfg(c Cfg) {
	os.MkdirAll(filepath.Dir(cfgFile()), 0o755)
	b, _ := json.Marshal(c)
	os.WriteFile(cfgFile(), b, 0o644)
}

func detect() string {
	if c := loadCfg(); validGame(c.Path) {
		return c.Path
	}
	for _, d := range []string{
		filepath.Join(home(), "Library/Application Support/Path of Exile 2"),
		"/Applications/Path of Exile 2",
	} {
		if validGame(d) {
			return d
		}
	}
	return ""
}

func saveCfg(p string) {
	c := loadCfg()
	c.Path = p
	writeCfg(c)
}

// gameRunning 按进程的可执行文件名判断游戏或官方启动器是否在运行。
// 只看程序本身（ps comm），不看命令行参数，避免把命令文本里恰好带着游戏路径的其他进程误判为游戏。
func gameRunning() bool {
	out, err := exec.Command("/bin/ps", "-axo", "comm=").Output()
	if err != nil {
		return false
	}
	for _, l := range strings.Split(string(out), "\n") {
		if filepath.Base(strings.TrimSpace(l)) == "Path of Exile 2" {
			return true
		}
	}
	return false
}

func python() string {
	for _, p := range []string{"/usr/bin/python3", "/opt/homebrew/bin/python3", "/usr/local/bin/python3"} {
		if fileExists(p) {
			return p
		}
	}
	return "python3"
}

const msgCLT = "缺少 macOS「命令行开发者工具」（汉化要用其中的 Python 3）。已弹出安装窗口：点「安装」，等几分钟装完后点「重新检查」。没看到窗口的话，在「终端」运行：xcode-select --install"

var cltPrompted bool

// envProblem 检查运行补丁工具需要的 Python 3 是否可用；可用返回 ""。
// 系统自带的 /usr/bin/python3 只是个壳，没装命令行开发者工具时运行不了。
func envProblem(prompt bool) string {
	py := python()
	if py == "/usr/bin/python3" && exec.Command("/usr/bin/xcode-select", "-p").Run() != nil {
		if prompt || !cltPrompted {
			cltPrompted = true
			exec.Command("/usr/bin/xcode-select", "--install").Start()
		}
		return msgCLT
	}
	out, err := exec.Command(py, "-I", "-c", "import ctypes, zlib, struct; print('ok')").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "ok") {
		if py == "/usr/bin/python3" {
			return msgCLT
		}
		return "Python 3 无法运行：" + lastLine(string(out))
	}
	return ""
}

func lastLine(s string) string {
	ls := tailLines(s, 1)
	if len(ls) == 0 {
		return "（没有输出）"
	}
	return ls[0]
}

// tailLines 返回最后 n 行非空文字。
func tailLines(s string, n int) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}

const msgPerm = "没有权限读取游戏文件。如果游戏装在外置硬盘：系统设置 → 隐私与安全性 → 文件与文件夹 → 允许本软件访问「可移除的宗卷」，然后点「重新检查」。"

// explainPy 把补丁工具的报错翻成用户看得懂的原因。
func explainPy(stderr string) string {
	l := lastLine(stderr)
	switch {
	case strings.Contains(stderr, "incompatible architecture") || strings.Contains(stderr, "mach-o file, but is an incompatible"):
		return "压缩库和这台 Mac 的芯片不兼容（目前只支持 Apple 芯片的 Mac）。"
	case strings.Contains(stderr, "Operation not permitted") || strings.Contains(stderr, "PermissionError"):
		return msgPerm
	case strings.Contains(stderr, "xcrun") || strings.Contains(stderr, "developer tools") || strings.Contains(stderr, "CommandLineTools"):
		return msgCLT
	case strings.Contains(stderr, "AssertionError") || strings.Contains(stderr, "KeyError") || strings.Contains(stderr, "struct.error") || strings.Contains(stderr, "block "):
		return "Content.ggpk 的格式认不出来（文件可能损坏、正在更新，或者游戏刚大改版）。可以先用官方启动器修复或更新游戏再试。原始错误：" + l
	}
	return "读取 Content.ggpk 失败：" + l
}

// readState 返回 ZH / EN；读不出来时返回 "?" 和原因。
func readState(ggpk string) (string, string) {
	root := toolsRoot()
	if root == "" {
		return "?", "找不到汉化工具（tools/ 和 lib/），请重新下载安装本软件。"
	}
	if f, err := os.Open(ggpk); err != nil {
		if os.IsPermission(err) {
			return "?", msgPerm
		}
		return "?", "打不开 Content.ggpk：" + err.Error()
	} else {
		f.Close()
	}
	if e := envProblem(false); e != "" {
		return "?", e
	}
	var se bytes.Buffer
	c := exec.Command(python(), "-I", filepath.Join(root, "tools/state.py"), ggpk)
	c.Stderr = &se
	out, err := c.Output()
	if err != nil {
		return "?", explainPy(se.String())
	}
	st := strings.TrimSpace(string(out))
	if st != "ZH" && st != "EN" {
		return "?", "读取 Content.ggpk 得到意外结果：" + st
	}
	return st, ""
}

func (s *Svc) Info() Info {
	s.mu.Lock()
	p, busy, ad, dm := s.path, s.prog.Busy, s.autoDND, s.dndMsg
	s.mu.Unlock()
	root := toolsRoot()
	in := Info{Path: p, Valid: validGame(p), Running: gameRunning(), Busy: busy, ToolsOK: root != "", ToolsDir: root, State: "?", Version: version,
		AutoDND: ad, DNDPerm: dndPerm(), DNDMsg: dm}
	if in.Valid {
		in.HasOfficial = fileExists(filepath.Join(p, "Content.ggpk.official"))
		in.HasV1 = fileExists(filepath.Join(p, "Content.ggpk.zh-v1"))
		s.mu.Lock()
		if s.state == "" && !busy {
			s.state, s.stateErr = readState(filepath.Join(p, "Content.ggpk"))
		}
		in.State, in.StateErr = s.state, s.stateErr
		s.mu.Unlock()
	}
	return in
}

// SetAutoDND 打开/关闭「进入游戏后自动开启勿扰模式」。打开时如果还没有辅助功能权限，弹出系统授权提示。
func (s *Svc) SetAutoDND(on bool) Info {
	s.mu.Lock()
	s.autoDND = on
	if !on {
		s.dndMsg = ""
	}
	s.mu.Unlock()
	c := loadCfg()
	c.AutoDND = on
	writeCfg(c)
	if on && !dndPerm() {
		dndRequest()
	}
	return s.Info()
}

// FitHeight 把窗口内容区调成页面内容的高度（页面算好、已按屏幕可用高度封顶）。
func (s *Svc) FitHeight(h int) {
	s.mu.Lock()
	w := s.win
	s.mu.Unlock()
	if w == nil || h < 300 {
		return
	}
	cw, _ := w.ContentSize()
	w.SetContentSize(cw, h)
}

// OpenAXSettings 打开「系统设置 → 隐私与安全性 → 辅助功能」。
func (s *Svc) OpenAXSettings() error {
	return exec.Command("/usr/bin/open", "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility").Start()
}

// Refresh 重新读取汉化状态。
func (s *Svc) Refresh() Info {
	s.mu.Lock()
	s.state = ""
	cltPrompted = false // 用户主动点「重新检查」时，如果还缺工具就再弹一次安装窗口
	s.mu.Unlock()
	return s.Info()
}

func (s *Svc) ChoosePath(ctx context.Context) (Info, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:    mygo.CallerWindow(ctx),
		Title:     "选择流亡黯道2 游戏目录",
		Message:   "请选择包含 Content.ggpk 和 Path of Exile 2.app 的文件夹",
		Directory: true,
	})
	if err != nil {
		return s.Info(), err
	}
	if len(paths) == 0 {
		return s.Info(), nil
	}
	p := paths[0]
	if !validGame(p) {
		return s.Info(), errors.New("这个文件夹里没有 Content.ggpk 和 Path of Exile 2.app")
	}
	saveCfg(p)
	s.mu.Lock()
	s.path, s.state = p, ""
	s.mu.Unlock()
	return s.Info(), nil
}

func (s *Svc) OpenFolder() {
	s.mu.Lock()
	p := s.path
	s.mu.Unlock()
	if p != "" {
		exec.Command("open", p).Start()
	}
}

func (s *Svc) GetProgress() Progress {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.prog
	p.Lines = append([]string(nil), s.prog.Lines...)
	return p
}

func (s *Svc) say(f string, a ...any) {
	s.mu.Lock()
	s.prog.Lines = append(s.prog.Lines, fmt.Sprintf(f, a...))
	s.mu.Unlock()
}

// begin 检查前置条件并占用任务锁。
func (s *Svc) begin(task string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.prog.Busy {
		return "", errors.New("已有任务在进行中")
	}
	if !validGame(s.path) {
		return "", errors.New("还没有找到游戏目录")
	}
	if gameRunning() {
		return "", errors.New("请先完全退出游戏和启动器")
	}
	lf, err := os.OpenFile(filepath.Join(s.path, ".poe2zh.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return "", err
	}
	if syscall.Flock(int(lf.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		lf.Close()
		return "", errors.New("上一次的汉化/还原还在后台进行，请等一两分钟再试")
	}
	s.lockf = lf
	s.prog = Progress{Busy: true, Task: task}
	return s.path, nil
}

// finish 结束任务。done 是成功后已知的语言状态（ZH/EN），直接记下，界面不必再花几秒重新读取 ggpk；
// 未知或失败时为 ""，下次查询时重新读取。
func (s *Svc) finish(err error, done string) {
	s.mu.Lock()
	ok := err == nil
	if err != nil {
		s.prog.Lines = append(s.prog.Lines, "❌ "+err.Error())
		var de *detailErr
		if errors.As(err, &de) && len(de.detail) > 0 {
			s.prog.Lines = append(s.prog.Lines, "—— 日志末尾 ——")
			s.prog.Lines = append(s.prog.Lines, de.detail...)
		}
		s.prog.Lines = append(s.prog.Lines, "（游戏文件没有被改动）")
	}
	s.prog.Busy, s.prog.OK, s.state, s.stateErr = false, &ok, "", ""
	if ok && done != "" {
		s.state = done
	}
	if s.lockf != nil {
		s.lockf.Close()
		s.lockf = nil
	}
	s.mu.Unlock()
}

// detailErr 是带附加说明行（例如日志末尾）的错误，界面会把说明行显示在错误下方。
type detailErr struct {
	msg    string
	detail []string
}

func (e *detailErr) Error() string { return e.msg }

// clone 用 APFS 克隆复制（几乎不占空间），先写临时文件再改名。
func clone(src, dst string) error {
	tmp := dst + ".tmp"
	os.Remove(tmp)
	if out, err := exec.Command("/bin/cp", "-c", src, tmp).CombinedOutput(); err != nil {
		os.Remove(tmp)
		o := strings.TrimSpace(string(out))
		switch {
		case strings.Contains(o, "No space left"):
			return errors.New("磁盘空间不足（至少要留 2 GB），清出空间后再试。")
		case strings.Contains(o, "not supported") || strings.Contains(o, "clonefile"):
			return errors.New("游戏所在的磁盘不是 APFS 格式（例如 exFAT 移动硬盘），无法使用克隆。请把游戏装在系统盘。原始错误：" + o)
		case strings.Contains(o, "Operation not permitted") || strings.Contains(o, "Permission denied"):
			return errors.New(msgPerm)
		}
		return fmt.Errorf("复制失败：%s", o)
	}
	return os.Rename(tmp, dst)
}

func logPath() string {
	return filepath.Join(home(), "Library/Logs/PoE2-zh-helper/最近一次汉化.log")
}

func (s *Svc) Localize() error {
	g, err := s.begin("汉化")
	if err != nil {
		return err
	}
	go func() { s.finish(s.localize(g), "ZH") }()
	return nil
}

func (s *Svc) localize(g string) error {
	root := toolsRoot()
	if root == "" {
		return errors.New("找不到汉化工具（tools/ 和 lib/）")
	}
	ggpk, off, pt := filepath.Join(g, "Content.ggpk"), filepath.Join(g, "Content.ggpk.official"), filepath.Join(g, "Content.ggpk.patchtest")
	s.say("检查运行环境……")
	s.setPct(1)
	if e := envProblem(true); e != "" {
		return errors.New(e)
	}
	s.say("检查当前状态……")
	st, why := readState(ggpk)
	s.say("检查游戏版本……")
	gv := s.gameVer(g, true)
	s.setPct(3)
	switch st {
	case "EN":
		if gv.Newer {
			return fmt.Errorf("官方已发布游戏更新（本机 %s → 最新 %s）。请先点「進入遊戲」用官方启动器更新，下载完后完全退出启动器（Cmd+Q），再回来汉化", gv.Local, gv.Server)
		}
		s.say("当前是英文原版，先保存英文原版副本（APFS 克隆）……")
		if err := clone(ggpk, off); err != nil {
			return err
		}
		if gv.Local != "" {
			os.WriteFile(officialVerFile(g), []byte(gv.Local+"\n"), 0o644)
		} else {
			os.Remove(officialVerFile(g))
		}
	case "ZH":
		if !fileExists(off) {
			return errors.New("当前已是繁中，但找不到英文原版副本 Content.ggpk.official")
		}
		if ov := officialVer(g); ov != "" && gv.Local != "" && ov != gv.Local {
			return fmt.Errorf("游戏已更新到 %s，但英文原版副本还是 %s 版，用它重新汉化会把游戏退回旧版。请点「還原英文」，再点「進入遊戲」让官方启动器更新到最新，下载完后退出启动器，再回来汉化", gv.Local, ov)
		}
		if gv.Newer {
			return fmt.Errorf("官方已发布游戏更新（本机 %s → 最新 %s）。请先点「還原英文」，再点「進入遊戲」让官方启动器更新，下载完后退出启动器，再回来汉化", gv.Local, gv.Server)
		}
		s.say("当前已是繁中，将基于英文原版副本重新生成。")
	default:
		return errors.New(why)
	}
	s.say("生成测试副本并打补丁……（约 1 分半钟）")
	s.setPct(5)
	os.Remove(pt)
	if err := clone(off, pt); err != nil {
		return err
	}
	os.MkdirAll(filepath.Dir(logPath()), 0o755)
	lf, err := os.Create(logPath())
	if err != nil {
		return err
	}
	defer lf.Close()
	run := func(script string, from, to float64, expect time.Duration, marks []mark, args ...string) error {
		line, stop := s.stage(from, to, expect, marks)
		defer stop()
		c := exec.Command(python(), append([]string{"-I", "-u", filepath.Join(root, "tools", script)}, args...)...)
		w := &lineWriter{w: lf, on: line}
		c.Stdout, c.Stderr = w, w
		s.mu.Lock()
		c.ExtraFiles = []*os.File{s.lockf}
		s.mu.Unlock()
		return c.Run()
	}
	fail := func(msg string) error {
		os.Remove(pt)
		b, _ := os.ReadFile(logPath())
		if e := explainPy(string(b)); e == msgCLT || e == msgPerm || strings.HasPrefix(e, "压缩库") {
			msg = e
		}
		return &detailErr{msg + "。完整日志：" + logPath() + "（反馈问题时请附上）", tailLines(string(b), 6)}
	}
	if err := run("patch_tw.py", 6, 45, 37*time.Second, patchMarks, pt); err != nil {
		return fail("打补丁失败（游戏可能大改版了，需要等汉化工具更新）")
	}
	s.say("核对补丁……")
	if err := run("verify_tw.py", 45, 98, 48*time.Second, verifyMarks, pt, off); err != nil {
		return fail("核对没通过，已放弃本次补丁")
	}
	if b, _ := os.ReadFile(logPath()); !strings.Contains(string(b), "OVERALL: PASS") {
		return fail("核对没通过，已放弃本次补丁")
	}
	if err := os.Rename(pt, ggpk); err != nil {
		return err
	}
	s.setPct(100)
	s.say("✅ 已切换为繁体中文。请用本软件的「启动游戏」启动，不要用官方启动器。")
	return nil
}

func (s *Svc) Restore() error {
	g, err := s.begin("还原英文")
	if err != nil {
		return err
	}
	go func() {
		s.finish(func() error {
			off := filepath.Join(g, "Content.ggpk.official")
			if !fileExists(off) {
				return errors.New("找不到英文原版副本 Content.ggpk.official")
			}
			s.say("用英文原版副本还原……")
			if err := clone(off, filepath.Join(g, "Content.ggpk")); err != nil {
				return err
			}
			s.say("✅ 已还原为英文原版。现在可以正常使用官方启动器（游戏有更新时它会自动下载）。")
			return nil
		}(), "EN")
	}()
	return nil
}

func (s *Svc) RestoreV1() error {
	g, err := s.begin("切回上一版繁中")
	if err != nil {
		return err
	}
	go func() {
		s.finish(func() error {
			v1 := filepath.Join(g, "Content.ggpk.zh-v1")
			if !fileExists(v1) {
				return errors.New("找不到上一版繁中 Content.ggpk.zh-v1")
			}
			s.say("切回上一版繁中……")
			if err := clone(v1, filepath.Join(g, "Content.ggpk")); err != nil {
				return err
			}
			s.say("✅ 已切回上一版繁中。")
			return nil
		}(), "ZH")
	}()
	return nil
}

// Launch 繁中状态下带 --nopatch 启动（跳过启动器还原），英文状态下正常启动。
func (s *Svc) Launch() (string, error) {
	s.mu.Lock()
	g, busy := s.path, s.prog.Busy
	s.mu.Unlock()
	if busy {
		return "", errors.New("请等当前任务完成")
	}
	if !validGame(g) {
		return "", errors.New("还没有找到游戏目录")
	}
	if gameRunning() {
		return "", errors.New("游戏已经在运行")
	}
	st := s.Refresh().State
	var c *exec.Cmd
	msg := "已啟動（英文原版，官方啟動器會正常更新）"
	if st == "ZH" {
		c = exec.Command(filepath.Join(g, appExe), "--nopatch")
		msg = "已啟動繁中版：等啟動器顯示 Connecting… 時，直接點右下角 Launch 進入遊戲（不會還原漢化）"
	} else {
		c = exec.Command("/usr/bin/open", filepath.Join(g, "Path of Exile 2.app"))
	}
	c.Dir = home()
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return "", err
	}
	go c.Wait()
	return msg, nil
}

// ── 游戏版本检测 ──
// 官方启动器每次更新时会向补丁服务器查询最新版本，并在 Cache/Logs/Client.txt 记一行
// "Web root: https://patch-poe2.poecdn.com/<版本>/"。本机版本取日志里最后一条，最新版本向补丁服务器查询（与启动器相同的匿名请求）。

const patchServer = "patch.pathofexile2.com:13060"

var reWebRoot = regexp.MustCompile(`patch-poe2\.poecdn\.com/([0-9]+(?:\.[0-9]+)+)/`)

// serverGameVer 向官方补丁服务器查询当前最新的游戏版本号。
func serverGameVer() (string, error) {
	c, err := net.DialTimeout("tcp", patchServer, 6*time.Second)
	if err != nil {
		return "", err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(8 * time.Second))
	if _, err := c.Write([]byte{1, 6}); err != nil {
		return "", err
	}
	var buf []byte
	tmp := make([]byte, 1024)
	for len(buf) < 8192 {
		n, err := c.Read(tmp)
		buf = append(buf, tmp[:n]...)
		// 回复里是 UTF-16LE 字符串，网址都是 ASCII，去掉 0 字节即可匹配
		if m := reWebRoot.FindSubmatch(bytes.ReplaceAll(buf, []byte{0}, nil)); m != nil {
			return string(m[1]), nil
		}
		if err != nil {
			break
		}
	}
	return "", errors.New("补丁服务器的回复里没有版本号")
}

// localGameVer 从游戏日志里找最后一次官方启动器更新到的版本；找不到返回 ""。
func localGameVer(g string) string {
	f, err := os.Open(filepath.Join(g, "Cache/Logs/Client.txt"))
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	key := []byte("Web root: https://patch-poe2.poecdn.com/")
	const chunk = 8 << 20
	for end := st.Size(); end > 0; {
		start := end - chunk
		if start < 0 {
			start = 0
		}
		hi := end + 128 // 与上一块重叠一点，避免一行被切在两块之间
		if hi > st.Size() {
			hi = st.Size()
		}
		buf := make([]byte, hi-start)
		if _, err := f.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
			return ""
		}
		if i := bytes.LastIndex(buf, key); i >= 0 {
			if m := reWebRoot.FindSubmatch(buf[i:]); m != nil {
				return string(m[1])
			}
		}
		end = start
	}
	return ""
}

func officialVerFile(g string) string { return filepath.Join(g, "Content.ggpk.official.version") }

// officialVer 是英文原版副本对应的游戏版本（v1.0.3 起汉化时记录；旧副本没有记录则为 ""）。
func officialVer(g string) string {
	b, _ := os.ReadFile(officialVerFile(g))
	return strings.TrimSpace(string(b))
}

// GameVer 是本机游戏版本与官方最新版本的比较结果。
type GameVer struct {
	Local  string `json:"local"`  // 本机（最后一次官方启动器更新到的版本）
	Server string `json:"server"` // 官方补丁服务器上的最新版本
	Newer  bool   `json:"newer"`  // 官方有更新还没装
	Err    string `json:"err"`    // 查询服务器失败的原因
}

// serverVer 带 1 分钟缓存地查询最新版本。
func (s *Svc) serverVer(force bool) (string, error) {
	s.mu.Lock()
	v, at := s.srvVer, s.srvAt
	s.mu.Unlock()
	if !force && v != "" && time.Since(at) < time.Minute {
		return v, nil
	}
	v, err := serverGameVer()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.srvVer, s.srvAt = v, time.Now()
	s.mu.Unlock()
	return v, nil
}

func (s *Svc) gameVer(g string, force bool) GameVer {
	r := GameVer{Local: localGameVer(g)}
	v, err := s.serverVer(force)
	if err != nil {
		r.Err = "查不到官方最新版本（网络不通？）"
		return r
	}
	r.Server = v
	r.Newer = r.Local != "" && newerThan(v, r.Local)
	return r
}

// GameVersion 给界面用：比较本机游戏版本和官方最新版本。
func (s *Svc) GameVersion(force bool) GameVer {
	s.mu.Lock()
	g := s.path
	s.mu.Unlock()
	if !validGame(g) {
		return GameVer{}
	}
	return s.gameVer(g, force)
}

// UpdateGame 为官方更新做准备：繁中状态先还原英文，然后打开官方启动器让它更新。
func (s *Svc) UpdateGame() error {
	g, err := s.begin("更新遊戲")
	if err != nil {
		return err
	}
	go func() {
		s.finish(func() error {
			st, why := readState(filepath.Join(g, "Content.ggpk"))
			switch st {
			case "ZH":
				off := filepath.Join(g, "Content.ggpk.official")
				if !fileExists(off) {
					return errors.New("找不到英文原版副本 Content.ggpk.official，无法还原")
				}
				s.say("先用英文原版副本还原……")
				if err := clone(off, filepath.Join(g, "Content.ggpk")); err != nil {
					return err
				}
			case "EN":
			default:
				return errors.New(why)
			}
			s.say("打开官方启动器……")
			if err := exec.Command("/usr/bin/open", filepath.Join(g, "Path of Exile 2.app")).Run(); err != nil {
				return fmt.Errorf("打不开官方启动器：%v", err)
			}
			s.say("✅ 官方启动器已打开，它会自动下载更新。下载完成后先完全退出启动器（Cmd+Q），再回来点「一鍵漢化」。")
			return nil
		}(), "")
	}()
	return nil
}

// Update 是 GitHub 最新 Release 的信息。
type Update struct {
	Current string `json:"current"`
	Latest  string `json:"latest"`
	Newer   bool   `json:"newer"`
	Title   string `json:"title"`
	Notes   string `json:"notes"`
	Date    string `json:"date"`
	URL     string `json:"url"` // Release 页面
	DMG     string `json:"dmg"` // DMG 直链
}

// verParts 把 "v1.2.3" 解析成 [1 2 3]。
func verParts(v string) []int {
	var out []int
	for _, p := range strings.Split(strings.TrimPrefix(strings.TrimSpace(v), "v"), ".") {
		n, _ := strconv.Atoi(strings.TrimFunc(p, func(r rune) bool { return r < '0' || r > '9' }))
		out = append(out, n)
	}
	return out
}

func newerThan(a, b string) bool {
	x, y := verParts(a), verParts(b)
	for i := 0; i < len(x) || i < len(y); i++ {
		var m, n int
		if i < len(x) {
			m = x[i]
		}
		if i < len(y) {
			n = y[i]
		}
		if m != n {
			return m > n
		}
	}
	return false
}

// CheckUpdate 读取 GitHub 上最新的 Release，和当前版本比较。只发一个匿名请求，不上传任何信息。
func (s *Svc) CheckUpdate() (Update, error) {
	u := Update{Current: version}
	req, _ := http.NewRequest("GET", "https://api.github.com/repos/"+repo+"/releases/latest", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "poe2zh-helper")
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return u, errors.New("连不上 GitHub，请检查网络后再试")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return u, fmt.Errorf("GitHub 返回 %d，请稍后再试", resp.StatusCode)
	}
	var r struct {
		TagName     string `json:"tag_name"`
		Name        string `json:"name"`
		Body        string `json:"body"`
		HTMLURL     string `json:"html_url"`
		PublishedAt string `json:"published_at"`
		Assets      []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return u, errors.New("读不懂 GitHub 返回的内容")
	}
	u.Latest, u.Title, u.Notes, u.URL = strings.TrimPrefix(r.TagName, "v"), r.Name, r.Body, r.HTMLURL
	if len(r.PublishedAt) >= 10 {
		u.Date = r.PublishedAt[:10]
	}
	for _, a := range r.Assets {
		if strings.HasSuffix(strings.ToLower(a.Name), ".dmg") {
			u.DMG = a.URL
		}
	}
	u.Newer = version != "dev" && newerThan(u.Latest, version)
	return u, nil
}

// OpenURL 用默认浏览器打开本项目在 GitHub 上的链接（只允许本仓库）。
func (s *Svc) OpenURL(u string) error {
	if !strings.HasPrefix(u, "https://github.com/"+repo+"/") {
		return errors.New("不允许打开这个链接")
	}
	return exec.Command("/usr/bin/open", u).Start()
}

func main() {
	s := &Svc{path: detect(), autoDND: loadCfg().AutoDND}
	if os.Getenv("POE2ZH_SNAPSHOT") == "" {
		go s.dndLoop()
	}
	mygo.Bind(s)
	web, _ := fs.Sub(webFS, "web")
	mygo.SetFrontend(web)
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{Title: "流亡黯道2 繁中助手", URL: "/", Width: 580, Height: 940})
		s.mu.Lock()
		s.win = win
		s.mu.Unlock()
		if out := os.Getenv("POE2ZH_SNAPSHOT"); out != "" { // 自检：逐个界面状态截图后退出（只改界面，不调用任何操作）
			go func() {
				time.Sleep(8 * time.Second)
				shot := func(name string) {
					if png, err := win.CapturePage(); err == nil {
						os.WriteFile(out+"-"+name+".png", png, 0o644)
					}
				}
				shot("real")
				win.Page().Eval("window.__noPoll = true; if (window.__still) document.head.insertAdjacentHTML('beforeend', '<style>*{animation:none!important;transition:none!important}</style>')")
				for _, k := range []string{"en", "busy", "done", "missing", "running", "help", "fail", "update", "gupdate"} {
					win.Page().Eval("window.__demo('" + k + "')")
					time.Sleep(2500 * time.Millisecond)
					win.CapturePage()
					time.Sleep(300 * time.Millisecond)
					shot(k)
				}
				win.Page().Eval("document.getElementById('app').scrollTop = 1e9; window.__demo('en')")
				time.Sleep(2500 * time.Millisecond)
				win.CapturePage()
				time.Sleep(300 * time.Millisecond)
				shot("bottom")
				mygo.App.Quit()
			}()
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

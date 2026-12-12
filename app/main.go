// 流亡黯道2 繁中助手：自动识别游戏路径、一键汉化、一键还原英文、一键启动。
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/egoist/mygo"
)

//go:embed all:web
var webFS embed.FS

const appExe = "Path of Exile 2.app/Contents/MacOS/Path of Exile 2"

type Info struct {
	Path        string `json:"path"`
	Valid       bool   `json:"valid"`
	State       string `json:"state"` // ZH / EN / ?
	HasOfficial bool   `json:"hasOfficial"`
	HasV1       bool   `json:"hasV1"`
	Running     bool   `json:"running"`
	Busy        bool   `json:"busy"`
	ToolsOK     bool   `json:"toolsOK"`
	ToolsDir    string `json:"toolsDir"`
}

type Progress struct {
	Busy  bool     `json:"busy"`
	Task  string   `json:"task"`
	Lines []string `json:"lines"`
	OK    *bool    `json:"ok"`
}

type Svc struct {
	mu    sync.Mutex
	path  string
	state string
	prog  Progress
	lockf *os.File // 游戏目录下的任务锁，子进程继承，助手被关掉也不会并发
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

func detect() string {
	var c struct{ Path string }
	if b, err := os.ReadFile(cfgFile()); err == nil && json.Unmarshal(b, &c) == nil && validGame(c.Path) {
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
	os.MkdirAll(filepath.Dir(cfgFile()), 0o755)
	b, _ := json.Marshal(map[string]string{"Path": p})
	os.WriteFile(cfgFile(), b, 0o644)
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

func readState(ggpk string) string {
	root := toolsRoot()
	if root == "" {
		return "?"
	}
	out, err := exec.Command(python(), "-I", filepath.Join(root, "tools/state.py"), ggpk).Output()
	if err != nil {
		return "?"
	}
	return strings.TrimSpace(string(out))
}

func (s *Svc) Info() Info {
	s.mu.Lock()
	p, busy := s.path, s.prog.Busy
	s.mu.Unlock()
	root := toolsRoot()
	in := Info{Path: p, Valid: validGame(p), Running: gameRunning(), Busy: busy, ToolsOK: root != "", ToolsDir: root, State: "?"}
	if in.Valid {
		in.HasOfficial = fileExists(filepath.Join(p, "Content.ggpk.official"))
		in.HasV1 = fileExists(filepath.Join(p, "Content.ggpk.zh-v1"))
		s.mu.Lock()
		if s.state == "" && !busy {
			s.state = readState(filepath.Join(p, "Content.ggpk"))
		}
		in.State = s.state
		s.mu.Unlock()
	}
	return in
}

// Refresh 重新读取汉化状态。
func (s *Svc) Refresh() Info {
	s.mu.Lock()
	s.state = ""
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

func (s *Svc) finish(err error) {
	s.mu.Lock()
	ok := err == nil
	if err != nil {
		s.prog.Lines = append(s.prog.Lines, "❌ "+err.Error(), "（游戏文件没有被改动）")
	}
	s.prog.Busy, s.prog.OK, s.state = false, &ok, ""
	if s.lockf != nil {
		s.lockf.Close()
		s.lockf = nil
	}
	s.mu.Unlock()
}

// clone 用 APFS 克隆复制（几乎不占空间），先写临时文件再改名。
func clone(src, dst string) error {
	tmp := dst + ".tmp"
	os.Remove(tmp)
	if out, err := exec.Command("/bin/cp", "-c", src, tmp).CombinedOutput(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("复制失败：%s", strings.TrimSpace(string(out)))
	}
	return os.Rename(tmp, dst)
}

func logPath() string { return filepath.Join(home(), "Library/Logs/PoE2-zh-helper/最近一次汉化.log") }

func (s *Svc) Localize() error {
	g, err := s.begin("汉化")
	if err != nil {
		return err
	}
	go func() { s.finish(s.localize(g)) }()
	return nil
}

func (s *Svc) localize(g string) error {
	root := toolsRoot()
	if root == "" {
		return errors.New("找不到汉化工具（tools/ 和 lib/）")
	}
	ggpk, off, pt := filepath.Join(g, "Content.ggpk"), filepath.Join(g, "Content.ggpk.official"), filepath.Join(g, "Content.ggpk.patchtest")
	s.say("检查当前状态……")
	switch st := readState(ggpk); st {
	case "EN":
		s.say("当前是英文原版，先保存英文原版副本（APFS 克隆）……")
		if err := clone(ggpk, off); err != nil {
			return err
		}
	case "ZH":
		if !fileExists(off) {
			return errors.New("当前已是繁中，但找不到英文原版副本 Content.ggpk.official")
		}
		s.say("当前已是繁中，将基于英文原版副本重新生成。")
	default:
		return errors.New("读取 Content.ggpk 失败")
	}
	s.say("生成测试副本并打补丁……（约 1 分钟）")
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
	run := func(script string, args ...string) error {
		c := exec.Command(python(), append([]string{"-I", filepath.Join(root, "tools", script)}, args...)...)
		c.Stdout, c.Stderr = lf, lf
		s.mu.Lock()
		c.ExtraFiles = []*os.File{s.lockf}
		s.mu.Unlock()
		return c.Run()
	}
	if err := run("patch_tw.py", pt); err != nil {
		os.Remove(pt)
		return errors.New("打补丁失败（可能游戏大改版，需要更新汉化工具）。日志：" + logPath())
	}
	s.say("核对补丁……")
	if err := run("verify_tw.py", pt, off); err != nil {
		os.Remove(pt)
		return errors.New("核对没通过，已放弃本次补丁。日志：" + logPath())
	}
	if b, _ := os.ReadFile(logPath()); !strings.Contains(string(b), "OVERALL: PASS") {
		os.Remove(pt)
		return errors.New("核对没通过，已放弃本次补丁。日志：" + logPath())
	}
	if err := os.Rename(pt, ggpk); err != nil {
		return err
	}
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
			s.say("✅ 已还原为英文原版。现在可以正常使用官方启动器。")
			return nil
		}())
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
		}())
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

func main() {
	s := &Svc{path: detect()}
	mygo.Bind(s)
	web, _ := fs.Sub(webFS, "web")
	mygo.SetFrontend(web)
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{Title: "流亡黯道2 繁中助手", URL: "/", Width: 580, Height: 940})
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
				for _, k := range []string{"en", "busy", "done", "missing", "running", "help"} {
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

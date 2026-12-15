// 自动勿扰：进入游戏后替玩家在聊天框输入 /dnd。
// Mac 版官方客户端解析某些世界/交易频道消息时会抛出 Network::DeserialisationFailure 闪退，
// 开启勿扰模式后不再收到这些消息。勿扰模式每次重开游戏都会失效，所以每次登录后补一次。
//
// 做法：读取游戏日志 Cache/Logs/Client.txt 新增的行——登录后第一次读完地图（[LOADING SCREEN]）
// 等几秒，没看到「勿擾模式啟動」就模拟按键「回车 /dnd 回车」，只发给游戏进程，
// 而且只在游戏是最前面的窗口时才发。看到「勿擾模式關閉」说明原本已开启、被切掉了，再补一次。
// 默认关闭，需要用户在界面里手动打开，并在系统设置里允许「辅助功能」。
package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework ApplicationServices -framework AppKit
#include <ApplicationServices/ApplicationServices.h>
#import <AppKit/AppKit.h>
#include <unistd.h>

static int axPerm(void) { return CGPreflightPostEventAccess() ? 1 : 0; }
static int axRequest(void) { return CGRequestPostEventAccess() ? 1 : 0; }

static int frontPid(void) {
	@autoreleasepool {
		NSRunningApplication *a = [[NSWorkspace sharedWorkspace] frontmostApplication];
		return a ? (int)a.processIdentifier : 0;
	}
}

// key 发送一次按键（按下+松开）：同时带虚拟键码和字符串，不受键盘布局影响。
// toPid=1 时只投递给该进程；否则投递到系统输入流（调用前已确认游戏在最前面）。gap 是事件之间的间隔（微秒）。
static void key(int pid, int toPid, CGKeyCode code, const UniChar *str, int n, int gap) {
	CGEventSourceRef src = CGEventSourceCreate(kCGEventSourceStateHIDSystemState);
	for (int down = 1; down >= 0; down--) {
		CGEventRef e = CGEventCreateKeyboardEvent(src, code, down ? true : false);
		CGEventSetFlags(e, 0);
		if (n > 0) CGEventKeyboardSetUnicodeString(e, n, str);
		if (toPid) CGEventPostToPid((pid_t)pid, e); else CGEventPost(kCGHIDEventTap, e);
		CFRelease(e);
		if (gap) usleep(gap);
	}
	if (src) CFRelease(src);
}

// typeDND 输入「回车 /dnd 回车」。
// mode 0：「/dnd」作为一次按键整串送出，总共 3 次按键，几乎瞬间完成；
// mode 1：逐字快速输入（约 0.05 秒）；mode 2：逐字慢速输入（约 0.6 秒），给反应慢的情况重试用。
static void typeDND(int pid, int toPid, int mode) {
	static const UniChar cmd[] = {'/', 'd', 'n', 'd'};
	static const CGKeyCode codes[] = {44, 2, 45, 2};
	int gap = mode == 2 ? 30000 : 1000, open = mode == 2 ? 150000 : (mode == 1 ? 20000 : 8000);
	key(pid, toPid, 36, 0, 0, gap);   // Return：打开聊天框
	usleep(open);
	if (mode == 0) {
		key(pid, toPid, 44, cmd, 4, gap);
	} else {
		for (int i = 0; i < 4; i++) key(pid, toPid, codes[i], &cmd[i], 1, gap);
	}
	usleep(mode == 2 ? 60000 : 4000);
	key(pid, toPid, 36, 0, 0, gap);   // Return：发送
}
*/
import "C"

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

func dndRequest() bool { return C.axRequest() == 1 }

// 以下几个做成变量，测试时可替换成假的，不真的发送按键。
var (
	dndPerm  = func() bool { return C.axPerm() == 1 }
	frontPid = func() int { return int(C.frontPid()) }
	typeDND  = func(pid int, toPid bool, mode int) {
		t := C.int(0)
		if toPid {
			t = 1
		}
		C.typeDND(C.int(pid), t, C.int(mode))
	}
)

var (
	reLogPid  = regexp.MustCompile(`\[[A-Z]+ Client (\d+)\]`)
	reLogin   = regexp.MustCompile(`Connected to [a-z0-9.-]*login\.pathofexile2?\.com`)
	reLoaded  = regexp.MustCompile(`\[LOADING SCREEN\] \(`)
	reDNDOn   = regexp.MustCompile(`勿擾模式啟動|勿扰模式启动|DND mode is (?:now )?ON`)
	reDNDOff  = regexp.MustCompile(`勿擾模式(?:已)?關閉|勿扰模式(?:已)?关闭|DND mode is (?:now )?OFF`)
	dndWaitOn = 500 * time.Millisecond // 读完地图后等服务器提示「已在勿扰模式」的时间
	dndRetry  = 5 * time.Second        // 发出 /dnd 后等结果的时间
	dndMaxTry = 4
	dndGiveUp = 10 * time.Minute // 游戏一直不在最前面就放弃这次
)

// dndLog 记下自动勿扰每一步的判断，便于排查：~/Library/Logs/PoE2-zh-helper/自动勿扰.log
var dndLogPath = filepath.Join(home(), "Library/Logs/PoE2-zh-helper/自动勿扰.log")

func dndLog(f string, a ...any) {
	p := dndLogPath
	os.MkdirAll(filepath.Dir(p), 0o755)
	if st, err := os.Stat(p); err == nil && st.Size() > 1<<20 {
		os.Remove(p)
	}
	lf, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	fmt.Fprintf(lf, "%s "+f+"\n", append([]any{time.Now().Format("2006-01-02 15:04:05.000")}, a...)...)
	lf.Close()
}

func (s *Svc) setDNDMsg(m string) {
	dndLog("结果：%s", m)
	s.mu.Lock()
	s.dndMsg = time.Now().Format("15:04") + " " + m
	s.mu.Unlock()
}

// dndLoop 常驻后台：开关打开时跟踪游戏日志，每次登录后确保勿扰模式开启。
func (s *Svc) dndLoop() {
	var (
		f          *os.File
		logPath    string
		carry      []byte // 上次读到的半行
		pending    bool   // 这次登录还没确认勿扰已开启
		pid        int
		loaded     time.Time
		sent       time.Time
		tries      int
		waitLogged int
	)
	buf := make([]byte, 256<<10)
	reset := func() { pending, loaded, sent, tries = false, time.Time{}, time.Time{}, 0 }
	for ; ; time.Sleep(200 * time.Millisecond) {
		s.mu.Lock()
		on, g := s.autoDND, s.path
		s.mu.Unlock()
		p := filepath.Join(g, "Cache/Logs/Client.txt")
		if f != nil && (!on || p != logPath) {
			f.Close()
			f, logPath, carry = nil, "", nil
			reset()
		}
		if !on || g == "" {
			continue
		}
		if f == nil {
			var err error
			if f, err = os.Open(p); err != nil {
				f = nil
				continue
			}
			f.Seek(0, io.SeekEnd) // 只看打开开关之后的新日志
			logPath = p
			dndLog("开始跟踪游戏日志 %s（辅助功能权限：%v）", p, dndPerm())
		}
		if st, err := os.Stat(p); err == nil {
			if pos, _ := f.Seek(0, io.SeekCurrent); st.Size() < pos { // 日志被截断或重建
				f.Close()
				f, logPath, carry = nil, "", nil
				continue
			}
		}
		var lines []string
		for {
			n, _ := f.Read(buf)
			if n <= 0 {
				break
			}
			carry = append(carry, buf[:n]...)
			for {
				i := bytes.IndexByte(carry, '\n')
				if i < 0 {
					break
				}
				lines = append(lines, string(carry[:i]))
				carry = carry[i+1:]
			}
		}
		if len(carry) > 1<<20 { // 不正常的超长行，丢掉
			carry = nil
		}
		for _, line := range lines {
			m := reLogPid.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			lp, _ := strconv.Atoi(m[1])
			switch {
			case reLogin.MatchString(line):
				if !pending || lp != pid {
					reset()
					pending, pid = true, lp
					dndLog("检测到登录（游戏进程 %d）", lp)
				}
			case lp != pid:
			case reDNDOn.MatchString(line):
				if pending {
					if tries > 0 {
						s.setDNDMsg("已自動開啟勿擾模式")
					} else {
						s.setDNDMsg("勿擾模式已是開啟狀態")
					}
				}
				reset()
			case reDNDOff.MatchString(line):
				dndLog("日志显示勿扰模式被关闭")
				if pending && !sent.IsZero() { // 原本已开启，刚才那次把它切掉了，马上再补一次
					sent = time.Time{}
				}
			case reLoaded.MatchString(line):
				if pending && loaded.IsZero() {
					loaded = time.Now()
					dndLog("已进入地图，%v 后检查勿扰状态", dndWaitOn)
				}
			}
		}
		if !pending || loaded.IsZero() {
			continue
		}
		now := time.Now()
		if now.Sub(loaded) < dndWaitOn || (!sent.IsZero() && now.Sub(sent) < dndRetry) {
			continue
		}
		if tries >= dndMaxTry || now.Sub(loaded) > dndGiveUp {
			s.setDNDMsg("沒能自動開啟勿擾模式，請在聊天框手動輸入 /dnd")
			reset()
			continue
		}
		if !dndPerm() { // 等玩家在系统设置里允许（不放弃，直到超时）
			if waitLogged != -pid {
				waitLogged = -pid
				s.setDNDMsg("缺少「輔助使用」權限：允許後請重新打開本軟體")
			}
			continue
		}
		if fp := frontPid(); fp != pid { // 游戏不在最前面：等玩家切回游戏，免得按键打进别的程序
			if waitLogged != pid {
				waitLogged = pid
				dndLog("等待游戏切到最前面（最前面的是进程 %d，游戏是 %d）", fp, pid)
			}
			continue
		}
		// 依次尝试：整串瞬间输入 → 逐字快速 → 逐字慢速（都只投递给游戏进程）→ 逐字慢速走系统输入流（此时游戏确定在最前面）
		mode, toPid := []int{0, 1, 2, 2}[tries%4], tries < 3
		dndLog("发送 /dnd（第 %d 次，%s，%s）", tries+1, map[bool]string{true: "只投递给游戏进程", false: "系统输入流"}[toPid], []string{"整串瞬间", "逐字快速", "逐字慢速"}[mode])
		typeDND(pid, toPid, mode)
		tries++
		sent = time.Now()
	}
}

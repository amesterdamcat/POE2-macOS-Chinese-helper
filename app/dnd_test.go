package main

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestDNDLoop(t *testing.T) {
	dndWaitOn, dndRetry = 300*time.Millisecond, 1500*time.Millisecond
	g := t.TempDir()
	dndLogPath = filepath.Join(g, "dnd.log")
	os.MkdirAll(filepath.Join(g, "Cache/Logs"), 0o755)
	lp := filepath.Join(g, "Cache/Logs/Client.txt")
	os.WriteFile(lp, []byte("2026/12/15 10:00:00 1 x [INFO Client 777] Connected to hkg.login.pathofexile2.com in 2ms.\n"), 0o644) // 开关打开前的旧日志，应忽略
	var mu sync.Mutex
	front, sent := 0, []bool{}
	dndPerm = func() bool { return true }
	frontPid = func() int { mu.Lock(); defer mu.Unlock(); return front }
	typeDND = func(pid int, toPid bool, mode int) { mu.Lock(); sent = append(sent, toPid); mu.Unlock() }
	f, _ := os.OpenFile(lp, os.O_APPEND|os.O_WRONLY, 0)
	w := func(l string) { f.WriteString("2026/12/15 10:00:01 1 x [INFO Client 4242] " + l + "\n") }
	nsent := func() int { mu.Lock(); defer mu.Unlock(); return len(sent) }
	s := &Svc{path: g, autoDND: true}
	go s.dndLoop()
	time.Sleep(700 * time.Millisecond)

	// 1. 登录→读完地图，游戏不在最前面：不发
	w("Connected to hkg.login.pathofexile2.com in 2ms.")
	w("[SCENE] Set Source [皆伐營地]")
	f.WriteString("2026/12/15 10:00:02 1 x [INFO Client 4242] [LOADING SCREEN] (皆伐營地) Dura") // 半行
	time.Sleep(300 * time.Millisecond)
	f.WriteString("tion = 1.2 seconds\n")
	time.Sleep(1200 * time.Millisecond)
	if n := nsent(); n != 0 {
		t.Fatalf("sent %d while game not front", n)
	}
	// 2. 切回游戏：发一次（先投递给进程）
	mu.Lock()
	front = 4242
	mu.Unlock()
	time.Sleep(900 * time.Millisecond)
	if n := nsent(); n != 1 || !sent[0] {
		t.Fatalf("want 1 toPid send, got %v", sent)
	}
	// 3. 日志显示被切成关闭（原本已开）→ 立刻再补一次（走系统输入流）
	w(": 勿擾模式關閉。")
	time.Sleep(900 * time.Millisecond)
	if n := nsent(); n != 2 {
		t.Fatalf("want 2nd send, got %v", sent)
	}
	// 4. 开启成功 → 不再发
	w(`: 勿擾模式啟動。自動回覆 "此流亡者正在勿擾模式中。"`)
	time.Sleep(1500 * time.Millisecond)
	s.mu.Lock()
	m := s.dndMsg
	s.mu.Unlock()
	if n := nsent(); n != 2 {
		t.Fatalf("sent after ON: %v", sent)
	}
	t.Log("msg:", m)
	// 5. 换图时服务器提示已开启：不发
	w("[LOADING SCREEN] (不朽帝國之墓) Duration = 1 seconds")
	w(`: 勿擾模式啟動。自動回覆 "此流亡者正在勿擾模式中。"`)
	time.Sleep(1200 * time.Millisecond)
	// 6. 重新登录且服务器已提示开启：不发
	w("Connected to hkg.login.pathofexile2.com in 2ms.")
	w("[LOADING SCREEN] (皆伐營地) Duration = 1 seconds")
	w(`: 勿擾模式啟動。自動回覆 "此流亡者正在勿擾模式中。"`)
	time.Sleep(1200 * time.Millisecond)
	if n := nsent(); n != 2 {
		t.Fatalf("sent when already on: %v", sent)
	}
	s.mu.Lock()
	m = s.dndMsg
	s.mu.Unlock()
	t.Log("msg:", m)
	// 7. 关掉开关后再登录：不发
	s.mu.Lock()
	s.autoDND = false
	s.mu.Unlock()
	time.Sleep(700 * time.Millisecond)
	w("Connected to hkg.login.pathofexile2.com in 2ms.")
	w("[LOADING SCREEN] (皆伐營地) Duration = 1 seconds")
	time.Sleep(1200 * time.Millisecond)
	if n := nsent(); n != 2 {
		t.Fatalf("sent while disabled: %v", sent)
	}
	// 8. 一直没回应：最多 dndMaxTry 次后放弃
	s.mu.Lock()
	s.autoDND = true
	s.mu.Unlock()
	time.Sleep(700 * time.Millisecond)
	w("Connected to hkg.login.pathofexile2.com in 2ms.")
	w("[LOADING SCREEN] (皆伐營地) Duration = 1 seconds")
	time.Sleep(8 * time.Second)
	s.mu.Lock()
	m = s.dndMsg
	s.mu.Unlock()
	if n := nsent(); n != 2+dndMaxTry {
		t.Fatalf("want %d sends, got %v", 2+dndMaxTry, sent)
	}
	t.Log("msg:", m)
}

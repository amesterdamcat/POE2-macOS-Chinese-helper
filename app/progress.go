// 汉化进度：按脚本输出里的里程碑推进，里程碑之间按实测耗时平滑前进（不会超过下一个里程碑）。
package main

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"time"
)

type mark struct {
	key  string  // 脚本输出里出现这段文字
	frac float64 // 表示这一阶段完成了多少（0–1）
}

// 实测（M 系列 Mac，PoE2 1.0.0.4.3）：patch_tw.py 约 37 秒，verify_tw.py 约 48 秒。
var (
	patchMarks  = []mark{{"index ", .10}, {"tables:", .61}, {"uisettings:", .62}, {"csd files", .82}, {"punctuation", .94}, {"built raw bundles", .97}, {"done;", 1}}
	verifyMarks = []mark{{"path list identical", .13}, {"english tables hold", .36}, {"tables themselves", .76}, {"csd other language", .77}, {"random untouched", .995}, {"OVERALL", 1}}
)

func (s *Svc) setPct(p float64) {
	s.mu.Lock()
	if p > s.prog.Pct {
		s.prog.Pct = p
	}
	s.mu.Unlock()
}

// stage 让进度在 [from, to] 之间推进；返回逐行喂脚本输出的函数和结束函数。
func (s *Svc) stage(from, to float64, expect time.Duration, marks []mark) (func(string), func()) {
	var mu sync.Mutex
	done := make(chan struct{})
	last := 0 // 已经到达的里程碑个数
	t0 := time.Now()
	cur := func() float64 {
		mu.Lock()
		defer mu.Unlock()
		lo, hi := 0.0, 1.0
		if last > 0 {
			lo = marks[last-1].frac
		}
		if last < len(marks) {
			hi = marks[last].frac - 0.005
		}
		f := time.Since(t0).Seconds() / expect.Seconds()
		if f > hi {
			f = hi
		}
		if f < lo {
			f = lo
		}
		return from + (to-from)*f
	}
	go func() {
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				s.setPct(cur())
			}
		}
	}()
	line := func(l string) {
		mu.Lock()
		for i := last; i < len(marks); i++ {
			if strings.Contains(l, marks[i].key) {
				last = i + 1
				break
			}
		}
		mu.Unlock()
		s.setPct(cur())
	}
	stop := func() { close(done); s.setPct(to) }
	return line, stop
}

// lineWriter 把写入的内容原样转给 w，同时按行回调。
type lineWriter struct {
	w   io.Writer
	on  func(string)
	buf []byte
}

func (l *lineWriter) Write(b []byte) (int, error) {
	l.buf = append(l.buf, b...)
	for {
		i := bytes.IndexByte(l.buf, '\n')
		if i < 0 {
			break
		}
		l.on(string(l.buf[:i]))
		l.buf = l.buf[i+1:]
	}
	return l.w.Write(b)
}

package main

import (
	"testing"
	"time"
)

func TestStage(t *testing.T) {
	s := &Svc{}
	get := func() float64 { s.mu.Lock(); defer s.mu.Unlock(); return s.prog.Pct }
	line, stop := s.stage(6, 45, 2*time.Second, patchMarks)
	time.Sleep(600 * time.Millisecond) // 时间到了 30%，但还没到第一个里程碑（10%）：停在 10% 前
	if p := get(); p < 6 || p > 6+39*0.10 {
		t.Fatalf("before first mark: %.2f", p)
	}
	line("[  3.7s] index 178670173 bytes")
	time.Sleep(300 * time.Millisecond)
	if p := get(); p < 6+39*0.10 || p > 6+39*0.61 {
		t.Fatalf("after index: %.2f", p)
	}
	line("[ 30.8s] csd files: 793 blocks swapped") // 跳过中间的里程碑也可以
	p1 := get()
	if p1 < 6+39*0.82-0.01 {
		t.Fatalf("after csd: %.2f", p1)
	}
	time.Sleep(3 * time.Second) // 时间早超了：不超过下一个里程碑
	if p := get(); p > 6+39*0.94 || p < p1 {
		t.Fatalf("capped: %.2f", p)
	}
	stop()
	if p := get(); p != 45 {
		t.Fatalf("stop: %.2f", p)
	}
	line2, stop2 := s.stage(45, 98, time.Second, verifyMarks)
	line2("OVERALL: PASS")
	stop2()
	if p := get(); p != 98 {
		t.Fatalf("verify end: %.2f", p)
	}
}

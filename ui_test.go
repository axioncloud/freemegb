package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/axioncloud/freemegb/core"
	"github.com/gotk3/gotk3/gtk"
)

func TestPlayerIntegration(t *testing.T) {
	if os.Getenv("FREEMEGB_GUI_TEST") != "1" {
		t.Skip("requires a display; run under Xvfb with FREEMEGB_GUI_TEST=1")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := gtk.InitCheck(nil); err != nil {
		t.Fatal(err)
	}
	p := newPlayer()
	defer func() {
		p.closed = true
		p.window.Destroy()
		for gtk.EventsPending() {
			gtk.MainIterationDo(false)
		}
	}()
	p.window.ShowAll()
	if p.play.GetSensitive() || p.step.GetSensitive() {
		t.Fatal("execution controls enabled without a cartridge")
	}
	p.singleStep()
	p.resetMachine()
	p.toggle()

	path := filepath.Join(t.TempDir(), "demo.gb")
	if err := os.WriteFile(path, diagnosticROM(), 0600); err != nil {
		t.Fatal(err)
	}
	load := func(path string) {
		t.Helper()
		p.load(path)
		deadline := time.Now().Add(5 * time.Second)
		for p.loading && time.Now().Before(deadline) {
			gtk.MainIterationDo(false)
			time.Sleep(time.Millisecond)
		}
		if p.loading {
			t.Fatal("ROM load timed out")
		}
	}
	load(path)
	if p.machine == nil || !p.play.GetSensitive() {
		t.Fatal("loaded cartridge did not enable controls")
	}
	p.paused = true
	p.machine.Reset()
	p.singleStep()
	if !p.paused || p.machine.CPU.PC != 0x150 {
		t.Fatal("step did not execute exactly the entry jump and pause")
	}
	if text, err := p.registers.GetText(); err != nil || !strings.Contains(text, "PC  0150") {
		t.Fatalf("register display not refreshed: %q, %v", text, err)
	}
	for _, address := range []string{"$0150", "0x0160"} {
		p.breakpointEntry.SetText(address)
		p.toggleBreakpoint()
	}
	p.breakpointEntry.SetText("oops")
	p.toggleBreakpoint()
	if len(p.breakpoints) != 2 || !p.breakpoints[0x150] || !p.breakpoints[0x160] {
		t.Fatal("breakpoint parsing or invalid input handling")
	}
	p.paused = false
	p.credit = 4
	p.last = time.Now()
	p.advance()
	if !p.paused || p.machine.CPU.PC != 0x150 {
		t.Fatal("breakpoint did not stop before execution")
	}
	p.toggle()
	if !p.skipBreakpoint || p.paused {
		t.Fatal("resume did not bypass the current breakpoint once")
	}
	p.credit = 4
	p.last = time.Now()
	p.advance()
	if p.machine.CPU.PC == 0x150 || p.skipBreakpoint {
		t.Fatal("resume remained stuck on the same breakpoint")
	}
	p.paused = true
	p.machine.SetButton(core.A, true)
	p.machine.Write(0xff00, 0x10)
	p.releaseButtons()
	if p.machine.Read(0xff00)&1 == 0 {
		t.Fatal("focus loss left a held button")
	}
	p.resetMachine()
	if p.machine.CPU.PC != 0x100 {
		t.Fatal("reset failed")
	}
	p.breakpointEntry.SetText("$0150")
	p.toggleBreakpoint()
	if p.breakpoints[0x150] {
		t.Fatal("breakpoint was not removed")
	}
	for i := 0; i < 205; i++ {
		p.message("bounded activity <not markup>")
	}
	if p.consoleBuffer.GetLineCount() != 201 {
		t.Fatalf("activity log not bounded: %d lines", p.consoleBuffer.GetLineCount())
	}
	before := p.machine
	load(filepath.Join(t.TempDir(), "absent.gb"))
	if p.machine != before {
		t.Fatal("failed load replaced the working cartridge")
	}
	bad := filepath.Join(t.TempDir(), "bad.gb")
	if err := os.WriteFile(bad, []byte{1}, 0600); err != nil {
		t.Fatal(err)
	}
	load(bad)
	if p.machine != before {
		t.Fatal("invalid ROM replaced the working cartridge")
	}
	p.closed = true
	if p.advance() {
		t.Fatal("closed window retained its timer")
	}
}

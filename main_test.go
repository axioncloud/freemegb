package main

import (
	"bytes"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/axioncloud/freemegb/core"
)

func TestPackagedDiagnostic(t *testing.T) {
	if os.Getenv("FREEMEGB_PACKAGE_TEST") != "1" {
		t.Skip("set FREEMEGB_PACKAGE_TEST=1 after scripts/package.sh")
	}
	stage := filepath.Join("build", "smoke", "freemegb-"+runtime.GOOS+"-"+runtime.GOARCH)
	binary := filepath.Join(stage, "freemegb")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	} else if runtime.GOOS == "darwin" {
		binary = filepath.Join(stage, "FreeMeGB.app", "Contents", "MacOS", "FreeMeGB")
	}
	binary, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	rom, screen := filepath.Join(dir, "demo.gb"), filepath.Join(dir, "frame.png")
	if err := os.WriteFile(rom, diagnosticROM(), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "-headless", "-rom", rom, "-cycles", "140448", "-screenshot", screen)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	if runtime.GOOS == "windows" {
		// Do not accidentally resolve GTK DLLs from the build toolchain.
		for i, value := range cmd.Env {
			if strings.HasPrefix(strings.ToUpper(value), "PATH=") {
				root := os.Getenv("SystemRoot")
				cmd.Env[i] = "PATH=" + filepath.Join(root, "System32") + ";" + root
			}
		}
	}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("packaged executable: %v\n%s", err, output)
	}
	f, err := os.Open(screen)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	for x, shade := range []int{0, 1, 2, 3} {
		r, g, b, a := img.At(x, 0).RGBA()
		wr, wg, wb, wa := palettes[0][shade].RGBA()
		if r != wr || g != wg || b != wb || a != wa {
			t.Fatalf("packaged framebuffer pixel %d is incorrect", x)
		}
	}
}

// diagnosticROM is original test code: paint a repeating four-shade tile and loop.
func diagnosticROM() []byte {
	data := make([]byte, 32768)
	copy(data[0x100:], []byte{0xc3, 0x50, 0x01})
	copy(data[0x134:], []byte("FREEME DEMO"))
	program := []byte{0xf3, 0x31, 0xfe, 0xff, 0xaf, 0xe0, 0x40, 0x21, 0x00, 0x80}
	for row := 0; row < 8; row++ {
		program = append(program, 0x3e, 0x55, 0x22, 0x3e, 0x33, 0x22)
	}
	program = append(program, 0x3e, 0xe4, 0xe0, 0x47, 0x3e, 0x91, 0xe0, 0x40, 0x18, 0xfe)
	copy(data[0x150:], program)
	var checksum byte
	for _, b := range data[0x134:0x14d] {
		checksum = checksum - b - 1
	}
	data[0x14d] = checksum
	return data
}

func TestHeadlessDiagnostic(t *testing.T) {
	dir := t.TempDir()
	rom, screen := filepath.Join(dir, "demo.gb"), filepath.Join(dir, "frame.png")
	if err := os.WriteFile(rom, diagnosticROM(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runHeadless(rom, core.FrameCycles*2, screen); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(screen)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 160 || img.Bounds().Dy() != 144 {
		t.Fatal("wrong framebuffer shape")
	}
	for x, shade := range []int{0, 1, 2, 3, 0, 1, 2, 3} {
		got := img.At(x, 0)
		want := palettes[0][shade]
		r, g, b, a := got.RGBA()
		wr, wg, wb, wa := want.RGBA()
		if r != wr || g != wg || b != wb || a != wa {
			t.Fatalf("pixel %d: got %v want %v", x, got, want)
		}
	}
	if err := runHeadless("", 100, ""); err == nil {
		t.Fatal("missing ROM accepted")
	}
	if err := runHeadless(filepath.Join(dir, "absent.gb"), 100, ""); err == nil {
		t.Fatal("missing file accepted")
	}
	bad := diagnosticROM()
	bad[0x150] = 0xd3
	if err := os.WriteFile(rom, bad, 0600); err != nil {
		t.Fatal(err)
	}
	if err := runHeadless(rom, 100, ""); err == nil {
		t.Fatal("illegal opcode reported success")
	}
}

func TestBatterySaveAtomicReplacement(t *testing.T) {
	data := diagnosticROM()
	data[0x147], data[0x149] = 3, 2
	var sum byte
	for _, b := range data[0x134:0x14d] {
		sum = sum - b - 1
	}
	data[0x14d] = sum
	cart, err := core.LoadCartridge(data)
	if err != nil {
		t.Fatal(err)
	}
	p := &player{machine: core.New(cart), path: filepath.Join(t.TempDir(), "game.gb"), savedRAM: append([]byte(nil), cart.RAM...)}
	cart.RAM[0] = 0x42
	if err := p.save(); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(p.path + ".sav")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved, cart.RAM) {
		t.Fatal("save does not match RAM")
	}
	cart.RAM[len(cart.RAM)-1] = 0x7f
	if err := p.save(); err != nil {
		t.Fatal(err)
	}
	saved, err = os.ReadFile(p.path + ".sav")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved, cart.RAM) {
		t.Fatal("replacement does not match RAM")
	}
	files, err := filepath.Glob(filepath.Join(filepath.Dir(p.path), ".freemegb-save-*"))
	if err != nil || len(files) != 0 {
		t.Fatal("temporary saves left behind")
	}
	p.path = filepath.Join(t.TempDir(), "missing", "game.gb")
	cart.RAM[0]++
	if err := p.save(); err == nil {
		t.Fatal("save error was hidden")
	}
	if bytes.Equal(p.savedRAM, cart.RAM) {
		t.Fatal("failed save marked as successful")
	}
}

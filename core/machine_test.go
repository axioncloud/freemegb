package core

import (
	"bytes"
	"strings"
	"testing"
)

func TestCartridgeHeaderLimits(t *testing.T) {
	for _, tt := range []struct {
		name  string
		kind  byte
		banks int
		ram   byte
		want  string
	}{
		{"unbanked ROM", 0, 4, 0, "32 KiB ROM"},
		{"MBC1 ROM", 3, 256, 0, "2 MiB ROM"},
		{"MBC2 ROM", 6, 32, 0, "256 KiB ROM"},
		{"MBC3 ROM", 0x13, 256, 0, "2 MiB ROM"},
		{"RAM size code", 3, 2, 0xff, "RAM size code"},
		{"unbanked RAM", 9, 2, 3, "8 KiB RAM"},
		{"MBC1 RAM", 3, 2, 4, "32 KiB RAM"},
		{"MBC3 RAM", 0x13, 2, 4, "32 KiB RAM"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := testROM(tt.kind, tt.banks)
			data[0x149] = tt.ram
			fixHeader(data)
			if _, err := LoadCartridge(data); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want %q rejection", err, tt.want)
			}
		})
	}
	for code, banks := range map[byte]int{0x52: 72, 0x53: 80, 0x54: 96} {
		data := make([]byte, banks*0x4000)
		data[0x147], data[0x148] = 0x19, code
		fixHeader(data)
		if _, err := LoadCartridge(data); err != nil {
			t.Fatalf("valid unusual ROM size %02x: %v", code, err)
		}
	}
}

func TestBatteryRestoreAndRAMBankIsolation(t *testing.T) {
	for _, kind := range []byte{3, 0x13, 0x1b} {
		data := testROM(kind, 4)
		data[0x149] = 3
		fixHeader(data)
		c, err := LoadCartridge(data)
		if err != nil {
			t.Fatal(err)
		}
		save := bytes.Repeat([]byte{0x42}, len(c.RAM))
		if err := c.RestoreRAM(save); err != nil {
			t.Fatal(err)
		}
		save[0] = 0
		if c.RAM[0] != 0x42 {
			t.Fatal("save buffer aliases RAM")
		}
		before := append([]byte(nil), c.RAM...)
		if err := c.RestoreRAM([]byte{1}); err == nil || !bytes.Equal(c.RAM, before) {
			t.Fatal("failed restoration must leave RAM unchanged")
		}
		m := New(c)
		m.Write(0, 0x0a)
		if kind == 3 {
			m.Write(0x6000, 1)
		}
		for bank := byte(0); bank < 4; bank++ {
			m.Write(0x4000, bank)
			m.Write(0xa123, bank+0x50)
		}
		for bank := byte(0); bank < 4; bank++ {
			m.Write(0x4000, bank)
			if got := m.Read(0xa123); got != bank+0x50 {
				t.Fatalf("mapper %02x RAM bank %d: %02x", kind, bank, got)
			}
		}
		if kind == 0x13 {
			m.Write(0x4000, 8)
			m.Write(0xa123, 0)
			if m.Read(0xa123) != 0xff {
				t.Fatal("unsupported RTC register must not expose RAM")
			}
			m.Write(0x4000, 0)
			if m.Read(0xa123) != 0x50 {
				t.Fatal("RTC selection corrupted RAM")
			}
		}
	}
}

func TestCartridgeValidation(t *testing.T) {
	valid := testROM(0, 2)
	for _, mutate := range []func([]byte) []byte{
		func(d []byte) []byte { return d[:100] },
		func(d []byte) []byte { d[0x14d]++; return d },
		func(d []byte) []byte { return d[:len(d)-1] },
		func(d []byte) []byte { d[0x143] = 0xc0; fixHeader(d); return d },
		func(d []byte) []byte { d[0x147] = 0x10; fixHeader(d); return d },
		func(d []byte) []byte { d[0x148] = 0xff; fixHeader(d); return d },
	} {
		if _, err := LoadCartridge(mutate(append([]byte(nil), valid...))); err == nil {
			t.Fatal("invalid ROM accepted")
		}
	}
	copy(valid[0x134:0x144], []byte("SIXTEENCHARACTER"))
	fixHeader(valid)
	c, err := LoadCartridge(valid)
	if err != nil || c.Title != "SIXTEENCHARACTER" {
		t.Fatalf("bounded title: %+v %v", c, err)
	}
}

func TestBankControllers(t *testing.T) {
	for _, kind := range []byte{3, 6, 0x13, 0x1b} {
		data := testROM(kind, 16)
		data[0x149] = 3
		fixHeader(data)
		c, err := LoadCartridge(data)
		if err != nil {
			t.Fatal(err)
		}
		m := New(c)
		m.Write(0xff40, 0)
		m.Write(0x2100, 3)
		if m.Read(0x4000) != 3 || c.ROM[0x2100] != 0 {
			t.Fatalf("mapper %02X ROM bank/write", kind)
		}
		m.Write(0x0000, 0xa)
		m.Write(0xa000, 0x5e)
		want := byte(0x5e)
		if kind == 6 {
			want = 0xfe
		}
		if m.Read(0xa000) != want {
			t.Fatalf("mapper %02X RAM read", kind)
		}
		m.Write(0x0000, 0)
		if m.Read(0xa000) != 0xff {
			t.Fatal("disabled RAM")
		}
		if err := c.RestoreRAM([]byte{1}); err == nil {
			t.Fatal("invalid save accepted")
		}
		m.Reset()
		m.Write(0xff40, 0)
		m.Write(0x0000, 0xa)
		if m.Read(0xa000) != want || m.Read(0x4000) != 1 {
			t.Fatal("reset RAM preservation or bank reset")
		}
	}
}

func TestMBC1ModeAndMBC5HighBank(t *testing.T) {
	data := testROM(3, 128)
	data[0x149] = 3
	fixHeader(data)
	c, err := LoadCartridge(data)
	if err != nil {
		t.Fatal(err)
	}
	m := New(c)
	m.Write(0x4000, 2)
	if m.Read(0) != 0 || m.Read(0x4000) != 65 {
		t.Fatal("MBC1 upper bits")
	}
	m.Write(0x6000, 1)
	if m.Read(0) != 64 {
		t.Fatal("MBC1 mode 1 fixed bank")
	}
	m.Write(0x2000, 0)
	if m.Read(0x4000) != 65 {
		t.Fatal("MBC1 forbidden bank")
	}
	data = testROM(0x19, 512)
	data[256*0x4000] = 0xab
	c, err = LoadCartridge(data)
	if err != nil {
		t.Fatal(err)
	}
	m = New(c)
	m.Write(0x2000, 0)
	m.Write(0x3000, 1)
	if m.Read(0x4000) != 0xab {
		t.Fatal("MBC5 ninth bank bit")
	}
}

func TestMemoryTimerDMAJoypad(t *testing.T) {
	m := testMachine(t)
	m.Write(0xc123, 0x42)
	if m.Read(0xe123) != 0x42 {
		t.Fatal("WRAM echo")
	}
	m.Write(0xff80, 0x7a)
	if m.Read(0xff80) != 0x7a {
		t.Fatal("HRAM write")
	}
	m.Write(0xfea0, 1)
	if m.Read(0xfea0) != 0xff {
		t.Fatal("unusable memory")
	}
	m.Write(0xff04, 0)
	m.Write(0xff07, 5)
	m.Write(0xff06, 0x91)
	m.Write(0xff05, 0xff)
	m.IO[0xf] = 0
	m.tick(16)
	if m.Read(0xff05) != 0 || m.IO[0xf]&4 != 0 {
		t.Fatal("timer overflow not delayed")
	}
	m.tick(4)
	if m.Read(0xff05) != 0x91 || m.IO[0xf]&4 == 0 {
		t.Fatal("timer reload interrupt")
	}
	m.Write(0xff04, 0)
	m.Write(0xff05, 0)
	m.tick(8)
	m.Write(0xff04, 0)
	if m.Read(0xff05) != 1 {
		t.Fatal("DIV falling edge")
	}
	for i := 0; i < 160; i++ {
		m.WRAM[i] = byte(i)
	}
	m.Write(0xff46, 0xc0)
	if m.Read(0xc000) != 0xff || m.Read(0xff80) != 0x7a {
		t.Fatal("DMA bus restriction")
	}
	m.tick(640)
	for i := 0; i < 160; i++ {
		if m.OAM[i] != byte(i) {
			t.Fatal("DMA copy")
		}
	}
	m.IO[0xf] = 0
	m.Write(0xff00, 0x20)
	m.SetButton(Right, true)
	if m.Read(0xff00)&1 != 0 || m.IO[0xf]&0x10 == 0 {
		t.Fatal("JOYP press")
	}
	m.SetButton(Right, false)
	if m.Read(0xff00)&1 == 0 {
		t.Fatal("JOYP release")
	}
	m.Write(0xff00, 0x10)
	m.SetButton(A, true)
	if m.Read(0xff00)&1 != 0 {
		t.Fatal("JOYP button group")
	}
}

func TestTimerCancelAndSerial(t *testing.T) {
	m := testMachine(t)
	m.Write(0xff04, 0)
	m.Write(0xff07, 5)
	m.Write(0xff05, 0xff)
	m.tick(16)
	m.Write(0xff05, 0x33)
	m.tick(4)
	if m.Read(0xff05) != 0x33 || m.IO[0xf]&4 != 0 {
		t.Fatal("TIMA write did not cancel reload")
	}
	m.Write(0xff01, 'X')
	m.Write(0xff02, 0x81)
	m.tick(4096)
	if m.Serial != "X" || m.Read(0xff02)&0x80 != 0 || m.IO[0xf]&8 == 0 {
		t.Fatal("serial transfer")
	}
}

func TestPPUFrameAndBackground(t *testing.T) {
	m := testMachine(t)
	m.VRAM[0], m.VRAM[1] = 0x80, 0x40
	m.Write(0xff47, 0xe4)
	m.Write(0xff40, 0x91)
	m.IO[0xf] = 0
	m.tick(80)
	if m.PPU.Mode != 3 || m.Read(0x8000) != 0xff {
		t.Fatal("mode 3 access")
	}
	m.tick(172)
	if m.PPU.Mode != 0 || m.PPU.Pixels[0] != 1 || m.PPU.Pixels[1] != 2 || m.PPU.Pixels[2] != 0 {
		t.Fatal("2bpp background")
	}
	m.tick(456*144 - 252)
	if m.PPU.Frame != 1 || m.PPU.Line != 144 || m.PPU.Mode != 1 || m.IO[0xf]&1 == 0 {
		t.Fatal("VBlank")
	}
	m.tick(456 * 10)
	if m.PPU.Line != 0 || m.PPU.Mode != 2 {
		t.Fatal("frame wrap")
	}
	m.Write(0xff40, 0)
	if m.PPU.Line != 0 || m.PPU.Mode != 0 || m.PPU.Pixels[0] != 0 {
		t.Fatal("LCD disable")
	}
}

func TestWindowAndSprites(t *testing.T) {
	m := testMachine(t)
	m.Write(0xff47, 0xe4)
	m.Write(0xff48, 0xe4)
	m.VRAM[0x1c00] = 1
	m.VRAM[16] = 0xff
	m.VRAM[32+1] = 0xff
	m.OAM[0], m.OAM[1], m.OAM[2] = 16, 8, 2
	m.Write(0xff4b, 7)
	m.Write(0xff4a, 0)
	m.Write(0xff40, 0xf3)
	m.tick(252)
	if m.PPU.Pixels[0] != 2 || m.PPU.Pixels[8] != 0 || m.PPU.windowLine != 1 {
		t.Fatal("window/sprite render")
	}
	m.Write(0xff40, 0)
	m.OAM[3] = 0x80
	m.Write(0xff40, 0xf3)
	m.tick(252)
	if m.PPU.Pixels[0] != 1 {
		t.Fatal("sprite behind background")
	}
}

func TestSTATInterruptEdge(t *testing.T) {
	m := testMachine(t)
	m.Write(0xff41, 0x20)
	m.IO[0xf] = 0
	m.Write(0xff40, 0x91)
	if m.IO[0xf]&2 == 0 {
		t.Fatal("mode 2 STAT interrupt")
	}
	m.IO[0xf] = 0
	m.tick(4)
	m.updateSTAT()
	if m.IO[0xf]&2 != 0 {
		t.Fatal("STAT retriggered without edge")
	}
	m.tick(452)
	if m.IO[0xf]&2 == 0 {
		t.Fatal("next mode 2 STAT edge")
	}
}

func TestSignedTilesScrollingAndWindowCounter(t *testing.T) {
	m := testMachine(t)
	m.Write(0xff47, 0xe4)
	m.VRAM[0x1800] = 0xff
	m.VRAM[0xff0] = 0x80
	m.Write(0xff40, 0x81)
	m.tick(252)
	if m.PPU.Pixels[0] != 1 || m.PPU.Pixels[1] != 0 {
		t.Fatal("signed tile address")
	}
	m.Write(0xff40, 0)
	m.VRAM[0x1800] = 0
	m.VRAM[0], m.VRAM[2] = 0x80, 0x40
	m.Write(0xff42, 1)
	m.Write(0xff43, 1)
	m.Write(0xff40, 0x91)
	m.tick(252)
	if m.PPU.Pixels[0] != 1 {
		t.Fatal("SCX/SCY addressing")
	}
	m.Write(0xff40, 0)
	m.Write(0xff42, 0)
	m.Write(0xff43, 0)
	m.VRAM[0x1c00] = 1
	m.VRAM[16] = 0xff
	m.VRAM[18+1] = 0xff
	m.Write(0xff4b, 7)
	m.Write(0xff4a, 1)
	m.Write(0xff40, 0xf1)
	m.tick(456 + 252)
	if m.PPU.Pixels[160] != 1 || m.PPU.windowLine != 1 {
		t.Fatal("window starts at WY")
	}
	m.Write(0xff40, 0xd1)
	m.tick(456)
	if m.PPU.windowLine != 1 {
		t.Fatal("hidden window advanced counter")
	}
	m.Write(0xff40, 0xf1)
	m.tick(456)
	if m.PPU.Pixels[3*160] != 2 || m.PPU.windowLine != 2 {
		t.Fatal("window did not resume internal line")
	}
}

func TestSpriteSelectionFlippingAndTallTiles(t *testing.T) {
	m := testMachine(t)
	m.Write(0xff48, 0xe4)
	m.VRAM[16] = 0x80
	m.VRAM[32+14+1] = 0x01
	for i := 0; i < 11; i++ {
		m.OAM[i*4], m.OAM[i*4+1], m.OAM[i*4+2] = 16, 0, 1
	}
	m.OAM[10*4+1] = 8
	m.Write(0xff40, 0x92)
	m.tick(252)
	if m.PPU.Pixels[0] != 0 {
		t.Fatal("eleventh sprite rendered")
	}
	m.Write(0xff40, 0)
	m.OAM = [160]byte{}
	m.OAM[0], m.OAM[1], m.OAM[2], m.OAM[3] = 16, 8, 2, 0x60
	m.Write(0xff40, 0x92)
	m.tick(252)
	if m.PPU.Pixels[0] != 2 {
		t.Fatal("sprite X/Y flip")
	}
	m.Write(0xff40, 0)
	m.OAM[2], m.OAM[3] = 3, 0
	m.VRAM[32] = 0x80
	m.VRAM[48+1] = 0x80
	m.Write(0xff40, 0x96)
	m.tick(252)
	if m.PPU.Pixels[0] != 1 {
		t.Fatal("8x16 did not mask low tile bit")
	}
	m.tick(456 * 8)
	if m.PPU.Pixels[8*160] != 2 {
		t.Fatal("8x16 second tile")
	}
}

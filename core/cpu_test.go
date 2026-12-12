package core

import (
	"strings"
	"testing"
)

func testROM(kind byte, banks int) []byte {
	data := make([]byte, banks*0x4000)
	for i := range data {
		data[i] = byte(i / 0x4000)
	}
	for i := 0x134; i <= 0x14f; i++ {
		data[i] = 0
	}
	data[0x147] = kind
	for n := banks / 2; n > 1; n >>= 1 {
		data[0x148]++
	}
	fixHeader(data)
	return data
}

func fixHeader(data []byte) {
	var sum byte
	for _, b := range data[0x134:0x14d] {
		sum = sum - b - 1
	}
	data[0x14d] = sum
}

func testMachine(t *testing.T, program ...byte) *Machine {
	t.Helper()
	data := testROM(0, 2)
	copy(data[0x100:], program)
	cart, err := LoadCartridge(data)
	if err != nil {
		t.Fatal(err)
	}
	m := New(cart)
	m.Write(0xff40, 0)
	return m
}

func step(t *testing.T, m *Machine) int {
	t.Helper()
	cycles, err := m.Step()
	if err != nil {
		t.Fatal(err)
	}
	return cycles
}

func TestOpcodeCoverage(t *testing.T) {
	illegal := map[byte]bool{0xd3: true, 0xdb: true, 0xdd: true, 0xe3: true, 0xe4: true, 0xeb: true, 0xec: true, 0xed: true, 0xf4: true, 0xfc: true, 0xfd: true}
	for op := 0; op < 256; op++ {
		m := testMachine(t, byte(op), 0, 0xc0)
		m.CPU.setPair(2, 0xc000)
		cycles, err := m.Step()
		if (err != nil) != illegal[byte(op)] {
			t.Fatalf("opcode %02X: %v", op, err)
		}
		if err == nil && (cycles < 4 || cycles > 24 || cycles%4 != 0) {
			t.Fatalf("opcode %02X cycles %d", op, cycles)
		}
		name, _ := Disassemble(m.read, 0x100)
		if strings.HasPrefix(name, "ILLEGAL") != illegal[byte(op)] {
			t.Fatalf("decode %02X: %s", op, name)
		}
	}
	for op := 0; op < 256; op++ {
		m := testMachine(t, 0xcb, byte(op))
		m.CPU.setPair(2, 0xc000)
		cycles := step(t, m)
		want := 8
		if op&7 == 6 {
			want = 16
			if op>>6 == 1 {
				want = 12
			}
		}
		if cycles != want || m.CPU.PC != 0x102 {
			t.Fatalf("CB %02X: cycles=%d PC=%04X", op, cycles, m.CPU.PC)
		}
	}
}

func TestArithmeticExhaustive(t *testing.T) {
	for op := byte(0); op < 4; op++ {
		for a := 0; a < 256; a++ {
			for b := 0; b < 256; b++ {
				for carry := 0; carry < 2; carry++ {
					c := CPU{A: byte(a), F: byte(carry) << 4}
					c.alu(op, byte(b))
					k := carry
					if op == 0 || op == 2 {
						k = 0
					}
					result := a + b + k
					flags := byte(0)
					if op < 2 {
						if (a&15)+(b&15)+k > 15 {
							flags |= flagH
						}
						if result > 255 {
							flags |= flagC
						}
					} else {
						result = a - b - k
						flags |= flagN
						if (a&15)-(b&15)-k < 0 {
							flags |= flagH
						}
						if result < 0 {
							flags |= flagC
						}
					}
					if byte(result) == 0 {
						flags |= flagZ
					}
					if c.A != byte(result) || c.F != flags {
						t.Fatalf("ALU %d %02X %02X carry %d: got %02X/%02X want %02X/%02X", op, a, b, carry, c.A, c.F, byte(result), flags)
					}
				}
			}
		}
	}
}

func TestDAA(t *testing.T) {
	bcd := func(n int) byte { return byte((n/10)<<4 | n%10) }
	for a := 0; a < 100; a++ {
		for b := 0; b < 100; b++ {
			for _, op := range []byte{0, 2} {
				c := CPU{A: bcd(a)}
				c.alu(op, bcd(b))
				c.daa()
				result := a + b
				if op == 2 {
					result = a - b
				}
				carry := result < 0 || result >= 100
				result = (result + 100) % 100
				if c.A != bcd(result) || (c.F&flagC != 0) != carry || (c.F&flagZ != 0) != (result == 0) || c.F&flagH != 0 {
					t.Fatalf("DAA %d %d op %d: A=%02X F=%02X", a, b, op, c.A, c.F)
				}
			}
		}
	}
}

func TestControlFlowAndBusFetch(t *testing.T) {
	m := testMachine(t, 0x31, 0xfe, 0xff, 0xcd, 0x10, 0xc0)
	copy(m.WRAM[0x10:], []byte{0x3e, 0x42, 0xc9})
	if step(t, m) != 12 || step(t, m) != 24 {
		t.Fatal("LD SP/CALL timing")
	}
	if m.CPU.PC != 0xc010 || m.Read(0xfffc) != 6 || m.Read(0xfffd) != 1 {
		t.Fatal("CALL stack")
	}
	step(t, m)
	if m.CPU.A != 0x42 {
		t.Fatal("CPU did not fetch from WRAM")
	}
	if step(t, m) != 16 || m.CPU.PC != 0x106 || m.CPU.SP != 0xfffe {
		t.Fatal("RET")
	}
}

func TestInterruptDelayAndHaltBug(t *testing.T) {
	m := testMachine(t, 0xfb, 0, 0)
	m.IE, m.IO[0xf] = 1, 1
	step(t, m)
	if m.CPU.IME {
		t.Fatal("EI enabled too early")
	}
	step(t, m)
	if !m.CPU.IME {
		t.Fatal("EI did not enable after next instruction")
	}
	if step(t, m) != 20 || m.CPU.PC != 0x40 || m.CPU.IME || m.IO[0xf]&1 != 0 {
		t.Fatal("interrupt dispatch")
	}
	m = testMachine(t, 0x76, 0x3e, 0x42)
	m.IE, m.IO[0xf] = 1, 1
	step(t, m)
	step(t, m)
	if m.CPU.A != 0x3e || m.CPU.PC != 0x102 {
		t.Fatal("HALT bug did not suppress opcode PC increment")
	}
	m = testMachine(t, 0x76, 0)
	m.IO[0xf] = 0
	step(t, m)
	pc := m.CPU.PC
	step(t, m)
	if m.CPU.PC != pc {
		t.Fatal("HALT advanced PC")
	}
	m.IE, m.IO[0xf] = 1, 1
	step(t, m)
	if m.CPU.Halted || m.CPU.PC != pc+1 {
		t.Fatal("HALT did not wake with IME off")
	}
}

func TestSignedStackAndFlags(t *testing.T) {
	m := testMachine(t, 0xe8, 0xff, 0xf8, 1, 0xf1)
	m.CPU.SP = 1
	if step(t, m) != 16 || m.CPU.SP != 0 || m.CPU.F != flagH|flagC {
		t.Fatal("ADD SP,-1")
	}
	step(t, m)
	if m.CPU.HL() != 1 || m.CPU.F != 0 {
		t.Fatal("LD HL,SP+1")
	}
	m.CPU.SP = 0xff80
	m.HRAM[0], m.HRAM[1] = 0xff, 0x12
	step(t, m)
	if m.CPU.AF() != 0x12f0 {
		t.Fatal("POP AF did not mask low flags")
	}
}

func TestConditionalTiming(t *testing.T) {
	for _, tc := range []struct {
		op              byte
		notTaken, taken int
	}{
		{0x20, 8, 12}, {0xc2, 12, 16}, {0xc4, 12, 24}, {0xc0, 8, 20},
	} {
		for _, taken := range []bool{false, true} {
			m := testMachine(t, tc.op, 0, 0xc0)
			m.CPU.F = flagZ
			if taken {
				m.CPU.F = 0
			}
			want := tc.notTaken
			if taken {
				want = tc.taken
			}
			if got := step(t, m); got != want {
				t.Fatalf("%02X taken %v: %d != %d", tc.op, taken, got, want)
			}
		}
	}
}

func TestBaseOpcodeTiming(t *testing.T) {
	timing := [256]int{
		4, 12, 8, 8, 4, 4, 8, 4, 20, 8, 8, 8, 4, 4, 8, 4,
		4, 12, 8, 8, 4, 4, 8, 4, 12, 8, 8, 8, 4, 4, 8, 4,
		8, 12, 8, 8, 4, 4, 8, 4, 8, 8, 8, 8, 4, 4, 8, 4,
		8, 12, 8, 8, 12, 12, 12, 4, 8, 8, 8, 8, 4, 4, 8, 4,
		4, 4, 4, 4, 4, 4, 8, 4, 4, 4, 4, 4, 4, 4, 8, 4,
		4, 4, 4, 4, 4, 4, 8, 4, 4, 4, 4, 4, 4, 4, 8, 4,
		4, 4, 4, 4, 4, 4, 8, 4, 4, 4, 4, 4, 4, 4, 8, 4,
		8, 8, 8, 8, 8, 8, 4, 8, 4, 4, 4, 4, 4, 4, 8, 4,
		4, 4, 4, 4, 4, 4, 8, 4, 4, 4, 4, 4, 4, 4, 8, 4,
		4, 4, 4, 4, 4, 4, 8, 4, 4, 4, 4, 4, 4, 4, 8, 4,
		4, 4, 4, 4, 4, 4, 8, 4, 4, 4, 4, 4, 4, 4, 8, 4,
		4, 4, 4, 4, 4, 4, 8, 4, 4, 4, 4, 4, 4, 4, 8, 4,
		8, 12, 12, 16, 12, 16, 8, 16, 8, 16, 12, 8, 12, 24, 8, 16,
		8, 12, 12, 0, 12, 16, 8, 16, 8, 16, 12, 0, 12, 0, 8, 16,
		12, 12, 8, 0, 0, 16, 8, 16, 16, 4, 16, 0, 0, 0, 8, 16,
		12, 12, 8, 4, 0, 16, 8, 16, 12, 8, 16, 4, 0, 0, 8, 16,
	}
	for op, want := range timing {
		if want == 0 {
			continue
		}
		m := testMachine(t, byte(op), 0, 0xc0)
		m.CPU.setPair(2, 0xc000)
		condition := byte(op>>3) & 3
		switch condition {
		case 0:
			m.CPU.F = flagZ
		case 1:
			m.CPU.F = 0
		case 2:
			m.CPU.F = flagC
		case 3:
			m.CPU.F = 0
		}
		if got := step(t, m); got != want {
			t.Fatalf("opcode %02X: %d cycles, want %d", op, got, want)
		}
	}
}

func TestIncrementDecrementFlags(t *testing.T) {
	m := testMachine(t)
	for _, op := range []byte{0x04, 0x05, 0x34, 0x35} {
		for v := 0; v < 256; v++ {
			for carry := byte(0); carry <= 1; carry++ {
				m.CPU.PC = 0xc000
				m.WRAM[0] = op
				m.CPU.setPair(2, 0xc010)
				m.CPU.B = byte(v)
				m.WRAM[0x10] = byte(v)
				m.CPU.F = carry << 4
				step(t, m)
				result := byte(v + 1)
				want := carry << 4
				if op&1 != 0 {
					result = byte(v - 1)
					want |= flagN
					if v&15 == 0 {
						want |= flagH
					}
				} else if v&15 == 15 {
					want |= flagH
				}
				if result == 0 {
					want |= flagZ
				}
				got := m.CPU.B
				if op&0x30 == 0x30 {
					got = m.WRAM[0x10]
				}
				if got != result || m.CPU.F != want {
					t.Fatalf("INC/DEC %02X v=%02X carry=%d: %02X/%02X want %02X/%02X", op, v, carry, got, m.CPU.F, result, want)
				}
			}
		}
	}
}

func TestCBOperationsExhaustive(t *testing.T) {
	m := testMachine(t)
	for op := 0; op < 256; op++ {
		for v := 0; v < 256; v++ {
			for carry := byte(0); carry < 2; carry++ {
				m.CPU = CPU{PC: 0xc000, SP: 0xfffe, F: carry << 4}
				m.CPU.setPair(2, 0xc010)
				m.WRAM[0], m.WRAM[1] = 0xcb, byte(op)
				m.CPU.writeReg(m, byte(op)&7, byte(v))
				// H/L operands alter HL; only (HL) needs a stable memory address.
				step(t, m)
				result := byte(v)
				flags := carry << 4
				x, y := op>>6, (op>>3)&7
				if x == 0 {
					out := byte(0)
					switch y {
					case 0:
						result = byte(v<<1 | v>>7)
						out = byte(v >> 7)
					case 1:
						result = byte(v>>1 | (v&1)<<7)
						out = byte(v & 1)
					case 2:
						result = byte(v<<1) | carry
						out = byte(v >> 7)
					case 3:
						result = byte(v>>1) | carry<<7
						out = byte(v & 1)
					case 4:
						result = byte(v << 1)
						out = byte(v >> 7)
					case 5:
						result = byte(v>>1 | v&0x80)
						out = byte(v & 1)
					case 6:
						result = byte(v<<4 | v>>4)
					case 7:
						result = byte(v >> 1)
						out = byte(v & 1)
					}
					flags = out << 4
					if result == 0 {
						flags |= flagZ
					}
				} else if x == 1 {
					flags |= flagH
					if v&(1<<y) == 0 {
						flags |= flagZ
					}
				} else if x == 2 {
					result &= ^(1 << y)
				} else {
					result |= 1 << y
				}
				got := m.CPU.readReg(m, byte(op)&7)
				if got != result || m.CPU.F != flags {
					t.Fatalf("CB %02X v=%02X carry=%d: %02X/%02X want %02X/%02X", op, v, carry, got, m.CPU.F, result, flags)
				}
			}
		}
	}
}

func TestRegisterLoadsAndLogicalALU(t *testing.T) {
	m := testMachine(t)
	for dst := byte(0); dst < 8; dst++ {
		for src := byte(0); src < 8; src++ {
			if dst == 6 && src == 6 {
				continue
			}
			m.CPU = CPU{PC: 0xc000, F: 0xf0}
			m.CPU.setPair(2, 0xc010)
			m.WRAM[0] = 0x40 | dst<<3 | src
			value := byte(0x5a)
			if src == 4 {
				value = 0xc0
			}
			m.CPU.writeReg(m, src, value)
			step(t, m)
			if dst == 6 {
				if m.read(m.CPU.HL()) != value {
					t.Fatal("LD (HL),r")
				}
			} else if m.CPU.readReg(m, dst) != value {
				t.Fatalf("LD %d,%d", dst, src)
			}
			if m.CPU.F != 0xf0 {
				t.Fatal("LD changed flags")
			}
		}
	}
	for a := 0; a < 256; a++ {
		for v := 0; v < 256; v++ {
			for _, op := range []byte{4, 5, 6, 7} {
				c := CPU{A: byte(a), F: 0xf0}
				c.alu(op, byte(v))
				result, flags := byte(a&v), flagH
				switch op {
				case 5:
					result, flags = byte(a^v), 0
				case 6:
					result, flags = byte(a|v), 0
				case 7:
					result, flags = byte(a-v), flagN
					if a&15 < v&15 {
						flags |= flagH
					}
					if a < v {
						flags |= flagC
					}
				}
				if result == 0 {
					flags |= flagZ
				}
				wantA := result
				if op == 7 {
					wantA = byte(a)
				}
				if c.A != wantA || c.F != flags {
					t.Fatalf("logical ALU %d A=%02X v=%02X", op, a, v)
				}
			}
		}
	}
}

package core

import "fmt"

const (
	flagZ byte = 0x80
	flagN byte = 0x40
	flagH byte = 0x20
	flagC byte = 0x10
)

type CPU struct {
	A, F, B, C, D, E, H, L byte
	SP, PC                 uint16
	IME                    bool
	Halted, Stopped        bool
	imeDelay               int
	haltBug                bool
}

func (c *CPU) AF() uint16 { return uint16(c.A)<<8 | uint16(c.F) }
func (c *CPU) BC() uint16 { return uint16(c.B)<<8 | uint16(c.C) }
func (c *CPU) DE() uint16 { return uint16(c.D)<<8 | uint16(c.E) }
func (c *CPU) HL() uint16 { return uint16(c.H)<<8 | uint16(c.L) }

func (c *CPU) pair(p byte) uint16 {
	switch p {
	case 0:
		return c.BC()
	case 1:
		return c.DE()
	case 2:
		return c.HL()
	default:
		return c.SP
	}
}
func (c *CPU) setPair(p byte, v uint16) {
	switch p {
	case 0:
		c.B, c.C = byte(v>>8), byte(v)
	case 1:
		c.D, c.E = byte(v>>8), byte(v)
	case 2:
		c.H, c.L = byte(v>>8), byte(v)
	case 3:
		c.SP = v
	}
}
func (c *CPU) readReg(m *Machine, r byte) byte {
	switch r {
	case 0:
		return c.B
	case 1:
		return c.C
	case 2:
		return c.D
	case 3:
		return c.E
	case 4:
		return c.H
	case 5:
		return c.L
	case 6:
		return m.Read(c.HL())
	default:
		return c.A
	}
}
func (c *CPU) writeReg(m *Machine, r, v byte) {
	switch r {
	case 0:
		c.B = v
	case 1:
		c.C = v
	case 2:
		c.D = v
	case 3:
		c.E = v
	case 4:
		c.H = v
	case 5:
		c.L = v
	case 6:
		m.Write(c.HL(), v)
	case 7:
		c.A = v
	}
}
func (c *CPU) fetch(m *Machine) byte  { v := m.Read(c.PC); c.PC++; return v }
func (c *CPU) word(m *Machine) uint16 { lo := c.fetch(m); return uint16(lo) | uint16(c.fetch(m))<<8 }
func (c *CPU) push(m *Machine, v uint16) {
	c.SP--
	m.Write(c.SP, byte(v>>8))
	c.SP--
	m.Write(c.SP, byte(v))
}
func (c *CPU) pop(m *Machine) uint16 {
	lo := m.Read(c.SP)
	c.SP++
	hi := m.Read(c.SP)
	c.SP++
	return uint16(lo) | uint16(hi)<<8
}
func (c *CPU) condition(y byte) bool {
	switch y {
	case 0:
		return c.F&flagZ == 0
	case 1:
		return c.F&flagZ != 0
	case 2:
		return c.F&flagC == 0
	default:
		return c.F&flagC != 0
	}
}
func (c *CPU) zero(v byte) {
	if v == 0 {
		c.F |= flagZ
	}
}

func (c *CPU) alu(op, v byte) {
	a := c.A
	carry := byte(0)
	if c.F&flagC != 0 {
		carry = 1
	}
	switch op {
	case 0, 1:
		if op == 0 {
			carry = 0
		}
		sum := uint16(a) + uint16(v) + uint16(carry)
		c.A = byte(sum)
		c.F = 0
		if int(a&0xf)+int(v&0xf)+int(carry) > 0xf {
			c.F |= flagH
		}
		if sum > 0xff {
			c.F |= flagC
		}
		c.zero(c.A)
	case 2, 3, 7:
		if op != 3 {
			carry = 0
		}
		result := byte(int(a) - int(v) - int(carry))
		c.F = flagN
		if int(a&0xf) < int(v&0xf)+int(carry) {
			c.F |= flagH
		}
		if int(a) < int(v)+int(carry) {
			c.F |= flagC
		}
		c.zero(result)
		if op != 7 {
			c.A = result
		}
	case 4:
		c.A &= v
		c.F = flagH
		c.zero(c.A)
	case 5:
		c.A ^= v
		c.F = 0
		c.zero(c.A)
	case 6:
		c.A |= v
		c.F = 0
		c.zero(c.A)
	}
}

func (c *CPU) rotate(op, v byte) byte {
	carry := byte(0)
	if c.F&flagC != 0 {
		carry = 1
	}
	var out byte
	switch op {
	case 0:
		out = v >> 7
		v = v<<1 | out
	case 1:
		out = v & 1
		v = v>>1 | out<<7
	case 2:
		out = v >> 7
		v = v<<1 | carry
	case 3:
		out = v & 1
		v = v>>1 | carry<<7
	case 4:
		out = v >> 7
		v <<= 1
	case 5:
		out = v & 1
		v = v>>1 | v&0x80
	case 6:
		v = v<<4 | v>>4
	case 7:
		out = v & 1
		v >>= 1
	}
	c.F = out << 4
	c.zero(v)
	return v
}

func (c *CPU) cb(m *Machine, op byte) int {
	x, y, z := op>>6, op>>3&7, op&7
	v := c.readReg(m, z)
	switch x {
	case 0:
		c.writeReg(m, z, c.rotate(y, v))
	case 1:
		c.F = c.F&flagC | flagH
		if v&(1<<y) == 0 {
			c.F |= flagZ
		}
	case 2:
		c.writeReg(m, z, v & ^(1<<y))
	case 3:
		c.writeReg(m, z, v|(1<<y))
	}
	if z == 6 {
		if x == 1 {
			return 12
		}
		return 16
	}
	return 8
}

func (c *CPU) daa() {
	adjust := byte(0)
	carry := c.F&flagC != 0
	if c.F&flagN == 0 {
		if carry || c.A > 0x99 {
			adjust |= 0x60
			carry = true
		}
		if c.F&flagH != 0 || c.A&0xf > 9 {
			adjust |= 6
		}
		c.A += adjust
	} else {
		if carry {
			adjust |= 0x60
		}
		if c.F&flagH != 0 {
			adjust |= 6
		}
		c.A -= adjust
	}
	c.F &= flagN
	if carry {
		c.F |= flagC
	}
	c.zero(c.A)
}

func (c *CPU) addSP(v byte) uint16 {
	c.F = 0
	if int(c.SP&0xf)+int(v&0xf) > 0xf {
		c.F |= flagH
	}
	if int(c.SP&0xff)+int(v) > 0xff {
		c.F |= flagC
	}
	return uint16(int32(c.SP) + int32(int8(v)))
}

func (c *CPU) step(m *Machine) (int, error) {
	pending := m.IE & m.IO[0xf] & 0x1f
	if pending != 0 {
		c.Halted = false
		if c.IME {
			for bit := byte(0); bit < 5; bit++ {
				if pending&(1<<bit) != 0 {
					c.IME, c.imeDelay = false, 0
					m.IO[0xf] &= ^(1 << bit)
					c.push(m, c.PC)
					c.PC = 0x40 + uint16(bit)*8
					return 20, nil
				}
			}
		}
	}
	if c.Halted || c.Stopped {
		return 4, nil
	}
	pc := c.PC
	op := c.fetch(m)
	if c.haltBug {
		c.PC--
		c.haltBug = false
	}
	x, y, z := op>>6, op>>3&7, op&7
	p, q := y>>1, y&1
	cycles := 4
	legal := true
	switch x {
	case 0:
		switch z {
		case 0:
			switch y {
			case 0: // NOP
			case 1:
				addr := c.word(m)
				m.Write(addr, byte(c.SP))
				m.Write(addr+1, byte(c.SP>>8))
				cycles = 20
			case 2:
				c.fetch(m)
				c.Stopped = true
			case 3:
				offset := int8(c.fetch(m))
				c.PC = uint16(int32(c.PC) + int32(offset))
				cycles = 12
			default:
				offset := int8(c.fetch(m))
				cycles = 8
				if c.condition(y - 4) {
					c.PC = uint16(int32(c.PC) + int32(offset))
					cycles = 12
				}
			}
		case 1:
			if q == 0 {
				c.setPair(p, c.word(m))
				cycles = 12
			} else {
				a, b := c.HL(), c.pair(p)
				sum := uint32(a) + uint32(b)
				c.F &= flagZ
				if (a&0xfff)+(b&0xfff) > 0xfff {
					c.F |= flagH
				}
				if sum > 0xffff {
					c.F |= flagC
				}
				c.setPair(2, uint16(sum))
				cycles = 8
			}
		case 2:
			addr := c.HL()
			if p < 2 {
				addr = c.pair(p)
			}
			if q == 0 {
				m.Write(addr, c.A)
			} else {
				c.A = m.Read(addr)
			}
			if p == 2 {
				c.setPair(2, addr+1)
			}
			if p == 3 {
				c.setPair(2, addr-1)
			}
			cycles = 8
		case 3:
			if q == 0 {
				c.setPair(p, c.pair(p)+1)
			} else {
				c.setPair(p, c.pair(p)-1)
			}
			cycles = 8
		case 4:
			v := c.readReg(m, y)
			c.F &= flagC
			if v&0xf == 0xf {
				c.F |= flagH
			}
			v++
			c.zero(v)
			c.writeReg(m, y, v)
			if y == 6 {
				cycles = 12
			}
		case 5:
			v := c.readReg(m, y)
			c.F = c.F&flagC | flagN
			if v&0xf == 0 {
				c.F |= flagH
			}
			v--
			c.zero(v)
			c.writeReg(m, y, v)
			if y == 6 {
				cycles = 12
			}
		case 6:
			c.writeReg(m, y, c.fetch(m))
			cycles = 8
			if y == 6 {
				cycles = 12
			}
		case 7:
			switch y {
			case 0, 1, 2, 3:
				c.A = c.rotate(y, c.A)
				c.F &= ^flagZ
			case 4:
				c.daa()
			case 5:
				c.A = ^c.A
				c.F |= flagN | flagH
			case 6:
				c.F = c.F&flagZ | flagC
			case 7:
				c.F = c.F&flagZ | (c.F & flagC) ^ flagC
			}
		}
	case 1:
		if op == 0x76 {
			if !c.IME && pending != 0 {
				c.haltBug = true
			} else {
				c.Halted = true
			}
		} else {
			c.writeReg(m, y, c.readReg(m, z))
			if y == 6 || z == 6 {
				cycles = 8
			}
		}
	case 2:
		c.alu(y, c.readReg(m, z))
		if z == 6 {
			cycles = 8
		}
	case 3:
		switch z {
		case 0:
			switch {
			case y < 4:
				cycles = 8
				if c.condition(y) {
					c.PC = c.pop(m)
					cycles = 20
				}
			case y == 4:
				m.Write(0xff00+uint16(c.fetch(m)), c.A)
				cycles = 12
			case y == 5:
				c.SP = c.addSP(c.fetch(m))
				cycles = 16
			case y == 6:
				c.A = m.Read(0xff00 + uint16(c.fetch(m)))
				cycles = 12
			case y == 7:
				c.setPair(2, c.addSP(c.fetch(m)))
				cycles = 12
			}
		case 1:
			if q == 0 {
				v := c.pop(m)
				if p == 3 {
					c.A, c.F = byte(v>>8), byte(v)&0xf0
				} else {
					c.setPair(p, v)
				}
				cycles = 12
			} else {
				switch p {
				case 0:
					c.PC = c.pop(m)
					cycles = 16
				case 1:
					c.PC = c.pop(m)
					c.IME, c.imeDelay = true, 0
					cycles = 16
				case 2:
					c.PC = c.HL()
				case 3:
					c.SP = c.HL()
					cycles = 8
				}
			}
		case 2:
			if y < 4 {
				addr := c.word(m)
				cycles = 12
				if c.condition(y) {
					c.PC = addr
					cycles = 16
				}
			} else {
				switch y {
				case 4:
					m.Write(0xff00+uint16(c.C), c.A)
					cycles = 8
				case 5:
					m.Write(c.word(m), c.A)
					cycles = 16
				case 6:
					c.A = m.Read(0xff00 + uint16(c.C))
					cycles = 8
				case 7:
					c.A = m.Read(c.word(m))
					cycles = 16
				}
			}
		case 3:
			switch y {
			case 0:
				c.PC = c.word(m)
				cycles = 16
			case 1:
				cycles = c.cb(m, c.fetch(m))
			case 6:
				c.IME, c.imeDelay = false, 0
			case 7:
				if c.imeDelay == 0 {
					c.imeDelay = 2
				}
			default:
				legal = false
			}
		case 4:
			if y < 4 {
				addr := c.word(m)
				cycles = 12
				if c.condition(y) {
					c.push(m, c.PC)
					c.PC = addr
					cycles = 24
				}
			} else {
				legal = false
			}
		case 5:
			if q == 0 {
				v := c.pair(p)
				if p == 3 {
					v = c.AF()
				}
				c.push(m, v)
				cycles = 16
			} else if p == 0 {
				addr := c.word(m)
				c.push(m, c.PC)
				c.PC = addr
				cycles = 24
			} else {
				legal = false
			}
		case 6:
			c.alu(y, c.fetch(m))
			cycles = 8
		case 7:
			c.push(m, c.PC)
			c.PC = uint16(y) * 8
			cycles = 16
		}
	}
	if !legal {
		c.PC = pc
		return 0, fmt.Errorf("illegal opcode $%02X at $%04X", op, pc)
	}
	if c.imeDelay > 0 {
		c.imeDelay--
		if c.imeDelay == 0 {
			c.IME = true
		}
	}
	return cycles, nil
}

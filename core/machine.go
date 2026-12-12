package core

const (
	ClockHz     = 4194304
	FrameCycles = 70224
	Width       = 160
	Height      = 144
)

// Button follows the JOYP direction/button bit order.
type Button byte

const (
	Right Button = iota
	Left
	Up
	Down
	A
	B
	Select
	Start
)

// Machine owns all mutable hardware state. Frontends serialize access to it.
type Machine struct {
	CPU          CPU
	Cart         *Cartridge
	VRAM         [0x2000]byte
	WRAM         [0x2000]byte
	OAM          [160]byte
	HRAM         [127]byte
	IO           [128]byte
	IE           byte
	PPU          PPU
	Cycles       uint64
	Serial       string
	div          uint16
	timerReload  int
	dmaCycles    int
	dmaSource    uint16
	dmaIndex     int
	serialCycles int
	buttons      byte
}

func New(cart *Cartridge) *Machine {
	m := &Machine{Cart: cart}
	m.Reset()
	return m
}

// Reset preserves cartridge RAM, like a power cycle with a battery.
func (m *Machine) Reset() {
	cart := m.Cart
	*m = Machine{Cart: cart}
	m.CPU = CPU{A: 1, F: 0xb0, B: 0, C: 0x13, D: 0, E: 0xd8, H: 1, L: 0x4d, SP: 0xfffe, PC: 0x100}
	m.div = 0xabcc
	m.IO[0x00] = 0x30
	m.IO[0x0f] = 1
	m.IO[0x40] = 0x91
	m.IO[0x47] = 0xfc
	m.IO[0x48], m.IO[0x49] = 0xff, 0xff
	m.PPU.Mode = 2
	m.PPU.clear()
	m.updateSTAT()
	cart.bank, cart.ramBank, cart.mode = 1, 0, 0
	cart.ramEnabled = cart.Type == 8 || cart.Type == 9
}

// Read accesses the CPU memory bus, including LCD and DMA restrictions.
func (m *Machine) Read(addr uint16) byte {
	if m.dmaCycles > 0 && addr < 0xff80 {
		return 0xff
	}
	if addr >= 0x8000 && addr <= 0x9fff && m.PPU.Mode == 3 && m.IO[0x40]&0x80 != 0 {
		return 0xff
	}
	if addr >= 0xfe00 && addr <= 0xfe9f && (m.dmaCycles > 0 || (m.IO[0x40]&0x80 != 0 && m.PPU.Mode >= 2)) {
		return 0xff
	}
	return m.read(addr)
}

func (m *Machine) read(addr uint16) byte {
	switch {
	case addr < 0x8000:
		return m.Cart.read(addr)
	case addr < 0xa000:
		return m.VRAM[addr-0x8000]
	case addr < 0xc000:
		return m.Cart.read(addr)
	case addr < 0xe000:
		return m.WRAM[addr-0xc000]
	case addr < 0xfe00:
		return m.WRAM[addr-0xe000]
	case addr < 0xfea0:
		return m.OAM[addr-0xfe00]
	case addr < 0xff00:
		return 0xff
	case addr < 0xff80:
		switch addr {
		case 0xff00:
			return m.joypad()
		case 0xff02:
			return m.IO[2] | 0x7e
		case 0xff04:
			return byte(m.div >> 8)
		case 0xff07:
			return m.IO[7] | 0xf8
		case 0xff0f:
			return m.IO[0xf] | 0xe0
		case 0xff41:
			return m.IO[0x41] | 0x80
		case 0xff44:
			return byte(m.PPU.Line)
		}
		return m.IO[addr-0xff00]
	case addr < 0xffff:
		return m.HRAM[addr-0xff80]
	default:
		return m.IE
	}
}

func (m *Machine) Write(addr uint16, value byte) {
	if m.dmaCycles > 0 && addr < 0xff80 && addr != 0xff46 {
		return
	}
	switch {
	case addr < 0x8000:
		m.Cart.write(addr, value)
	case addr < 0xa000:
		if m.PPU.Mode != 3 || m.IO[0x40]&0x80 == 0 {
			m.VRAM[addr-0x8000] = value
		}
	case addr < 0xc000:
		m.Cart.write(addr, value)
	case addr < 0xe000:
		m.WRAM[addr-0xc000] = value
	case addr < 0xfe00:
		m.WRAM[addr-0xe000] = value
	case addr < 0xfea0:
		if m.IO[0x40]&0x80 == 0 || m.PPU.Mode < 2 {
			m.OAM[addr-0xfe00] = value
		}
	case addr < 0xff00:
		return
	case addr < 0xff80:
		i := addr - 0xff00
		switch addr {
		case 0xff00:
			before := m.joypad()
			m.IO[0] = value & 0x30
			if before & ^m.joypad() & 0xf != 0 {
				m.request(4)
			}
		case 0xff04:
			old := m.timerSignal()
			m.div = 0
			if old && !m.timerSignal() {
				m.incrementTimer()
			}
		case 0xff05:
			m.IO[5] = value
			m.timerReload = 0
		case 0xff07:
			old := m.timerSignal()
			m.IO[7] = value & 7
			if old && !m.timerSignal() {
				m.incrementTimer()
			}
		case 0xff0f:
			m.IO[i] = value & 0x1f
		case 0xff40:
			old := m.IO[i]
			m.IO[i] = value
			if old&0x80 != value&0x80 {
				m.PPU.Dot, m.PPU.Line, m.PPU.windowLine = 0, 0, 0
				m.PPU.Mode = 0
				m.PPU.statLine = false
				if value&0x80 != 0 {
					m.PPU.Mode = 2
				} else {
					m.PPU.clear()
				}
				m.updateSTAT()
			}
		case 0xff41:
			m.IO[i] = m.IO[i]&7 | value&0x78
			m.updateSTAT()
		case 0xff44:
			return
		case 0xff45:
			m.IO[i] = value
			m.updateSTAT()
		case 0xff46:
			m.IO[i] = value
			m.dmaSource, m.dmaIndex, m.dmaCycles = uint16(value)<<8, 0, 640
		case 0xff02:
			m.IO[i] = value & 0x81
			m.serialCycles = 0
		default:
			m.IO[i] = value
		}
	case addr < 0xffff:
		m.HRAM[addr-0xff80] = value
	default:
		m.IE = value
	}
}

func (m *Machine) request(bit byte) { m.IO[0xf] |= 1 << bit }

func (m *Machine) joypad() byte {
	value := byte(0xcf) | m.IO[0]&0x30
	if value&0x10 == 0 {
		value &= ^(m.buttons & 0xf)
	}
	if value&0x20 == 0 {
		value &= ^(m.buttons >> 4)
	}
	return value
}

func (m *Machine) SetButton(button Button, pressed bool) {
	old := m.joypad()
	if pressed {
		m.buttons |= 1 << button
	} else {
		m.buttons &= ^(1 << button)
	}
	if old & ^m.joypad() & 0xf != 0 {
		m.request(4)
		m.CPU.Stopped = false
	}
}

func (m *Machine) timerSignal() bool {
	bits := [...]uint{9, 3, 5, 7}
	return m.IO[7]&4 != 0 && m.div&(1<<bits[m.IO[7]&3]) != 0
}

func (m *Machine) incrementTimer() {
	if m.timerReload != 0 {
		return
	}
	m.IO[5]++
	if m.IO[5] == 0 {
		m.timerReload = 4
	}
}

func (m *Machine) tick(cycles int) {
	for i := 0; i < cycles; i++ {
		m.Cycles++
		if m.timerReload > 0 {
			m.timerReload--
			if m.timerReload == 0 {
				m.IO[5] = m.IO[6]
				m.request(2)
			}
		}
		old := m.timerSignal()
		m.div++
		if old && !m.timerSignal() {
			m.incrementTimer()
		}
		if m.dmaCycles > 0 {
			m.dmaCycles--
			if m.dmaCycles%4 == 0 {
				m.OAM[m.dmaIndex] = m.read(m.dmaSource + uint16(m.dmaIndex))
				m.dmaIndex++
			}
		}
		if m.IO[2]&0x81 == 0x81 {
			m.serialCycles++
			if m.serialCycles == 4096 {
				if len(m.Serial) < 65536 {
					m.Serial += string([]byte{m.IO[1]})
				}
				m.IO[1], m.IO[2] = 0xff, m.IO[2]&^0x80
				m.serialCycles = 0
				m.request(3)
			}
		}
		m.tickPPU()
	}
}

// Step executes one instruction (or one halted machine cycle).
func (m *Machine) Step() (int, error) {
	cycles, err := m.CPU.step(m)
	if err != nil {
		return 0, err
	}
	m.tick(cycles)
	return cycles, nil
}

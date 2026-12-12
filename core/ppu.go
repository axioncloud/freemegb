package core

import "sort"

// PPU uses fixed-duration scanlines, not a pixel FIFO.
type PPU struct {
	Pixels     [Width * Height]byte
	Frame      uint64
	Line, Dot  int
	Mode       byte
	windowLine int
	statLine   bool
}

func (p *PPU) clear() { p.Pixels = [Width * Height]byte{} }

func (m *Machine) updateSTAT() {
	p := &m.PPU
	m.IO[0x41] = m.IO[0x41]&0x78 | p.Mode
	equal := byte(p.Line) == m.IO[0x45]
	if equal {
		m.IO[0x41] |= 4
	}
	stat := m.IO[0x41]
	active := m.IO[0x40]&0x80 != 0 && ((p.Mode == 0 && stat&8 != 0) || (p.Mode == 1 && stat&0x10 != 0) || (p.Mode == 2 && stat&0x20 != 0) || (equal && stat&0x40 != 0))
	if active && !p.statLine {
		m.request(1)
	}
	p.statLine = active
}

func (m *Machine) tickPPU() {
	if m.IO[0x40]&0x80 == 0 {
		return
	}
	p := &m.PPU
	p.Dot++
	if p.Line < Height {
		if p.Dot == 80 {
			p.Mode = 3
			m.updateSTAT()
		}
		if p.Dot == 252 {
			m.renderLine()
			p.Mode = 0
			m.updateSTAT()
		}
	}
	if p.Dot == 456 {
		p.Dot = 0
		p.Line++
		switch {
		case p.Line == Height:
			p.Mode = 1
			p.Frame++
			m.request(0)
		case p.Line == 154:
			p.Line, p.windowLine, p.Mode = 0, 0, 2
		case p.Line < Height:
			p.Mode = 2
		}
		m.updateSTAT()
	}
}

func (m *Machine) tilePixel(mapBase, x, y int) byte {
	tile := m.VRAM[mapBase+(y/8)*32+x/8]
	addr := int(tile) * 16
	if m.IO[0x40]&0x10 == 0 {
		addr = 0x1000 + int(int8(tile))*16
	}
	lo, hi := m.VRAM[addr+(y%8)*2], m.VRAM[addr+(y%8)*2+1]
	bit := uint(7 - x%8)
	return (lo>>bit)&1 | ((hi>>bit)&1)<<1
}

func palette(color, mapping byte) byte { return mapping >> (color * 2) & 3 }

func (m *Machine) renderLine() {
	p := &m.PPU
	lcdc := m.IO[0x40]
	var bg [Width]byte
	window := false
	for x := 0; x < Width; x++ {
		color := byte(0)
		if lcdc&1 != 0 {
			base := 0x1800
			if lcdc&8 != 0 {
				base = 0x1c00
			}
			color = m.tilePixel(base, (x+int(m.IO[0x43]))&255, (p.Line+int(m.IO[0x42]))&255)
			wx := int(m.IO[0x4b]) - 7
			if lcdc&0x20 != 0 && p.Line >= int(m.IO[0x4a]) && x >= wx && wx < Width {
				base = 0x1800
				if lcdc&0x40 != 0 {
					base = 0x1c00
				}
				color = m.tilePixel(base, x-wx, p.windowLine)
				window = true
			}
		}
		bg[x] = color
		shade := byte(0)
		if lcdc&1 != 0 {
			shade = palette(color, m.IO[0x47])
		}
		p.Pixels[p.Line*Width+x] = shade
	}
	if window {
		p.windowLine++
	}
	if lcdc&2 == 0 {
		return
	}
	height := 8
	if lcdc&4 != 0 {
		height = 16
	}
	sprites := make([]int, 0, 10)
	for i := 0; i < 40 && len(sprites) < 10; i++ {
		y := int(m.OAM[i*4]) - 16
		if p.Line >= y && p.Line < y+height {
			sprites = append(sprites, i)
		}
	}
	sort.SliceStable(sprites, func(i, j int) bool { return m.OAM[sprites[i]*4+1] < m.OAM[sprites[j]*4+1] })
	var claimed [Width]bool
	for _, i := range sprites {
		s := m.OAM[i*4 : i*4+4]
		sx, sy, tile, flags := int(s[1])-8, int(s[0])-16, int(s[2]), s[3]
		row := p.Line - sy
		if flags&0x40 != 0 {
			row = height - 1 - row
		}
		if height == 16 {
			tile &= ^1
		}
		addr := tile*16 + row*2
		for col := 0; col < 8; col++ {
			x := sx + col
			if x < 0 || x >= Width || claimed[x] {
				continue
			}
			bit := uint(7 - col)
			if flags&0x20 != 0 {
				bit = uint(col)
			}
			color := m.VRAM[addr]>>bit&1 | (m.VRAM[addr+1]>>bit&1)<<1
			if color == 0 {
				continue
			}
			claimed[x] = true
			if flags&0x80 != 0 && bg[x] != 0 {
				continue
			}
			mapping := m.IO[0x48]
			if flags&0x10 != 0 {
				mapping = m.IO[0x49]
			}
			p.Pixels[p.Line*Width+x] = palette(color, mapping)
		}
	}
}

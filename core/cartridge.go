// Package core implements the monochrome Game Boy independently of any frontend.
package core

import (
	"fmt"
	"strings"
)

// Cartridge contains immutable ROM data and the cartridge's bank controller.
type Cartridge struct {
	Title      string
	Type       byte
	Battery    bool
	ColorAware bool
	ROM        []byte
	RAM        []byte
	bank       uint16
	ramBank    byte
	mode       byte
	ramEnabled bool
}

func LoadCartridge(data []byte) (*Cartridge, error) {
	if len(data) < 0x150 {
		return nil, fmt.Errorf("ROM is too short for a Game Boy header")
	}
	if data[0x143] == 0xc0 {
		return nil, fmt.Errorf("CGB-only cartridges require a Game Boy Color backend")
	}
	var checksum byte
	for _, b := range data[0x134:0x14d] {
		checksum = checksum - b - 1
	}
	if checksum != data[0x14d] {
		return nil, fmt.Errorf("invalid cartridge header checksum")
	}
	size := 0
	switch code := data[0x148]; {
	case code <= 8:
		size = 0x8000 << code
	case code == 0x52:
		size = 72 * 0x4000
	case code == 0x53:
		size = 80 * 0x4000
	case code == 0x54:
		size = 96 * 0x4000
	default:
		return nil, fmt.Errorf("unsupported ROM size code %02X", code)
	}
	if len(data) != size {
		return nil, fmt.Errorf("ROM size mismatch: header declares %d bytes, file has %d", size, len(data))
	}
	c := &Cartridge{Type: data[0x147], ROM: append([]byte(nil), data...), bank: 1, ColorAware: data[0x143] == 0x80}
	switch c.Type {
	case 0x00, 0x08, 0x09, 0x01, 0x02, 0x03, 0x05, 0x06, 0x11, 0x12, 0x13, 0x19, 0x1a, 0x1b:
	default:
		return nil, fmt.Errorf("unsupported cartridge controller %02X (RTC, rumble and special controllers are not implemented)", c.Type)
	}
	if (c.Type == 0x00 || c.Type == 0x08 || c.Type == 0x09) && size != 0x8000 {
		return nil, fmt.Errorf("unbanked cartridges must contain 32 KiB ROM")
	}
	if (c.Type >= 1 && c.Type <= 3) && size > 2*1024*1024 {
		return nil, fmt.Errorf("MBC1 supports at most 2 MiB ROM")
	}
	if (c.Type == 5 || c.Type == 6) && size > 256*1024 {
		return nil, fmt.Errorf("MBC2 supports at most 256 KiB ROM")
	}
	if c.Type >= 0x11 && c.Type <= 0x13 && size > 2*1024*1024 {
		return nil, fmt.Errorf("MBC3 supports at most 2 MiB ROM")
	}
	ramSizes := [...]int{0, 2048, 8192, 32768, 131072, 65536}
	if int(data[0x149]) >= len(ramSizes) {
		return nil, fmt.Errorf("unsupported RAM size code %02X", data[0x149])
	}
	ramSize := ramSizes[data[0x149]]
	if (c.Type == 0x08 || c.Type == 0x09) && ramSize > 8192 {
		return nil, fmt.Errorf("unbanked cartridges support at most 8 KiB RAM")
	}
	switch c.Type {
	case 0x00, 0x01, 0x11, 0x19:
		ramSize = 0
	case 0x05, 0x06:
		ramSize = 512
	}
	if ((c.Type >= 1 && c.Type <= 3) || (c.Type >= 0x11 && c.Type <= 0x13)) && ramSize > 32768 {
		return nil, fmt.Errorf("controller supports at most 32 KiB RAM")
	}
	c.RAM = make([]byte, ramSize)
	c.Battery = c.Type == 0x09 || c.Type == 0x03 || c.Type == 0x06 || c.Type == 0x13 || c.Type == 0x1b
	c.ramEnabled = c.Type == 0x08 || c.Type == 0x09
	end := 0x144
	if c.ColorAware {
		end = 0x13f
	}
	c.Title = strings.TrimRight(string(data[0x134:end]), "\x00 ")
	return c, nil
}

func (c *Cartridge) read(addr uint16) byte {
	if addr < 0x8000 {
		bank := 0
		if addr >= 0x4000 {
			bank = int(c.bank)
			if c.Type >= 1 && c.Type <= 3 {
				bank |= int(c.ramBank) << 5
			}
		} else if c.Type >= 1 && c.Type <= 3 && c.mode == 1 {
			bank = int(c.ramBank) << 5
		}
		bank %= len(c.ROM) / 0x4000
		return c.ROM[bank*0x4000+int(addr&0x3fff)]
	}
	if !c.ramEnabled || len(c.RAM) == 0 {
		return 0xff
	}
	if c.Type == 5 || c.Type == 6 {
		return 0xf0 | c.RAM[int(addr)&0x1ff]
	}
	bank := int(c.ramBank)
	if c.Type >= 1 && c.Type <= 3 && c.mode == 0 {
		bank = 0
	}
	if c.Type >= 0x11 && c.Type <= 0x13 && bank > 3 {
		return 0xff
	}
	return c.RAM[(bank*0x2000+int(addr&0x1fff))%len(c.RAM)]
}

func (c *Cartridge) write(addr uint16, value byte) {
	if addr >= 0xa000 {
		if !c.ramEnabled || len(c.RAM) == 0 {
			return
		}
		if c.Type == 5 || c.Type == 6 {
			c.RAM[int(addr)&0x1ff] = value & 0xf
			return
		}
		bank := int(c.ramBank)
		if c.Type >= 1 && c.Type <= 3 && c.mode == 0 {
			bank = 0
		}
		if c.Type >= 0x11 && c.Type <= 0x13 && bank > 3 {
			return
		}
		c.RAM[(bank*0x2000+int(addr&0x1fff))%len(c.RAM)] = value
		return
	}
	switch c.Type {
	case 0x01, 0x02, 0x03:
		switch {
		case addr < 0x2000:
			c.ramEnabled = value&0xf == 0xa
		case addr < 0x4000:
			c.bank = uint16(value & 0x1f)
			if c.bank == 0 {
				c.bank = 1
			}
		case addr < 0x6000:
			c.ramBank = value & 3
		default:
			c.mode = value & 1
		}
	case 0x05, 0x06:
		if addr < 0x4000 {
			if addr&0x100 == 0 {
				c.ramEnabled = value&0xf == 0xa
			} else {
				c.bank = uint16(value & 0xf)
				if c.bank == 0 {
					c.bank = 1
				}
			}
		}
	case 0x11, 0x12, 0x13:
		switch {
		case addr < 0x2000:
			c.ramEnabled = value&0xf == 0xa
		case addr < 0x4000:
			c.bank = uint16(value & 0x7f)
			if c.bank == 0 {
				c.bank = 1
			}
		case addr < 0x6000:
			c.ramBank = value
		}
	case 0x19, 0x1a, 0x1b:
		switch {
		case addr < 0x2000:
			c.ramEnabled = value&0xf == 0xa
		case addr < 0x3000:
			c.bank = c.bank&0x100 | uint16(value)
		case addr < 0x4000:
			c.bank = c.bank&0xff | uint16(value&1)<<8
		case addr < 0x6000:
			c.ramBank = value & 0xf
		}
	}
}

// RestoreRAM validates a battery save before modifying cartridge RAM.
func (c *Cartridge) RestoreRAM(data []byte) error {
	if len(data) != len(c.RAM) {
		return fmt.Errorf("save size mismatch: expected %d bytes, got %d", len(c.RAM), len(data))
	}
	copy(c.RAM, data)
	return nil
}

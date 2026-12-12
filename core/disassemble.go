package core

import "fmt"

// Disassemble decodes one instruction from a supplied memory reader.
func Disassemble(read func(uint16) byte, pc uint16) (string, uint16) {
	op := read(pc)
	x, y, z := op>>6, op>>3&7, op&7
	p, q := y>>1, y&1
	next := pc + 1
	imm := func() byte { v := read(next); next++; return v }
	word := func() uint16 { lo := imm(); return uint16(lo) | uint16(imm())<<8 }
	reg := [...]string{"B", "C", "D", "E", "H", "L", "(HL)", "A"}
	pair := [...]string{"BC", "DE", "HL", "SP"}
	cond := [...]string{"NZ", "Z", "NC", "C"}
	alu := [...]string{"ADD A", "ADC A", "SUB", "SBC A", "AND", "XOR", "OR", "CP"}
	name := fmt.Sprintf("ILLEGAL $%02X", op)
	switch x {
	case 0:
		switch z {
		case 0:
			switch y {
			case 0:
				name = "NOP"
			case 1:
				name = fmt.Sprintf("LD ($%04X),SP", word())
			case 2:
				imm()
				name = "STOP"
			case 3:
				offset := int8(imm())
				name = fmt.Sprintf("JR $%04X", uint16(int32(next)+int32(offset)))
			default:
				offset := int8(imm())
				name = fmt.Sprintf("JR %s,$%04X", cond[y-4], uint16(int32(next)+int32(offset)))
			}
		case 1:
			if q == 0 {
				name = fmt.Sprintf("LD %s,$%04X", pair[p], word())
			} else {
				name = "ADD HL," + pair[p]
			}
		case 2:
			r := [...]string{"(BC)", "(DE)", "(HL+)", "(HL-)"}
			if q == 0 {
				name = "LD " + r[p] + ",A"
			} else {
				name = "LD A," + r[p]
			}
		case 3:
			if q == 0 {
				name = "INC " + pair[p]
			} else {
				name = "DEC " + pair[p]
			}
		case 4:
			name = "INC " + reg[y]
		case 5:
			name = "DEC " + reg[y]
		case 6:
			name = fmt.Sprintf("LD %s,$%02X", reg[y], imm())
		case 7:
			name = [...]string{"RLCA", "RRCA", "RLA", "RRA", "DAA", "CPL", "SCF", "CCF"}[y]
		}
	case 1:
		name = "LD " + reg[y] + "," + reg[z]
		if op == 0x76 {
			name = "HALT"
		}
	case 2:
		name = alu[y] + "," + reg[z]
	case 3:
		switch z {
		case 0:
			switch {
			case y < 4:
				name = "RET " + cond[y]
			case y == 4:
				name = fmt.Sprintf("LDH ($FF%02X),A", imm())
			case y == 5:
				name = fmt.Sprintf("ADD SP,%+d", int8(imm()))
			case y == 6:
				name = fmt.Sprintf("LDH A,($FF%02X)", imm())
			case y == 7:
				name = fmt.Sprintf("LD HL,SP%+d", int8(imm()))
			}
		case 1:
			if q == 0 {
				if p == 3 {
					name = "POP AF"
				} else {
					name = "POP " + pair[p]
				}
			} else {
				name = [...]string{"RET", "RETI", "JP HL", "LD SP,HL"}[p]
			}
		case 2:
			if y < 4 {
				name = fmt.Sprintf("JP %s,$%04X", cond[y], word())
			} else {
				switch y {
				case 4:
					name = "LD ($FF00+C),A"
				case 5:
					name = fmt.Sprintf("LD ($%04X),A", word())
				case 6:
					name = "LD A,($FF00+C)"
				case 7:
					name = fmt.Sprintf("LD A,($%04X)", word())
				}
			}
		case 3:
			switch y {
			case 0:
				name = fmt.Sprintf("JP $%04X", word())
			case 1:
				cb := imm()
				cx, cy, cz := cb>>6, cb>>3&7, cb&7
				if cx == 0 {
					name = [...]string{"RLC", "RRC", "RL", "RR", "SLA", "SRA", "SWAP", "SRL"}[cy] + " " + reg[cz]
				} else {
					name = fmt.Sprintf("%s %d,%s", [...]string{"", "BIT", "RES", "SET"}[cx], cy, reg[cz])
				}
			case 6:
				name = "DI"
			case 7:
				name = "EI"
			}
		case 4:
			if y < 4 {
				name = fmt.Sprintf("CALL %s,$%04X", cond[y], word())
			}
		case 5:
			if q == 0 {
				if p == 3 {
					name = "PUSH AF"
				} else {
					name = "PUSH " + pair[p]
				}
			} else if p == 0 {
				name = fmt.Sprintf("CALL $%04X", word())
			}
		case 6:
			name = fmt.Sprintf("%s,$%02X", alu[y], imm())
		case 7:
			name = fmt.Sprintf("RST $%02X", y*8)
		}
	}
	return name, next
}

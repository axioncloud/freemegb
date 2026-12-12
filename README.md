# FreeMe!GB

A Game Boy emulator written in Go, with a GTK 3 player and debugger. The hardware
core is independent of GTK and owns its state per machine, so it can also be
tested or driven headlessly.

## What works

- All 245 legal LR35902 base opcodes and all 256 CB-prefixed operations, including
  flags, conditional cycle counts, stack operations, delayed EI, interrupts,
  HALT and the HALT bug. Illegal opcodes stop execution with their address.
- Banked ROM and RAM: ROM-only, MBC1, MBC2, non-RTC MBC3, and non-rumble MBC5.
  Cartridge headers, declared file size and battery saves are validated before
  replacing a running cartridge.
- Deterministic DIV/TIMA, timer reload interrupts, joypad interrupts, timed OAM
  DMA, WRAM echo and HRAM.
- 160×144 monochrome video: two-bit tiles, signed/unsigned tile addressing,
  background scrolling, window, palettes, 8×8/8×16 sprites, flipping, transparency,
  priority, ten-sprite scanline selection, LCD modes, STAT and VBlank.
- Single-window dark player, integer-scaled/letterboxed pixels, three display
  palettes, play/pause/reset, instruction stepping, live registers, disassembly
  from the memory bus, editable breakpoints and a bounded plain-text activity log.
- Real-time cycle pacing, asynchronous ROM loading and atomic battery saves
  beside the ROM (`game.gb.sav`), every five seconds and before replacement/exit.
  Reset preserves cartridge RAM. Save errors are reported rather than discarded.

**This is not yet a fully accurate or complete Game Boy emulator.** Instruction
timings are counted, but bus accesses happen at instruction boundaries. The PPU
uses fixed scanline phases, not a pixel FIFO. Audio, RTC, rumble, link cable,
boot ROM execution, save states and native CGB/GBA hardware are not implemented.
Compatibility has been checked with original synthetic diagnostics, not a
commercial game compatibility suite. No games or Nintendo boot ROM are bundled.

## Build and run

Requires **Go 1.23+**, a C compiler, `pkg-config`, and GTK 3 development libraries.
OpenGL is no longer required. The stylesheet and window icon are embedded;
the executable does not depend on the current working directory.

On Debian/Ubuntu:

```sh
sudo apt-get install build-essential pkg-config libgtk-3-dev
go build -o bin/freemegb .
./bin/freemegb -rom /path/to/game.gb
```

Or run `make host`. For Windows, build in an MSYS2 MinGW64 environment with
Go, GCC, pkg-config and GTK 3 installed; `make windows_amd64` builds the executable.
GTK runtime DLLs must be distributed separately. Cross-compiling GTK requires
the target's C toolchain and GTK libraries; setting `GOOS` alone is insufficient.

Open a ROM with **Open ROM** or **Ctrl+O**. CGB-enhanced cartridges (`$80` header)
run in monochrome compatibility mode; CGB-only (`$C0`) cartridges and unsupported
controllers are rejected with an explanation. A malformed or unreadable battery
save also rejects the load, preserving the previously loaded cartridge.

| Action | Key |
| --- | --- |
| D-pad | Arrow keys |
| A / B | Z / X |
| Start / Select | Enter / Shift |
| Play or pause | Space |
| Step one instruction | F10 |
| Fullscreen | F11 |

Open **Debugger** to inspect registers and the next instructions. Enter a
hexadecimal address (for example `0150`, `$0150`, or `0x0150`) and press Enter or
**Toggle breakpoint** to add/remove it. Breakpoints stop *before* execution;
resuming skips that breakpoint once. Stepping executes exactly one instruction
(or one idle machine cycle while halted), then remains paused. Focus loss releases
held game buttons.

### Headless diagnostics

```sh
./bin/freemegb -headless -rom /path/to/diagnostic.gb -cycles 4194304 -screenshot frame.png
go test ./core
go test -race ./core
make check
```

The CLI prints the cycle/frame counts, PC and captured internal-clock serial
output. The optional PNG is exactly 160×144. The cycle budget is a minimum:
execution finishes at the next instruction boundary. The `core` tests need no
GTK installation; building the CLI or running all tests does.

Tests include every opcode's legal/illegal classification and base/CB timings,
exhaustive arithmetic and CB value/flag vectors, BCD correction, memory-bus code
execution, interrupts/HALT, banking, timer overflow, DMA, joypad, PPU composition,
headless PNG output and battery-save replacement.

## Issue follow-through and extension path

The rebuilt execution and UI paths address the missing instructions (#2), video
(#3), ROM validation (#4), debugger/stepping/register updates (#5, #6, #23),
breakpoints (#24), and console behavior (#20, #21). Build targets (#17) and
reporting instructions (#25) are updated too. These issues should be closed only
after the changes are merged and reviewed.

Remaining work is tracked explicitly:

| Area | Issue |
| --- | --- |
| DMG audio synthesis and output | #26 |
| Machine-cycle bus timing and pixel-FIFO accuracy | #27 |
| Native Game Boy Color mode | #28 |
| Separate Game Boy Advance backend | #29 |
| RTC, rumble and unusual cartridge bank layouts | #30 |

`core.Machine` provides `Step`, `Reset`, `Read`, `Write`, button input, cycle counts
and a shade-index framebuffer without frontend dependencies. Native **GBC** can
reuse the CPU while adding an explicit hardware model, VRAM/WRAM banks, color
attributes/palettes, HDMA and double-speed timing. **GBA** needs a separate
ARM7TDMI/ARM/Thumb backend, bus, BIOS contract, audio and 240×160 display pipeline;
it cannot be implemented by adding opcodes to the Game Boy CPU. Introduce a
shared frontend backend interface when that second implementation exists.

Licensed homebrew and diagnostic ROMs can be supplied by users for further
validation. Only use ROMs you are entitled to use.

## License

See [LICENSE](LICENSE).

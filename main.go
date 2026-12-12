// FreeMe!GB is a GTK player and debugger for the monochrome Game Boy.
package main

import (
	"bytes"
	_ "embed"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/axioncloud/freemegb/core"
	"github.com/gotk3/gotk3/cairo"
	"github.com/gotk3/gotk3/gdk"
	"github.com/gotk3/gotk3/glib"
	"github.com/gotk3/gotk3/gtk"
)

//go:embed ui/style.css
var stylesheet string

//go:embed ui/freemegb64.png
var icon []byte

var palettes = [][4]color.RGBA{
	{{0xe0, 0xf0, 0xc0, 255}, {0x98, 0xb8, 0x70, 255}, {0x48, 0x68, 0x48, 255}, {0x18, 0x30, 0x30, 255}},
	{{0xff, 0xff, 0xff, 255}, {0xaa, 0xaa, 0xaa, 255}, {0x55, 0x55, 0x55, 255}, {0x00, 0x00, 0x00, 255}},
	{{0xf7, 0xe9, 0xc6, 255}, {0xc6, 0xa6, 0x75, 255}, {0x83, 0x65, 0x4b, 255}, {0x36, 0x2c, 0x29, 255}},
}

func must[T any](v T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return v
}

func main() {
	rom := flag.String("rom", "", "Game Boy ROM to open")
	headless := flag.Bool("headless", false, "run without a display")
	cycles := flag.Uint64("cycles", core.ClockHz, "cycle budget for headless execution")
	screenshot := flag.String("screenshot", "", "write the headless framebuffer as PNG")
	flag.Parse()
	if *rom == "" && flag.NArg() > 0 {
		*rom = flag.Arg(0)
	}
	if *headless {
		if err := runHeadless(*rom, *cycles, *screenshot); err != nil {
			log.Fatal(err)
		}
		return
	}
	runtime.LockOSThread()
	gtk.Init(nil)
	player := newPlayer()
	player.window.ShowAll()
	player.screen.GrabFocus()
	if *rom != "" {
		player.load(*rom)
	}
	gtk.Main()
}

func runHeadless(path string, budget uint64, screenshot string) error {
	if path == "" {
		return fmt.Errorf("-headless requires -rom")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	cart, err := core.LoadCartridge(data)
	if err != nil {
		return err
	}
	m := core.New(cart)
	for m.Cycles < budget {
		if _, err := m.Step(); err != nil {
			return err
		}
	}
	fmt.Printf("%s | cycles=%d frames=%d PC=$%04X\n", cart.Title, m.Cycles, m.PPU.Frame, m.CPU.PC)
	if m.Serial != "" {
		fmt.Print(m.Serial)
	}
	if screenshot != "" {
		img := image.NewRGBA(image.Rect(0, 0, core.Width, core.Height))
		for i, shade := range m.PPU.Pixels {
			img.SetRGBA(i%core.Width, i/core.Width, palettes[0][shade])
		}
		f, err := os.Create(screenshot)
		if err != nil {
			return err
		}
		encodeErr := png.Encode(f, img)
		closeErr := f.Close()
		if encodeErr != nil {
			return encodeErr
		}
		return closeErr
	}
	return nil
}

type player struct {
	window                       *gtk.Window
	screen                       *gtk.DrawingArea
	header                       *gtk.HeaderBar
	status, registers, cartridge *gtk.Label
	play, reset, step            *gtk.Button
	debugger                     *gtk.Box
	code                         *gtk.TextBuffer
	console                      *gtk.TextView
	consoleBuffer                *gtk.TextBuffer
	breakpointEntry              *gtk.Entry
	breakpointLabel              *gtk.Label
	machine                      *core.Machine
	path                         string
	paused, loading, closed      bool
	fullscreen                   bool
	breakpoints                  map[uint16]bool
	skipBreakpoint               bool
	palette                      int
	last                         time.Time
	credit                       float64
	lastSave                     time.Time
	lastUI                       time.Time
	savedRAM                     []byte
	consoleLines                 int
}

func label(text string, class string) *gtk.Label {
	l := must(gtk.LabelNew(text))
	l.SetXAlign(0)
	l.SetLineWrap(true)
	if class != "" {
		must(l.GetStyleContext()).AddClass(class)
	}
	return l
}

func button(text, tip string, action func()) *gtk.Button {
	b := must(gtk.ButtonNewWithLabel(text))
	b.SetTooltipText(tip)
	b.SetCanFocus(false)
	b.Connect("clicked", action)
	return b
}

func newPlayer() *player {
	p := &player{paused: true, breakpoints: make(map[uint16]bool)}
	p.window = must(gtk.WindowNew(gtk.WINDOW_TOPLEVEL))
	p.window.SetDefaultSize(1040, 760)
	p.window.SetTitle("FreeMe!GB")
	p.window.SetIcon(must(gdk.PixbufNewFromBytesOnly(icon)))
	provider := must(gtk.CssProviderNew())
	if err := provider.LoadFromData(stylesheet); err != nil {
		log.Fatal(err)
	}
	gtk.AddProviderForScreen(must(gdk.ScreenGetDefault()), provider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
	p.header = must(gtk.HeaderBarNew())
	p.header.SetTitle("FreeMe!GB")
	p.header.SetSubtitle("Monochrome Game Boy • Player & debugger")
	p.header.SetShowCloseButton(true)
	p.window.SetTitlebar(p.header)
	p.header.PackStart(button("Open ROM", "Open a .gb cartridge (Ctrl+O)", p.chooseROM))
	debug := must(gtk.ToggleButtonNewWithLabel("Debugger"))
	debug.SetCanFocus(false)
	p.header.PackEnd(debug)
	p.header.PackEnd(button("Fullscreen", "Toggle fullscreen (F11)", p.toggleFullscreen))

	root := must(gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 0))
	p.window.Add(root)
	body := must(gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 24))
	body.SetBorderWidth(24)
	root.PackStart(body, true, true, 0)
	left := must(gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 16))
	body.PackStart(left, true, true, 0)
	left.PackStart(label("GAME BOY  /  DMG", "eyebrow"), false, false, 0)
	p.screen = must(gtk.DrawingAreaNew())
	p.screen.SetSizeRequest(480, 432)
	p.screen.SetHExpand(true)
	p.screen.SetVExpand(true)
	p.screen.SetCanFocus(true)
	left.PackStart(p.screen, true, true, 0)
	p.screen.Connect("draw", p.draw)
	controls := must(gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 8))
	left.PackStart(controls, false, false, 0)
	p.play = button("Play", "Play / pause (Space)", p.toggle)
	must(p.play.GetStyleContext()).AddClass("suggested-action")
	p.reset = button("Reset", "Reset hardware, preserving battery RAM", p.resetMachine)
	p.step = button("Step", "Execute one instruction (F10)", p.singleStep)
	controls.PackStart(p.play, false, false, 0)
	controls.PackStart(p.reset, false, false, 0)
	controls.PackStart(p.step, false, false, 0)
	choice := must(gtk.ComboBoxTextNew())
	for _, text := range []string{"Classic green", "Grayscale", "Warm amber"} {
		choice.AppendText(text)
	}
	choice.SetActive(0)
	choice.SetCanFocus(false)
	choice.Connect("changed", func() { p.palette = choice.GetActive(); p.screen.QueueDraw() })
	controls.PackEnd(choice, false, false, 0)
	left.PackStart(label("Arrow keys  D-pad     Z  A     X  B     Enter  Start     Shift  Select", "hint"), false, false, 0)

	p.debugger = must(gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 12))
	p.debugger.SetSizeRequest(300, -1)
	body.PackStart(p.debugger, false, true, 0)
	p.debugger.PackStart(label("DEBUGGER", "eyebrow"), false, false, 0)
	p.cartridge = label("No cartridge loaded", "hint")
	p.debugger.PackStart(p.cartridge, false, false, 0)
	p.registers = label("AF  01B0    BC  0013\nDE  00D8    HL  014D\nSP  FFFE    PC  0100", "registers")
	p.debugger.PackStart(p.registers, false, false, 0)
	codeView := must(gtk.TextViewNew())
	codeView.SetEditable(false)
	codeView.SetCursorVisible(false)
	codeView.SetCanFocus(false)
	must(codeView.GetStyleContext()).AddClass("code")
	p.code = must(codeView.GetBuffer())
	codeScroll := must(gtk.ScrolledWindowNew(nil, nil))
	codeScroll.SetPolicy(gtk.POLICY_AUTOMATIC, gtk.POLICY_AUTOMATIC)
	codeScroll.Add(codeView)
	p.debugger.PackStart(codeScroll, true, true, 0)
	p.breakpointEntry = must(gtk.EntryNew())
	p.breakpointEntry.SetPlaceholderText("Breakpoint: hex address, e.g. 0150")
	p.breakpointEntry.SetMaxLength(6)
	p.debugger.PackStart(p.breakpointEntry, false, false, 0)
	p.breakpointEntry.Connect("activate", p.toggleBreakpoint)
	p.debugger.PackStart(button("Toggle breakpoint", "Add or remove the entered address", p.toggleBreakpoint), false, false, 0)
	p.breakpointLabel = label("No breakpoints", "hint")
	p.debugger.PackStart(p.breakpointLabel, false, false, 0)
	debug.Connect("toggled", func() { p.debugger.SetVisible(debug.GetActive()) })
	p.debugger.ShowAll()
	p.debugger.SetNoShowAll(true)
	p.debugger.Hide()

	p.status = label("Ready  •  Open a Game Boy ROM to begin", "status")
	p.status.SetMarginStart(24)
	p.status.SetMarginEnd(24)
	root.PackStart(p.status, false, false, 8)
	consoleTitle := label("ACTIVITY", "eyebrow")
	consoleTitle.SetMarginStart(24)
	root.PackStart(consoleTitle, false, false, 4)
	p.console = must(gtk.TextViewNew())
	p.console.SetEditable(false)
	p.console.SetCursorVisible(false)
	p.console.SetCanFocus(false)
	p.console.SetWrapMode(gtk.WRAP_WORD_CHAR)
	must(p.console.GetStyleContext()).AddClass("console")
	p.consoleBuffer = must(p.console.GetBuffer())
	consoleScroll := must(gtk.ScrolledWindowNew(nil, nil))
	consoleScroll.SetSizeRequest(-1, 110)
	consoleScroll.SetPolicy(gtk.POLICY_NEVER, gtk.POLICY_AUTOMATIC)
	consoleScroll.Add(p.console)
	root.PackStart(consoleScroll, false, true, 0)
	p.message("Ready. ROM-only, MBC1, MBC2, non-RTC MBC3 and MBC5 cartridges supported. Audio is not yet implemented.")
	p.update()
	p.window.Connect("key-press-event", func(_ *gtk.Window, event *gdk.Event) bool { return p.key(gdk.EventKeyNewFromEvent(event), true) })
	p.window.Connect("key-release-event", func(_ *gtk.Window, event *gdk.Event) bool { return p.key(gdk.EventKeyNewFromEvent(event), false) })
	p.window.Connect("focus-out-event", func() bool { p.releaseButtons(); return false })
	p.window.Connect("delete-event", func() bool {
		p.releaseButtons()
		if err := p.save(); err != nil {
			p.message("Save failed: " + err.Error())
			p.status.SetText("Save failed; close again after resolving the error")
			return true
		}
		p.closed = true
		gtk.MainQuit()
		return false
	})
	glib.TimeoutAdd(4, p.advance)
	return p
}

func (p *player) message(text string) {
	log.Print(text)
	p.consoleBuffer.Insert(p.consoleBuffer.GetEndIter(), time.Now().Format("15:04:05")+"  "+text+"\n")
	p.consoleLines++
	if p.consoleLines > 200 {
		p.consoleBuffer.Delete(p.consoleBuffer.GetStartIter(), p.consoleBuffer.GetIterAtLine(p.consoleLines-200))
		p.consoleLines = 200
	}
	// Scroll after GTK has recalculated the text layout; never parse ROM text as markup.
	glib.IdleAdd(func() {
		if !p.closed {
			p.console.ScrollToIter(p.consoleBuffer.GetEndIter(), 0, false, 0, 1)
		}
	})
}

func (p *player) chooseROM() {
	if p.loading {
		return
	}
	wasPaused := p.paused
	p.paused = true
	p.releaseButtons()
	p.update()
	dialog := must(gtk.FileChooserDialogNewWith2Buttons("Open Game Boy ROM", p.window, gtk.FILE_CHOOSER_ACTION_OPEN, "Cancel", gtk.RESPONSE_CANCEL, "Open", gtk.RESPONSE_ACCEPT))
	filter := must(gtk.FileFilterNew())
	filter.SetName("Game Boy cartridges (*.gb, *.gbc)")
	for _, pattern := range []string{"*.gb", "*.GB", "*.gbc", "*.GBC"} {
		filter.AddPattern(pattern)
	}
	dialog.AddFilter(filter)
	all := must(gtk.FileFilterNew())
	all.SetName("All files")
	all.AddPattern("*")
	dialog.AddFilter(all)
	response := dialog.Run()
	path := dialog.GetFilename()
	dialog.Destroy()
	if response == gtk.RESPONSE_ACCEPT {
		p.load(path)
	} else {
		p.paused = wasPaused
		p.last = time.Now()
		p.update()
	}
	p.screen.GrabFocus()
}

func (p *player) load(path string) {
	if p.loading {
		return
	}
	p.paused = true
	p.releaseButtons()
	if err := p.save(); err != nil {
		p.message("Cannot replace cartridge: " + err.Error())
		p.update()
		return
	}
	p.loading = true
	p.status.SetText("Loading  •  " + filepath.Base(path))
	p.update()
	go func() {
		// Read and validate away from GTK; publish only a complete cartridge.
		data, err := os.ReadFile(path)
		var cart *core.Cartridge
		if err == nil {
			cart, err = core.LoadCartridge(data)
		}
		if err == nil && cart.Battery {
			saved, readErr := os.ReadFile(path + ".sav")
			if readErr == nil {
				err = cart.RestoreRAM(saved)
			} else if !os.IsNotExist(readErr) {
				err = readErr
			}
			if err != nil {
				err = fmt.Errorf("battery save could not be restored: %w", err)
			}
		}
		glib.IdleAdd(func() {
			if p.closed {
				return
			}
			p.loading = false
			if err != nil {
				p.message("Load failed: " + err.Error())
				p.update()
				p.status.SetText("Load failed  •  " + err.Error())
				return
			}
			p.machine = core.New(cart)
			p.path = path
			p.savedRAM = append([]byte(nil), cart.RAM...)
			p.breakpoints = make(map[uint16]bool)
			p.breakpointLabel.SetText("No breakpoints")
			p.skipBreakpoint = false
			p.last, p.lastSave = time.Now(), time.Now()
			p.credit = 0
			p.paused = false
			p.header.SetSubtitle(cart.Title + "  •  DMG")
			p.cartridge.SetText(fmt.Sprintf("%s\n%d KiB ROM  /  %d KiB RAM\nController $%02X", cart.Title, len(cart.ROM)/1024, len(cart.RAM)/1024, cart.Type))
			p.message("Loaded " + filepath.Base(path) + ": " + cart.Title)
			if cart.ColorAware {
				p.message("CGB-enhanced cartridge running in monochrome compatibility mode.")
			}
			p.update()
			p.screen.QueueDraw()
			p.screen.GrabFocus()
		})
	}()
}

func (p *player) save() error {
	if p.machine == nil || !p.machine.Cart.Battery || bytes.Equal(p.savedRAM, p.machine.Cart.RAM) {
		return nil
	}
	path := p.path + ".sav"
	f, err := os.CreateTemp(filepath.Dir(path), ".freemegb-save-*")
	if err != nil {
		return err
	}
	temp := f.Name()
	defer os.Remove(temp)
	_, writeErr := f.Write(p.machine.Cart.RAM)
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Rename(temp, path); err != nil {
		return err
	}
	p.savedRAM = append(p.savedRAM[:0], p.machine.Cart.RAM...)
	return nil
}

func (p *player) toggle() {
	if p.machine == nil || p.loading {
		return
	}
	p.paused = !p.paused
	p.skipBreakpoint = !p.paused && p.breakpoints[p.machine.CPU.PC]
	p.last = time.Now()
	p.credit = 0
	p.releaseButtons()
	p.update()
	p.screen.GrabFocus()
}

func (p *player) resetMachine() {
	if p.machine == nil || p.loading {
		return
	}
	p.machine.Reset()
	p.credit = 0
	p.last = time.Now()
	p.skipBreakpoint = false
	p.message("Hardware reset; cartridge RAM preserved.")
	p.update()
	p.screen.QueueDraw()
	p.screen.GrabFocus()
}

func (p *player) singleStep() {
	if p.machine == nil || p.loading {
		return
	}
	p.paused = true
	p.credit = 0
	p.releaseButtons()
	if _, err := p.machine.Step(); err != nil {
		p.message(err.Error())
	}
	p.update()
	p.screen.QueueDraw()
}

func (p *player) toggleBreakpoint() {
	text := strings.TrimSpace(must(p.breakpointEntry.GetText()))
	text = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(text, "$"), "0x"), "0X")
	addr, err := strconv.ParseUint(text, 16, 16)
	if err != nil {
		p.message("Invalid breakpoint: enter a hexadecimal address from 0000 to FFFF.")
		return
	}
	address := uint16(addr)
	if p.breakpoints[address] {
		delete(p.breakpoints, address)
	} else {
		p.breakpoints[address] = true
	}
	addresses := make([]int, 0, len(p.breakpoints))
	for addr := range p.breakpoints {
		addresses = append(addresses, int(addr))
	}
	sort.Ints(addresses)
	texts := make([]string, len(addresses))
	for i, addr := range addresses {
		texts[i] = fmt.Sprintf("$%04X", addr)
	}
	if len(texts) == 0 {
		p.breakpointLabel.SetText("No breakpoints")
	} else {
		p.breakpointLabel.SetText("Breakpoints: " + strings.Join(texts, ", "))
	}
	p.update()
	p.screen.GrabFocus()
}

func (p *player) advance() bool {
	if p.closed {
		return false
	}
	now := time.Now()
	if p.machine == nil || p.paused || p.loading {
		p.last = now
		return true
	}
	elapsed := now.Sub(p.last).Seconds()
	p.last = now
	p.credit += elapsed * core.ClockHz
	// Bound catch-up after a stalled desktop so the UI remains responsive.
	if p.credit > core.FrameCycles*3 {
		p.credit = core.FrameCycles * 3
	}
	frame := p.machine.PPU.Frame
	for p.credit >= 4 {
		if p.breakpoints[p.machine.CPU.PC] && !p.skipBreakpoint {
			p.paused = true
			p.credit = 0
			p.message(fmt.Sprintf("Breakpoint at $%04X", p.machine.CPU.PC))
			break
		}
		p.skipBreakpoint = false
		cycles, err := p.machine.Step()
		if err != nil {
			p.paused = true
			p.credit = 0
			p.message(err.Error())
			break
		}
		p.credit -= float64(cycles)
	}
	if frame != p.machine.PPU.Frame || p.paused || now.Sub(p.lastUI) >= time.Second/60 {
		p.lastUI = now
		p.screen.QueueDraw()
		p.update()
	}
	if now.Sub(p.lastSave) >= 5*time.Second {
		p.lastSave = now
		if err := p.save(); err != nil {
			p.paused = true
			p.message("Battery save failed: " + err.Error())
			p.update()
		}
	}
	return true
}

func (p *player) update() {
	ready := p.machine != nil && !p.loading
	p.play.SetSensitive(ready)
	p.reset.SetSensitive(ready)
	p.step.SetSensitive(ready)
	if p.paused {
		p.play.SetLabel("Play")
	} else {
		p.play.SetLabel("Pause")
	}
	if p.machine == nil {
		p.code.SetText("Open a cartridge to inspect instructions.")
		return
	}
	m := p.machine
	c := &m.CPU
	p.registers.SetText(fmt.Sprintf("AF  %04X    BC  %04X\nDE  %04X    HL  %04X\nSP  %04X    PC  %04X\n\nZ %d  N %d  H %d  C %d  IME %t\nLY %03d  Mode %d", c.AF(), c.BC(), c.DE(), c.HL(), c.SP, c.PC, c.F>>7&1, c.F>>6&1, c.F>>5&1, c.F>>4&1, c.IME, m.PPU.Line, m.PPU.Mode))
	var code strings.Builder
	pc := c.PC
	for i := 0; i < 12; i++ {
		name, next := core.Disassemble(m.Read, pc)
		marker := " "
		if i == 0 {
			marker = ">"
		}
		if p.breakpoints[pc] {
			marker = "*"
		}
		fmt.Fprintf(&code, "%s $%04X  %s\n", marker, pc, name)
		pc = next
	}
	p.code.SetText(code.String())
	if !p.loading {
		state := "Running"
		if p.paused {
			state = "Paused"
		}
		p.status.SetText(fmt.Sprintf("%s  •  %s  •  Frame %d  •  4.19 MHz / 59.73 Hz", state, m.Cart.Title, m.PPU.Frame))
	}
}

func (p *player) releaseButtons() {
	if p.machine != nil {
		for b := core.Right; b <= core.Start; b++ {
			p.machine.SetButton(b, false)
		}
	}
}

func (p *player) toggleFullscreen() {
	p.fullscreen = !p.fullscreen
	if p.fullscreen {
		p.window.Fullscreen()
	} else {
		p.window.Unfullscreen()
	}
	p.screen.GrabFocus()
}

func (p *player) key(event *gdk.EventKey, pressed bool) bool {
	key := event.KeyVal()
	if pressed && key == gdk.KEY_F11 {
		p.toggleFullscreen()
		return true
	}
	if pressed && event.State()&uint(gdk.CONTROL_MASK) != 0 && (key == gdk.KEY_o || key == gdk.KEY_O) {
		p.chooseROM()
		return true
	}
	if p.breakpointEntry.HasFocus() {
		return false
	}
	if pressed && key == gdk.KEY_space {
		p.toggle()
		return true
	}
	if pressed && key == gdk.KEY_F10 {
		p.singleStep()
		return true
	}
	buttons := map[uint]core.Button{
		gdk.KEY_Right: core.Right, gdk.KEY_Left: core.Left, gdk.KEY_Up: core.Up, gdk.KEY_Down: core.Down,
		gdk.KEY_z: core.A, gdk.KEY_Z: core.A, gdk.KEY_x: core.B, gdk.KEY_X: core.B,
		gdk.KEY_Return: core.Start, gdk.KEY_Shift_L: core.Select, gdk.KEY_Shift_R: core.Select,
	}
	if b, ok := buttons[key]; ok && p.machine != nil && !p.paused && !p.loading {
		p.machine.SetButton(b, pressed)
		return true
	}
	return false
}

func (p *player) draw(_ *gtk.DrawingArea, cr *cairo.Context) bool {
	w, h := p.screen.GetAllocatedWidth(), p.screen.GetAllocatedHeight()
	cr.SetSourceRGB(0.035, 0.055, 0.07)
	cr.Paint()
	scale := w / core.Width
	if h/core.Height < scale {
		scale = h / core.Height
	}
	if scale < 1 {
		return false
	}
	ox, oy := (w-core.Width*scale)/2, (h-core.Height*scale)/2
	colors := palettes[p.palette]
	for y := 0; y < core.Height; y++ {
		for x := 0; x < core.Width; {
			shade := byte(0)
			if p.machine != nil {
				shade = p.machine.PPU.Pixels[y*core.Width+x]
			}
			end := x + 1
			for end < core.Width && (p.machine == nil || p.machine.PPU.Pixels[y*core.Width+end] == shade) {
				end++
			}
			c := colors[shade]
			cr.SetSourceRGB(float64(c.R)/255, float64(c.G)/255, float64(c.B)/255)
			cr.Rectangle(float64(ox+x*scale), float64(oy+y*scale), float64((end-x)*scale), float64(scale))
			cr.Fill()
			x = end
		}
	}
	if p.machine == nil {
		cr.SetSourceRGB(0.094, 0.188, 0.188)
		cr.SelectFontFace("sans", cairo.FONT_SLANT_NORMAL, cairo.FONT_WEIGHT_BOLD)
		cr.SetFontSize(24)
		cr.MoveTo(float64(ox+24), float64(oy+core.Height*scale/2-12))
		cr.ShowText("Your next adventure starts here.")
		cr.SetFontSize(15)
		cr.MoveTo(float64(ox+24), float64(oy+core.Height*scale/2+20))
		cr.ShowText("Open a Game Boy ROM to play.")
	}
	return true
}

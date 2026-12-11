package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"tfsweep/internal/build"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The app window is a WebView2 showing the page. Only the thread that creates a window receives its
// messages, so showWindow keeps its goroutine on one thread (go-webview2 does not). The page draws the
// title bar and window buttons; the native frame keeps its side and bottom resize borders.

var (
	user32                        = windows.NewLazySystemDLL("user32.dll")
	setProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	getDpiForSystem               = user32.NewProc("GetDpiForSystem")
	getSystemMetrics              = user32.NewProc("GetSystemMetrics")
	setWindowLongPtr              = user32.NewProc("SetWindowLongPtrW")
	setWindowLong                 = user32.NewProc("SetWindowLongW") // 32-bit Windows has no SetWindowLongPtrW
	callWindowProc                = user32.NewProc("CallWindowProcW")
	setWindowPos                  = user32.NewProc("SetWindowPos")
	isZoomed                      = user32.NewProc("IsZoomed")
	releaseCapture                = user32.NewProc("ReleaseCapture")
	sendMessage                   = user32.NewProc("SendMessageW")
	postMessage                   = user32.NewProc("PostMessageW")
	getCursorPos                  = user32.NewProc("GetCursorPos")
	getAsyncKeyState              = user32.NewProc("GetAsyncKeyState")
	getDoubleClickTime            = user32.NewProc("GetDoubleClickTime")
	showWindowProc                = user32.NewProc("ShowWindow")
	setWindowsHookEx              = user32.NewProc("SetWindowsHookExW")
	unhookWindowsHookEx           = user32.NewProc("UnhookWindowsHookEx")
	callNextHookEx                = user32.NewProc("CallNextHookEx")
	getClassName                  = user32.NewProc("GetClassNameW")
	getClientRect                 = user32.NewProc("GetClientRect")
	loadImage                     = user32.NewProc("LoadImageW")
	fillRect                      = user32.NewProc("FillRect")
	createSolidBrush              = windows.NewLazySystemDLL("gdi32.dll").NewProc("CreateSolidBrush")
)

const (
	// dpiAwarenessPerMonitorV2 is DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2, ((DPI_AWARENESS_CONTEXT)-4):
	// without it Windows stretches the window's bitmap on scaled displays and the page looks blurry.
	dpiAwarenessPerMonitorV2 = ^uintptr(3)
	smCxScreen, smCyScreen   = 0, 1
	smCxDoubleClk            = 36
	smCyDoubleClk            = 37
	smSwapButton             = 23

	// The window's size at 100% scaling, shrunk to fit smaller screens.
	windowWidth, windowHeight = 1280, 860

	// dwmwaBorderColor is a DWMWINDOWATTRIBUTE value from Windows 11; older systems ignore it.
	dwmwaBorderColor = 34

	gwlpWndProc     = ^uintptr(3) // GWLP_WNDPROC, -4
	wmNCCalcSize    = 0x0083
	wmEraseBkgnd    = 0x0014
	whCBT           = 5
	hcbtCreateWnd   = 3
	wmNCLButtonDown = 0x00A1
	wmClose         = 0x0010
	swMinimize      = 6
	swMaximize      = 3
	swRestore       = 9
	htCaption       = 2
	idYes           = 6 // MessageBox's result for the Yes button
	htTop           = 12
	htTopLeft       = 13
	htTopRight      = 14
	vkLButton       = 0x01
	vkRButton       = 0x02

	// appIconID is the exe's icon group (RT_GROUP_ICON "#1" in cmd/tfsweep/winres/winres.json). The
	// window's own icon is what the taskbar preview and Alt+Tab show.
	appIconID  = 1
	smCxSmIcon = 49
	smCySmIcon = 50
	wmSetIcon  = 0x0080
	iconSmall  = 0
	imageIcon  = 1
	lrShared   = 0x8000

	// The page's background (app.css --bg) in each color scheme, shown until the page has drawn.
	darkBackground  = 0x212121
	lightBackground = 0xf1f1ef
)

// webView2Installer is Microsoft's download of the WebView2 runtime installer (the Evergreen Bootstrapper).
const webView2Installer = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"

// errNoRuntime is the window's error on a PC without the WebView2 runtime (some Windows 10 installs).
var errNoRuntime = errors.New("the WebView2 runtime is not installed")

// windowLogPath is where showWindow writes the steps it took, "" when the cache folder is unknown.
func windowLogPath() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "tfsweep", "window.log")
}

// windowLog records each step of opening the window, so a window that fails on another PC can be
// explained. It is only written from the window's thread.
type windowLog struct {
	start time.Time
	lines []string
}

func (l *windowLog) printf(format string, args ...any) {
	line := fmt.Sprintf("%7.3fs  %s", time.Since(l.start).Seconds(), fmt.Sprintf(format, args...))
	l.lines = append(l.lines, line)
}

func (l *windowLog) print() {
	for _, line := range l.lines {
		fmt.Fprintln(os.Stderr, "window:", line)
	}
}

func (l *windowLog) save() {
	path := windowLogPath()
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "window: saving the log:", err)
		return
	}
	if err := os.WriteFile(path, []byte(strings.Join(l.lines, "\r\n")+"\r\n"), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "window: saving the log:", err)
	}
}

// showWindow shows url in an app window and returns when the window is closed.
func showWindow(url string) (err error) {
	log := &windowLog{start: time.Now()}
	defer func() {
		if err != nil {
			log.printf("failed: %v", err)
			log.print()
		}
		log.save()
	}()

	// Otherwise the framing hook could watch a thread that never creates the window, and the message
	// loop could read another thread's queue and leave the window unresponsive.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	osv := windows.RtlGetVersion()
	log.printf("tfsweep %s, Windows %d.%d build %d, %s, thread %d", build.ToolVersion, osv.MajorVersion, osv.MinorVersion,
		osv.BuildNumber, runtime.GOARCH, windows.GetCurrentThreadId())

	switch v, err := webviewloader.GetInstalledVersion(); {
	case err != nil:
		return fmt.Errorf("WebView2: %w", err)
	case v == "":
		return errNoRuntime
	default:
		log.printf("WebView2 runtime %s", v)
	}
	if setProcessDpiAwarenessContext.Find() == nil {
		r, _, callErr := setProcessDpiAwarenessContext.Call(dpiAwarenessPerMonitorV2)
		log.printf("per-monitor DPI awareness: %v (%v)", r != 0, callErr)
	}
	scale := uintptr(96)
	if getDpiForSystem.Find() == nil {
		if dpi, _, _ := getDpiForSystem.Call(); dpi > 0 {
			scale = dpi
		}
	}
	screenW, _, _ := getSystemMetrics.Call(smCxScreen)
	screenH, _, _ := getSystemMetrics.Call(smCyScreen)
	width := min(windowWidth*scale/96, screenW*9/10)
	height := min(windowHeight*scale/96, screenH*9/10)
	log.printf("DPI %d, screen %dx%d, window %dx%d", scale, screenW, screenH, width, height)

	// The browser profile (cookies, cache) lives with TF Sweep's other files, not next to the exe.
	data, err := os.UserCacheDir()
	if err != nil {
		return fmt.Errorf("cache folder: %w", err)
	}
	dataPath := filepath.Join(data, "tfsweep", "webview2")
	// Until the page draws, the window and WebView2 show the page's background, not white. WebView2 reads
	// its color (AARRGGBB) from the environment when it starts.
	background := uint32(lightBackground)
	if darkMode() {
		background = darkBackground
	}
	os.Setenv("WEBVIEW2_DEFAULT_BACKGROUND_COLOR", fmt.Sprintf("FF%06X", background))
	log.printf("browser data in %s, background %06X", dataPath, background)
	watch, err := frameNextWindow(background, log)
	if err != nil {
		return err
	}
	log.printf("creating the window")
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  dataPath,
		WindowOptions: webview2.WindowOptions{
			Title:  "TF Sweep",
			Width:  uint(width),
			Height: uint(height),
			IconId: appIconID,
			Center: true,
		},
	})
	hooked, frameErr := watch()
	if w == nil {
		return errors.New("WebView2 could not start")
	}
	defer w.Destroy()
	hwnd := uintptr(w.Window())
	var owner uint32
	ownerThread, _ := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &owner)
	log.printf("WebView2 started: window %#x, class %q, thread %d", hwnd, windowClass(hwnd), ownerThread)
	switch {
	case frameErr != nil:
		return frameErr
	case !hooked:
		// Framed late, so the native title bar may show for a moment.
		log.printf("the hook missed the window; framing it now")
		if err := frameWindow(hwnd, background); err != nil {
			return err
		}
		refreshFrame(hwnd)
	}
	hideStatusBar(w)
	setSmallIcon(hwnd)
	// The page reports its top bar's background, so the window border and system menus match it.
	if err := w.Bind("tfSweepFrame", func(background string) error {
		return colorFrame(hwnd, background)
	}); err != nil {
		return err
	}
	controls := &windowControls{hwnd: hwnd, dispatch: w.Dispatch}
	if err := w.Bind("tfSweepWindow", controls.do); err != nil {
		return err
	}
	w.Navigate(url)
	log.printf("showing the page")
	log.save() // the window stays open until the user closes it
	w.Run()
	log.printf("window closed")
	return nil
}

// windowFailed tells the user in a message box why the window did not open, since a double-clicked
// TF Sweep has no console. Without the WebView2 runtime it offers Microsoft's installer.
func windowFailed(err error) {
	caption, _ := windows.UTF16PtrFromString("TF Sweep")
	show := func(text string, flags uint32) int32 {
		t, _ := windows.UTF16PtrFromString(text)
		r, _ := windows.MessageBox(0, t, caption, flags|windows.MB_SETFOREGROUND)
		return r
	}
	if errors.Is(err, errNoRuntime) {
		text := "The TF Sweep window needs Microsoft Edge WebView2, which is not installed on this PC. " +
			"TF Sweep opens in your web browser instead.\n\n" +
			"Download WebView2 from Microsoft now? Once it is installed, start TF Sweep again to get its window."
		if show(text, windows.MB_YESNO|windows.MB_ICONINFORMATION) == idYes {
			if err := openBrowser(webView2Installer); err != nil {
				fmt.Println(err)
			}
		}
		return
	}
	text := fmt.Sprintf("The TF Sweep window could not open: %v.\n\nTF Sweep opens in your web browser instead.", err)
	if path := windowLogPath(); path != "" {
		text += "\n\nWhat happened is written in " + path + "."
	}
	show(text, windows.MB_OK|windows.MB_ICONWARNING)
}

// nccalcsizeParams is NCCALCSIZE_PARAMS.
type nccalcsizeParams struct {
	rgrc  [3]windows.Rect
	lppos uintptr
}

// frameNextWindow frames the window go-webview2 creates next on this thread from the moment it exists:
// no title bar, painted with background (0xRRGGBB) until the page covers it. The returned function ends
// the watch and reports whether the hook saw the window, and any error framing it.
func frameNextWindow(background uint32, log *windowLog) (watch func() (hooked bool, err error), err error) {
	var hook uintptr
	var frameErr error
	done := false
	created := 0 // windows created on this thread while watching, logged up to a few
	proc := windows.NewCallback(func(code, wp, lp uintptr) uintptr {
		// The code is a 32-bit int: on 64-bit Windows the upper half of its register is undefined.
		if int32(code) == hcbtCreateWnd {
			class := windowClass(wp)
			if created++; created <= 8 {
				log.printf("hook: window %#x of class %q created (raw code %#x)", wp, class, code)
			}
			// Class names ignore case, and Windows may report the spelling another program registered the
			// name with first (seen as "WebView").
			if !done && strings.EqualFold(class, "webview") {
				done = true
				frameErr = frameWindow(wp, background)
			}
		}
		r, _, _ := callNextHookEx.Call(hook, code, wp, lp)
		return r
	})
	hook, _, err = setWindowsHookEx.Call(whCBT, proc, 0, uintptr(windows.GetCurrentThreadId()))
	if hook == 0 {
		return nil, fmt.Errorf("watching for the window: %w", err)
	}
	log.printf("hook %#x installed on thread %d", hook, windows.GetCurrentThreadId())
	return func() (bool, error) {
		unhookWindowsHookEx.Call(hook)
		log.printf("hook removed: %d windows created, app window seen: %v", created, done)
		return done, frameErr
	}, nil
}

// refreshFrame makes Windows measure an existing window's frame again, through the window procedure.
func refreshFrame(hwnd uintptr) {
	const swpNoSize, swpNoMove, swpNoZOrder, swpNoActivate, swpFrameChanged = 0x1, 0x2, 0x4, 0x10, 0x20
	setWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoZOrder|swpNoActivate|swpFrameChanged)
}

func windowClass(hwnd uintptr) string {
	var name [64]uint16
	n, _, _ := getClassName.Call(hwnd, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	return windows.UTF16ToString(name[:n])
}

// frameWindow replaces the window procedure of a window, ideally while it is being created, before its
// frame is measured or its background painted. On a window that already exists, refreshFrame applies it.
func frameWindow(hwnd uintptr, background uint32) error {
	r, g, b := background>>16, background>>8&0xff, background&0xff
	brush, _, _ := createSolidBrush.Call(uintptr(colorRef(r, g, b)))
	var prev uintptr
	proc := windows.NewCallback(func(h, msg, wp, lp uintptr) uintptr {
		// The message is a 32-bit UINT: on 64-bit Windows the upper half of its register is undefined.
		switch m := uint32(msg); {
		case m == wmNCCalcSize:
			// lp points at NCCALCSIZE_PARAMS, or during creation (wp 0) at a lone RECT, its first field.
			// Windows owns the memory, so the GC never moves it; reading the bits as a pointer tells vet so.
			p := *(**nccalcsizeParams)(unsafe.Pointer(&lp))
			window := p.rgrc[0]
			r, _, _ := callWindowProc.Call(prev, h, msg, wp, lp)
			p.rgrc[0].Top = window.Top
			// A maximized window reaches past the screen by its frame's width on every side. The native
			// frame insets the other sides by that much; the top needs the same.
			if zoomed, _, _ := isZoomed.Call(h); zoomed != 0 {
				p.rgrc[0].Top += p.rgrc[0].Left - window.Left
			}
			return r
		case m == wmEraseBkgnd && brush != 0:
			var rc windows.Rect
			getClientRect.Call(h, uintptr(unsafe.Pointer(&rc)))
			fillRect.Call(wp, uintptr(unsafe.Pointer(&rc)), brush)
			return 1
		}
		r, _, _ := callWindowProc.Call(prev, h, msg, wp, lp)
		return r
	})
	set := setWindowLongPtr
	if set.Find() != nil {
		set = setWindowLong
	}
	prev, _, _ = set.Call(hwnd, gwlpWndProc, proc)
	if prev == 0 {
		return errors.New("the window frame could not be changed")
	}
	return nil
}

// setSmallIcon gives the window the icon's small size: go-webview2 sets the large one for both, which
// Windows would shrink for the title of the taskbar preview. Without the icon resource (go run) the
// window keeps what it has.
func setSmallIcon(hwnd uintptr) {
	var exe windows.Handle
	if windows.GetModuleHandleEx(0, nil, &exe) != nil {
		return
	}
	cx, _, _ := getSystemMetrics.Call(smCxSmIcon)
	cy, _, _ := getSystemMetrics.Call(smCySmIcon)
	icon, _, _ := loadImage.Call(uintptr(exe), appIconID, imageIcon, cx, cy, lrShared)
	if icon != 0 {
		sendMessage.Call(hwnd, wmSetIcon, iconSmall, icon)
	}
}

// hideStatusBar turns off the link-address box shown on hover (only ever a localhost address here).
// go-webview2 keeps the control in an unexported field, read by reflection; if that changes, the box stays.
func hideStatusBar(w webview2.WebView) {
	v := reflect.ValueOf(w)
	if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
		return
	}
	field := v.Elem().FieldByName("browser")
	if !field.IsValid() || field.Kind() != reflect.Interface {
		return
	}
	field = reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem()
	chromium, ok := field.Interface().(*edge.Chromium)
	if !ok {
		return
	}
	if settings, err := chromium.GetSettings(); err == nil {
		settings.PutIsStatusBarEnabled(false)
	}
}

// darkMode reports whether apps use the dark color scheme, which the page follows too.
func darkMode() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	light, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err == nil && light == 0
}

// windowControls carries out what the page's title bar asks of the window.
type windowControls struct {
	hwnd     uintptr
	dispatch func(func()) // runs a function on the window's thread once the current message is handled

	lastDrag time.Time // when and where the last drag started, to tell a double click
	lastX    int32
	lastY    int32
}

// do carries out action and reports whether the window is maximized afterwards. Actions: "state" (only
// report), "minimize", "maximize" (or restore), "close", "drag" (move the window while the button is held;
// a double click maximizes or restores), and "resize-top", "resize-top-left", "resize-top-right".
func (c *windowControls) do(action string) (bool, error) {
	switch action {
	case "state":
	case "minimize":
		showWindowProc.Call(c.hwnd, swMinimize)
	case "maximize":
		c.toggleMaximized()
	case "close":
		postMessage.Call(c.hwnd, wmClose, 0, 0)
	case "drag":
		var pt struct{ X, Y int32 }
		getCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		interval, _, _ := getDoubleClickTime.Call()
		cx, _, _ := getSystemMetrics.Call(smCxDoubleClk)
		cy, _, _ := getSystemMetrics.Call(smCyDoubleClk)
		if time.Since(c.lastDrag) <= time.Duration(interval)*time.Millisecond &&
			abs(pt.X-c.lastX) <= int32(cx)/2 && abs(pt.Y-c.lastY) <= int32(cy)/2 {
			c.lastDrag = time.Time{}
			c.toggleMaximized()
			break
		}
		c.lastDrag, c.lastX, c.lastY = time.Now(), pt.X, pt.Y
		c.startMoveSize(htCaption, pt.X, pt.Y)
	case "resize-top", "resize-top-left", "resize-top-right":
		hit := map[string]uintptr{"resize-top": htTop, "resize-top-left": htTopLeft, "resize-top-right": htTopRight}[action]
		var pt struct{ X, Y int32 }
		getCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		c.startMoveSize(hit, pt.X, pt.Y)
	default:
		return false, fmt.Errorf("ui: unknown window action %q", action)
	}
	zoomed, _, _ := isZoomed.Call(c.hwnd)
	return zoomed != 0, nil
}

func (c *windowControls) toggleMaximized() {
	show := swMaximize
	if zoomed, _, _ := isZoomed.Call(c.hwnd); zoomed != 0 {
		show = swRestore
	}
	showWindowProc.Call(c.hwnd, uintptr(show))
}

// startMoveSize hands the held mouse button to Windows' own move or resize loop, as if the press had been
// on the native frame at hit. The loop runs after the page's message is handled, and only while the button
// is still down: a quick click is over by then and must not leave the window following the pointer.
func (c *windowControls) startMoveSize(hit uintptr, x, y int32) {
	c.dispatch(func() {
		button := uintptr(vkLButton)
		if swapped, _, _ := getSystemMetrics.Call(smSwapButton); swapped != 0 {
			button = vkRButton
		}
		if state, _, _ := getAsyncKeyState.Call(button); state&0x8000 == 0 {
			return
		}
		releaseCapture.Call()
		sendMessage.Call(c.hwnd, wmNCLButtonDown, hit, uintptr(uint16(x))|uintptr(uint16(y))<<16)
	})
}

func abs(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// colorFrame colors the window's border with background, a CSS "rgb(r, g, b)" color, and picks the dark
// system menus and border shading for a dark background.
func colorFrame(hwnd uintptr, background string) error {
	r, g, b, err := parseRGB(background)
	if err != nil {
		return err
	}
	set := func(attr uint32, value uint32) {
		windows.DwmSetWindowAttribute(windows.HWND(hwnd), attr, unsafe.Pointer(&value), uint32(unsafe.Sizeof(value)))
	}
	dark := uint32(0)
	if 299*r+587*g+114*b < 128*1000 { // perceived brightness below half
		dark = 1
	}
	set(windows.DWMWA_USE_IMMERSIVE_DARK_MODE, dark)
	set(dwmwaBorderColor, colorRef(r, g, b))
	return nil
}

// colorRef is a Win32 COLORREF, 0x00BBGGRR.
func colorRef(r, g, b uint32) uint32 { return b<<16 | g<<8 | r }

// parseRGB reads a computed CSS color, "rgb(r, g, b)" or "rgba(r, g, b, a)".
func parseRGB(s string) (r, g, b uint32, err error) {
	if _, err = fmt.Sscanf(s, "rgb(%d, %d, %d)", &r, &g, &b); err == nil {
		return r, g, b, nil
	}
	var a float64
	if _, err = fmt.Sscanf(s, "rgba(%d, %d, %d, %g)", &r, &g, &b, &a); err == nil {
		return r, g, b, nil
	}
	return 0, 0, 0, fmt.Errorf("ui: color %q is not rgb(r, g, b)", s)
}

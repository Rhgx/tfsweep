//go:build linux

package ui

import (
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
)

// The app window on Linux is a WebKitGTK web view in a GTK 3 window, as WebView2 is on Windows. The
// libraries are loaded at run time, so TF Sweep still starts without them and opens the browser instead.
// The window keeps the system title bar; the page draws its own only on Windows.
//
// The GTK 4 WebKitGTK (libwebkitgtk-6.0) is left out on purpose: it always sandboxes its web process with
// bubblewrap, which Ubuntu's AppArmor rules refuse for programs without their own profile, and WebKit
// then aborts the whole process instead of failing.

// webkitLibs are the GTK 3 WebKitGTK builds, tried in order.
var webkitLibs = []string{"libwebkit2gtk-4.1.so.0", "libwebkit2gtk-4.0.so.37"}

const (
	// The window's size in GTK's scaled pixels, as on Windows at 100% scaling.
	windowWidth, windowHeight = 1280, 860

	gtkWindowToplevel = 0 // GTK_WINDOW_TOPLEVEL
	gtkWinPosCenter   = 1 // GTK_WIN_POS_CENTER
	gConnectSwapped   = 2 // G_CONNECT_SWAPPED: the handler gets the data first
)

// gtk holds the GLib, GTK, GdkPixbuf and WebKitGTK functions the window uses.
type gtk struct {
	setPrgname         func(name string)
	setApplicationName func(name string)
	mainLoopNew        func(context unsafe.Pointer, running bool) unsafe.Pointer
	mainLoopRun        func(loop unsafe.Pointer)
	signalConnectData  func(instance unsafe.Pointer, signal string, handler uintptr, data unsafe.Pointer, destroy uintptr, flags int32) uint64
	objectUnref        func(object unsafe.Pointer)
	initCheck          func(argc, argv unsafe.Pointer) bool
	windowNew          func(kind int32) unsafe.Pointer
	windowSetTitle     func(window unsafe.Pointer, title string)
	windowSetSize      func(window unsafe.Pointer, width, height int32)
	windowSetPosition  func(window unsafe.Pointer, position int32)
	windowSetIcon      func(window, pixbuf unsafe.Pointer)
	containerAdd       func(container, widget unsafe.Pointer)
	widgetShowAll      func(widget unsafe.Pointer)
	loaderNew          func() unsafe.Pointer
	loaderSetSize      func(loader unsafe.Pointer, width, height int32)
	loaderWrite        func(loader unsafe.Pointer, data *byte, size uintptr, err unsafe.Pointer) bool
	loaderClose        func(loader unsafe.Pointer, err unsafe.Pointer) bool
	loaderPixbuf       func(loader unsafe.Pointer) unsafe.Pointer
	webViewNew         func() unsafe.Pointer
	webViewLoadURI     func(view unsafe.Pointer, uri string)
	mainLoopQuit       uintptr // connected to the window's destroy signal, never called from Go
}

// loadGTK opens the first WebKitGTK it finds and looks up every function the window calls.
func loadGTK() (*gtk, error) {
	var lib uintptr
	var errs []error
	for _, name := range webkitLibs {
		h, err := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err == nil {
			lib = h
			break
		}
		errs = append(errs, err)
	}
	if lib == 0 {
		return nil, fmt.Errorf("WebKitGTK for GTK 3 is not installed: %w", errors.Join(errs...))
	}

	g := &gtk{}
	funcs := map[string]any{
		"g_set_prgname":                &g.setPrgname,
		"g_set_application_name":       &g.setApplicationName,
		"g_main_loop_new":              &g.mainLoopNew,
		"g_main_loop_run":              &g.mainLoopRun,
		"g_signal_connect_data":        &g.signalConnectData,
		"g_object_unref":               &g.objectUnref,
		"gtk_init_check":               &g.initCheck,
		"gtk_window_new":               &g.windowNew,
		"gtk_window_set_title":         &g.windowSetTitle,
		"gtk_window_set_default_size":  &g.windowSetSize,
		"gtk_window_set_position":      &g.windowSetPosition,
		"gtk_window_set_icon":          &g.windowSetIcon,
		"gtk_container_add":            &g.containerAdd,
		"gtk_widget_show_all":          &g.widgetShowAll,
		"gdk_pixbuf_loader_new":        &g.loaderNew,
		"gdk_pixbuf_loader_set_size":   &g.loaderSetSize,
		"gdk_pixbuf_loader_write":      &g.loaderWrite,
		"gdk_pixbuf_loader_close":      &g.loaderClose,
		"gdk_pixbuf_loader_get_pixbuf": &g.loaderPixbuf,
		"webkit_web_view_new":          &g.webViewNew,
		"webkit_web_view_load_uri":     &g.webViewLoadURI,
	}
	for name, fptr := range funcs {
		sym, err := purego.Dlsym(lib, name)
		if err != nil {
			return nil, fmt.Errorf("WebKitGTK: %w", err)
		}
		purego.RegisterFunc(fptr, sym)
	}
	quit, err := purego.Dlsym(lib, "g_main_loop_quit")
	if err != nil {
		return nil, fmt.Errorf("WebKitGTK: %w", err)
	}
	g.mainLoopQuit = quit
	return g, nil
}

// showWindow shows url in the app window and returns once the window is closed.
func showWindow(url string) error {
	// GTK is used from one thread only: the one that initialized it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	g, err := loadGTK()
	if err != nil {
		return err
	}
	// The program name sets the window's app id and where WebKitGTK keeps its data
	// (~/.local/share/tfsweep and ~/.cache/tfsweep).
	g.setPrgname("tfsweep")
	g.setApplicationName("TF Sweep")
	if !g.initCheck(nil, nil) {
		return errors.New("GTK could not open the display")
	}

	window := g.windowNew(gtkWindowToplevel)
	g.windowSetTitle(window, "TF Sweep")
	g.windowSetSize(window, windowWidth, windowHeight)
	g.windowSetPosition(window, gtkWinPosCenter)
	setIcon(g, window)
	view := g.webViewNew()
	g.containerAdd(window, view)

	loop := g.mainLoopNew(nil, false)
	g.signalConnectData(window, "destroy", g.mainLoopQuit, loop, 0, gConnectSwapped)
	g.webViewLoadURI(view, url)
	g.widgetShowAll(window)
	g.mainLoopRun(loop)
	return nil
}

// setIcon gives the window the page's icon, for window lists that read it from the window. It needs
// GdkPixbuf's SVG loader; without it the window keeps the default icon.
func setIcon(g *gtk, window unsafe.Pointer) {
	svg, err := distFiles.ReadFile("web/dist/favicon.svg")
	if err != nil || len(svg) == 0 {
		return
	}
	loader := g.loaderNew()
	defer g.objectUnref(loader)
	g.loaderSetSize(loader, 256, 256)
	ok := g.loaderWrite(loader, &svg[0], uintptr(len(svg)), nil)
	runtime.KeepAlive(svg)
	if !g.loaderClose(loader, nil) || !ok {
		return
	}
	if pixbuf := g.loaderPixbuf(loader); pixbuf != nil {
		g.windowSetIcon(window, pixbuf)
	}
}

// windowFailed has nothing to add to the printed message on Linux; the browser opens instead.
func windowFailed(error) {}

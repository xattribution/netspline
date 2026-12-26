package main

import (
	"strconv"
	"strings"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
)

// The page goes up to the window's top edge and has the window's buttons in it
// (server/web/app/frame.js). Everything else of the frame stays Windows' own: the edges
// that resize it, its shadow and corners, and snapping.

// frame takes the title bar away: what Windows would keep for it goes to the page.
func frame(o *application.Options, w *application.WebviewWindowOptions) {
	w.Windows.NonClientRegionSupport = true // the page says with app-region where the window can be dragged
	w.Windows.DisableMenu = true
	o.Windows.WndProcInterceptor = func(hwnd uintptr, msg uint32, wParam, lParam uintptr) (uintptr, bool) {
		if msg != w32.WM_NCCALCSIZE || wParam == 0 {
			return 0, false
		}
		// not the window behind the tray icon, nor a video that fills the screen
		style := uint32(w32.GetWindowLong(hwnd, w32.GWL_STYLE))
		if style&w32.WS_THICKFRAME == 0 {
			return 0, false
		}
		r := *(**w32.RECT)(unsafe.Pointer(&lParam)) // the first of NCCALCSIZE_PARAMS
		top := r.Top
		if v := w32.DefWindowProc(hwnd, msg, wParam, lParam); v != 0 {
			return v, true
		}
		r.Top = top
		if style&w32.WS_MAXIMIZE != 0 { // then the frame is outside the screen on all sides
			dpi := w32.GetDpiForWindow(hwnd)
			r.Top += int32(w32.GetSystemMetricsForDpi(w32.SM_CYSIZEFRAME, dpi) + w32.GetSystemMetricsForDpi(w32.SM_CXPADDEDBORDER, dpi))
		}
		return 0, true
	}
	o.RawMessageHandler = func(win application.Window, m string, _ *application.OriginInfo) {
		switch m {
		case "window:minimize":
			win.Minimise()
		case "window:size":
			win.ToggleMaximise()
		case "window:close":
			win.Close()
		default:
			if n, ok := strings.CutPrefix(m, "window:taller:"); ok {
				if by, err := strconv.Atoi(n); err == nil && by > 0 {
					roomFor(win, by)
				}
			}
		}
	}
}

const frameButtons = `<style>html{app-region:drag}b{position:fixed;top:0;width:46px;height:40px;display:grid;place-items:center;app-region:no-drag}b:hover{background:#8884}b:last-of-type:hover{background:#c42b1c;color:#fff}</style>` +
	`<b style="right:92px" onclick="chrome.webview.postMessage('window:minimize')"><svg width="10" height="10" fill="none" stroke="currentColor"><path d="M0 5.5h10"/></svg></b>` +
	`<b style="right:46px" onclick="chrome.webview.postMessage('window:size')"><svg width="10" height="10" fill="none" stroke="currentColor"><path d="M.5 .5h9v9h-9z"/></svg></b>` +
	`<b style="right:0" onclick="chrome.webview.postMessage('window:close')"><svg width="10" height="10" fill="none" stroke="currentColor"><path d="M.5 .5l9 9M9.5 .5l-9 9"/></svg></b>`

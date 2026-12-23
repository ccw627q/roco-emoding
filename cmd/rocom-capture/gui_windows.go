//go:build windows

package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/google/gopacket/pcap"
	"github.com/whoisnian/rocom-capture/internal/build"
	"github.com/whoisnian/rocom-capture/internal/capture"
	"github.com/whoisnian/rocom-capture/internal/gamedata"
	"github.com/whoisnian/rocom-capture/internal/pipeline"
	"github.com/whoisnian/rocom-capture/internal/server"
	"github.com/whoisnian/rocom-capture/internal/store"
)

// ── Windows API ──────────────────────────────────────────────────────────────

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")

	pGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	pPostQuitMessage  = user32.NewProc("PostQuitMessage")
	pShowWindow       = user32.NewProc("ShowWindow")

	pRegisterClassExW     = user32.NewProc("RegisterClassExW")
	pCreateWindowExW      = user32.NewProc("CreateWindowExW")
	pDefWindowProcW       = user32.NewProc("DefWindowProcW")
	pGetMessageW          = user32.NewProc("GetMessageW")
	pDispatchMessageW     = user32.NewProc("DispatchMessageW")
	pTranslateMessage     = user32.NewProc("TranslateMessage")
	pSendMessageW         = user32.NewProc("SendMessageW")
	pSetWindowTextW       = user32.NewProc("SetWindowTextW")
	pGetWindowTextW       = user32.NewProc("GetWindowTextW")
	pGetWindowTextLengthW = user32.NewProc("GetWindowTextLengthW")
	pEnableWindow         = user32.NewProc("EnableWindow")
	pMessageBoxW          = user32.NewProc("MessageBoxW")
	pDestroyWindow        = user32.NewProc("DestroyWindow")
	pGetSystemMetrics     = user32.NewProc("GetSystemMetrics")
	pLoadCursorW          = user32.NewProc("LoadCursorW")
	pLoadImageW           = user32.NewProc("LoadImageW")
	pMoveWindow           = user32.NewProc("MoveWindow")
	pPostMessageW         = user32.NewProc("PostMessageW")

	pCreateFontW  = gdi32.NewProc("CreateFontW")
	pDeleteObject = gdi32.NewProc("DeleteObject")

	pSetStdHandle = kernel32.NewProc("SetStdHandle")
)

// stdErrorHandle 是 Windows 标准错误句柄的固定索引(-12)。
const stdErrorHandle = ^uintptr(11)

// ── Constants ────────────────────────────────────────────────────────────────

const (
	// Window styles
	WS_OVERLAPPED    = 0x00000000
	WS_CAPTION       = 0x00C00000
	WS_SYSMENU       = 0x00080000
	WS_MINIMIZEBOX   = 0x00020000
	WS_VISIBLE       = 0x10000000
	WS_CHILD         = 0x40000000
	WS_TABSTOP       = 0x00010000
	WS_GROUP         = 0x00020000
	WS_EX_CLIENTEDGE = 0x00000200

	// Class styles
	CS_HREDRAW = 0x0002
	CS_VREDRAW = 0x0001

	// Messages
	WM_CREATE  = 0x0001
	WM_DESTROY = 0x0002
	WM_COMMAND = 0x0111
	WM_CLOSE   = 0x0010
	WM_SETFONT = 0x0030
	WM_GETTEXT = 0x000D
	WM_SETTEXT = 0x000C
	WM_USER    = 0x0400

	WM_APP_STATUS     = WM_USER + 100
	WM_APP_APPLIED    = WM_USER + 101
	WM_APP_STOPPED    = WM_USER + 102
	WM_APP_KEY_PARSED = WM_USER + 103
	WM_APP_AUTOSTART  = WM_USER + 104

	// Notifications
	BN_CLICKED = 0

	// Combo box messages
	CB_ADDSTRING = 0x0143
	CB_GETCURSEL = 0x0147
	CB_SETCURSEL = 0x014E

	// Button messages
	BM_GETCHECK = 0x00F0
	BST_CHECKED = 0x0001

	// Control styles
	CBS_DROPDOWNLIST = 0x0003
	ES_AUTOHSCROLL   = 0x0080
	BS_AUTOCHECKBOX  = 0x0003
	BS_PUSHBUTTON    = 0x0000
	BS_GROUPBOX      = 0x0007
	SS_LEFT          = 0x00000000

	// System metrics
	SM_CXSCREEN = 0
	SM_CYSCREEN = 1

	// Cursors / Icons
	IDC_ARROW      = 32512
	IMAGE_ICON     = 1
	LR_DEFAULTSIZE = 0x0040

	// MessageBox
	MB_OK              = 0x00000000
	MB_ICONERROR       = 0x00000010
	MB_ICONINFORMATION = 0x00000040
	MB_YESNO           = 0x00000004
	MB_ICONQUESTION    = 0x00000020
	IDYES              = 6

	// Colors
	COLOR_BTNFACE = 15

	// Font
	FW_NORMAL         = 400
	DEFAULT_CHARSET   = 1
	CLEARTYPE_QUALITY = 5
)

// Control IDs
const (
	idcGroupTraffic = iota + 100
	idcIfaceLabel
	idcIfaceCombo
	idcStatusLabel
	idcStatusValue
	idcKeyLabel
	idcKeyValue

	idcGroupWeb = iota + 200
	idcAddrLabel
	idcAddrEdit
	idcPortLabel
	idcPortEdit
	idcTlsCheck
	idcApplyBtn
	idcWebBtn

	idcLogBtn = iota + 300
	idcResetBtn
	idcReconnectBtn
)

// ── Structs ──────────────────────────────────────────────────────────────────

type wndclassex struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type point struct {
	x, y int32
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

// ── GUI state ─────────────────────────────────────────────────────────────────

var (
	guiInst uintptr
	guiFont uintptr

	statusMu  sync.Mutex
	statusMsg string
)

type guiState struct {
	hwnd         uintptr
	ifaceCombo   uintptr
	statusVal    uintptr
	keyVal       uintptr
	addrEdit     uintptr
	portEdit     uintptr
	tlsCheck     uintptr
	applyBtn     uintptr
	webBtn       uintptr
	reconnectBtn uintptr

	port     int
	dbPath   string
	certPath string
	keyPath  string

	devs    []pcap.Interface
	running bool
	logPath string

	db      *gamedata.DB // 静态游戏数据表全局只加载一次，启停复用
	svcMu   sync.Mutex
	eng     *capture.Engine
	httpSrv *http.Server
	hub     *server.Hub
	st      *store.Store
}

var gs *guiState

// ── Helpers ──────────────────────────────────────────────────────────────────

func utf16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func loword(w uintptr) int32 { return int32(w & 0xFFFF) }
func hiword(w uintptr) int32 { return int32((w >> 16) & 0xFFFF) }

func createCtl(parent uintptr, class, text string, style, exStyle uint32, x, y, w, h int32, id int32) uintptr {
	ret, _, _ := pCreateWindowExW.Call(
		uintptr(exStyle),
		uintptr(unsafe.Pointer(utf16(class))),
		uintptr(unsafe.Pointer(utf16(text))),
		uintptr(WS_VISIBLE|WS_CHILD|style),
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		parent, uintptr(id), guiInst, 0,
	)
	return ret
}

func setText(hwnd uintptr, text string) {
	pSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(utf16(text))))
}

func getText(hwnd uintptr) string {
	n, _, _ := pGetWindowTextLengthW.Call(hwnd)
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	pGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(n+1))
	return syscall.UTF16ToString(buf)
}

func sendMsg(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	ret, _, _ := pSendMessageW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func enableCtl(hwnd uintptr, enable bool) {
	pEnableWindow.Call(hwnd, boolTouintptr(enable))
}

func boolTouintptr(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}

func isChecked(hwnd uintptr) bool {
	return sendMsg(hwnd, BM_GETCHECK, 0, 0) == BST_CHECKED
}

func messageBox(hwnd uintptr, text, title string, flags uint32) int {
	r, _, _ := pMessageBoxW.Call(hwnd,
		uintptr(unsafe.Pointer(utf16(text))),
		uintptr(unsafe.Pointer(utf16(title))),
		uintptr(flags))
	return int(r)
}

func centerWindow(hwnd uintptr, w, h int32) {
	cx, _, _ := pGetSystemMetrics.Call(SM_CXSCREEN)
	cy, _, _ := pGetSystemMetrics.Call(SM_CYSCREEN)
	x := (int32(cx) - w) / 2
	y := (int32(cy) - h) / 2
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	pMoveWindow.Call(hwnd, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 1)
}

// ── runGUI ───────────────────────────────────────────────────────────────────

func runGUI(port int, dbPath, certPath, keyPath string) {
	// Pin the GUI goroutine to the current OS thread so the Windows message loop
	// (GetMessage/DispatchMessage) and window procedures always run on the same
	// thread. Without this, the Go runtime can migrate the goroutine to another
	// thread mid-loop, causing the window to freeze ("未响应").
	runtime.LockOSThread()

	// Admin check
	if !isAdmin() {
		exe, err := os.Executable()
		if err != nil {
			messageBox(0, fmt.Sprintf("获取程序路径失败: %v", err), "错误", MB_OK|MB_ICONERROR)
			os.Exit(1)
		}
		verbPtr := utf16("runas")
		exePtr := utf16(exe)
		dirPtr := utf16(filepath.Dir(exe))
		ret, _, _ := procShellExecuteW.Call(
			0,
			uintptr(unsafe.Pointer(verbPtr)),
			uintptr(unsafe.Pointer(exePtr)),
			uintptr(unsafe.Pointer(utf16(""))),
			uintptr(unsafe.Pointer(dirPtr)),
			1,
		)
		if ret <= 32 {
			messageBox(0, "请求管理员权限失败，请右键以管理员身份运行", "错误", MB_OK|MB_ICONERROR)
		}
		os.Exit(0)
	}

	// Setup logging and resolve all paths relative to exe directory
	// (admin elevation via runas may change the working directory to System32)
	exe, _ := os.Executable()
	exeDir := filepath.Dir(exe)
	resolvePath := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(exeDir, p)
	}

	gs = &guiState{
		port:     port,
		dbPath:   resolvePath(dbPath),
		certPath: resolvePath(certPath),
		keyPath:  resolvePath(keyPath),
	}
	gs.logPath = filepath.Join(exeDir, "rocom-capture.log")
	if f, err := os.Create(gs.logPath); err == nil {
		log.SetOutput(f)
	}
	// GUI 无控制台:把 stderr 重定向到崩溃日志,否则未 recover 的 goroutine
	// panic 时栈信息直接丢失,进程"无声退出"无法排查。
	if cf, err := os.OpenFile(filepath.Join(exeDir, "rocom-capture-crash.log"),
		os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		pSetStdHandle.Call(stdErrorHandle, cf.Fd())
		syscall.Stderr = syscall.Handle(cf.Fd())
	}

	guiInst, _, _ = pGetModuleHandleW.Call(0)

	// Font
	fontName := utf16("Segoe UI")
	var fontHeight int32 = -12 // negative = character height; 12px ≈ 9pt at 96 DPI
	guiFont, _, _ = pCreateFontW.Call(
		uintptr(fontHeight),
		0, 0, 0,
		uintptr(FW_NORMAL), 0, 0, 0,
		uintptr(DEFAULT_CHARSET), 0, 0,
		uintptr(CLEARTYPE_QUALITY), 0,
		uintptr(unsafe.Pointer(fontName)),
	)

	// Window class
	className := utf16("RoComCaptureGUI")
	wc := wndclassex{
		cbSize:        uint32(unsafe.Sizeof(wndclassex{})),
		style:         CS_HREDRAW | CS_VREDRAW,
		lpfnWndProc:   syscall.NewCallback(guiWndProc),
		hInstance:     guiInst,
		hCursor:       uintptr(loadCursor(IDC_ARROW)),
		hbrBackground: COLOR_BTNFACE + 1,
		lpszClassName: className,
	}
	// Load icon from resources
	if hIco := loadAppIcon(); hIco != 0 {
		wc.hIcon = hIco
		wc.hIconSm = hIco
	}
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	// Create window
	ww, wh := int32(430), int32(385)
	hwnd, _, _ := pCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(utf16("恶魔叮 - 洛克王国抓包工具 v"+build.Version))),
		uintptr(WS_OVERLAPPED|WS_CAPTION|WS_SYSMENU|WS_MINIMIZEBOX),
		uintptr(0), uintptr(0), uintptr(ww), uintptr(wh),
		0, 0, guiInst, 0,
	)
	gs.hwnd = hwnd

	createControls(hwnd)
	centerWindow(hwnd, ww, wh)

	// Show window
	pSendMessageW.Call(hwnd, 0x0018, 1, 0) // WM_SHOWWINDOW
	pShowWindow.Call(hwnd, 1)              // SW_SHOWNORMAL
	pSendMessageW.Call(hwnd, 0x0006, 1, 0) // WM_ACTIVATE

	// 窗口显示后自动开始抓包(消息入队,进入消息循环后处理)
	pPostMessageW.Call(hwnd, uintptr(WM_APP_AUTOSTART), 0, 0)

	// Message loop
	var m msg
	for {
		ret, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if ret == 0 {
			break
		}
		if ret == ^uintptr(0) {
			break // error
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	os.Exit(0)
}

func loadCursor(id uintptr) uintptr {
	ret, _, _ := pLoadCursorW.Call(0, id)
	return ret
}

func loadAppIcon() uintptr {
	name := utf16("APP")
	ret, _, _ := pLoadImageW.Call(
		guiInst,
		uintptr(unsafe.Pointer(name)),
		uintptr(IMAGE_ICON),
		0, 0,
		uintptr(LR_DEFAULTSIZE),
	)
	return ret
}

// ── Controls ──────────────────────────────────────────────────────────────────

func setFont(hwnd uintptr) {
	sendMsg(hwnd, WM_SETFONT, guiFont, 1)
}

func createControls(hwnd uintptr) {
	// Group: 流量解析
	g1 := createCtl(hwnd, "BUTTON", "流量解析", BS_GROUPBOX, 0, 10, 10, 400, 110, idcGroupTraffic)
	setFont(g1)

	l1 := createCtl(hwnd, "STATIC", "网卡选择:", SS_LEFT, 0, 25, 35, 70, 18, idcIfaceLabel)
	setFont(l1)

	gs.ifaceCombo = createCtl(hwnd, "COMBOBOX", "", CBS_DROPDOWNLIST|WS_TABSTOP, 0, 100, 32, 295, 200, idcIfaceCombo)
	setFont(gs.ifaceCombo)

	l2 := createCtl(hwnd, "STATIC", "状态:", SS_LEFT, 0, 25, 62, 70, 18, idcStatusLabel)
	setFont(l2)

	gs.statusVal = createCtl(hwnd, "STATIC", "未启动", SS_LEFT, 0, 100, 62, 250, 18, idcStatusValue)
	setFont(gs.statusVal)

	l3 := createCtl(hwnd, "STATIC", "AES key:", SS_LEFT, 0, 25, 89, 70, 18, idcKeyLabel)
	setFont(l3)

	gs.keyVal = createCtl(hwnd, "STATIC", "未解析", SS_LEFT, 0, 100, 89, 250, 18, idcKeyValue)
	setFont(gs.keyVal)

	// Group: Web服务
	g2 := createCtl(hwnd, "BUTTON", "Web服务", BS_GROUPBOX, 0, 10, 130, 400, 140, idcGroupWeb)
	setFont(g2)

	l4 := createCtl(hwnd, "STATIC", "绑定地址:", SS_LEFT, 0, 25, 155, 70, 18, idcAddrLabel)
	setFont(l4)

	gs.addrEdit = createCtl(hwnd, "COMBOBOX", "", CBS_DROPDOWNLIST|WS_TABSTOP, WS_EX_CLIENTEDGE, 100, 153, 120, 120, idcAddrEdit)
	setFont(gs.addrEdit)
	// 添加常用选项
	sendMsg(gs.addrEdit, CB_ADDSTRING, 0, uintptr(unsafe.Pointer(utf16("localhost"))))
	sendMsg(gs.addrEdit, CB_ADDSTRING, 0, uintptr(unsafe.Pointer(utf16("127.0.0.1"))))
	sendMsg(gs.addrEdit, CB_ADDSTRING, 0, uintptr(unsafe.Pointer(utf16("0.0.0.0"))))
	sendMsg(gs.addrEdit, CB_SETCURSEL, 1, 0) // 默认 127.0.0.1(明确 IPv4 回环,不走解析)

	l5 := createCtl(hwnd, "STATIC", "端口:", SS_LEFT, 0, 235, 155, 35, 18, idcPortLabel)
	setFont(l5)

	gs.portEdit = createCtl(hwnd, "EDIT", "4939", ES_AUTOHSCROLL|WS_TABSTOP, WS_EX_CLIENTEDGE, 275, 153, 115, 22, idcPortEdit)
	setFont(gs.portEdit)

	gs.tlsCheck = createCtl(hwnd, "BUTTON", "启用TLS", BS_AUTOCHECKBOX|WS_TABSTOP, 0, 100, 183, 100, 20, idcTlsCheck)
	setFont(gs.tlsCheck)

	gs.applyBtn = createCtl(hwnd, "BUTTON", "启动", BS_PUSHBUTTON|WS_TABSTOP, 0, 100, 213, 100, 30, idcApplyBtn)
	setFont(gs.applyBtn)

	gs.webBtn = createCtl(hwnd, "BUTTON", "打开Web界面", BS_PUSHBUTTON|WS_TABSTOP, 0, 220, 213, 120, 30, idcWebBtn)
	setFont(gs.webBtn)
	enableCtl(gs.webBtn, false)

	// Bottom buttons
	b1 := createCtl(hwnd, "BUTTON", "查看日志", BS_PUSHBUTTON|WS_TABSTOP, 0, 20, 295, 110, 28, idcLogBtn)
	setFont(b1)

	b2 := createCtl(hwnd, "BUTTON", "恢复默认设置", BS_PUSHBUTTON|WS_TABSTOP, 0, 145, 295, 140, 28, idcResetBtn)
	setFont(b2)

	b3 := createCtl(hwnd, "BUTTON", "断网重连", BS_PUSHBUTTON|WS_TABSTOP, 0, 300, 295, 95, 28, idcReconnectBtn)
	setFont(b3)
	gs.reconnectBtn = b3
	enableCtl(gs.reconnectBtn, false)

	// Populate combo box
	populateNetCards()
}

func populateNetCards() {
	devs, err := pcap.FindAllDevs()
	if err != nil {
		messageBox(gs.hwnd, fmt.Sprintf("获取网卡列表失败: %v\n请确认已安装 Npcap", err), "错误", MB_OK|MB_ICONERROR)
		sendMsg(gs.ifaceCombo, CB_ADDSTRING, 0, uintptr(unsafe.Pointer(utf16("(无法获取网卡列表)"))))
		enableCtl(gs.applyBtn, false)
		return
	}
	if len(devs) == 0 {
		messageBox(gs.hwnd, "未找到任何网卡，请确认已安装 Npcap 并勾选 WinPcap 兼容模式", "错误", MB_OK|MB_ICONERROR)
		sendMsg(gs.ifaceCombo, CB_ADDSTRING, 0, uintptr(unsafe.Pointer(utf16("(无可用网卡)"))))
		enableCtl(gs.applyBtn, false)
		return
	}
	gs.devs = devs

	// 默认选中系统当前正在出网的网卡(UDP 出口探测 + 设备地址匹配);
	// 探测不到(离线/无路由)再退回“第一个非虚拟物理网卡”的老启发式。
	defaultIdx := activeInterfaceIdx(devs)
	auto := defaultIdx >= 0
	if !auto {
		defaultIdx = -1
	}
	for i, d := range devs {
		desc := d.Description
		if desc == "" {
			desc = d.Name
		}
		ip := ""
		for _, a := range d.Addresses {
			if a.IP.To4() != nil && !a.IP.IsLoopback() {
				ip = " [" + a.IP.String() + "]"
				break
			}
		}
		text := desc + ip
		sendMsg(gs.ifaceCombo, CB_ADDSTRING, 0, uintptr(unsafe.Pointer(utf16(text))))

		// 兜底:探测失败时选第一个物理网卡
		if !auto && defaultIdx < 0 {
			lower := strings.ToLower(desc)
			if strings.Contains(lower, "loopback") ||
				strings.Contains(lower, "virtual") ||
				strings.Contains(lower, "hyper-v") ||
				strings.Contains(lower, "vmware") ||
				strings.Contains(lower, "virtualbox") ||
				strings.Contains(lower, "miniport") ||
				strings.Contains(lower, "wi-fi direct") {
				continue
			}
			if len(d.Addresses) > 0 {
				defaultIdx = i
			}
		}
	}
	if defaultIdx < 0 {
		defaultIdx = 0
	}
	sendMsg(gs.ifaceCombo, CB_SETCURSEL, uintptr(defaultIdx), 0)
}

// ── WndProc ───────────────────────────────────────────────────────────────────

func guiWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_COMMAND:
		if hiword(wParam) == BN_CLICKED {
			id := loword(wParam)
			switch id {
			case idcApplyBtn:
				if gs.running {
					onStop()
				} else {
					onApply()
				}
			case idcWebBtn:
				onOpenWeb()
			case idcLogBtn:
				onViewLog()
			case idcResetBtn:
				onReset()
			case idcReconnectBtn:
				onReconnectGame()
			}
		}
	case WM_CLOSE:
		stopServices()
		pDestroyWindow.Call(hwnd)
	case WM_DESTROY:
		pPostQuitMessage.Call(0)
	case WM_APP_STATUS:
		statusMu.Lock()
		s := statusMsg
		statusMu.Unlock()
		if wParam == 1 {
			setText(gs.statusVal, "抓包失败")
			setText(gs.applyBtn, "启动")
			enableCtl(gs.applyBtn, true)
			enableCtl(gs.webBtn, false)
			enableCtl(gs.ifaceCombo, true)
			enableCtl(gs.addrEdit, true)
			enableCtl(gs.portEdit, true)
			enableCtl(gs.tlsCheck, true)
			enableCtl(gs.reconnectBtn, false)
			setText(gs.keyVal, "未解析")
			gs.running = false
			messageBox(hwnd, s, "抓包错误", MB_OK|MB_ICONERROR)
		}
		return 0
	case WM_APP_APPLIED:
		setText(gs.statusVal, "运行中")
		setText(gs.applyBtn, "停止")
		enableCtl(gs.applyBtn, true)
		enableCtl(gs.webBtn, true)
		enableCtl(gs.reconnectBtn, true)
		gs.running = true
		return 0
	case WM_APP_STOPPED:
		setText(gs.statusVal, "已停止")
		setText(gs.applyBtn, "启动")
		enableCtl(gs.applyBtn, true)
		enableCtl(gs.webBtn, false)
		enableCtl(gs.ifaceCombo, true)
		enableCtl(gs.addrEdit, true)
		enableCtl(gs.portEdit, true)
		enableCtl(gs.tlsCheck, true)
		enableCtl(gs.reconnectBtn, false)
		setText(gs.keyVal, "未解析")
		gs.running = false
		return 0
	case WM_APP_KEY_PARSED:
		setText(gs.keyVal, "已解析")
		return 0
	case WM_APP_AUTOSTART:
		// 启动时自动抓包;无可用网卡时 populateNetCards 已提示,这里静默跳过
		idx := int(sendMsg(gs.ifaceCombo, CB_GETCURSEL, 0, 0))
		if !gs.running && idx >= 0 && idx < len(gs.devs) {
			onApply()
		}
		return 0
	}
	ret, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

// ── Event handlers ───────────────────────────────────────────────────────────

func onApply() {
	if gs.running {
		messageBox(gs.hwnd, "已在运行中", "提示", MB_OK|MB_ICONINFORMATION)
		return
	}

	idx := int(sendMsg(gs.ifaceCombo, CB_GETCURSEL, 0, 0))
	if idx < 0 || idx >= len(gs.devs) {
		messageBox(gs.hwnd, "请选择网卡", "提示", MB_OK|MB_ICONERROR)
		return
	}

	ifaceName := gs.devs[idx].Name
	ifaceDesc := gs.devs[idx].Description
	if ifaceDesc == "" {
		ifaceDesc = ifaceName
	}

	addr := getText(gs.addrEdit)
	if addr == "" {
		addr = "127.0.0.1"
	}
	webPort := getText(gs.portEdit)
	if webPort == "" {
		webPort = "4939"
	}
	useTLS := isChecked(gs.tlsCheck)

	listenAddr := addr + ":" + webPort

	// Disable controls and show loading status immediately to keep UI responsive
	setText(gs.statusVal, "加载中...")
	setText(gs.keyVal, "未解析")
	enableCtl(gs.applyBtn, false)
	enableCtl(gs.ifaceCombo, false)
	enableCtl(gs.addrEdit, false)
	enableCtl(gs.portEdit, false)
	enableCtl(gs.tlsCheck, false)

	// Run blocking I/O in background; GUI thread stays free to pump messages
	go func() {
		defer func() {
			if r := recover(); r != nil {
				statusMu.Lock()
				statusMsg = fmt.Sprintf("内部错误: %v", r)
				statusMu.Unlock()
				pPostMessageW.Call(gs.hwnd, uintptr(WM_APP_STATUS), 1, 0)
			}
		}()

		db := gs.db
		if db == nil {
			var err error
			db, err = gamedata.Load()
			if err != nil {
				statusMu.Lock()
				statusMsg = fmt.Sprintf("加载名称库失败: %v", err)
				statusMu.Unlock()
				pPostMessageW.Call(gs.hwnd, uintptr(WM_APP_STATUS), 1, 0)
				return
			}
			gs.db = db
		}

		st, err := store.New(gs.dbPath, db)
		if err != nil {
			statusMu.Lock()
			statusMsg = fmt.Sprintf("无法创建数据库文件(%s): %v\n请不要直接在压缩包内运行，请解压到一个有写入权限的文件夹后再使用。", gs.dbPath, err)
			statusMu.Unlock()
			pPostMessageW.Call(gs.hwnd, uintptr(WM_APP_STATUS), 1, 0)
			return
		}

		hub := server.NewHub()
		srv := server.New(st, hub, db)
		eng := capture.NewEngine(gs.port)
		eng.Keys = st
		srv.SetStatusFn(func() bool { return eng.ActiveConns() > 0 }) // 页面上的连接指示灯(GUI 模式此前漏注入)
		eng.OnKeyParsed = func() {
			pPostMessageW.Call(gs.hwnd, uintptr(WM_APP_KEY_PARSED), 0, 0)
		}
		pl := pipeline.New(st, db, srv)

		httpSrv, err := serveWeb(listenAddr, srv.Handler(), useTLS, gs.certPath, gs.keyPath)
		if err != nil {
			hub.Close()
			_ = st.Close()
			statusMu.Lock()
			statusMsg = err.Error()
			statusMu.Unlock()
			pPostMessageW.Call(gs.hwnd, uintptr(WM_APP_STATUS), 1, 0)
			return
		}

		gs.svcMu.Lock()
		gs.eng = eng
		gs.httpSrv = httpSrv
		gs.hub = hub
		gs.st = st
		gs.svcMu.Unlock()

		plDone := make(chan struct{})
		go func() {
			defer close(plDone)
			pl.Run(eng)
		}()

		// Notify GUI thread that initialization is complete
		pPostMessageW.Call(gs.hwnd, uintptr(WM_APP_APPLIED), 0, 0)

		log.Printf("实时抓包: 网卡=%s (%s) 端口=%d", ifaceDesc, ifaceName, gs.port)
		runErr := eng.RunLive(ifaceName)
		// RunLive 退出后会关闭 eng.Out，等待 pipeline 排空再清理 HTTP/SSE/SQLite，
		// 避免启停或抓包失败后残留连接和端口占用。
		<-plDone
		cleanupServices(eng, httpSrv, hub, st)

		if runErr != nil {
			statusMu.Lock()
			statusMsg = runErr.Error()
			statusMu.Unlock()
			pPostMessageW.Call(gs.hwnd, uintptr(WM_APP_STATUS), 1, 0)
		} else {
			pPostMessageW.Call(gs.hwnd, uintptr(WM_APP_STOPPED), 0, 0)
		}
	}()
}

// stopServices 主动触发停止：先关抓包和 SSE 长连接，再限时关闭 HTTP 服务。
func stopServices() {
	gs.svcMu.Lock()
	eng := gs.eng
	httpSrv := gs.httpSrv
	hub := gs.hub
	gs.svcMu.Unlock()

	if eng != nil {
		eng.Stop()
	}
	if hub != nil {
		hub.Close()
	}
	if httpSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(ctx); err != nil {
			_ = httpSrv.Close()
		}
	}
}

// cleanupServices 在抓包与 pipeline 退出后统一回收 HTTP、SSE 与 SQLite 句柄。
func cleanupServices(eng *capture.Engine, httpSrv *http.Server, hub *server.Hub, st *store.Store) {
	if hub != nil {
		hub.Close()
	}
	if httpSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(ctx); err != nil {
			_ = httpSrv.Close()
		}
	}
	if st != nil {
		_ = st.Close()
	}
	gs.svcMu.Lock()
	if gs.eng == eng {
		gs.eng = nil
	}
	if gs.httpSrv == httpSrv {
		gs.httpSrv = nil
	}
	if gs.hub == hub {
		gs.hub = nil
	}
	if gs.st == st {
		gs.st = nil
	}
	gs.svcMu.Unlock()
}

func onStop() {
	setText(gs.statusVal, "停止中...")
	enableCtl(gs.applyBtn, false)
	go stopServices()
}

func onOpenWeb() {
	addr := getText(gs.addrEdit)
	port := getText(gs.portEdit)
	useTLS := isChecked(gs.tlsCheck)

	scheme := "http"
	if useTLS {
		scheme = "https"
	}
	if addr == "0.0.0.0" || addr == "" {
		addr = "127.0.0.1"
	}
	url := fmt.Sprintf("%s://%s:%s", scheme, addr, port)
	openBrowser(url)
}

func openBrowser(url string) {
	openPtr := utf16("open")
	urlPtr := utf16(url)
	procShellExecuteW.Call(0,
		uintptr(unsafe.Pointer(openPtr)),
		uintptr(unsafe.Pointer(urlPtr)),
		0, 0, 1,
	)
}

func onViewLog() {
	if gs.logPath == "" {
		messageBox(gs.hwnd, "日志文件未创建", "提示", MB_OK|MB_ICONINFORMATION)
		return
	}
	exec.Command("notepad.exe", gs.logPath).Start()
}

// onReconnectGame 删除到游戏服务器的 8195 连接，让客户端重连并重新下发 AES key。
func onReconnectGame() {
	if !gs.running {
		messageBox(gs.hwnd, "请先启动抓包，再断网重连；新连接握手时才能解析 AES key。", "断网重连", MB_OK|MB_ICONINFORMATION)
		return
	}
	if !isElevated() {
		messageBox(gs.hwnd, "断网重连需要管理员权限。\n请关闭本程序，右键选择「以管理员身份运行」后再试。", "断网重连", MB_OK|MB_ICONINFORMATION)
		return
	}
	if messageBox(gs.hwnd,
		"将立即断开到游戏服务器的 8195 TCP 连接，触发游戏自动重连。\n对局中操作可能掉线或判负，确定继续吗？",
		"断网重连", MB_YESNO|MB_ICONQUESTION) != IDYES {
		return
	}
	n, err := resetGameConnections()
	if err != nil {
		messageBox(gs.hwnd, "断网失败: "+err.Error()+"\n请右键以管理员身份运行本工具。", "断网重连", MB_OK|MB_ICONERROR)
		return
	}
	if n == 0 {
		messageBox(gs.hwnd, "未发现到游戏服务器的 8195 连接。\n请确认游戏已登录并处于频道/大厅。", "断网重连", MB_OK|MB_ICONINFORMATION)
		return
	}
	setText(gs.keyVal, "等待重连...")
	messageBox(gs.hwnd, fmt.Sprintf("已断开 %d 条游戏连接，等待游戏自动重连。\n重连成功后 AES key 会自动解析。", n), "断网重连", MB_OK|MB_ICONINFORMATION)
}

func onReset() {
	sendMsg(gs.addrEdit, CB_SETCURSEL, 1, 0) // 恢复默认 127.0.0.1
	setText(gs.portEdit, "4939")
	sendMsg(gs.tlsCheck, 0x00F1, 0, 0) // BM_SETCHECK, BST_UNCHECKED
	if !gs.running && gs.devs != nil {
		// Re-select default
		defaultIdx := 0
		for i, d := range gs.devs {
			desc := strings.ToLower(d.Description)
			if strings.Contains(desc, "loopback") ||
				strings.Contains(desc, "virtual") ||
				strings.Contains(desc, "hyper-v") ||
				strings.Contains(desc, "vmware") ||
				strings.Contains(desc, "wi-fi direct") {
				continue
			}
			if len(d.Addresses) > 0 {
				defaultIdx = i
				break
			}
		}
		sendMsg(gs.ifaceCombo, CB_SETCURSEL, uintptr(defaultIdx), 0)
		messageBox(gs.hwnd, "已恢复默认设置", "提示", MB_OK|MB_ICONINFORMATION)
	}
}

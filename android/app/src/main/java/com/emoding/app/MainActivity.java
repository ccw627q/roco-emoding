package com.emoding.app;

import android.Manifest;
import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.graphics.Color;
import android.graphics.PixelFormat;
import android.graphics.Point;
import android.net.ConnectivityManager;
import android.net.LinkProperties;
import android.net.Network;
import android.net.Uri;
import android.net.VpnService;
import android.os.Build;
import android.os.Bundle;
import android.provider.Settings;
import android.util.DisplayMetrics;
import android.view.Display;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.webkit.JavascriptInterface;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;

/**
 * 全屏 WebView 壳：Go 核心把 Web 界面挂在 127.0.0.1:4939，这里只负责加载与重试。
 *
 * 通过 EmoNative JS 接口把原生能力暴露给页面：
 *   vpnOn() / setVpn(bool)     首页顶栏的 VPN 开关
 *   toggleOverlay() / overlayOn()  龙棋士悬浮窗(系统悬浮窗,可盖在游戏上,带透明度)
 */
public class MainActivity extends Activity {
    private static final String URL = "http://127.0.0.1:4939";
    private static final int REQ_VPN = 100;

    private WebView webView;
    private boolean reloadScheduled;
    // 龙棋士悬浮窗(盖在游戏上):系统悬浮窗 + 顶部拖动/透明度控制条。
    private WebView overlayWeb;
    private View overlayView;
    private WindowManager overlayWm;
    private WindowManager.LayoutParams overlayParams;
    private boolean overlayPending;
    private int overlayRotation = -1;
    private int dragTouchX;
    private int dragTouchY;
    private int dragWinX;
    private int dragWinY;
    // 卡片上直接手势:单指拖动窗口,双指捏合缩放。
    private boolean overlayDragging;
    private boolean overlayPinching;
    private float pinchStartSpan;
    private float pinchStartScale;
    private float pinchScale;   // 捏合中的临时缩放(百分比),0 = 没在捏合
    private long overlayZoomAt; // 上次把缩放推给页面的时刻(节流)
    // 卡片在视口里的归一化矩形(页面 JS 上报):只有按在卡片上才拖动/缩放,
    // 免得在窗口内卡片外的透明区域滑动也把窗口拖走。
    private volatile float cardL;
    private volatile float cardT;
    private volatile float cardR = 1f;
    private volatile float cardB = 1f;
    private volatile boolean cardRectKnown;
    // 卡片实际底边(未缩放 CSS px,页面 JS 上报):窗口高度收紧到卡片大小,
    // 卡片下方不再留"按上去点不动游戏"的透明死区。0 = 还没报上来。
    private volatile float cardH;
    // 屏幕尺寸缓存:拖动时不能每帧去问 Display(要走系统 IPC,是丢帧的主因)。
    private int screenW;
    private int screenH;
    // 拖动时最多每帧搬一次窗口(用 Choreographer 对齐 vsync),避免一帧里排好几次 relayout。
    private boolean overlayMovePosted;
    private float pendingRawX;
    private float pendingRawY;
    private final Runnable overlayMoveTask = new Runnable() {
        @Override
        public void run() {
            overlayMovePosted = false;
            if (!overlayDragging || overlayView == null || overlayParams == null) {
                return;
            }
            overlayParams.x = dragWinX - ((int) pendingRawX - dragTouchX);
            overlayParams.y = dragWinY + (int) pendingRawY - dragTouchY;
            clampOverlayPos();
            try {
                overlayWm.updateViewLayout(overlayView, overlayParams);
            } catch (Exception ignored) {
            }
        }
    };
    private final android.view.Choreographer.FrameCallback overlayFrameCb =
            frameTimeNanos -> overlayMoveTask.run();
    private final android.os.Handler overlayHandler = new android.os.Handler(android.os.Looper.getMainLooper());
    private final Runnable overlayTicker = new Runnable() {
        @Override
        public void run() {
            if (overlayView == null) {
                return;
            }
            int rot = currentRotation();
            if (rot != overlayRotation) {
                overlayRotation = rot;
                updateScreenSize();
                applyOverlaySize();
            }
            overlayHandler.postDelayed(this, 800);
        }
    };

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);

        webView = new WebView(this);
        webView.setBackgroundColor(Color.parseColor("#12161C"));
        WebSettings s = webView.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setDatabaseEnabled(true);
        s.setCacheMode(WebSettings.LOAD_NO_CACHE);
        s.setMixedContentMode(WebSettings.MIXED_CONTENT_ALWAYS_ALLOW);
        webView.addJavascriptInterface(new NativeBridge(), "EmoNative");
        WebView.setWebContentsDebuggingEnabled(true);
        webView.setWebViewClient(new WebViewClient() {
            @Override
            public void onReceivedError(WebView view, WebResourceRequest req, WebResourceError err) {
                if (req.isForMainFrame()) {
                    scheduleReload();
                }
            }

            @Override
            @SuppressWarnings("deprecation")
            public void onReceivedError(WebView view, int code, String desc, String url) {
                if (URL.equals(url)) {
                    scheduleReload();
                }
            }
        });
        // targetSdk 35 下窗口是边到边的，WebView 会压到状态栏下面；
        // WebView 不认自己的 padding，所以套一层容器，由容器接收系统 inset。
        android.widget.FrameLayout root = new android.widget.FrameLayout(this);
        // inset 留出来的那条边要和页面同色，否则状态栏一片白。
        root.setBackgroundColor(Color.parseColor("#12161C"));
        root.addView(webView, new android.widget.FrameLayout.LayoutParams(
                android.view.ViewGroup.LayoutParams.MATCH_PARENT,
                android.view.ViewGroup.LayoutParams.MATCH_PARENT));
        root.setOnApplyWindowInsetsListener((v, insets) -> {
            int top;
            int bottom;
            if (Build.VERSION.SDK_INT >= 30) {
                android.graphics.Insets bars = insets.getInsets(WindowInsets.Type.systemBars());
                top = bars.top;
                bottom = bars.bottom;
            } else {
                top = insets.getSystemWindowInsetTop();
                bottom = insets.getSystemWindowInsetBottom();
            }
            v.setPadding(0, top, 0, bottom);
            return insets;
        });
        setContentView(root);

        if (Build.VERSION.SDK_INT >= 33
                && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, 1);
        }
        requestIgnoreBatteryOptimizations();

        Intent svc = new Intent(this, CoreService.class);
        Intent vpn = VpnService.prepare(this);
        startCoreService(svc);
        if (vpn != null) {
            startActivityForResult(vpn, REQ_VPN);
        } else {
            startTunnel();
        }
        webView.loadUrl(URL);
    }

    private void startCoreService(Intent svc) {
        if (Build.VERSION.SDK_INT >= 26) {
            startForegroundService(svc);
        } else {
            startService(svc);
        }
    }

    /** 拉起 :vpn 进程建立 TUN（它会把 fd 通过 AIDL 回调交给主进程）。 */
    private void startTunnel() {
        TunnelClient.setOn(this, true);
    }

    /** 关掉 VPN：让隧道进程退出，系统随之拆除 VPN 网络与路由，页面与核心不受影响。 */
    private void stopTunnel() {
        TunnelClient.setOn(this, false);
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        if (requestCode == REQ_VPN && resultCode == RESULT_OK) {
            startTunnel();
        }
    }

    /** 供 WebView 调用：必须在 UI 线程操作服务与 PiP。 */
    private class NativeBridge {
        @JavascriptInterface
        public boolean vpnOn() {
            return CoreService.isVpnRunning();
        }

        @JavascriptInterface
        public void setVpn(boolean on) {
            runOnUiThread(() -> {
                if (on) {
                    Intent vpn = VpnService.prepare(MainActivity.this);
                    if (vpn != null) {
                        startActivityForResult(vpn, REQ_VPN);
                    } else {
                        startTunnel();
                    }
                } else {
                    stopTunnel();
                }
            });
        }

        /** 龙棋士悬浮窗:再点一次关闭。 */
        @JavascriptInterface
        public void toggleOverlay() {
            runOnUiThread(MainActivity.this::toggleOverlayWindow);
        }

        @JavascriptInterface
        public boolean overlayOn() {
            return overlayView != null;
        }

        /** 悬浮窗是否处于点击穿透锁定态(默认 true:不挡游戏点击)。 */
        @JavascriptInterface
        public boolean overlayLocked() {
            return isOverlayLocked();
        }

        /** 切换悬浮窗点击穿透锁定态(锁定=穿透不挡点击，解锁=可拖动/捏合缩放)。 */
        @JavascriptInterface
        public void setOverlayLocked(boolean locked) {
            runOnUiThread(() -> setOverlayLockState(locked));
        }

        /** 悬浮窗页面把卡片矩形(占视口比例)报上来,触摸时据此判断是否按在卡片上。 */
        @JavascriptInterface
        public void setCardRect(float l, float t, float r, float b) {
            cardL = Math.max(0f, Math.min(1f, l));
            cardT = Math.max(0f, Math.min(1f, t));
            cardR = Math.max(cardL, Math.min(1f, r));
            cardB = Math.max(cardT, Math.min(1f, b));
            cardRectKnown = true;
        }

        /** 卡片底边高度变化时收紧窗口高度,消掉卡片下方的死区。 */
        @JavascriptInterface
        public void setCardHeight(float h) {
            if (h <= 0 || Math.abs(h - cardH) < 0.5f) {
                return;
            }
            cardH = h;
            runOnUiThread(MainActivity.this::applyOverlaySize);
        }

        /** B 设备接入用的 SOCKS5 地址(如 192.168.43.1:1080);未启动时为空。 */
        @JavascriptInterface
        public String socksAddr() {
            String raw;
            try {
                raw = com.emoding.mobile.Mobile.socks5Addr();
            } catch (Throwable t) {
                return "";
            }
            if (raw == null || raw.isEmpty()) {
                return "";
            }
            // Go 侧只绑到通配地址时拿到的是 [::]:1080,这里换成局域网 IPv4 给 B 设备填。
            int i = raw.lastIndexOf(':');
            String port = i >= 0 ? raw.substring(i + 1) : "1080";
            String pick = socksIp();
            String ip = pick.isEmpty() ? lanIPv4() : pick;
            return ip.isEmpty() ? raw : ip + ":" + port;
        }

        /** 本机可选 IPv4 列表(JSON: [{ip,iface,active}]),供设置面板自由选 B 端接入 IP。 */
        @JavascriptInterface
        public String listIps() {
            org.json.JSONArray arr = new org.json.JSONArray();
            String active = defaultIfaceName();
            try {
                java.util.Enumeration<java.net.NetworkInterface> nis =
                        java.net.NetworkInterface.getNetworkInterfaces();
                while (nis != null && nis.hasMoreElements()) {
                    java.net.NetworkInterface ni = nis.nextElement();
                    if (!ni.isUp() || ni.isLoopback()) {
                        continue;
                    }
                    java.util.Enumeration<java.net.InetAddress> addrs = ni.getInetAddresses();
                    while (addrs.hasMoreElements()) {
                        java.net.InetAddress a = addrs.nextElement();
                        if (!(a instanceof java.net.Inet4Address)
                                || a.isLoopbackAddress() || a.isLinkLocalAddress()) {
                            continue;
                        }
                        try {
                            org.json.JSONObject o = new org.json.JSONObject();
                            o.put("ip", a.getHostAddress());
                            o.put("iface", ni.getName());
                            o.put("active", ni.getName().equals(active));
                            arr.put(o);
                        } catch (Throwable ignored) {
                        }
                    }
                }
            } catch (Throwable ignored) {
            }
            return arr.toString();
        }

        /** 手动选定的接入 IP;空串表示自动挑选。 */
        @JavascriptInterface
        public String socksIp() {
            return getSharedPreferences("emoding", MODE_PRIVATE).getString("socks_ip", "");
        }

        @JavascriptInterface
        public void setSocksIp(String ip) {
            getSharedPreferences("emoding", MODE_PRIVATE).edit()
                    .putString("socks_ip", ip == null ? "" : ip.trim()).apply();
        }

        /** 是否允许局域网(热点里的 iPhone)打开页面。 */
        @JavascriptInterface
        public boolean httpLanOn() {
            return getSharedPreferences("emoding", MODE_PRIVATE).getBoolean("http_lan", false);
        }

        @JavascriptInterface
        public void setHttpLan(boolean on) {
            getSharedPreferences("emoding", MODE_PRIVATE).edit().putBoolean("http_lan", on).apply();
            try {
                com.emoding.mobile.Mobile.setAllowLAN(on);
            } catch (Throwable ignored) {
            }
        }

        /** B 设备用浏览器打开页面的地址(如 http://192.168.43.1:4939);没开热点时为空串。 */
        @JavascriptInterface
        public String pageAddr() {
            String ip = lanIPv4();
            return ip.isEmpty() ? "" : "http://" + ip + ":4939";
        }
    }

    /**
     * 枚举网卡的私有 IPv4,给 B 设备填 SOCKS5 地址。
     *
     * 本机常常同时连着 Wi-Fi 并且开着热点,两者都是 192.168.x.x,
     * 所以要把「当前上网用的默认网卡」排除掉,剩下的才是 B 连上热点后能访问的地址。
     */
    private String lanIPv4() {
        String skip = defaultIfaceName();
        String fallback = "";
        try {
            java.util.Enumeration<java.net.NetworkInterface> nis =
                    java.net.NetworkInterface.getNetworkInterfaces();
            while (nis != null && nis.hasMoreElements()) {
                java.net.NetworkInterface ni = nis.nextElement();
                if (!ni.isUp() || ni.isLoopback() || ni.getName().equals(skip)) {
                    continue;
                }
                java.util.Enumeration<java.net.InetAddress> addrs = ni.getInetAddresses();
                while (addrs.hasMoreElements()) {
                    java.net.InetAddress a = addrs.nextElement();
                    if (!(a instanceof java.net.Inet4Address) || a.isLoopbackAddress() || a.isLinkLocalAddress()) {
                        continue;
                    }
                    String ip = a.getHostAddress();
                    if (ip.startsWith("192.168.")) {
                        return ip;
                    }
                    if (fallback.isEmpty()) {
                        fallback = ip;
                    }
                }
            }
        } catch (Throwable ignored) {
        }
        return fallback;
    }

    /** 当前默认上网的网卡名(如 wlan0、rmnet_data4);拿不到时返回空串。 */
    private String defaultIfaceName() {
        try {
            ConnectivityManager cm = (ConnectivityManager) getSystemService(Context.CONNECTIVITY_SERVICE);
            if (cm == null) {
                return "";
            }
            Network active = cm.getActiveNetwork();
            if (active == null) {
                return "";
            }
            LinkProperties lp = cm.getLinkProperties(active);
            return lp != null && lp.getInterfaceName() != null ? lp.getInterfaceName() : "";
        } catch (Throwable t) {
            return "";
        }
    }

    @Override
    protected void onResume() {
        super.onResume();
        // 用户从「显示在其他应用上层」授权页回来,继续打开悬浮窗。
        if (overlayPending && Settings.canDrawOverlays(this)) {
            overlayPending = false;
            showOverlay();
        }
    }

    private void toggleOverlayWindow() {
        if (overlayView != null) {
            hideOverlay();
            return;
        }
        if (!Settings.canDrawOverlays(this)) {
            overlayPending = true;
            try {
                startActivity(new Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION,
                        Uri.parse("package:" + getPackageName())));
            } catch (Exception ignored) {
            }
            return;
        }
        showOverlay();
    }

    /** 物理默认屏幕（不走 Activity，避免本 App 在后台竖屏时拿到旧的竖屏旋转/尺寸）。 */
    @SuppressWarnings("deprecation")
    private Display defaultDisplay() {
        android.hardware.display.DisplayManager dm = (android.hardware.display.DisplayManager)
                getApplicationContext().getSystemService(Context.DISPLAY_SERVICE);
        if (dm != null) {
            Display d = dm.getDisplay(Display.DEFAULT_DISPLAY);
            if (d != null) {
                return d;
            }
        }
        return overlayWm != null
                ? overlayWm.getDefaultDisplay()
                : getWindowManager().getDefaultDisplay();
    }

    /** 当前屏幕旋转（从 DisplayManager 读，不依赖后台 Activity 状态）。 */
    private int currentRotation() {
        return defaultDisplay().getRotation();
    }

    /** 悬浮窗缩放(百分比),顶部「－/＋」或卡片上双指捏合调整。 */
    private int overlayScale() {
        if (pinchScale > 0) {
            return (int) Math.min(180f, Math.max(60f, Math.round(pinchScale)));
        }
        return Math.min(180, Math.max(60,
                getSharedPreferences("emoding", MODE_PRIVATE).getInt("overlay_scale", 100)));
    }

    /**
     * 悬浮窗所在屏幕的真实尺寸。
     * Activity 的 resources/display 在「游戏横屏、本 App 停在竖屏」时仍是竖屏宽高,
     * 拿它做边界会把窗口锁在右半屏(横屏后只能右半屏拖动),所以直接问 DisplayManager。
     */
    @SuppressWarnings("deprecation")
    private int[] screenSize() {
        Point p = new Point();
        defaultDisplay().getRealSize(p);
        return new int[]{p.x, p.y};
    }

    /** 缓存屏幕尺寸(开窗与旋转时刷新),拖动/缩放时直接用,不再每帧问 Display。 */
    private void updateScreenSize() {
        int[] s = screenSize();
        screenW = s[0];
        screenH = s[1];
    }

    /** 悬浮窗尺寸:横竖屏统一竖版单栏卡片(横屏两栏左栏太空,已废弃)。 */
    private int overlayWidth() {
        DisplayMetrics dm = getResources().getDisplayMetrics();
        float d = dm.density;
        if (screenW <= 0) {
            updateScreenSize();
        }
        int want = (int) (340 * d * overlayScale() / 100f);
        return Math.min(want, (int) (screenW * 0.8));
    }

    private int overlayHeight() {
        DisplayMetrics dm = getResources().getDisplayMetrics();
        float d = dm.density;
        if (screenH <= 0) {
            updateScreenSize();
        }
        // 已经没有顶部控制条,窗口高度就是卡片区,跟着缩放比例变。
        // 优先用页面实测的卡片高度(JS 上报,已除回缩放),没报到前用 215 兜底(适配 2×3 紧凑卡)。
        float content = cardH > 0 ? cardH : 215f;
        int want = (int) (content * overlayScale() / 100f * d);
        return Math.min(want, (int) (screenH * 0.75));
    }

    /** 窗口变小后内容也要等比缩放,否则卡片会被裁掉。 */
    private void applyOverlayScale() {
        if (overlayWeb == null) {
            return;
        }
        float z = overlayScale() / 100f;
        // --ov-zoom 给页面把 100vh 换算回真实视口高度(body 的 zoom 会把 vh 再缩一次,见 meteor.css)
        overlayWeb.evaluateJavascript(
                "document.documentElement.style.setProperty('--ov-zoom','" + z + "');"
                        + "document.body.style.zoom='" + z + "'", null);
    }

    /** 悬浮窗卡片透明度:控制条已去掉,固定用最透的一档(40% 不透明)。 */
    private static final int OVERLAY_ALPHA = 40;

    /**
     * 把卡片的矩形按视口比例报给原生(页面渲染完由 onPageFinished 注入)。
     * 卡片高度会随战斗状态变、缩放也会改变它,所以每 300ms 采一次,值变了才回调。
     */
    private static final String CARD_RECT_JS =
            "(function(){var last='';function report(){"
            + "var el=document.querySelector('.meteor-pip-only .meteor-card')"
            + "||document.querySelector('.meteor-pip-only .meteor-wait');"
            + "if(!el)return;"
            + "var r=el.getBoundingClientRect(),"
            + "vw=window.innerWidth||1,vh=window.innerHeight||1;"
            + "var l=r.left/vw,t=r.top/vh,rr=r.right/vw,b=r.bottom/vh;"
            + "var z=parseFloat(document.body.style.zoom)||1;"
            + "try{EmoNative.setCardHeight(r.bottom/z+6);}catch(e){}"
            + "var s=[l,t,rr,b].map(function(x){return x.toFixed(3);}).join(',');"
            + "if(s===last)return;last=s;"
            + "try{EmoNative.setCardRect(l,t,rr,b);}catch(e){}}"
            + "setInterval(report,300);report();})();";

    /** 手指是否落在卡片上;还没拿到卡片位置时按旧行为处理(整窗可拖)。 */
    private boolean overlayHitCard(MotionEvent e) {
        View v = overlayView;
        if (!cardRectKnown || v == null || v.getWidth() <= 0 || v.getHeight() <= 0) {
            return true;
        }
        float fx = e.getX() / v.getWidth();
        float fy = e.getY() / v.getHeight();
        return fx >= cardL && fx <= cardR && fy >= cardT && fy <= cardB;
    }

    private void applyOverlayAlpha(int percent) {
        if (overlayWeb == null) {
            return;
        }
        overlayWeb.evaluateJavascript(
                "document.documentElement.style.setProperty('--ov-alpha','" + (percent / 100f) + "')", null);
    }

    private boolean isOverlayLocked() {
        return getSharedPreferences("emoding", MODE_PRIVATE).getBoolean("overlay_locked", true);
    }

    private void setOverlayLockState(boolean locked) {
        getSharedPreferences("emoding", MODE_PRIVATE).edit().putBoolean("overlay_locked", locked).apply();
        applyOverlayTouchable();
        CoreService.updateOverlayState(this, overlayView != null, locked);
    }

    private void applyOverlayTouchable() {
        if (overlayView == null || overlayParams == null) {
            return;
        }
        boolean locked = isOverlayLocked();
        if (locked) {
            overlayParams.flags |= WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE;
            overlayDragging = false;
            overlayPinching = false;
        } else {
            overlayParams.flags &= ~WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE;
        }
        try {
            overlayWm.updateViewLayout(overlayView, overlayParams);
        } catch (Exception ignored) {
        }
        if (overlayWeb != null) {
            overlayWeb.evaluateJavascript(
                    "document.documentElement.classList.toggle('overlay-unlocked'," + (!locked) + ")", null);
        }
    }

    private void saveOverlayPos() {
        if (overlayParams == null) {
            return;
        }
        getSharedPreferences("emoding", MODE_PRIVATE).edit()
                .putInt("overlay_x", overlayParams.x)
                .putInt("overlay_y", overlayParams.y)
                .apply();
    }

    private void placeOverlay() {
        DisplayMetrics dm = getResources().getDisplayMetrics();
        float d = dm.density;
        android.content.SharedPreferences sp = getSharedPreferences("emoding", MODE_PRIVATE);
        int savedX = sp.getInt("overlay_x", -1);
        int savedY = sp.getInt("overlay_y", -1);
        if (savedX >= 0 && savedY >= 0) {
            overlayParams.x = savedX;
            overlayParams.y = savedY;
            clampOverlayPos();
            return;
        }
        // 用 END 贴右边,避免横屏时带上左侧挖孔的 inset 偏移。
        // END 下 x 正值向左偏移,所以要留右边距得用正数。
        overlayParams.x = (int) (12 * d);
        overlayParams.y = (int) (16 * d);
    }

    /** 拖到屏幕外就拉回来,避免整个窗口丢失。 */
    private void clampOverlayPos() {
        DisplayMetrics dm = getResources().getDisplayMetrics();
        float d = dm.density;
        if (screenW <= 0 || screenH <= 0) {
            updateScreenSize();
        }
        // END 重力:0 是最右边,-x 会跑出屏幕;上限是窗口贴左边。
        int maxX = Math.max(0, screenW - overlayParams.width);
        overlayParams.x = Math.min(maxX, Math.max(0, overlayParams.x));
        // 窗口坐标从状态栏下面算起,所以底部要留出状态栏高度。
        int maxY = Math.max(0, screenH - overlayParams.height - (int) (40 * d));
        overlayParams.y = Math.min(maxY, Math.max(0, overlayParams.y));
    }

    private void applyOverlaySize() {
        if (overlayView == null) {
            return;
        }
        overlayParams.width = overlayWidth();
        overlayParams.height = overlayHeight();
        // 保留用户拖到的位置,只做越界修正(旋转后窗口变大可能超出屏幕)。
        clampOverlayPos();
        try {
            overlayWm.updateViewLayout(overlayView, overlayParams);
        } catch (Exception ignored) {
        }
    }

    /** 两指间距(用视口坐标算,窗口移动不影响距离)。 */
    private static float pointerSpan(MotionEvent e) {
        if (e.getPointerCount() < 2) {
            return 0;
        }
        float dx = e.getX(0) - e.getX(1);
        float dy = e.getY(0) - e.getY(1);
        return (float) Math.hypot(dx, dy);
    }

    /** 捏合结束:把临时缩放落盘,并按新尺寸重排一次。 */
    private void endOverlayPinch() {
        if (pinchScale > 0) {
            int s = overlayScale();
            getSharedPreferences("emoding", MODE_PRIVATE).edit().putInt("overlay_scale", s).apply();
            pinchScale = 0;
            applyOverlaySize();
            applyOverlayScale();
            saveOverlayPos();
        }
        overlayPinching = false;
        pinchStartSpan = 0;
    }

    /** 捏合过程中把缩放推给页面(节流,免得每个 move 都排队一次 JS)。 */
    private void pushOverlayZoom() {
        long now = System.currentTimeMillis();
        if (now - overlayZoomAt < 40) {
            return;
        }
        overlayZoomAt = now;
        applyOverlayScale();
    }

    private void showOverlay() {
        if (overlayView == null) {
            overlayWm = (WindowManager) getApplicationContext().getSystemService(WINDOW_SERVICE);
            overlayRotation = currentRotation();
            updateScreenSize();

            overlayWeb = new WebView(this);
            overlayWeb.setBackgroundColor(Color.TRANSPARENT);
            WebSettings ws = overlayWeb.getSettings();
            ws.setJavaScriptEnabled(true);
            ws.setDomStorageEnabled(true);
            ws.setDatabaseEnabled(true);
            ws.setCacheMode(WebSettings.LOAD_NO_CACHE);
            ws.setMixedContentMode(WebSettings.MIXED_CONTENT_ALWAYS_ALLOW);
            WebView.setWebContentsDebuggingEnabled(true);
            overlayWeb.addJavascriptInterface(new NativeBridge(), "EmoNative");
            overlayWeb.setWebViewClient(new WebViewClient() {
                @Override
                public void onPageFinished(WebView v, String url) {
                    // 悬浮窗里只渲染紧凑卡片,页面其余部分透明。
                    v.evaluateJavascript("window.dispatchEvent(new Event('emoding:pip'))", null);
                    applyOverlayAlpha(OVERLAY_ALPHA);
                    applyOverlayScale();
                    v.evaluateJavascript(CARD_RECT_JS, null);
                    v.evaluateJavascript(
                            "document.documentElement.classList.toggle('overlay-unlocked'," + (!isOverlayLocked()) + ")",
                            null);
                }
            });
            overlayView = overlayWeb;
            int flags = WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE
                    | WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL;
            if (isOverlayLocked()) {
                flags |= WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE;
            }
            overlayParams = new WindowManager.LayoutParams(
                    overlayWidth(), overlayHeight(),
                    Build.VERSION.SDK_INT >= 26
                            ? WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY
                            : WindowManager.LayoutParams.TYPE_PHONE,
                    flags,
                    PixelFormat.TRANSLUCENT);
            overlayParams.gravity = Gravity.TOP | Gravity.END;
            // 窗口本身保持不透明:低于 0.8 的窗口 alpha 在系统里会被当成「可穿透」,触摸会被拦掉。
            // 半透明交给页面卡片自己的背景色(--ov-alpha)。
            placeOverlay();

            // 卡片本身就能操作:单指拖动窗口、双指捏合缩放,不用抓顶部横条。
            // 卡片没有可点击内容,所以这里把触摸事件全部吃掉,不交给 WebView 自己处理。
            overlayWeb.setOnTouchListener((v, e) -> {
                switch (e.getActionMasked()) {
                    case MotionEvent.ACTION_DOWN:
                        // 只有按在卡片上才拖动;按在卡片外的透明区域不吃手势。
                        if (!overlayHitCard(e)) {
                            overlayDragging = false;
                            overlayPinching = false;
                            return true;
                        }
                        // 按下时先同步一次屏幕尺寸，避免刚旋转完在 800ms ticker 触发前拖动仍用旧宽高。
                        int rot = currentRotation();
                        if (rot != overlayRotation) {
                            overlayRotation = rot;
                        }
                        updateScreenSize();
                        overlayDragging = true;
                        overlayPinching = false;
                        pinchStartSpan = 0;
                        dragTouchX = (int) e.getRawX();
                        dragTouchY = (int) e.getRawY();
                        dragWinX = overlayParams.x;
                        dragWinY = overlayParams.y;
                        return true;
                    case MotionEvent.ACTION_POINTER_DOWN:
                        if (e.getPointerCount() >= 2) {
                            overlayDragging = false;
                            overlayPinching = true;
                            pinchStartSpan = pointerSpan(e);
                            pinchStartScale = overlayScale();
                        }
                        return true;
                    case MotionEvent.ACTION_MOVE:
                        if (overlayPinching && e.getPointerCount() >= 2 && pinchStartSpan > 0) {
                            pinchScale = Math.min(180f, Math.max(60f,
                                    pinchStartScale * pointerSpan(e) / pinchStartSpan));
                            applyOverlaySize();
                            pushOverlayZoom();
                            return true;
                        }
                        if (overlayDragging) {
                            // 只记最新手指位置,窗口搬到下一帧再做(一次触摸可能来好几个 move)。
                            pendingRawX = e.getRawX();
                            pendingRawY = e.getRawY();
                            if (!overlayMovePosted) {
                                overlayMovePosted = true;
                                android.view.Choreographer.getInstance().postFrameCallback(overlayFrameCb);
                            }
                        }
                        return true;
                    case MotionEvent.ACTION_POINTER_UP:
                        if (overlayPinching) {
                            endOverlayPinch();
                            // 还剩一根手指:以它为新的拖动起点,免得窗口跳一下。
                            int remain = e.getActionIndex() == 0 ? 1 : 0;
                            dragTouchX = (int) (e.getRawX() + e.getX(remain) - e.getX(0));
                            dragTouchY = (int) (e.getRawY() + e.getY(remain) - e.getY(0));
                            dragWinX = overlayParams.x;
                            dragWinY = overlayParams.y;
                            overlayDragging = true;
                        }
                        return true;
                    case MotionEvent.ACTION_UP:
                    case MotionEvent.ACTION_CANCEL:
                        if (overlayPinching) {
                            endOverlayPinch();
                        }
                        if (overlayDragging) {
                            // 松手时补上这一帧还没搬的位置,避免停手后窗口还差一小截。
                            pendingRawX = e.getRawX();
                            pendingRawY = e.getRawY();
                            overlayMoveTask.run();
                            saveOverlayPos();
                        }
                        overlayDragging = false;
                        overlayPinching = false;
                        return true;
                    default:
                        return true;
                }
            });

            overlayWm.addView(overlayView, overlayParams);
            overlayWeb.loadUrl(URL + "/?overlay=1#/meteor");
            overlayTicker.run();
            CoreService.setOverlayLockToggler(() -> runOnUiThread(() -> setOverlayLockState(!isOverlayLocked())));
            CoreService.updateOverlayState(this, true, isOverlayLocked());
            return;
        }
        overlayView.setVisibility(View.VISIBLE);
        CoreService.updateOverlayState(this, true, isOverlayLocked());
    }

    private void hideOverlay() {
        overlayHandler.removeCallbacks(overlayTicker);
        CoreService.setOverlayLockToggler(null);
        CoreService.updateOverlayState(this, false, isOverlayLocked());
        if (overlayView != null) {
            try {
                overlayWm.removeView(overlayView);
            } catch (Exception ignored) {
            }
            overlayView = null;
        }
        if (overlayWeb != null) {
            overlayWeb.destroy();
            overlayWeb = null;
        }
    }

    /** 核心启动比 WebView 快时不稳，首次加载失败后隔 800ms 重试。 */
    private void scheduleReload() {
        if (reloadScheduled) {
            return;
        }
        reloadScheduled = true;
        webView.postDelayed(() -> {
            reloadScheduled = false;
            webView.loadUrl(URL);
        }, 800);
    }

    /** 后台保活：仅首次启动时引导一次，避免每次打开都弹系统对话框。 */
    private void requestIgnoreBatteryOptimizations() {
        if (Build.VERSION.SDK_INT < 23) {
            return;
        }
        if (getSharedPreferences("emoding", MODE_PRIVATE).getBoolean("battery_asked", false)) {
            return;
        }
        getSharedPreferences("emoding", MODE_PRIVATE).edit().putBoolean("battery_asked", true).apply();
        try {
            Intent i = new Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS);
            i.setData(Uri.parse("package:" + getPackageName()));
            startActivity(i);
        } catch (Exception ignored) {
        }
    }

    @Override
    public void onBackPressed() {
        if (webView != null && webView.canGoBack()) {
            webView.goBack();
        } else {
            moveTaskToBack(true);
        }
    }

    @Override
    protected void onDestroy() {
        hideOverlay();
        if (webView != null) {
            webView.destroy();
            webView = null;
        }
        super.onDestroy();
    }
}

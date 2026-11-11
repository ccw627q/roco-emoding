package com.emoding.app;

import android.Manifest;
import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.graphics.Color;
import android.graphics.PixelFormat;
import android.net.ConnectivityManager;
import android.net.LinkProperties;
import android.net.Network;
import android.net.Uri;
import android.net.VpnService;
import android.os.Build;
import android.os.Bundle;
import android.provider.Settings;
import android.util.DisplayMetrics;
import android.view.Gravity;
import android.view.Surface;
import android.view.View;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.webkit.JavascriptInterface;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.LinearLayout;
import android.widget.SeekBar;
import android.widget.TextView;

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
            String ip = lanIPv4();
            return ip.isEmpty() ? raw : ip + ":" + port;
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

    /** 当前屏幕旋转;Activity.getDisplay() 要到 API 30 才有。 */
    @SuppressWarnings("deprecation")
    private int currentRotation() {
        if (Build.VERSION.SDK_INT >= 30) {
            return getDisplay().getRotation();
        }
        return getWindowManager().getDefaultDisplay().getRotation();
    }

    private boolean landscapeNow() {
        int r = currentRotation();
        return r == Surface.ROTATION_90 || r == Surface.ROTATION_270;
    }

    /** 悬浮窗缩放(百分比),顶部「－/＋」调整。 */
    private int overlayScale() {
        return Math.min(180, Math.max(60,
                getSharedPreferences("emoding", MODE_PRIVATE).getInt("overlay_scale", 100)));
    }

    /** 悬浮窗尺寸:竖屏窄长给卡片,横屏(游戏)给宽矮两栏。 */
    private int overlayWidth() {
        DisplayMetrics dm = getResources().getDisplayMetrics();
        float d = dm.density;
        int want = (int) ((landscapeNow() ? 460 : 300) * d * overlayScale() / 100f);
        return Math.min(want, (int) (dm.widthPixels * (landscapeNow() ? 0.62 : 0.8)));
    }

    private int overlayHeight() {
        DisplayMetrics dm = getResources().getDisplayMetrics();
        float d = dm.density;
        // 控制条高度不跟着缩放,只有卡片区(WebView)按比例变:否则小尺寸时卡片会被裁掉。
        int content = landscapeNow() ? 160 : 315;
        int want = (int) ((30 + content * overlayScale() / 100f) * d);
        return Math.min(want, (int) (dm.heightPixels * 0.75));
    }

    private void setOverlayScale(int delta) {
        int s = Math.min(180, Math.max(60, overlayScale() + delta));
        getSharedPreferences("emoding", MODE_PRIVATE).edit().putInt("overlay_scale", s).apply();
        applyOverlayScale();
        applyOverlaySize();
    }

    /** 窗口变小后内容也要等比缩放,否则卡片会被裁掉。 */
    private void applyOverlayScale() {
        if (overlayWeb == null) {
            return;
        }
        overlayWeb.evaluateJavascript(
                "document.body.style.zoom='" + (overlayScale() / 100f) + "'", null);
    }

    private int overlayAlpha() {
        return Math.min(100, Math.max(40,
                getSharedPreferences("emoding", MODE_PRIVATE).getInt("overlay_alpha", 85)));
    }

    private void applyOverlayAlpha(int percent) {
        if (overlayWeb == null) {
            return;
        }
        overlayWeb.evaluateJavascript(
                "document.documentElement.style.setProperty('--ov-alpha','" + (percent / 100f) + "')", null);
    }

    private void placeOverlay() {
        DisplayMetrics dm = getResources().getDisplayMetrics();
        float d = dm.density;
        // 用 END 贴右边,避免横屏时带上左侧挖孔的 inset 偏移。
        // END 下 x 正值向左偏移,所以要留右边距得用正数。
        overlayParams.x = (int) (12 * d);
        overlayParams.y = (int) (16 * d);
    }

    /** 拖到屏幕外就拉回来,避免整个窗口丢失。 */
    private void clampOverlayPos() {
        DisplayMetrics dm = getResources().getDisplayMetrics();
        float d = dm.density;
        // END 重力:0 是最右边,-x 会跑出屏幕;上限是窗口贴左边。
        int maxX = Math.max(0, dm.widthPixels - overlayParams.width);
        overlayParams.x = Math.min(maxX, Math.max(0, overlayParams.x));
        // 窗口坐标从状态栏下面算起,所以底部要留出状态栏高度。
        int maxY = Math.max(0, dm.heightPixels - overlayParams.height - (int) (40 * d));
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

    private void showOverlay() {
        if (overlayView == null) {
            float d = getResources().getDisplayMetrics().density;
            overlayWm = (WindowManager) getApplicationContext().getSystemService(WINDOW_SERVICE);
            overlayRotation = currentRotation();

            LinearLayout root = new LinearLayout(this);
            root.setOrientation(LinearLayout.VERTICAL);
            root.setBackgroundColor(Color.TRANSPARENT);

            // 顶部控制条:左侧抓手拖动,中间透明度,右侧关闭。
            LinearLayout bar = new LinearLayout(this);
            bar.setOrientation(LinearLayout.HORIZONTAL);
            bar.setGravity(Gravity.CENTER_VERTICAL);
            bar.setBackgroundColor(0xF012161C);
            bar.setPadding((int) (6 * d), 0, (int) (4 * d), 0);

            TextView grip = new TextView(this);
            grip.setText("⠿");
            grip.setTextSize(18);
            grip.setTextColor(0xFFB9C2CC);
            grip.setGravity(Gravity.CENTER);
            grip.setPadding((int) (10 * d), 0, (int) (10 * d), 0);
            bar.addView(grip, new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.MATCH_PARENT));

            SeekBar alpha = new SeekBar(this);
            alpha.setMax(60);
            alpha.setProgress(overlayAlpha() - 40);
            alpha.setPadding(0, 0, 0, 0);
            bar.addView(alpha, new LinearLayout.LayoutParams(0, (int) (28 * d), 1f));

            TextView close = new TextView(this);
            close.setText("✕");
            close.setTextSize(16);
            close.setTextColor(0xFFB9C2CC);
            close.setGravity(Gravity.CENTER);
            close.setPadding((int) (10 * d), 0, (int) (8 * d), 0);
            // 缩放按钮:窗口整体放大/缩小(步长 20%),记在 prefs 里。
            TextView shrink = new TextView(this);
            shrink.setText("−");
            shrink.setTextSize(16);
            shrink.setTextColor(0xFFB9C2CC);
            shrink.setGravity(Gravity.CENTER);
            shrink.setPadding((int) (8 * d), 0, (int) (8 * d), 0);
            bar.addView(shrink, new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.MATCH_PARENT));

            TextView enlarge = new TextView(this);
            enlarge.setText("+");
            enlarge.setTextSize(16);
            enlarge.setTextColor(0xFFB9C2CC);
            enlarge.setGravity(Gravity.CENTER);
            enlarge.setPadding((int) (8 * d), 0, (int) (8 * d), 0);
            bar.addView(enlarge, new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.MATCH_PARENT));

            bar.addView(close, new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.MATCH_PARENT));

            root.addView(bar, new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.MATCH_PARENT, (int) (30 * d)));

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
                    applyOverlayAlpha(overlayAlpha());
                    applyOverlayScale();
                }
            });
            root.addView(overlayWeb, new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.MATCH_PARENT, 0, 1f));

            overlayView = root;
            overlayParams = new WindowManager.LayoutParams(
                    overlayWidth(), overlayHeight(),
                    Build.VERSION.SDK_INT >= 26
                            ? WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY
                            : WindowManager.LayoutParams.TYPE_PHONE,
                    WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE
                            | WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL,
                    PixelFormat.TRANSLUCENT);
            overlayParams.gravity = Gravity.TOP | Gravity.END;
            // 窗口本身保持不透明:低于 0.8 的窗口 alpha 在系统里会被当成「可穿透」,触摸会被拦掉。
            // 半透明交给页面卡片自己的背景色(--ov-alpha)。
            placeOverlay();

            grip.setOnTouchListener((v, e) -> {
                switch (e.getActionMasked()) {
                    case android.view.MotionEvent.ACTION_DOWN:
                        dragTouchX = (int) e.getRawX();
                        dragTouchY = (int) e.getRawY();
                        dragWinX = overlayParams.x;
                        dragWinY = overlayParams.y;
                        return true;
                    case android.view.MotionEvent.ACTION_MOVE:
                        // END 重力下 x 是「距右边距离」,方向与手指相反,所以要减。
                        overlayParams.x = dragWinX - ((int) e.getRawX() - dragTouchX);
                        overlayParams.y = dragWinY + (int) e.getRawY() - dragTouchY;
                        clampOverlayPos();
                        try {
                            overlayWm.updateViewLayout(overlayView, overlayParams);
                        } catch (Exception ignored) {
                        }
                        return true;
                    default:
                        return false;
                }
            });

            close.setOnClickListener(v -> hideOverlay());
            shrink.setOnClickListener(v -> setOverlayScale(-20));
            enlarge.setOnClickListener(v -> setOverlayScale(20));
            alpha.setOnSeekBarChangeListener(new SeekBar.OnSeekBarChangeListener() {
                @Override
                public void onProgressChanged(SeekBar sb, int progress, boolean fromUser) {
                    if (!fromUser) {
                        return;
                    }
                    int pct = progress + 40;
                    applyOverlayAlpha(pct);
                    getSharedPreferences("emoding", MODE_PRIVATE).edit()
                            .putInt("overlay_alpha", pct).apply();
                }

                @Override
                public void onStartTrackingTouch(SeekBar sb) {
                }

                @Override
                public void onStopTrackingTouch(SeekBar sb) {
                }
            });

            overlayWm.addView(overlayView, overlayParams);
            overlayWeb.loadUrl(URL + "/?overlay=1#/meteor");
            overlayTicker.run();
            return;
        }
        overlayView.setVisibility(View.VISIBLE);
    }

    private void hideOverlay() {
        overlayHandler.removeCallbacks(overlayTicker);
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

package com.emoding.app;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.os.Build;
import android.os.IBinder;
import android.util.Log;

import com.emoding.mobile.Mobile;

import java.io.File;

/**
 * 核心服务：Go 核心（Web 服务 + 数据库 + 抓包解析）常驻主进程，带前台通知保活。
 *
 * TUN 生命周期在 :vpn 进程（EmoVpnService）里，关掉 VPN 只会让那个进程退出，
 * 本服务与 Web 界面不受影响，所以页面上可以随时开关 VPN。
 */
public class CoreService extends Service {
    private static final String TAG = "EmoCore";
    private static final String CHANNEL_ID = "emoding_vpn";
    private static final int NOTI_ID = 1001;
    private static final int HTTP_PORT = 4939;
    public static final String ACTION_TOGGLE_OVERLAY_LOCK = "com.emoding.app.TOGGLE_OVERLAY_LOCK";

    private static volatile CoreService instance;
    private static volatile Runnable overlayLockToggler;
    private static volatile boolean overlayShown;
    private static volatile boolean overlayLocked = true;

    public static void setOverlayLockToggler(Runnable toggler) {
        overlayLockToggler = toggler;
    }

    /** 悬浮窗开关或锁定状态变化时刷新常驻通知，方便下拉通知栏一键切换穿透/拖动。 */
    public static void updateOverlayState(Context ctx, boolean shown, boolean locked) {
        overlayShown = shown;
        overlayLocked = locked;
        CoreService svc = instance;
        if (svc != null) {
            NotificationManager nm = (NotificationManager) svc.getSystemService(NOTIFICATION_SERVICE);
            if (nm != null) {
                nm.notify(NOTI_ID, svc.buildNotification());
            }
        }
    }

    public static boolean isVpnRunning() {
        return TunnelClient.isOn();
    }

    /** 启动核心（可重复调用）。会阻塞到核心就绪，调用方负责放到后台线程。 */
    public static synchronized void startCore(Context ctx) {
        if (ctx == null) {
            return;
        }
        try {
            Mobile.touch();
            if (!Mobile.running()) {
                File dir = ctx.getFilesDir();
                // 监听全网卡:是否真的允许局域网访问由下面的 setAllowLAN 决定(默认只放行本机)。
                Mobile.start(
                        "0.0.0.0:" + HTTP_PORT,
                        new File(dir, "emoding.db").getAbsolutePath(),
                        new File(dir, "emoding.log").getAbsolutePath());
                Log.i(TAG, "核心已就绪: " + Mobile.version());
            }
            // 页面顶栏的「局域」开关存在偏好里,进程重启后要重新推给 Go 侧。
            Mobile.setAllowLAN(ctx.getSharedPreferences("emoding", Context.MODE_PRIVATE)
                    .getBoolean("http_lan", false));
            // B 设备(iPhone 上的 QX 等)把游戏流量转到本机解析;监听热点网段即可。
            String socks = Mobile.startSocks5("0.0.0.0:1080");
            Log.i(TAG, "SOCKS5 入口: " + socks);
        } catch (Throwable t) {
            Log.e(TAG, "核心启动失败", t);
        }
    }

    @Override
    public void onCreate() {
        super.onCreate();
        instance = this;
        if (Build.VERSION.SDK_INT >= 26) {
            NotificationChannel ch = new NotificationChannel(
                    CHANNEL_ID, "抓包服务", NotificationManager.IMPORTANCE_LOW);
            ch.setShowBadge(false);
            NotificationManager nm = getSystemService(NotificationManager.class);
            if (nm != null) {
                nm.createNotificationChannel(ch);
            }
        }
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        if (intent != null && ACTION_TOGGLE_OVERLAY_LOCK.equals(intent.getAction())) {
            Runnable r = overlayLockToggler;
            if (r != null) {
                r.run();
            }
            return START_STICKY;
        }
        startForeground(NOTI_ID, buildNotification());
        new Thread(() -> startCore(this), "emoding-core").start();
        return START_STICKY;
    }

    @SuppressWarnings("deprecation")
    private Notification buildNotification() {
        Intent open = new Intent(this, MainActivity.class);
        PendingIntent pi = PendingIntent.getActivity(
                this, 0, open, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
        Notification.Builder nb = Build.VERSION.SDK_INT >= 26
                ? new Notification.Builder(this, CHANNEL_ID)
                : new Notification.Builder(this);
        String text = overlayShown
                ? (overlayLocked ? "悬浮窗已锁定穿透（不挡游戏点击）" : "悬浮窗已解锁（可拖动/双指缩放）")
                : "抓包与数据服务运行中";
        nb.setContentTitle("恶魔叮")
                .setContentText(text)
                .setSmallIcon(R.drawable.ic_stat_emoding)
                .setContentIntent(pi)
                .setOngoing(true);
        if (overlayShown) {
            Intent toggle = new Intent(this, CoreService.class);
            toggle.setAction(ACTION_TOGGLE_OVERLAY_LOCK);
            PendingIntent togglePi = PendingIntent.getService(
                    this, 1, toggle, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
            String label = overlayLocked ? "解锁拖动" : "锁定穿透";
            nb.addAction(0, label, togglePi);
        }
        return nb.build();
    }

    @Override
    public void onDestroy() {
        Log.i(TAG, "onDestroy");
        instance = null;
        try {
            Mobile.stopVPN();
        } catch (Throwable ignored) {
        }
        stopForeground(true);
        super.onDestroy();
    }
}

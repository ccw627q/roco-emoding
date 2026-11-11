package com.emoding.app;

import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.ServiceConnection;
import android.os.IBinder;
import android.os.ParcelFileDescriptor;
import android.os.RemoteException;
import android.util.Log;

import com.emoding.mobile.Mobile;

/**
 * 主进程侧的隧道客户端：绑定 :vpn 进程的 EmoVpnService，拿到 TUN fd 后交给 Go 转发。
 *
 * 状态跟着用户意图走（wanted）：:vpn 进程被结束后系统可能立刻把服务重新拉起，
 * 重连时只有 wanted 为 true 才会重新建隧道，避免刚关掉又自动开回来。
 */
public final class TunnelClient {
    private static final String TAG = "EmoTunnel";

    private static final ServiceConnection CONN = new ServiceConnection() {
        @Override
        public void onServiceConnected(ComponentName name, IBinder service) {
            Log.i(TAG, "隧道服务已连接, wanted=" + wanted);
            tunnel = IVpnTunnel.Stub.asInterface(service);
            if (wanted) {
                requestTunnel();
            }
        }

        @Override
        public void onServiceDisconnected(ComponentName name) {
            Log.i(TAG, "隧道服务断开");
            tunnel = null;
            on = false;
        }
    };

    private static final IVpnTunnelCallback CB = new IVpnTunnelCallback.Stub() {
        @Override
        public void onTun(ParcelFileDescriptor pfd, int mtu) {
            Log.i(TAG, "收到 TUN fd=" + pfd.getFd() + " mtu=" + mtu);
            releaseTun();
            tun = pfd;
            on = true;
            final Context ctx = app;
            new Thread(() -> {
                try {
                    CoreService.startCore(ctx);
                    Mobile.startVPN(pfd.getFd(), mtu);
                    Log.i(TAG, "VPN 转发开启");
                } catch (Throwable t) {
                    Log.e(TAG, "接管 TUN 失败", t);
                    on = false;
                }
            }, "emoding-tun").start();
        }

        @Override
        public void onError(String msg) {
            Log.e(TAG, "隧道建立失败: " + msg);
            on = false;
        }
    };

    private static Context app;
    private static IVpnTunnel tunnel;
    private static ParcelFileDescriptor tun;
    private static boolean wanted;
    private static volatile boolean on;

    private TunnelClient() {
    }

    public static boolean isOn() {
        return on;
    }

    /** 打开/关闭 VPN。系统授权（VpnService.prepare）由调用方负责。 */
    public static synchronized void setOn(Context ctx, boolean enable) {
        app = ctx.getApplicationContext();
        if (enable) {
            wanted = true;
            if (tunnel == null) {
                app.bindService(new Intent(app, EmoVpnService.class), CONN, Context.BIND_AUTO_CREATE);
            } else {
                requestTunnel();
            }
            return;
        }

        wanted = false;
        on = false;
        IVpnTunnel t = tunnel;
        tunnel = null;
        if (t != null) {
            Log.i(TAG, "请求结束隧道", new Throwable("stop"));
            try {
                t.stop();
            } catch (RemoteException e) {
                Log.w(TAG, "stop 失败", e);
            }
        }
        releaseTun();
        // netstack 关闭可能阻塞，放后台；核心与页面继续可用。
        new Thread(() -> {
            try {
                Mobile.stopVPN();
                Log.i(TAG, "netstack 已关闭");
            } catch (Throwable e) {
                Log.w(TAG, "netstack 关闭失败", e);
            }
        }, "emoding-stopvpn").start();
    }

    private static void requestTunnel() {
        try {
            tunnel.start(CB);
        } catch (RemoteException e) {
            Log.w(TAG, "start 失败", e);
            tunnel = null;
        }
    }

    private static void releaseTun() {
        ParcelFileDescriptor old = tun;
        tun = null;
        if (old != null) {
            try {
                Log.i(TAG, "释放 TUN PFD fd=" + old.getFd());
                old.close();
            } catch (Exception e) {
                Log.w(TAG, "释放 TUN PFD 失败", e);
            }
        }
    }
}

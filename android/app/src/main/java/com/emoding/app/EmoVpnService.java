package com.emoding.app;

import android.content.Intent;
import android.net.VpnService;
import android.os.IBinder;
import android.os.ParcelFileDescriptor;
import android.os.Process;
import android.os.RemoteException;
import android.util.Log;

/**
 * TUN 隧道服务，运行在独立进程 :vpn 中，只负责建立 TUN 并把 fd 交给主进程。
 *
 * 为什么单独开进程：系统会一直 bound 着 VpnService，stopService/stopSelf 都无法让它退出；
 * 实测 HyperOS 关闭 establish() 给出的 ParcelFileDescriptor 之后，VPN 网络与路由也不会被拆除。
 * 可靠的做法是让持有 TUN 的进程退出，但核心（Web 服务 + 抓包解析）必须继续活着，
 * 所以核心在主进程的 CoreService 里，这里只留最薄的一层，随时可以死。
 */
public class EmoVpnService extends VpnService {
    private static final String TAG = "EmoVpnTunnel";
    private static final String GAME_PACKAGE = "com.tencent.nrc";
    private static final int MTU = 1500;

    private final IVpnTunnel.Stub binder = new IVpnTunnel.Stub() {
        @Override
        public void start(IVpnTunnelCallback cb) {
            try {
                // 核心进程一旦退出（被清理/崩溃），这边也跟着退出，避免 VPN 留着没人转发导致整机断网。
                cb.asBinder().linkToDeath(() -> {
                    Log.i(TAG, "核心进程已退出，结束隧道进程");
                    Process.killProcess(Process.myPid());
                }, 0);
                establishAndHandoff(cb);
            } catch (Throwable t) {
                Log.e(TAG, "建立 TUN 失败", t);
                try {
                    cb.onError(String.valueOf(t.getMessage()));
                } catch (Exception ignored) {
                }
            }
        }

        @Override
        public void stop() {
            // 进程退出后系统才会拆除 VPN 网络与路由，主进程的页面与核心不受影响。
            Log.i(TAG, "结束隧道进程");
            new Thread(() -> Process.killProcess(Process.myPid()), "emoding-tunnel-exit").start();
        }
    };

    /** 交出去之后本进程不再使用，但要留着引用，避免过早释放 fd。 */
    private ParcelFileDescriptor tun;

    @Override
    public IBinder onBind(Intent intent) {
        // 系统用 android.net.VpnService 这个 action 绑定，必须交回父类实现。
        if (intent != null && VpnService.SERVICE_INTERFACE.equals(intent.getAction())) {
            return super.onBind(intent);
        }
        return binder;
    }

    private void establishAndHandoff(IVpnTunnelCallback cb) throws RemoteException {
        if (tun != null) {
            Log.i(TAG, "TUN 已存在，直接复用");
            cb.onTun(tun, MTU);
            return;
        }
        VpnService.Builder b = new VpnService.Builder();
        b.setSession("恶魔叮");
        b.setMtu(MTU);
        b.addAddress("10.8.0.2", 32);
        b.addRoute("0.0.0.0", 0);
        b.addDnsServer("223.5.5.5");
        b.addDnsServer("119.29.29.29");
        // 优先仅接管游戏包名（分应用代理），避免整机其他 App 流量都走用户态 netstack 导致发热耗电。
        // addAllowedApplication 与 addDisallowedApplication 互斥；仅当未安装游戏包名时回退全局并排除自身。
        boolean scoped = false;
        try {
            b.addAllowedApplication(GAME_PACKAGE);
            scoped = true;
            Log.i(TAG, "VPN 仅接管游戏: " + GAME_PACKAGE);
        } catch (Exception e) {
            Log.w(TAG, "addAllowedApplication 失败，回退全局代理: " + e.getMessage());
        }
        if (!scoped) {
            try {
                // 自己的 socket 不进 VPN：核心直接连真实服务器，无需 protect。
                b.addDisallowedApplication(getPackageName());
            } catch (Exception e) {
                Log.w(TAG, "addDisallowedApplication 失败", e);
            }
        }

        tun = b.establish();
        if (tun == null) {
            Log.e(TAG, "establish 返回 null（未授权或 VPN 已被占用）");
            cb.onError("establish 返回 null");
            return;
        }
        cb.onTun(tun, MTU);
        Log.i(TAG, "TUN 已交给核心进程");
    }
}

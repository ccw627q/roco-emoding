package com.emoding.app;

import com.emoding.app.IVpnTunnelCallback;

/**
 * 控制 :vpn 进程里的隧道服务：建立 TUN 后通过回调把 fd 交给主进程，stop 则让该进程退出。
 */
interface IVpnTunnel {
    void start(IVpnTunnelCallback cb);

    void stop();
}

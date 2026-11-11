package com.emoding.app;

import android.os.ParcelFileDescriptor;

/**
 * 隧道进程回传 TUN fd 的接口。
 */
interface IVpnTunnelCallback {
    void onTun(in ParcelFileDescriptor pfd, int mtu);

    void onError(String msg);
}

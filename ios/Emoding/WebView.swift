import SwiftUI
import WebKit

// 直接内嵌 Web 界面。页面自带顶栏与底部 tab,原生侧只负责给一块全屏画布。
struct WebView: UIViewRepresentable {
    let url: URL

    func makeUIView(context: Context) -> WKWebView {
        NSLog("EMD: webview makeUIView")
        let cfg = WKWebViewConfiguration()
        cfg.allowsInlineMediaPlayback = true
        cfg.allowsPictureInPictureMediaPlayback = true
        cfg.mediaTypesRequiringUserActionForPlayback = []

        let v = WKWebView(frame: .zero, configuration: cfg)
        v.isOpaque = false
        v.backgroundColor = .clear
        v.scrollView.backgroundColor = .clear
        v.scrollView.contentInsetAdjustmentBehavior = .never
        v.allowsBackForwardNavigationGestures = true
        v.navigationDelegate = context.coordinator
        if #available(iOS 16.4, *) {
            v.isInspectable = true // Safari 网页检查器里可调试
        }
        v.load(URLRequest(url: url))
        NSLog("EMD: webview load issued")
        return v
    }

    func updateUIView(_ uiView: WKWebView, context: Context) {}

    func makeCoordinator() -> Coordinator { Coordinator(url: url) }

    final class Coordinator: NSObject, WKNavigationDelegate {
        let url: URL
        private var retries = 0

        init(url: URL) { self.url = url }

        // Go 侧刚起服务时端口可能还没监听,连接被拒就退避重试,最多 30 次(约 9 秒)。
        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!,
                     withError error: Error) {
            NSLog("EMD: webview didFail \(error.localizedDescription)")
            guard retries < 30 else { return }
            retries += 1
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) {
                webView.load(URLRequest(url: self.url))
            }
        }

        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
            NSLog("EMD: webview didFinish")
            retries = 0
        }
    }
}

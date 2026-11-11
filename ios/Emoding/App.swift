import SwiftUI

@main
struct EmodingApp: App {
    // EMD: 是诊断标记,配合爱思实时日志过滤,定位容器内启动死在哪一步(1.0.5 临时用)。
    init() { NSLog("EMD: app init") }

    var body: some Scene {
        WindowGroup {
            RootView()
                .preferredColorScheme(.dark)
        }
    }
}

// 启动页:先起 Go 核心,成功后再把 WKWebView 挂上去(页面用 127.0.0.1:4939)。
struct RootView: View {
    @StateObject private var core = Core()

    var body: some View {
        ZStack {
            Color.black.ignoresSafeArea()
            if core.ready {
                WebView(url: core.url)
                    .ignoresSafeArea(edges: .bottom)
            } else {
                VStack(spacing: 14) {
                    ProgressView()
                    Text(core.message)
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                        .padding(.horizontal, 32)
                }
                .onAppear { core.start() }
            }
        }
    }
}

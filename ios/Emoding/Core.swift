import AVFoundation
import Combine
import Foundation
import Mobileios

// 解析核心的 Swift 外壳:起 Go 的 Web + SOCKS5,并负责进后台后不被系统挂起。
final class Core: ObservableObject {
    @Published var ready = false
    @Published var message = "正在启动解析核心…"

    let url = URL(string: "http://127.0.0.1:4939")!

    private var started = false
    private let audio = BackgroundAudio()

    // LiveContainer 会把进程名和 bundle 路径都伪装成普通 App(实测 1.0.4 的这两种检测全部失效),
    // 但它必须往子进程注入自己的 dylib,注入路径在 com.kdt.livecontainer 容器里,这个伪造不了。
    // 三个信号任一命中即算容器环境。
    static var isContainerized: Bool {
        if ProcessInfo.processInfo.processName == "LiveContainer" { return true }
        if Bundle.main.executablePath?.contains("/Documents/Applications/") == true { return true }
        // 注意: _dyld_get_image_name 返回的是非 Optional(隐式解包),不能再 if let,
        // Xcode 16 编译器会直接报错。合法下标下它不会为 nil。
        for i in 0..<_dyld_image_count() {
            let path = String(cString: _dyld_get_image_name(i))
            if path.lowercased().contains("livecontainer") { return true }
        }
        return false
    }

    func start() {
        guard !started else { return }
        started = true
        NSLog("EMD: core.start enter, containerized=\(Self.isContainerized)")

        // 游戏在前台、本 App 在后台。没有这一步,iOS 会在几十秒内把进程挂起,
        // SOCKS5 就收不到连接了。接管 audio 后台模式 + 循环播放极低幅度音频可长期保活。
        // 但实测在 LiveContainer 容器里 AVAudioEngine 一初始化进程就被杀(崩溃日志停在
        // AudioToolboxCore 那行),而容器内 App 的后台存活本来就归 LiveContainer 管,
        // 所以检测到容器就跳过音频保活。
        if !Self.isContainerized {
            audio.start()
        }

        let docs = FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0]
        let dbPath = docs.appendingPathComponent("emoding.db").path
        let logPath = docs.appendingPathComponent("emoding.log").path

        DispatchQueue.global(qos: .userInitiated).async {
            NSLog("EMD: call MobileiosStart")
            // gomobile 把 Go 的 error 返回值映射成「BOOL 返回值 + 末尾 NSError** 参数」,
            // 不是 Swift 的 throws,所以这里要自己传 &err。
            var err: NSError?
            // 1080 常被 QX / Shadowrocket 这类工具自己占用,这里用和 Web 界面相邻的 4938。
            let ok = MobileiosStart("127.0.0.1:4939", "127.0.0.1:4938", dbPath, logPath, &err)
            NSLog("EMD: MobileiosStart ok=\(ok) err=\(err?.localizedDescription ?? "-")")
            DispatchQueue.main.async {
                if ok {
                    self.ready = true
                } else {
                    self.message = "解析核心启动失败：\(err?.localizedDescription ?? "未知错误")"
                }
            }
        }
    }
}

// BackgroundAudio 用一个听不见的正弦波占住音频通道,借 audio 后台模式换取常驻。
// 自签安装不需要过 App Store 审核,所以可以用这种办法;正式上架会被拒。
final class BackgroundAudio {
    private let engine = AVAudioEngine()
    private let node = AVAudioPlayerNode()
    private var running = false

    func start() {
        guard !running else { return }
        running = true

        let session = AVAudioSession.sharedInstance()
        try? session.setCategory(.playback, mode: .default, options: [.mixWithOthers])
        try? session.setActive(true)

        guard let fmt = AVAudioFormat(standardFormatWithSampleRate: 44100, channels: 1),
              let buf = AVAudioPCMBuffer(pcmFormat: fmt, frameCapacity: 44100) else { return }
        buf.frameLength = 44100
        if let ch = buf.floatChannelData?[0] {
            for i in 0..<Int(buf.frameLength) {
                ch[i] = sinf(Float(i) * 0.1) * 1e-5
            }
        }

        engine.attach(node)
        engine.connect(node, to: engine.mainMixerNode, format: fmt)
        engine.mainMixerNode.outputVolume = 0.0001
        do {
            try engine.start()
        } catch {
            return
        }
        node.scheduleBuffer(buf, at: nil, options: .loops)
        node.play()
    }
}

# rocom-capture Windows 版使用说明

## 一、前置准备

### 1. 安装 Npcap（必须）
Windows 抓包依赖 Npcap 驱动：
- 下载地址：https://nmap.org/npcap/
- 安装时勾选 **"Install Npcap in WinPcap API-compatible Mode"**
- 安装完成后无需重启

### 2. 安装 Go（开发/编译用，仅在需要自己编译时）
- 下载 Go 1.26+ for Windows: https://go.dev/dl/
- 安装后打开命令行执行 `go version` 验证

### 3. 安装 Node.js（前端构建用，仅在修改前端时需要）
- 下载地址: https://nodejs.org/
- 验证: `node -v`

---

## 二、快速开始（已有编译好的 exe）

### 方式一：实时抓包（推荐）

1. 确认游戏和电脑在同一网络（同一路由器下）
2. 以**管理员身份**打开命令行（PowerShell 或 CMD）
3. 先查看可用网卡：
   ```cmd
   ipconfig
   ```
   找到你正在使用的网卡名称，例如 "以太网"、"WLAN"、"VMware Network Adapter VMnet8" 等。

4. 启动抓包：
   ```cmd
   rocom-capture.exe -iface "以太网" -port 8195 -addr :4939
   ```

   `-iface` 参数支持：
   - 网卡名称的一部分（不区分大小写），如 `"WLAN"`、`"以太网"`
   - 完整的 pcap 设备名，如 `\Device\NPF_{...}`

5. 打开浏览器访问：http://localhost:4939

### 方式二：离线回放 pcap 文件

如果你有抓包文件（.pcap），可以直接回放：

```cmd
rocom-capture.exe -pcap capture.pcap -addr :4939
```

---

## 三、自己编译

### 方法 1：双击运行 build-windows.bat

直接双击项目根目录下的 `build-windows.bat`，会自动构建前端（如未构建）和 Go 后端。

### 方法 2：手动编译

```cmd
cd rocom-capture-master

REM 构建前端（只需一次）
cd web
npm install
npm run build
cd ..

REM 构建 Go 二进制
set CGO_ENABLED=0
go build -trimpath -ldflags "-s -w -H windowsgui" -o rocom-capture.exe ./cmd/rocom-capture
```

---

## 四、命令行参数

| 参数 | 默认值 | 说明 |
|------|--------|------|
| `-iface` | 空 | 实时抓包网卡名（必填，开启实时模式） |
| `-pcap` | 空 | 离线 pcap 文件路径（开启回放模式） |
| `-port` | 8195 | 游戏服务器端口 |
| `-addr` | `:4939` | Web 服务监听地址 |
| `-db` | `rocom.db` | SQLite 数据库路径 |
| `-ignore-ip` | 空 | 额外忽略的 IP（逗号分隔） |
| `-tls` | 关闭 | 启用 HTTPS（自签证书） |
| `-cert` | `rocom-cert.pem` | TLS 证书路径 |
| `-key` | `rocom-key.pem` | TLS 私钥路径 |

---

## 五、网络部署方式

### 方案 A：路由器端口镜像（最稳定）
- 路由器支持端口镜像功能
- 将连接游戏设备的端口镜像到运行 rocom-capture 的电脑网卡

### 方案 B：电脑做热点（最简单）
1. Windows 开启移动热点
2. 游戏设备连接该热点
3. 抓包网卡选"本地连接"或对应的虚拟网卡

### 方案 C：虚拟机桥接 + 单臂网关
- Linux 虚拟机做网关转发
- Windows 宿主机桥接网卡抓包

---

## 六、常见问题

### Q1: 提示 "未找到任何 pcap 网卡"
A: 确认已安装 Npcap，并勾选了 WinPcap 兼容模式。安装后可能需要重启。

### Q2: 抓不到任何数据
A:
- 确认游戏正在运行且已登录
- 确认 `-iface` 指定的网卡是游戏流量经过的网卡
- 确认防火墙没有拦截
- 尝试用管理员权限运行

### Q3: 能抓到包但宠物列表是空的
A: 这是正常的——首次抓包需要先捕获到 ACK 密钥协商包才能解密数据。
- 确保游戏是在抓包启动**之后**才登录的
- 或者在游戏内重新登录一次

### Q4: Windows 版和 Linux 版有什么区别？
A: 功能完全一致，仅抓包底层不同：
- Linux 用 AF_PACKET（内核原生，性能好）
- Windows 用 Npcap（WinPcap 兼容，需安装驱动）

### Q5: 数据库文件在哪里？
A: 默认在程序同目录下的 `rocom.db`，可以用 SQLite 工具打开查看。

---

## 七、文件清单

```
rocom-capture-master/
├── rocom-capture.exe          # Windows 可执行文件（编译后生成）
├── build-windows.bat          # Windows 一键构建脚本
├── internal/capture/
│   ├── capture.go             # 抓包引擎核心（平台无关）
│   ├── capture_linux.go       # Linux 抓包实现（AF_PACKET）
│   └── capture_windows.go     # Windows 抓包实现（pcap/Npcap）
├── scripts/
│   ├── capture.sh             # Linux 抓包脚本
│   └── capture.ps1            # Windows 抓包脚本（PowerShell）
└── ...
```

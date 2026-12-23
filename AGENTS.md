# AGENTS.md

## 项目概述

`rocom-capture`：在 Linux 网关上被动抓取手机游戏《洛克王国：世界》(进程 `com.tencent.nrc`)
的 TCP 8195 流量，解析 tsf4g/GCP 协议，对**宠物信息**做自定义统计，并提供响应式 Web 页面。
支持局域网多设备同时在线,按登录 `user_id` 隔离多账号(单库加 `account` 列,见 docs/architecture.md)。
不读内存、不注入进程，只解析网络流量。Go 后端 + React 前端，构建为单二进制(前端经 embed)。

面向使用者的说明见 [README.md](README.md)；设计细节见 `docs/`：
[协议](docs/protocol.md)、[数据来源与解析](docs/data.md)、[服务架构](docs/architecture.md)、
[参考资料](docs/reference.md)。

## 解包数据流程

原始解包数据**不进仓库**,仓库只提交精炼后的生成物(详见 docs/data.md):

1. 从游戏目录原样复制 pak 到 `E:\rocom-capture\Paks\`(或直接用安卓 .apk)。
2. `scripts/unpack.sh` 用 CUE4Parse 全量解包到 `E:\rocom-capture\parsed\`,按虚拟路径镜像
   (顶层 `NRC/Content/...`):uasset/umap → 属性 json(纹理另出 png),其余(.bytes/.non/.pb/
   .lua 等)原样字节。并行、增量,`--filter <前缀>` 选导、`--list` 预览;默认排除三维美术/
   视频/音频等纯客户端运行时资源(`--exclude` 追加、`--no-exclude` 全量,清单见 --help)。C# 实现在
   `scripts/unpack/`,依赖 dotnet-sdk 与 CUE4Parse 克隆(默认 `~/Git/gh/CUE4Parse`,
   `CUE4PARSE_DIR` 覆盖;内置 `GAME_RocoKingdomWorld` 支持)。
   导出后自动跑两个后置步骤(增量,`--no-post` 跳过):全树 RocoBinData `.bytes` → 紧邻 `.json`
   (`scripts/bin2json.py`,需 uv;既供查数据也是 gen_* 输入)、`.luac` → `.lua` 反编译
   (`scripts/decompile_luac.sh`,需 unluac,单文件超时兜住死循环、真失败打 `.lua.nodecomp` 标记免重试)。
3. 生成脚本直接读 `parsed/`(解包根统一用环境变量 `ROCOM_PARSED` 覆盖,默认
   `E:\rocom-capture\parsed`),产出随仓库提交的生成物。

> **Windows 本机工具链（不入库）**: `update_game.ps1` / `auto_update.ps1` 用 `.gitignore` 忽略的
> `E:\rocom-capture\CUE4Parse_src\`（含 V12 PAK 自定义加密）和 `NrcUnpack\` 解包；换工具/换机器时
> 先看 [docs/pak-v12-mle.md](docs/pak-v12-mle.md)（V12 压缩块 MLE 解密修复、补丁、验证命令）。

## 约定

- Go：`go build ./...`。代码生成:`uv run python scripts/gen_proto.py`(all.pb → internal/pb)、
  `uv run python scripts/gen_gamedata.py`(Bin 配置 + all.pb → names.json)、
  `uv run python scripts/gen_pbdesc.py`(all.pb + ProtoCMD.lua → internal/pbdesc/data:
  裁剪后的描述符集 + opcode→消息名,供 pcapdump 精确解码)、
  `uv run python scripts/gen_images.py`(解包 PNG → internal/gamedata/data/img 的宠物图 webp)、
  `uv run python scripts/gen_icons.py`(UI 图标 → img/{filter,blood,static,worldmap,medal,egg}:属性/
  六维/搭档标记、血脉主图标、手挑杂项、手挑大地图 POI、奖牌小图、精灵蛋图与蛋品类角标;图集精灵从解包属性 JSON + 图集 PNG 裁切,
  奖牌与精灵蛋等整张贴图直接转码;webp 保持原始解包文件名,语义键→原名索引写入 names.json;
  详见 docs/data.md)、`uv run python scripts/gen_bigmap.py`(大地图瓦片 → img/bigmap 整图 webp,4x4
  行主序拼合;另转分层地图切片 LayerMap → img/bigmap/layer;坐标单位/投影见 docs/data.md 3.1/3.2);
  抓包脚本 `scripts/capture.sh`(bash)。`.bytes` 配置解码用 `uv run python scripts/bin2json.py`
  (unpack.sh 已自动调):全树 RocoBinData `.bytes` → 紧邻 `.json`(增量,秒级),既供 grep/jq
  查数据、也是 gen_gamedata/gen_icons 的输入(它们直接读这些 JSON,不再自行解 .bytes)。
- **shader 逆向与 3D 渲染的工具链已迁到 [rocom-pets](https://github.com/whoisnian/rocom-pets)**
  (`scripts/shaderdump.py` / `dxbcdis.c` / `dxbcsig.py` / `matshader.py` / `uniexpr.py` /
  `matparams.py` / `glsldump.py`,文档 `docs/shader.md` 与 `docs/android-glsl.md`)。
  它们只服务于宠物材质还原,与本仓库的抓包/统计/生成流程零耦合;`unpack.sh` 仍在本仓库
  (三维之外的 Bin 配置、图标、大地图都靠它)。
- pcap 调试:`go run ./cmd/pcapdump -pcap <文件>` 把回放消息输出为「适合 AI 分析」的结构化文本,
  免去为调试新协议临时写一次性程序。三种模式:无参=opcode 概览(次数/方向/名称);
  `-op 0x1888,FREE`=转储匹配 opcode 的消息(opcode 支持 hex/十进制/名称子串,`-hex` 附原始字节);
  `-gid 20508,15895`=扫描某宠物编号出现在哪些 opcode。
  转储默认**精确解码**:按 opcode 查 `internal/pbdesc` 内嵌的游戏描述符,用真实消息类型解出带
  字段名/枚举名的树(消息边界靠「无未知字段 + 消费最多 + 回序列化长度一致」在 c2s 子头/tsf4g 尾之间试出);
  opcode 未映射或该版本对不上时自动退回通用 wire 级解码(只有字段编号)。`-msg .Next.XxxRsp` 可
  强制消息类型,`-wire` 强制只用 wire 级。
- 数据来源**均为自行解包提取**,不依赖外部数据仓库:中文名称表来自解包目录的 Bin 配置
  (由 `scripts/bin2json.py` 按 CUE4Parse 的 FRocoBinData 算法解为 JSON);`internal/pb` 结构、opcode、枚举同出
  游戏描述符 all.pb(前者经 protoc `--descriptor_set_in` 生成 Go,后者经 `scripts/pbdesc.py`
  读描述符);宠物图片索引(conf_id→头像/全身图)取自 `PETBASE_CONF`/`MODEL_CONF`,
  图片本体(webp)经解包 PNG 转码后 embed。更新游戏版本:重新复制 pak、重跑 unpack.sh、
  重跑生成脚本(详见 docs/data.md)。
- 前端：`web/` 下 `npm run build`，产物输出到 `internal/server/web/`(已提交，便于 `go build` 开箱即用)。
- Python 脚本依赖用 uv 管理(项目内 `.venv`)，勿用系统级 pip。
- `internal/pb/*.pb.go`、`internal/gamedata/data/names.json`、`internal/pbdesc/data/*` 为生成物，
  改动应改生成脚本而非手改。
- 相关工具与开源项目清单见 [docs/reference.md](docs/reference.md)。

## 更新脚本常见坑（2026-12-10 事故记录）

**现象**：运行 `auto_update.ps1 -WithWardrobe -WithPets` 后日志只有 `[5] 更新时装数据`
就直接“更新完成”，没有 `[6] 更新 3D 衣柜` / `[7] 更新 3D 精灵`；时装新套装的图标/立绘没更新，
`wardrobe.json`、`petmodels.json` 时间戳不变。

**根因**：`auto_update.ps1` 文件头被写成**双 BOM**（`EF BB BF EF BB BF`）。
PowerShell 5 只吃掉第一个 BOM，第二个 U+FEFF 让第一行不再是注释、`param(...)` 不是脚本第一条
语句，参数绑定静默失败：开关全部保持 `$false`（落在 `$args` 里），脚本继续执行。
于是 Step 5 里 `if ($WithWardrobe)` 的“导出 `Appearance/Raw/{Suits,SuitsPose,Icon}`”分支被跳过，
Step 6/7 整段不跑，但日志仍显示“更新完成”。

**已加防护**：`auto_update.ps1` 在 `param` 之后做启动自检——
检测双 BOM、检测 `$args` 里残留 `-With*` 开关，命中直接 `exit 1` 并提示修复。

**修复方法**：把文件另存为 UTF-8（单 BOM），或删掉开头多余的 `EF BB BF`。

**验证检查（改过脚本后必须做）**：

```powershell
# 1) 字节：应为 EF BB BF 23，不能出现连续两组 BOM
$b=[IO.File]::ReadAllBytes('E:\rocom-capture\auto_update.ps1')
($b[0..5] | ForEach-Object { $_.ToString('X2') }) -join ' '

# 2) 解析：0 错误、参数块 2 个开关
$e=$null; $a=[System.Management.Automation.Language.Parser]::ParseFile('E:\rocom-capture\auto_update.ps1',[ref]$null,[ref]$e)
"errors=$($e.Count) params=$($a.ParamBlock.Parameters.Count)"

# 3) 日志：带开关运行时必须出现 [6]/[7]；只出现 [5] 后“更新完成”就说明开关没绑上
# 4) 资产：图标: 套装 N 应增加；suit_suits1_096.png 等应存在；wardrobe.json/petmodels.json 时间戳应为当天
```

**另一次误判**：手工用 `NrcUnpack --find` 查资产时把 AES 密钥少打了一段，返回空就得出
“包里没有新时装资产”的错误结论。`--find` 返回空时先核对密钥（以 `auto_update.ps1` 里的
`$AES_KEY` 为准）、退出码和挂载包数，再下结论。

## 更新脚本补漏（2026-12-17）

**现象**：游戏 12-17 更新后，活动页看不到「铛！生蛋破壳日」等新活动；新技能图标
`102047`（灯笼果）/`104040`（跳水）缺 png。

**原因与修正**：
- `auto_update.ps1` 原先没有调用 `gen_activities.py`，`activities.json` 一直停在旧快照；
  且 Step 2.5 未导出 `Activity/Raw`，新活动角标 `PaperSprite` 缺源。
  → Step 2.5 增加 `--filter "NRC/Content/NewRoco/Modules/System/Activity/Raw"`，
  并在 Step 4.5 后新增 `[4.6] 更新活动数据 (gen_activities.py)`。
- 时装图标源图 `Appearance/Raw/{Suits,SuitsPose,Icon}` 原先只在带 `-WithWardrobe` 时导出；
  → 移入 Step 2.5 无条件增量导出（已存在跳过，实测 2 秒），Step 5 不再重复导出。
- 技能图标 `102047`/`104040` 的 `SkillIcon` 源图已由 Step 2.5 导出，补跑
  `gen_icons.py` + `gen_rocotools_icons.py` 即生成到 `RocoTools/public/icons/skills/`；
  `700025`（风起）在当前全部 pak 中仍无 `SkillIcon` 资产，属客户端未下发。

**验证清单**：跑完后确认 `activities.json` 时间戳/条数变化、`public/icons/activities/` 有新角标、
`public/icons/skills/` 有新技能图标；同步到 `E:\RocoTools-apk` 后需重新 `npm run build` →
`npx cap sync android` → `gradlew assembleDebug` 出包。

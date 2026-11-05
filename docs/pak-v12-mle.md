# V12 PAK 压缩块 MLE 解密修复（CommonStatic zlib 失败）

面向下次交接/换机器：症状、根因、实际改动、验证命令，以及本地解包工具链在哪。

## 症状

更新游戏数据时 `NrcUnpack` 导出失败：

```text
NRC/Content/NewRoco/Modules/System/Common/CommonStatic/Textures/CommonStatic.uasset
[pak=...\Pak\pakchunk1-WindowsNoEditor_3_P.pak]:
System.IO.FileLoadException: Failed to decompress Zlib data (Expected: 65536, Result: 0)
   at CUE4Parse.Compression.Compression.Decompress(...)
   at CUE4Parse.UE4.Pak.PakFileReader.NRCExtractEntry(...)
   at CUE4Parse.UE4.Pak.PakFileReader.NRCExtract(...)
```

日志按 `.uasset` 包名归因，但真正失败的是同目录的 **`CommonStatic.uexp`**（65 个压缩块，
解压后 4,194,643 字节）。`.uasset` 本身只有 914 字节，能正常解开，别被文件名误导。

## 根因

- 该 pak 是 V12 格式，条目为 `IsEncrypted=true`、`CustomData=15`、`CompressionMethod=Zlib`、
  `CompressionBlockSize=65536`。`CustomData=15` 在 `FConfigurableCrypto` 策略表里是
  **MLE + 文件名派生密钥**。
- V12 的每个 **压缩块** 是单独做一次 MLE 加密（`DecryptSlice`），块与块之间有 16 字节对齐填充。
- MLE 的内部块布局由 **整段密文的长度** 决定（`DecryptSlice` 用 `sqrt(length)` 推算 blockSize、
  用密文哈希推算块顺序），不是位置无关的流密码。
- 旧实现把每个压缩块当成 4KB 连续流，调用 `FConfigurableCrypto.DecryptChunked`。压缩块大小通常
  不是 4096 的整数倍，MLE 在块尾会按错误的密文长度切分，解密错位，zlib 校验直接 `Result: 0`。
- **未压缩大文件** 才是 4KB 分块加密：例如 `ScriptC/Data/Bin/BinDataCompressed/*.bytes` 的
  `blocks=0`、`compressed=uncompressed=9MB+`，这类仍应走 `DecryptChunked`，不要改。

## 修复

文件：`CUE4Parse/GameTypes/RocoKingdomWorld/Encryption/NRCPakFileReader.cs`
（`NRCExtractEntry` 的压缩块分支）

修改前：

```csharp
var compressed = pakEntry.IsEncrypted
    ? FConfigurableCrypto.DecryptChunked(compressedBuffer, (byte) pakEntry.CustomData, AesKey, pakEntry.Name)
    : compressedBuffer;
```

修改后：

```csharp
// Each compression block is encrypted as a single MLE slice, not as part of a chunked stream.
// Pass exactly srcSize: MLE derives its block layout from the ciphertext length.
var compressed = pakEntry.IsEncrypted
    ? FConfigurableCrypto.Decrypt(compressedBuffer[..srcSize], (byte) pakEntry.CustomData, AesKey, pakEntry.Name)
    : compressedBuffer;
```

两个关键点：

1. 用 `Decrypt`（单段/`DecryptSlice`），不要用 `DecryptChunked`。
2. 必须传 `compressedBuffer[..srcSize]`，不能把复用的整个 buffer 传进去。`compressedBuffer` 会按
   之前最大块分配并复用，多出来的旧字节会改变 MLE 的密文长度，导致块布局算错。

仓库内补丁：`scripts/unpack/patches/nrc-pak-mle-block.patch`，由 `scripts/unpack.sh` 自动应用。

## SM4 PAK（2026-11-05）

2026-11-05 更新后有 17 个 pak 改用 SM4。它们使用标准 SM4 的 FK/CK、32 轮结构和大端字序，
但 S-box 是客户端魔改的**非置换表**：256 字节里只有 199 个不同值，位于
`NRC-Win64-Shipping.exe` 文件偏移 `0x7666990`（256 字节）。

不能用“S-box 是否为 256 个唯一值”来排除它——SM4 轮函数并不要求 S-box 可逆。密钥无需重新抓包，
仍由原有 KDF 派生：

- customData `6/7/8`：key1/key2/key3 经 `DeriveKey` 后取前 16 字节。
- customData `10`：`DeriveFileNameKey` 后取前 16 字节。

实现是 ECB、16 字节分块，解密轮密钥按 31→0 使用。仓库补丁
`scripts/unpack/patches/nrc-sm4-custom-sbox.patch` 同时补齐 `FConfigurableCrypto`、
`NRCPakFileReader`、`Algorithms/` 和 pak 字段读取，`unpack.sh` 会自动应用。

验证标准是完整索引哈希，而不是只看能读出字符串：

- 17 个 SM4 pak 解密后 `SHA1(index[..IndexSize]) == FPakInfo.IndexHash`。
- 156 个 pak 全部挂载，2375 份 RocoBinData 解析 0 失败。

## 验证

### Windows（`update_game.ps1` 使用的本地工具）

```powershell
dotnet build E:\rocom-capture\NrcUnpack\NrcUnpack.csproj -c Release
E:\rocom-capture\NrcUnpack\bin\Release\net10.0\NrcUnpack.exe `
  --inspect "CommonStatic/Textures/CommonStatic.uexp"
```

预期关键输出：

```text
pak=pakchunk1-WindowsNoEditor_3_P.pak version=12 encrypted=True customData=15 compression=Zlib blockSize=65536
offset=617 structSize=1097 compressed=522544 uncompressed=4194643 blocks=65
read ok: 4194643 bytes head=7EDC760E7EDC760EC14C674E00000000
```

再导出纹理，确认 JSON + PNG：

```powershell
E:\rocom-capture\NrcUnpack\bin\Release\net10.0\NrcUnpack.exe `
  --filter "NRC/Content/NewRoco/Modules/System/Common/CommonStatic/Textures/CommonStatic." `
  --out <临时目录> --force
```

预期 0 失败，`CommonStatic.png` 为 2048×2048 RGBA，`CommonStatic.json` 正常。该补丁包内
4 个资源包（CommonStatic、MainUIStatic、NRCTextTemplateData、UMG_UIIcon）全量导出也应 0 失败。

### Linux / 其他机器

```bash
CUE4PARSE_DIR=~/Git/gh/CUE4Parse ./scripts/unpack.sh --list CommonStatic
```

`unpack.sh` 会按文件名顺序尝试 `scripts/unpack/patches/*.patch`，已修复或目标文件不存在时
`git apply --check` 失败，自动跳过。当前 Linux 工具没有 Windows 版的 `--inspect` 参数；需要时
可直接导出，或用 `--filter` 缩小范围定位。

## 交接注意

- **Windows 一键更新用本地 gitignore 的工具，不在仓库里**：
  - `E:\rocom-capture\CUE4Parse_src\`：本地修改版 CUE4Parse，含 V12 自定义加密与 SM4
    （`FConfigurableCrypto`、`Algorithms/`、`NRCPakFileReader.cs`，以及对 `FPakEntry.cs`、
    `FPakInfo.cs`、`PakFileReader.cs`、`RocoKingdomWorldAes.cs` 的改动）。
  - `E:\rocom-capture\NrcUnpack\`：Windows 解包器（含 `--inspect` 诊断参数）。
  - `update_game.ps1` / `auto_update.ps1` 每次先 `dotnet build` 这份源码再运行，所以修源码后
    直接重跑脚本即可生效。
- 换机器时：加密/pak/SM4 部分应用 `nrc-sm4-custom-sbox.patch` 即可；Lua MLE 支持仍需
  `nrc` 分支的 `NRCLua.cs` / `NRCLuaReader.cs` 等（见文末），最省事仍是复制整个 `CUE4Parse_src`。
  新补丁里的 `NRCPakFileReader.cs` 已包含逐块 MLE 修复，因此在全新克隆上
  `nrc-pak-mle-block.patch` 会跳过，两者效果一致。
- `scripts/unpack/` 是 Linux 侧解包器，本身不实现解密，只引用 `CUE4PARSE_DIR` 指向的 CUE4Parse。
- 以后看到 `Failed to decompress`，先看 `update_game.ps1` 在 exit 2 时打印的 `[err]` 清单，再按
  本文核对 pak 条目的 `version/customData/compression/blocks`。

## MLE 封装的 luac（已支持）

2026-10-29 的 `pakchunk4-WindowsNoEditor_3_P.pak` 起，部分 `.luac`（如
`ScriptC/Core/Service/NetManager/*.luac`、`ScriptC/Data/PB/ProtoCMD.luac`）的原始字节以
`1B 4D 4C 45`（`\x1bMLE`）开头，不再是旧的 AES 密文。实现来源是
[LukeFZ/CUE4Parse `nrc` 分支](https://github.com/LukeFZ/CUE4Parse/tree/nrc) 的 `NRCLua.cs` /
`NRCLuaReader.cs`，本地 `CUE4Parse_src` 已同步。

**21 字节头**（`Pack = 1`，载荷从 offset 21 开始）：

| offset | 类型 | 字段 |
| --- | --- | --- |
| 0 | `uint32` | magic `1B 4D 4C 45` (`\x1bMLE`) |
| 4 | `byte` | version |
| 5 | `ushort` | BlockSize |
| 7 | `int` | BlockCount |
| 11 | `ushort` | LastBlockSize |
| 13 | `ulong` | KeySeed |
| 21 | — | MLE 加密的 Lua 函数数据 |

- 明文长度 = `(BlockCount - 1) * BlockSize + LastBlockSize`。
- 固定 **MLEKey**：
  `3B284C60BA389146342C51AC6B8DC6B1DE36EEAFA753A9FBAD0D0653408AC3B2`。
- 调用 `FConfigurableCryptoAlgorithmMLE.DecryptSlice(payload, MLEKey, plaintext, BlockSize, KeySeed)`；
  该重载已公开（原来的私有版本只能按整段长度自动推算 blockSize）。
- MLE 明文**没有完整 Lua 头**：`NRCLuaReader.ReadBytecode(Ar, usesNewHeader: true)` 先读 1 字节
  Closure，再用 `FLua54Reader.DefaultHeader` 补齐标准 Lua 5.4 头；旧的 AES 头/无头 luac 仍走原逻辑。
- AES 分支仍保留 `{0xFA,0xE5,0xC0}+len` 的 7 字节头剥离（`nrclua-luac-header.patch`）。

验证：

- `ProtoCMD.luac` 解出后 unluac 正常，映射 1,724 条（旧 1,651，**新增 73 条 opcode**）。
- 11 个 `NetManager/*.luac` 全部解出并可用 unluac 反编译（如 `ZoneServer.lua`）。
- 旧 AES `.luac`（如 `NRCDraggablePanel.luac`）和 CommonStatic 纹理回归正常。
- 早期“检测到 MLE 就跳过”的临时逻辑和 `nrclua-mle-container.patch` 已删除；现在全部正常解密，
  不再产生 `[skip]`。

> 换机器时若要复现 MLE Lua 支持，直接取 `nrc` 分支的 `NRCLua.cs` / `NRCLuaReader.cs` /
  `FLua54Reader.cs`（DefaultHeader）/ `FConfigurableCryptoAlgorithmMLE.cs`（公开 DecryptSlice），
> 或复制本机完整 `CUE4Parse_src`。本仓库跟踪的补丁现在有三个：pak 压缩块、SM4 自定义加密、
> AES luac 头。

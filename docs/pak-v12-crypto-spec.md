# 《洛克王国：世界》PAK V11/V12 解密算法规格书（适配 1.120+ 全 9 种算法）

本文档面向解包工具开发者（CUE4Parse / FModel / 自研解包器），完整给出《洛克王国：世界》（UE4，`GAME_RocoKingdomWorld`）V11 / V12 PAK 的 `FConfigurableCrypto` 加密框架、策略表、密钥派生、**全部 9 种解密算法**（含 1.120 新增的 RC5 / XTEA / Speck / Salsa20 / Simon / ChaCha20 及各魔改细节）、PAK 结构改动与 `.luac` 容器解密规则。

所有算法均已对照客户端真实二进制反汇编核对，并在 **1.120 预下载全 18 个 V12 PAK（224,876 个文件）** 上完成全索引 SHA-1 与条目解压实测验证（0 报错）。

---

## 1. 总览与算法清单

V12 PAK 引入了可配置加密系统 `FConfigurableCrypto`，由一个字节的 `StrategyIndex`（`0x00 ~ 0x2D`，共 46 条策略）决定 **(密钥来源, 解密算法)** 组合：

| AlgorithmId | 算法名称 | 密钥长度 | 块/流模式 | 是否魔改 | 1.120 真包实测状态 |
| :-: | :--- | :-: | :--- | :--- | :--- |
| `0` | **AES** | 32 B | 16 B ECB | **魔改**：密文字节位重排 + 密钥前 31 字节倒序 | ✅ 已验证（V11/V12） |
| `1` | **SM4** | 前 16 B | 16 B ECB（大端） | **魔改**：自定义非双射 S-box（仅 199 个不同值） | ✅ 已验证（1.112+） |
| `2` | **MLE** | 32 B | 自研块置乱流密码 | 自研（xxHash3 + Xorshift64） | ✅ 已验证（1.112+） |
| `3` | **RC5** | 前 16 B | **16 B（4×uint32）ECB** | **魔改**：标准 RC5-32/12 密钥表（26 字），**4 字 128 位块 × 6 轮** | ✅ `pakchunk0 / 20 / 21 / 23 / 26` 全索引 SHA-1 匹配 |
| `4` | **XTEA** | 前 16 B | 8 B ECB（小端） | 标准 32 轮小端 XTEA | ✅ 反汇编逐行核对 |
| `5` | **Speck** | 前 16 B | 16 B ECB（小端） | **魔改**：`l0/k0` 加载反序 + 轮密钥混合 `(l<<3)\|(t>>61)` | ✅ `pakchunk4` 全索引 SHA-1 匹配 |
| `6` | **Salsa20** | 32 B | 64 B 流密码（小端） | 标准 20 轮，零 nonce，`counter` 从 0 连续递增 | ✅ `pakchunk10 / 12 / 29 / 100` 索引 + 13.7 KB 未压缩条目验证 |
| `7` | **Simon** | 前 16 B | 16 B ECB（小端） | **魔改**：Simon-128/128 扩展 68 轮密钥但**只跑 66 轮**（`rks[0..65]`） | ✅ 反汇编逐行核对 |
| `8` | **ChaCha20** | 32 B | 64 B 流密码（小端） | 标准 20 轮，零 nonce，`counter` 从 0 连续递增 | ✅ `pakchunk6 / 11 / 22 / 24 / 27` 索引 + 409 KB 未压缩贴图验证 |

---

## 2. V12 PAK 文件格式改动与解密调用点

判定条件：`FPakInfo.Version >= 12`（即 `PakFile_Version_Utf8PakDirectory`）。

### 2.1 PAK Footer（`FPakInfo`）

在标准 UE4 V11 `FPakInfo` 末尾（`CompressionMethods` 数组之后）多 **1 字节** `CustomEncryptionData[0]`：
- 该字节为 **PAK 索引（Primary Index / PathHashIndex / FullDirectoryIndex）** 的 `StrategyIndex`。
- 若 `StrategyIndex == 0`：退回旧版 V11 主 AES 密钥解密（密文须 16 字节对齐）。
- 若 `StrategyIndex != 0`：调用 `FConfigurableCrypto.Decrypt(ciphertext, strategyIndex, masterAesKey, pakFileName)`。
- **验证标准**：解密后 `SHA1(decryptedIndex[..IndexSize]) == FPakInfo.IndexHash`。

### 2.2 PAK Entry（`FPakEntry` 编码目录位域）

在 V12 编码目录项的 `uint32 bitfield` 中，原本 `bits 6..21`（16 位）全部表示 `compressionBlocksCount`；洛克 V12 拆成了两段：

```csharp
// 读取条目策略号（6 bits: bits 16..21）
byte entryStrategy = (byte)((bitfield >> 16) & 0x3F);

// 清除 bits 16..21，只保留 bits 6..15（10 bits）作为真正的 compressionBlocksCount
bitfield &= ~(0x3Fu << 16);
```

> 若忘记清掉 `bits 16..21`，标准 UE4 解析器会把 `entryStrategy` 当成压缩块数量的高位，导致读取越界或直接崩溃。

### 2.3 条目载荷解密规则（极易踩坑）

加密条目按 `alignment = 16` 字节对齐读取。

1. **压缩条目（`IsCompressed == true`）**：
   - 每个压缩块按 `srcSize = Align(block.Size, 16)` 对齐读出，必须**精确切片 `compressedBuffer[..srcSize]`** 解密后再将前 `block.Size` 字节送入 Oodle / Zlib 解压。
   - **三类算法在多压缩块上的行为差异（极其关键！）**：
     - **MLE（AlgorithmId = 2）**：每个压缩块**单独**作为一段 MLE 切片加密，必须对 `compressedBuffer[..srcSize]` 调单段 `Decrypt`（切勿传入未切片的复用缓冲区，也切勿调 `DecryptChunked`）。
     - **ECB 分组密码（AES / SM4 / RC5 / XTEA / Speck / Simon）**：与位置无关，单块解密与连续解密等价。
     - **流密码（Salsa20 = 6 / ChaCha20 = 8）**：⚠️ **整条目的所有压缩块共用一条从偏移 0 开始的连续密钥流！** 第 `k` 个压缩块的流偏移为 `byteOffset = block[k].CompressedStart - block[0].CompressedStart`（即初始 `counter = byteOffset >> 6`，首个 64 字节密钥块跳过 `skip = byteOffset & 63` 字节）。若每块都从 `counter = 0` 重置，第 1 块及以后会全部解压失败！

2. **未压缩条目（`IsCompressed == false`）**：
   - 按 16 字节对齐读出后调用 `DecryptChunked`（带起始偏移 `readOffset`）。
   - **仅 MLE（AlgorithmId = 2）** 按 `0x1000`（4096 字节）逐片独立调用 `DecryptSlice`。
   - **其余 8 种算法**为整段连续解密：其中 `Salsa20` / `ChaCha20` 从偏移 `readOffset` 处起算连续密钥流（`counter = readOffset >> 6, skip = readOffset & 63`，**不**在 4096 字节边界重置）。

3. **单文件内层二次加密头（`FConfigurableCryptoInfoHeader`）**：
   - 条目解压/解密得到 `data` 后，检查是否以 16 字节内层头开头：
     ```c
     #pragma pack(push, 1)
     struct FConfigurableCryptoInfoHeader {
         uint64_t Magic;         // 0x7C3F9A215E8B4D26 (小端: 26 4D 8B 5E 21 9A 3F 7C)
         uint32_t StrategyIndex; // 内层解密策略号
         int32_t  DecryptedSize; // 解密后有效明文长度
     };
     #pragma pack(pop)
     ```
   - 若 `data.Length > 8 && LE64(data[0..8]) == 0x7C3F9A215E8B4D26`：
     对 `data[16..]` 调用 `FConfigurableCrypto.Decrypt(data[16..], (byte)StrategyIndex, masterAesKey, entryName)`，然后截取前 `DecryptedSize` 字节返回。

---

## 3. 策略表（`StrategyIndex` `0x00 ~ 0x2D`）

策略表构造规则：
- `0x00` → `(KeyId = 0 [主 AES Key], AlgorithmId = 0 [AES])`
- 对每个 `algo` ∈ `0..8`：依次生成 5 条策略，KeyId 分别为 `1, 2, 3, 4, 0x80`（其中 `0x80` 表示**按文件名派生密钥**）。

完整速查表：

| AlgorithmId | 算法 | KeyId=1 | KeyId=2 | KeyId=3 | KeyId=4 | KeyId=`0x80` (文件名) |
| :-: | :--- | :-: | :-: | :-: | :-: | :-: |
| `0` | AES | `0x01` (1) | `0x02` (2) | `0x03` (3) | `0x04` (4) | `0x05` (5) |
| `1` | SM4 | `0x06` (6) | `0x07` (7) | `0x08` (8) | `0x09` (9) | `0x0A` (10) |
| `2` | MLE | `0x0B` (11) | `0x0C` (12) | `0x0D` (13) | `0x0E` (14) | `0x0F` (15) |
| `3` | RC5 | `0x10` (16) | `0x11` (17) | `0x12` (18) | `0x13` (19) | `0x14` (20) |
| `4` | XTEA | `0x15` (21) | `0x16` (22) | `0x17` (23) | `0x18` (24) | `0x19` (25) |
| `5` | Speck | `0x1A` (26) | `0x1B` (27) | `0x1C` (28) | `0x1D` (29) | `0x1E` (30) |
| `6` | Salsa20 | `0x1F` (31) | `0x20` (32) | `0x21` (33) | `0x22` (34) | `0x23` (35) |
| `7` | Simon | `0x24` (36) | `0x25` (37) | `0x26` (38) | `0x27` (39) | `0x28` (40) |
| `8` | ChaCha20 | `0x29` (41) | `0x2A` (42) | `0x2B` (43) | `0x2C` (44) | `0x2D` (45) |

---

## 4. 密钥材料与密钥派生（KDF）

### 4.1 常量

- **主 AES 密钥（`KeyId = 0`，32 字节）**：
  ```text
  34254D23E47299B3B7F6C4CFDE9BD0688703446D9D8F37B2EBDDDE5B06ED5ADF
  ```

- **派生种子 `DerivationSeed`（32 字节，末尾为 `0x07`）**：
  ```text
  ASCII: "NRC_CRYPTO_OBFUSCATION_SEED2026\x07"
  HEX:   4E52435F43525950544F5F4F42465553434154494F4E5F534545443230323607
  ```

- **内置密钥材料 `KeyMaterial[1..4]`（每组 32 字节）**：
  ```text
  KeyId 1: DF1B0673B2F41A735BC4CE0684DC6F15AD4FC684F688B47454321934EAB37AFF
  KeyId 2: 7CE3619CC904E1FEE2EE0377BBDEC0E5BCB761E8FCCF8E81620321554A9641F7
  KeyId 3: E08E516EB7A3888EAD938CD6AA9C828A2585877EAB46C9694A625D1BA2FF059F
  KeyId 4: 60D2F9578A0322ED6231EDC8D75D032E8054339D37132F6F52BAABA6FEEA1155
  (备用 KeyId 5，当前策略表未引用):
  KeyId 5: 2368F214EDD0F18BC01034CF99620F5D640D6023480A908719D49F5EC5C47CA3
  ```

### 4.2 静态密钥派生 `DeriveKey(KeyMaterial[KeyId])`（`KeyId ∈ 1..4`）

输出 32 字节密钥（两轮 SHA-1 拼接）：

```python
def derive_key(key_material: bytes) -> bytes:
    # key_material: 32 bytes, SEED: 32 bytes
    h0 = sha1(key_material + SEED + b"\x00").digest()  # 20 bytes
    h1 = sha1(key_material + SEED + b"\x01").digest()  # 20 bytes
    return h0 + h1[:12]                                # 32 bytes
```

### 4.3 文件名密钥派生 `DeriveFileNameKey(fileName)`（`KeyId = 0x80`）

输出 32 字节密钥：
- 传入的 `fileName`：
  - 解 PAK 索引时为 `.pak` 文件名（例如 `pakchunk4-Android_ASTC_8_P.pak`）；
  - 解 PAK 条目时为条目路径（例如 `NRC/Content/ScriptC/Data/Bin/BinDataCompressed/PETBASE_CONF.bytes`）。
- **只取去掉路径和最后一层扩展名后的裸文件名，再转全小写**（等价 C# `Path.GetFileNameWithoutExtension(fileName).ToLower()`），编码为 **无 BOM 的 UTF-16LE**。

```python
def derive_filename_key(file_name: str) -> bytes:
    base = os.path.splitext(os.path.basename(file_name))[0].lower()
    encoded = base.encode("utf-16-le")

    sha_digest = sha1(encoded + SEED[:16]).digest()      # 20 bytes
    xor_key    = md5(sha_digest + SEED[16:]).digest()    # 16 bytes

    out = bytearray(32)
    for i in range(16):
        out[i]      = xor_key[i] ^ SEED[i]
        out[16 + i] = xor_key[i] ^ SEED[31 - i]
    return bytes(out)
```

> 所有 KDF 统一产出 32 字节密钥；128-bit 算法（SM4 / RC5 / XTEA / Speck / Simon）直接取 **前 16 字节 `key[0..16]`**。

---

## 5. 全部 9 种解密算法详细实现

下文约定：
- `LE32/LE64` = 小端无符号 32/64 位整数；`BE32` = 大端无符号 32 位整数；
- 所有加减均按对应位宽无符号回绕（`mod 2^32` 或 `mod 2^64`）；
- `ROL32/ROR32`、`ROL64/ROR64` 为 32/64 位循环移位；
- 对于分块算法（RC5 / XTEA / Speck / Simon），若末尾存在不足一个完整分组的尾部字节，保持原样不处理。

---

### Algo 0：AES（魔改密文字节置换 + 密钥翻转，AES-256-ECB）

1. 先对密文每个字节做位重排：
   ```csharp
   byte PermuteCiphertextByte(byte v) {
       byte s1 = (byte)(((v  & 0xD5) << 1) | ((v  >> 1) & 0x55));
       byte s2 = (byte)(((s1 & 0xF3) << 2) | ((s1 >> 2) & 0x33));
       return (byte)((s2 >> 4) | (s2 << 4));
   }
   ```
2. 密钥变换（前 31 字节倒序，第 32 字节保持不动）：
   ```csharp
   byte[] MutateGameKey(ReadOnlySpan<byte> key) {
       var outKey = new byte[key.Length];
       for (int i = 0; i < key.Length - 1; i++)
           outKey[i] = key[key.Length - i - 2];
       outKey[^1] = key[^1];
       return outKey;
   }
   ```
3. 使用变换后的 32 字节密钥对重排后的密文执行标准 **AES-256-ECB（NoPadding）** 解密。

---

### Algo 1：SM4（魔改非双射 S-box，128-bit ECB，大端）

标准 SM4 32 轮结构与标准 `FK`（`0xA3B1BAC6, 0x56AA3350, 0x677D9197, 0xB27022DC`）及标准 `CK`（`ck_i` 的第 `j` 字节为 `((4*i + j) * 7) & 0xFF`），**唯一改动是 S-box 替换为客户端自定义非置换表**（256 字节中含重复项，仅 199 个不同值；因 SM4 Feistel 结构无需 S-box 可逆，解密正常）：

```csharp
static readonly byte[] Sbox = [
    0xd6, 0x90, 0xe9, 0xfe, 0xcc, 0xe1, 0x3d, 0xb7, 0x16, 0xb6, 0x14, 0xc2, 0x28, 0xfb, 0x2c, 0x05,
    0x2b, 0x67, 0x9a, 0x76, 0x2a, 0xbe, 0x04, 0xc3, 0xaa, 0x44, 0x13, 0x26, 0x49, 0x86, 0x06, 0x99,
    0x9c, 0x42, 0x50, 0xf4, 0x91, 0xef, 0x98, 0x7a, 0x33, 0x54, 0x0b, 0x43, 0xed, 0xcf, 0xac, 0x62,
    0xe4, 0xb3, 0x1c, 0xa9, 0xc9, 0x08, 0xe8, 0x95, 0x80, 0xdf, 0x94, 0xfa, 0x75, 0x8f, 0x3f, 0xa6,
    0x47, 0x07, 0xa7, 0xfc, 0xf3, 0x73, 0x17, 0xba, 0x83, 0x59, 0x3c, 0x19, 0xe6, 0x85, 0x4f, 0xa8,
    0x68, 0x6b, 0x81, 0xb2, 0x71, 0x64, 0xda, 0x8b, 0xf8, 0xeb, 0x0f, 0x4b, 0x70, 0x56, 0x9d, 0x35,
    0x1e, 0x24, 0x0e, 0x5e, 0x63, 0x58, 0xd1, 0xa2, 0x25, 0x22, 0x7c, 0x3b, 0x01, 0x21, 0x78, 0x87,
    0xd4, 0x00, 0x46, 0x57, 0x9f, 0xd3, 0x27, 0x52, 0x4c, 0x36, 0x02, 0xe7, 0xa0, 0xc4, 0xc8, 0x9e,
    0xea, 0xbf, 0x8a, 0xd2, 0x40, 0xc7, 0x38, 0xb5, 0xe3, 0x39, 0x4a, 0x4d, 0x20, 0x0a, 0x90, 0x08,
    0x38, 0x57, 0xde, 0x24, 0x45, 0xc0, 0x77, 0x0e, 0x65, 0xb9, 0x70, 0xc1, 0x10, 0x9b, 0x18, 0x5a,
    0xe0, 0x9c, 0xa3, 0xbc, 0x48, 0xe5, 0xd7, 0x05, 0x41, 0x34, 0x8d, 0x28, 0x82, 0x2e, 0x42, 0xc5,
    0x6f, 0xa1, 0x72, 0xe2, 0xd5, 0x12, 0x4e, 0x28, 0x73, 0x97, 0x6d, 0x37, 0x92, 0x8e, 0xae, 0x95,
    0x7d, 0xbd, 0x4a, 0x21, 0x29, 0x9b, 0x6a, 0x8d, 0x0c, 0x16, 0x8e, 0xb0, 0x45, 0x05, 0xe7, 0xfa,
    0x7c, 0x5b, 0xca, 0xa8, 0x30, 0x53, 0x96, 0xa9, 0x5e, 0x9b, 0x2f, 0xcc, 0x99, 0x46, 0x68, 0x40,
    0xe4, 0x4e, 0xd2, 0xc0, 0x20, 0x4a, 0x9f, 0xa5, 0x36, 0x60, 0x08, 0x1e, 0x9a, 0xe3, 0xf7, 0xfb,
    0x7e, 0xc1, 0x2c, 0x9d, 0x66, 0x33, 0xa8, 0x5f, 0xc9, 0xb2, 0x1b, 0x53, 0x7b, 0x84, 0x0e, 0x16
];
```

- 密钥取 `key[0..16]`（4 个 `BE32`），轮密钥 `rk[0..31]` 按 `i = 0..31` 生成，解密时每 16 字节按 `rk[31]` 倒序至 `rk[0]` 迭代，输出 `(x3, x2, x1, x0)`（大端）。

---

### Algo 2：MLE（自研 xxHash3 + Xorshift64 块置乱流密码）

- `Decrypt(ciphertext, key)`：
  - `keySeed = XXH3_64bits(key)`（seed = 0）
  - 动态计算块大小：
    ```csharp
    int calc = (int)RoundUpToPowerOf2((uint)Math.Ceiling(Math.Sqrt(ciphertext.Length))) << 1;
    calc = Math.Min(calc, 0x2000);
    int blockSize = Math.Min(0x1000, Math.Max(0x10, calc));
    ```
  - 调用 `DecryptSlice(ciphertext, key, plaintext, blockSize, keySeed)`。
- `DecryptChunked(ciphertext, key)`：
  - 按 `0x1000`（4096 字节）切片，对每一片（最后一片可能不足 4096 字节）单独调 `Decrypt(slice, key)`。
- `DecryptSlice(ciphertext, key, plaintext, blockSize, keySeed)` 核心逻辑：
  1. `totalBlockCount = (ciphertext.Length + blockSize - 1) / blockSize`，`fullBlockCount = totalBlockCount - 1`。
  2. 生成满块置换表 `blockIndices[0..fullBlockCount-1]`：
     - 初始为 `0, 1, ..., fullBlockCount - 1`；
     - `s = XXH3_64bits_withSeed(key, keySeed)`，若 `s == 0` 则置 `0x9E3779B97F4A7C15`；
     - Fisher-Yates 倒序洗牌（`i = fullBlockCount - 1` down to `1`）：
       ```csharp
       s ^= s << 13; s ^= s >> 7; s ^= s << 17;
       int j = (int)(s % (uint)(i + 1));
       (blockIndices[j], blockIndices[i]) = (blockIndices[i], blockIndices[j]);
       ```
  3. 计算每块流密钥 `keys[0..totalBlockCount-1]`：
     - `keys[0] = XXH3_64bits(key || LE64(keySeed))`；
     - 对 `i = 0..fullBlockCount - 1`：`offset = blockSize * blockIndices[i]`，`keys[i + 1] = XXH3_64bits(ciphertext[offset .. offset + min(0x40, blockSize)])`（用密文计算！）。
  4. 逐块还原（`i = 0..totalBlockCount - 1`）：
     - 若 `i == fullBlockCount`（尾块）：`blockIndex = fullBlockCount`，`curSize = ciphertext.Length - fullBlockCount * blockSize`；否则 `blockIndex = blockIndices[i]`，`curSize = blockSize`。
     - `bk = keys[i] != 0 ? keys[i] : 0x9E3779B97F4A7C15`。
     - 源切片 `src = ciphertext[blockIndex * blockSize .. +curSize]`，目标切片 `dst = plaintext[i * blockSize .. +curSize]`。
     - 每 8 字节推进一步 Xorshift64：`bk ^= bk << 13; bk ^= bk >> 7; bk ^= bk << 17;`，将 `src` 的第 `k` 字节（`k = 0..7`）与 `(byte)(bk >> (8 * k))` 异或写入 `dst`。

---

### Algo 3：RC5 ★（1.120 新增，魔改 4 字 128 位块 × 6 轮）

> ⚠️ **注意魔改**：不能直接用标准 RC5-32/12（64 位块）。它使用**标准 RC5-32/12/16 的 26 字密钥表**，但加解密主体改为 **4 个 `uint32`（128 位块）× 6 轮 + 4 字白化**！

- 密钥：取前 16 字节 `key[0..16]`，按 4 个 `LE32` 读入 `L[0..3]`。
- 密钥扩展（`S[0..25]`，标准 RC5-32/12/16）：
  ```csharp
  const uint P32 = 0xB7E15163u, Q32 = 0x9E3779B9u;
  S[0] = P32;
  for (int k = 1; k < 26; k++) S[k] = S[k - 1] + Q32;

  uint A = 0, B = 0;
  int i = 0, j = 0;
  for (int n = 0; n < 78; n++) {
      A = S[i] = ROL32(S[i] + A + B, 3);
      B = L[j] = ROL32(L[j] + A + B, (int)((A + B) & 31));
      i = (i + 1) % 26;
      j = (j + 1) & 3;
  }
  ```
- 分组解密（每 16 字节一组，读为 4 个 `LE32`：`a, b, c, d`）：
  ```csharp
  for (int r = 6; r >= 1; r--) {
      d = ROR32(d - S[4 * r + 1], (int)(a & 31)) ^ a;
      c = ROR32(c - S[4 * r    ], (int)(d & 31)) ^ d;
      b = ROR32(b - S[4 * r - 1], (int)(c & 31)) ^ c;
      a = ROR32(a - S[4 * r - 2], (int)(b & 31)) ^ b;
  }
  d -= S[3];
  c -= S[2];
  b -= S[1];
  a -= S[0];
  // 写回 4 个 LE32: (a, b, c, d)
  ```

---

### Algo 4：XTEA ★（1.120 新增，标准 32 轮小端）

- 密钥：取前 16 字节 `key[0..16]`，按 4 个 `LE32` 读入 `k[0..3]`。
- 分组解密（每 8 字节一组，读为 2 个 `LE32`：`v0, v1`）：
  ```csharp
  const uint Delta = 0x9E3779B9u;
  uint sum = 0xC6EF3720u; // (uint)(Delta * 32)
  for (int r = 0; r < 32; r++) {
      v1 -= (((v0 << 4) ^ (v0 >> 5)) + v0) ^ (sum + k[(sum >> 11) & 3]);
      sum -= Delta;
      v0 -= (((v1 << 4) ^ (v1 >> 5)) + v1) ^ (sum + k[sum & 3]);
  }
  // 写回 2 个 LE32: (v0, v1)
  ```

---

### Algo 5：Speck ★（1.120 新增，魔改 Speck-128/128）

> ⚠️ **两处魔改（标准 Speck 无法解密！）**：
> 1. 密钥前 8 字节是 `l`，后 8 字节是 `k`（与标准 Speck 顺序相反）；
> 2. 轮密钥更新中 `mixed = (l << 3) | (t >> 61)`（低 3 位来自未异或 `i` 的 `t`，对应 ARM64 `extr(l, t, 61)`，而非 `ROL64(k, 3)`）。

- 密钥扩展（取前 16 字节 `key[0..16]`，产出 32 个 `uint64` 轮密钥 `rks[0..31]`）：
  ```csharp
  ulong l = LE64(key[0..8]);
  ulong k = LE64(key[8..16]);
  ulong[] rks = new ulong[32];
  rks[0] = k;
  for (ulong i = 0; i < 31; i++) {
      ulong t = ROR64(k, 8) + l;
      l = t ^ i;
      ulong mixed = (l << 3) | (t >> 61);
      k = mixed ^ k;
      rks[i + 1] = k;
  }
  ```
- 分组解密（每 16 字节一组，读为 2 个 `LE64`：`x, y`）：
  ```csharp
  for (int r = 31; r >= 0; r--) {
      y = ROR64(y ^ x, 3);
      x = ROL64((x ^ rks[r]) - y, 8);
  }
  // 写回 2 个 LE64: (x, y)
  ```

---

### Algo 6：Salsa20 ★（1.120 新增，标准 20 轮，零 Nonce）

- 密钥：完整 32 字节（8 个 `LE32`：`k0..k7`）。
- 常量：`Sigma = [0x61707865, 0x3320646E, 0x79622D32, 0x6B206574]`（`"expand 32-byte k"`）。
- Nonce：全 0（`st[6] = 0, st[7] = 0`）。
- 计数器：`uint64 counter = 0`，每 64 字节递增 1（`st[8] = (uint)counter`, `st[9] = (uint)(counter >> 32)`）。
- 初始矩阵 `st[0..15]`：
  ```text
  [ Sigma0,  k0,       k1,       k2     ]
  [ k3,      Sigma1,   0,        0      ]
  [ ctr_lo,  ctr_hi,   Sigma2,   k4     ]
  [ k5,      k6,       k7,       Sigma3 ]
  ```
- 标准 10 次双轮（共 20 轮，每轮列 ARX + 行 ARX，旋转位数 `7, 9, 13, 18`），结束加回 `st[i]` 按小端输出 64 字节密钥流并与密文逐字节异或。

---

### Algo 7：Simon ★（1.120 新增，魔改 66 轮 Simon-128/128）

> ⚠️ **注意魔改**：标准 Simon-128/128 为 68 轮；客户端虽按 `z2` 扩展出 68 个轮密钥，但**实际加解密只执行 66 轮（仅使用 `rks[0..65]`，忽略 `rks[66..67]`）**！

- 密钥扩展（取前 16 字节 `key[0..16]`，读为 `k0 = LE64(key[0..8])`, `k1 = LE64(key[8..16])`）：
  ```csharp
  ulong[] rks = new ulong[68];
  rks[0] = k0;
  rks[1] = k1;
  ulong z = 0x7369F885192C0EF5ul; // z2 序列
  for (int i = 2; i < 66; i++) {
      ulong c = (z & 1ul) | 0xFFFFFFFFFFFFFFFCul;
      ulong tmp = ROR64(k1, 3) ^ ROR64(k1, 4);
      ulong next = k0 ^ tmp ^ c;
      k0 = k1;
      k1 = next;
      rks[i] = next;
      z >>= 1;
  }
  ```
- 分组解密（每 16 字节一组，读为 2 个 `LE64`：`x11, x10`）：
  ```csharp
  for (int r = 64; r >= 0; r -= 2) {
      ulong f1 = (ROL64(x10, 1) & ROL64(x10, 8)) ^ ROL64(x10, 2);
      x11 ^= f1 ^ rks[r + 1];

      ulong f0 = (ROL64(x11, 1) & ROL64(x11, 8)) ^ ROL64(x11, 2);
      x10 ^= f0 ^ rks[r];
  }
  // 写回 2 个 LE64: (x11, x10)
  ```

---

### Algo 8：ChaCha20 ★（1.120 新增，标准 20 轮，零 Nonce）

- 密钥：完整 32 字节（8 个 `LE32`：`st[4..11]`）。
- 常量：`st[0..3] = [0x61707865, 0x3320646E, 0x79622D32, 0x6B206574]`（`"expand 32-byte k"`）。
- 计数器与 Nonce：`st[12] = counter`（`uint32`，从 `0` 开始每 64 字节 +1），`st[13..15] = 0`。
- 标准 10 次双轮（列轮 `(0,4,8,12)(1,5,9,13)(2,6,10,14)(3,7,11,15)` + 对角轮 `(0,5,10,15)(1,6,11,12)(2,7,8,13)(3,4,9,14)`，QuarterRound 旋转 `16, 12, 8, 7`），结束加回 `st[i]` 按小端输出 64 字节密钥流并与密文逐字节异或。

---

## 6. 附录：`.luac` 字节码解密

从 PAK 解出 `.luac` 文件后，客户端还会做一层 Lua 字节码加密，存在两种格式：

### 6.1 新版 `\x1bMLE` 容器（21 字节头）

当数据前 4 字节为 `1B 4D 4C 45`（`"\x1bMLE"`）时：

```c
#pragma pack(push, 1)
struct LuaMLEHeader {
    uint32_t Magic;         // 0x454C4D1B ("\x1bMLE")
    uint8_t  Version;
    uint16_t BlockSize;
    int32_t  BlockCount;
    uint16_t LastBlockSize;
    uint64_t KeySeed;
}; // 21 bytes
#pragma pack(pop)
```

- 明文长度：`max(0, BlockCount - 1) * BlockSize + LastBlockSize`
- 固定 32 字节密钥 `MLEKey`：
  ```text
  3B284C60BA389146342C51AC6B8DC6B1DE36EEAFA753A9FBAD0D0653408AC3B2
  ```
- 对 `data[21..]` 直接调用 `MLE.DecryptSlice(payload, MLEKey, plaintext, header.BlockSize, header.KeySeed)`。
- 注意：MLE 解出的 Lua 明文省略了标准 Lua 5.4 文件头（直接从 1 字节 Closure 开始），反编译前需补回标准 Lua 5.4 头。

### 6.2 旧版 AES-256-CBC 容器

- 若前 3 字节为 `FA E5 C0`，则紧跟 4 字节小端 `uint32 payloadLen`，密文在 `data[7 .. 7 + payloadLen]`；否则整段为密文。
- 算法：**AES-256-CBC（PKCS7）**
  - `Password = "UhpQKQT4xj+VZCY74SQd7klOeZDtW3d1YN6MAZLDgcc="`（UTF-8）
  - `Key = PBKDF2-HMAC-SHA256(password=Password, salt=SHA256(Password), iterations=100000, dkLen=32)`
  - `IV  = SHA256(Password || "iv")[0..16]`

---

## 7. 1.120 实测验证清单（自检参考）

如果你正在把上述算法接入自己的解包器，可用 1.120 预下载包快速回归以下策略点：

| 示例 PAK | Footer 策略号 | 对应算法与密钥槽 | 验证结果 |
| :--- | :-: | :--- | :--- |
| `pakchunk0-Android_ASTC_8_P.pak` | `0x10` (16) | RC5 + KeyId 1 | 索引 SHA-1 通过 |
| `pakchunk20/21/23/26-Android_ASTC_8_P.pak` | `0x14` (20) | RC5 + 文件名派生 | 索引 SHA-1 通过 |
| `pakchunk4-Android_ASTC_8_P.pak` | `0x1E` (30) | Speck + 文件名派生 | 索引 SHA-1 + 180 份配置表导出通过 |
| `pakchunk10/29/29optional-Android_ASTC_8_P.pak` | `0x1F` (31) | Salsa20 + KeyId 1 | 索引 SHA-1 通过 |
| `pakchunk100/100optional-Android_ASTC_8_P.pak` | `0x20` (32) | Salsa20 + KeyId 2 | 索引 SHA-1 通过 |
| `pakchunk12-Android_ASTC_8_P.pak` | `0x23` (35) | Salsa20 + 文件名派生 | 索引 SHA-1 + 13.7 KB 未压缩 `.bnk` 分段完整通过 |
| `pakchunk11/11optional-Android_ASTC_8_P.pak` | `0x29` (41) | ChaCha20 + KeyId 1 | 索引 SHA-1 + 409 KB 未压缩贴图解码通过 |
| `pakchunk27-Android_ASTC_8_P.pak` | `0x2A` (42) | ChaCha20 + KeyId 2 | 索引 SHA-1 通过 |
| `pakchunk24-Android_ASTC_8_P.pak` | `0x2B` (43) | ChaCha20 + KeyId 3 | 索引 SHA-1 通过 |
| `pakchunk22-Android_ASTC_8_P.pak` | `0x2C` (44) | ChaCha20 + KeyId 4 | 索引 SHA-1 通过 |
| `pakchunk6-Android_ASTC_8_P.pak` | `0x2D` (45) | ChaCha20 + 文件名派生 | 索引 SHA-1 通过 |

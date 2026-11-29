# 3D 衣柜接手文档（2026-11-30 晚）

给下一个接手的人。读完再动代码；里面每条"已验证"都附了怎么验，"未决"都附了候选方案与排除过的死路。

## 0. 一句话现状

RocoTools 的 `#/wardrobe` 能换装 1247 件散件 / 194 套套装（toon 着色 + 描边 + 放松站姿 + 逐配色切换），
但**清单里还残留上一轮 MatID 合成器写的 `_C` 映射，正常套装会出白块**——接手第一步就是重跑生成器把它清掉（见 §3.a）。

## 1. 资产与代码位置

- 生成器 `scripts/gen_wardrobe.py`（已入库）：pak → `RocoTools/public/wardrobe/{mesh,tex}` + `RocoTools/src/assets/data/wardrobe.json`。
  冷跑 15–25 分钟 / ~460MB，**不挂 update_game.ps1**，手工跑。增量：glb/webp/MI json 存在即跳过。
- 前端 `RocoTools/src/pages/Wardrobe.jsx`（RocoTools 整体不进 git）：懒加载路由 `#/wardrobe`，导航第 8 项。
- 解包器 `NrcUnpack/`（gitignore）：`--mesh`/`--paths-from`/`--inspect` 是这套流程的依赖。
- CUE4Parse fork `CUE4Parse_src/`（gitignore）：补丁入库在 `scripts/unpack/patches/`，其中
  `0003-umi-rkw-dynamicswitch-salvage.patch` = Roco 的 DynamicSwitch 尾部读崩时只丢尾部、保住 MI 属性块。
- 参考实现 `tools/ref/rocom-pets/`（whoisnian，口头授权）：`exporter/Materials.cs` 是材质还原的说明书（见 §5）。

## 2. 已修且浏览器验证过

| 问题 | 根因 | 修法 |
|---|---|---|
| 列表是编号没名字 | — | `FASHION_ITEM_CONF.id` 就是 Avatar 夹编号（`switch_id` 是异性夹），1175/1247 有配置名 |
| 整身偏深色像黑模 | 默认配色选了"最艳" | 默认 1 号配色，仅 1 号白模才退最艳；灯 1.7/1.5/0.7 |
| 手臂不见 | 姿势 66° 把手臂垂进躯干轮廓 | 35°（`rotateOnWorldAxis(Z, ∓0.62)`） |
| 姿势完全无效 | `clone(true)` 的 SkinnedMesh 骨架仍指向原 glb 骨骼 | `rebind()`：平行遍历映射骨骼 + 手抄 bindMatrix（**别调 `mesh.bind()`，这个 three 版本抛 calculateInverses**） |
| 贴图上下颠倒/前后片错位 | glTF UV 原点左上，TextureLoader 默认 flipY | `tex.flipY = false` |
| 连衣出棋盘格 | 连衣夹有 Cup+Ps 两组贴图，整件糊一张 | 按 MI 的 `BaseTex` 权威绑定（材质名→贴图），`_Im_` 内衬也纳入 |
| 换衣服脖子手臂变色 | 服装 glb 自带 `MI_PC1_By_*` 皮肤 primitive | 材质名命中身体贴图就回落身体贴图 |
| 黑短裤/黑背包轮廓 | 被隐藏默认件的描边壳没名字，隐藏逻辑跳过 | 描边材质照抄表面材质名 |
| 男号帽子藏掉女号默认帽 | 隐藏逻辑/已穿戴栏没按性别过滤 | 两处都只认当前性别 |
| 头饰落在脚边 | 插槽件自带 `Bone_TouShi_*` 骨链、根在原点 | 无 `Bip001-Pelvis` 骨骼 ⇒ 按 bbox 水平居中、底部 1.42m 摆放 |
| 23 件棋盘格 diffuse | 见 §5：mip0 真实内容就是占位棋盘 | 硬边密度>0.30 判定 → 中性灰 + 列表「待材质层」 |

## 3. 未决（按优先级）

### a. 套装白块回归 —— 接手第一件事
MatID 合成器（§5 的公式）会把**正常 diffuse 的 MatID 区域也刷白**，837 个材质全中招。
已加门控：合成只在 `WARDROBE_MATID=1` 时跑（`gen_wardrobe.py` step 3.5）。
**但最后一次成功 gen 是带合成器跑的，`wardrobe.json` 的 `mats` 里还留着 `_C` 映射。**
处理：`python scripts/gen_wardrobe.py`（不带环境变量）重跑一次（增量，~1 分钟），
然后浏览器穿一套多件套装确认无白块。剪枝逻辑已兼容 `_C` 名（`v[:-2]` 去后缀再比对 masked）。

### b. 套装点击先黑壳、加载慢
已改：装备并行 `Promise.all`（原先逐件 await）；回滚了描边 `depthWrite=false/renderOrder=-1` 实验
（该实验没修好棋盘格，反而让加载期先看到黑壳）。**未验证**，重跑 a 之后一起验。

### c. 套装缺眼镜/头饰
不是装备逻辑漏：套装引用的头饰/面饰编号（121001xx/122001xx 等）在客户端**没有 3D 网格**
（覆盖缺口：头饰 6/112、面饰 2/52、包挂饰 0/78、法杖 0/19，原始 spike 结论）。
已加 `suits[].total`，前端显示 `有网格件/总件数`。**未跑清单**（同 a 一条命令带上）。
想真补：查这些件是不是挂在别的命名（`SuitsPose`/挂件骨骼）下，或退而用 2D 图标在已穿戴栏占位。

### d. 头饰朝向
bbox 摆放位置对、朝向用件自身骨链，缺游戏里的插槽旋转；用户报"反转倒过来/没对齐"。
候选：对插槽件试 `rotation.z = π` / `rotation.x = π` 各截一张图定；或从同件的动作动画反推插座变换。
只有 6 件 Hi 有网格，值得修但别投入超过半小时。

## 4. 跑法速查

```bash
python scripts/gen_wardrobe.py            # 增量；清 _C 就用这条
WARDROBE_MATID=1 python scripts/gen_wardrobe.py   # 开合成器（当前已知会刷白正常件，别默认开）
rm -rf RocoTools/public/wardrobe/.raw RocoTools/public/wardrobe/tex && python scripts/gen_wardrobe.py
                                          # 换过解码逻辑后必须全量重导：.raw 里旧 png 会让导出器"已存在跳过"，坏解码会传染
cd RocoTools && npm run build             # 前端 sanity（Wardrobe 懒加载块 ~596KB）
```
浏览器验证：`http://127.0.0.1:5173/#/wardrobe`；改过 hooks 依赖或 import 后 HMR 不生效，**整页 reload**。

## 5. MatID / 材质还原调查结论（别再重复踩）

- 棋盘格 mip0 **不是解码 bug**：坏件与好件 pak 条目完全同构（V11/Zlib/ubulk 同 1,392,640 字节/22 块）。
  它是真实内容，游戏靠着色器替换那些区域。
- 替换规则不在 MI 参数里：翠顶夫人的 MI 无 `ColorID2..5`；父 `MI_Avatar_Object` 也没有；
  根 `M_C_Object` 的 `CachedExpressionData.Parameters` 里 **ColorID2..5 根默认 = FFFFFF 且 alpha=0**，
  ramp 行（`T_AllDebugRamp`）是近白照明色调。数据层推不出分区颜色。
- 根默认值**能读**（移植 his RootDefaults 的桥已验证）：`RuntimeEntries[1].ParameterInfos` 的名字数组与
  `VectorValues` 平行；GUID 配对可用（dress 的 `DebugID` GUID 命中根标量表同序位置）。
- 五档公式来自 `tools/ref/rocom-pets/exporter/Materials.cs`：MatID **R 通道**只有 0/76/127/178/255 五台阶，
  `材质ID = 1 + 5×(1−R)` ↔ `ColorID2..5 / RampID2..5 / SpecIntensity2..5`；他的 spike-s2 自认 `_ID`/ramp 在他渲染器里也还没接。
- 结论：真还原 = 在 three 里重写 `M_C_*` 材质图（成功率低），或接 whoisnian 的渲染器（Rust/wgpu→wasm，授权过，
  适合当独立查看器）。**两者都不建议现在做**；23 件灰模 + 「待材质层」标记是当前诚实的船状态。

## 6. 提交链与推送状态

- 已推：`… 226cfc7..ad0a318`（技能图标 / 衣柜生成器 / 命名 / 眼睛贴图 / BaseTex 绑定+0003 补丁）。
- 本地未推：`114148d` 套装+遮罩检测、`4caed5d` bbox 摆放、`3598ae9` 合成器+灰模、以及本次接手提交。
- 推送前照例确认 `恶魔叮.exe` 相关改动是否需要同步（衣柜纯 RocoTools，不涉及 exe）。

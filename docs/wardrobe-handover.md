# 3D 衣柜接手文档（2026-11-30 晚）

给下一个接手的人。读完再动代码；里面每条"已验证"都附了怎么验，"未决"都附了候选方案与排除过的死路。

## 0. 一句话现状

RocoTools 的 `#/wardrobe` 能换装 2189 件散件 / 304 套套装（toon 着色 + 描边 + 放松站姿 + 逐配色切换 +
套装自带发型/面饰），四个未决项已于 2026-11-30 晚全部关闭（见 §3）：`_C` 映射已清、套装无白块，头饰朝向/摆放已修。

## 1. 资产与代码位置

- **RocoTools 已于 2026-12-05 从本仓库拆出**，独立项目在 `E:\RocoTools`（独立 git 仓库，origin =
  `git@github.com:ccw627q/RocoTools.git`）。本仓库只留生成器，靠 `ROCO_TOOLS_HOME`（默认 `E:\RocoTools`）定位站点目录。
- 生成器 `scripts/gen_wardrobe.py`（已入库）：pak → `E:\RocoTools\public\wardrobe\{mesh,tex}` + `E:\RocoTools\src\assets\data\wardrobe.json`。
  冷跑 15–25 分钟 / ~460MB，**不挂 update_game.ps1**，手工跑。增量：glb/webp/MI json 存在即跳过。
- 前端 `E:\RocoTools\src\pages\Wardrobe.jsx`：懒加载路由 `#/wardrobe`，导航第 8 项。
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
| 乌拉塔这类头套穿上后默认帽子还在 | 默认帽 `MI_PC1_Ht_*` 的让位是靠**发型**(`Hr ⇒ Ht`)触发的,而 `conflictsOf(头套)` 会先把发型挤出 equipped,那条规则就没人触发了 | `Hg`/`Hp` 自己也要 `codes.add('Ht')`;帽子与头套本来就互斥,不会误藏玩家主动戴的帽子 |
| 换发型后女号那颗 R 字头饰悬在半空 | 默认头饰 `MI_PC2_Hi_*` 是长在默认头发上的独立 primitive,原先只有 `Ht/Hg/Hp` 会带走 `Hi`,换发型(`Hr`)把默认发藏了却留下 R 字 | `Hr` 同时 `codes.add('Hi')`(与 `Ht` 一起);PC1 身体没有 `Hi` primitive,加了无副作用 |
| 头饰落在脚边 | 插槽件没有共享骨架:静态 `SM_*`,或自带 `Bone_TouShi_*`/`Bone_CEC_*`/`Bone_CFC_*` 骨链、根在原点的蒙皮件;插槽偏移没导出 | **一律套身体 `Bip001-Head` 的绑定姿势矩阵**——顶点本来就是按头骨插槽局部空间导出的(+X 朝头顶、-Z 朝脸前),套上去即游戏内位置 |
| 测风蝉护目镜悬在头顶外、朝向反 | 旧兜底(绕 Z 硬转 90° + bbox 居中 + 底压 `headTop`)只算了"立正",没继承头骨朝向,还把件底抬到了发顶之上 | 兜底降级为身体节点尚未加载时的备用路径;走头骨矩阵后受影响的 10 件(测风蝉/裘卡/朔夜伊芙 × 男女)全部落位;`hx` 补偿见下一行 |
| 朔夜伊芙头饰卡在脖子上 | `hx`（HeadWearType 非 0 的抬升补偿）只在 `fd["skm"].startswith("SM_")` 那个分支里发，而它的头饰是 `SKM_PC*_Hi_12107201/22107201`——同样没有共享骨架、同样走头骨矩阵，却没拿到补偿 | 把 `hx` 移出 `SM_` 判断，只按 `hw_type.get(fd["skm"])` 和 `bb` 决定。表里 SKM 侧非 0 的就这 2 条（type 4/1），重跑后 4 件（含异色）拿到 `hx` 0.328/0.484，男女号各与官方立绘对上一致 |
| 23 件棋盘格 diffuse | **误判**：`to_webp` 拿 RGBA 直接 LANCZOS 缩放，Pillow 11+ 的 resize 按 alpha 预乘，而服装 `_D` 的 base alpha 大面积为 0（RGB 却是完整画面）→ RGB 被抹成近黑+彩噪，硬边判定把它认成占位棋盘 | `_D` 缩放前先 `convert("RGB")` 丢 alpha；重编后「待材质层」23 → 1（只剩 `PC2_Ge_20810901`，sat 0.045 的真灰度件） |
| 服装渲染成黑块/整件透明 | 同一个 alpha：three 把 map 的 alpha 乘进片元 alpha，面片不可见，只剩背面黑描边壳（用户报的「叮叮恶魔印象乱码黑块」） | 同上；`_ID`/`_M`/Ramp 这些遮罩类仍按 RGBA 走 |

## 3. 已关闭（2026-11-30 晚复查）

### a. 套装白块回归 —— 已修复
MatID 合成器（§5 的公式）会把**正常 diffuse 的 MatID 区域也刷白**，837 个材质全中招。
门控保留（合成只在 `WARDROBE_MATID=1` 时跑），本轮不带环境变量重跑生成器：
`mats` 里 4087 个 `_C` 映射清零、194/194 套补上 `total`，另删掉 2071 个孤儿 `_C.webp`（168.7MB）。
浏览器穿「魔法学院校服」验证无白块。

### b. 套装点击先黑壳、加载慢 —— 已处理
保留装备并行 `Promise.all`；描边 `depthWrite=false/renderOrder=-1` 实验保持回滚。
本轮重跑后套装加载正常，无黑壳。

### c. 套装缺眼镜/头饰 —— 已确认非 bug
套装引用的头饰/面饰编号（121001xx/122001xx 等）在客户端**没有 3D 网格**
（覆盖缺口：头饰 6/112、面饰 2/52、包挂饰 0/78、法杖 0/19，原始 spike 结论）。
清单已带 `suits[].total`，前端显示 `有网格件/总件数`（如「魔法学院校服 4/5 件」）。
想真补：查这些件是不是挂在别的命名（`SuitsPose`/挂件骨骼）下，或退而用 2D 图标在已穿戴栏占位。

### d. 头饰朝向/落点 —— 已修复
静态 `SM_` 头饰没有骨架，但顶点是按头骨插槽的局部空间导出的（+X 指头顶、-Z 指脸前）；
`place()` 直接套身体 `Bip001-Head` 的世界矩阵。`HEADWEAR_TYPE_CONF.HeadWearType≠0` 的一批
是绕自身中心建模的，再补一个局部抬升 `hx`（生成器按包围盒下沿对齐到帽檐 0.24 ≈ 世界 1.55）：
否则会落脖子（刨雪鹅）或半个陷进脑袋（小皮球）。`HEADWEAR_OFFSET_CONF` 只是按发型的微调，
不含基础插槽变换，别再走这条路。

### e. 2026-11-30 收尾修复
- 套装发型：解析 `FASHION_SUITS_CONF.lv_up_closet` 的「发型发色」→ `SALON_ITEM_CONF` → `Hr` 夹，
  按 icon 配色位建 163 件发型（默认发色跟套装一致）；type 10 的面饰/口罩按 id 精确补挂；
  异色套装沿用基础套装发型；items 2026→2189。
- 脸部：PC1 眉毛 primitive 的材质名在导出时丢了（`None`）→ 按 `MI_PC_Br` 的深棕 `#4F2317` 上色；
  脸部/眼球/眉毛不再生成描边壳；眼球改不受光材质（贴图自带虹膜明暗），侧面不再像黑窝；
  脸贴图用 `FaceTex(FM)` 暗部轻压 18% 补眼窝/鼻影（每次从原始 png 合成，幂等）。
- 切性别/切套装：`apply()` 加代次守卫，晚到的旧一轮资源加载直接丢弃；清理按性别过滤 + `allSettled`，
  旧帽子/旧性别整套件不会残留。
- 女号默认 R 字头饰（身体自带 `MI_PC2_Hi_*`）在戴帽子/头套/玩偶服时一并隐藏，避免从帽子里穿出。

## 4. 跑法速查

```bash
python scripts/gen_wardrobe.py            # 增量：贴图/材质清单**全量**递给 NrcUnpack，由它按 pak mtime 跳过未变项；
                                          # webp 再按「.raw 原图 mtime > webp mtime」决定重编 → 游戏改了老单品美术也会刷新
WARDROBE_MATID=1 python scripts/gen_wardrobe.py   # 开合成器（当前已知会刷白正常件，别默认开）
rm -rf /e/RocoTools/public/wardrobe/tex && python scripts/gen_wardrobe.py
                                          # **改了 to_webp 本身**时：png 和 webp 的 mtime 都没动，mtime 判据不会触发，
                                          # 必须删掉 webp（或 --force）才会重编；.raw 是好的就不用删
rm -rf /e/RocoTools/public/wardrobe/.raw /e/RocoTools/public/wardrobe/tex && python scripts/gen_wardrobe.py
                                          # 连 .raw 也坏过时的彻底重来（冷跑 15-25 分钟）
                                          # 网格仍是「glb 存在就跳过」，没做 mtime（glb 不是 pak 产物，没法直接比）
cd /e/RocoTools && npm run build          # 前端 sanity（Wardrobe 懒加载块 ~601KB）
```
浏览器验证：`http://127.0.0.1:5173/#/wardrobe`；改过 hooks 依赖或 import 后 HMR 不生效，**整页 reload**。

## 5. MatID / 材质还原调查结论（别再重复踩）

- 棋盘格 mip0 的结论**已于 2026-11-30 晚推翻**：当时比对了 pak 条目（坏件与好件同构，V11/Zlib/ubulk 同
  1,392,640 字节/22 块）就断定"mip0 真实内容是占位棋盘"——条目确实没问题，坏的是**我们自己的导出**：
  `to_webp` 用 RGBA 缩放被 alpha 预乘抹黑了 RGB。拿 `.raw` 原图核对即可看出（`T_PC1_Cup_1070250101_D`
  有 88.6% 像素 alpha=0，这些像素 RGB 均值是金色 (166,138,65)，整张是完整的金色蜂后甲）。
  也就是说 base.rgb 本来就带着颜色，不是靠 shader 替换出来的。
- 因此下面这条"分区颜色推不出来"只在**需要 MatID 分区细节**时成立，不构成灰模的理由：
  翠顶夫人的 MI 无 `ColorID2..5`；父 `MI_Avatar_Object` 也没有；
  根 `M_C_Object` 的 `CachedExpressionData.Parameters` 里 **ColorID2..5 根默认 = FFFFFF 且 alpha=0**，
  ramp 行（`T_AllDebugRamp`）是近白照明色调 → 数据层推不出分区颜色，但也不需要推。
- 根默认值**能读**（移植 his RootDefaults 的桥已验证）：`RuntimeEntries[1].ParameterInfos` 的名字数组与
  `VectorValues` 平行；GUID 配对可用（dress 的 `DebugID` GUID 命中根标量表同序位置）。
- 五档公式来自 `tools/ref/rocom-pets/exporter/Materials.cs`：MatID **R 通道**只有 0/76/127/178/255 五台阶，
  `材质ID = 1 + 5×(1−R)` ↔ `ColorID2..5 / RampID2..5 / SpecIntensity2..5`；他的 spike-s2 自认 `_ID`/ramp 在他渲染器里也还没接。
- 结论：接 whoisnian 的渲染器（Rust/wgpu→wasm，授权过，适合当独立查看器）或重写 `M_C_*` 材质图这两条路，
  原本是为了救 23 件灰模；**这个动机已经没了**（灰模只剩 1 件，且那件是真灰度）。剩下的收益只有
  金属高光/MatCap/分区细节这类锦上添花，**不建议现在做**。

## 6. 提交链与推送状态

- 已推：`… ad0a318..8075d24`（衣柜接手文档、套装发型/脸部修复、`auto_update.ps1` 的 `-WithWardrobe` 开关）。
  上面曾列的"本地未推"`114148d`/`4caed5d`/`3598ae9` 已随 `80024e4` 一并上去。
- 本轮：`to_webp` 对 `_D` 先转 RGB 再缩放（修黑块/灰模）+ 本文 §2/§5 的结论更正。
- 2026-12-05：RocoTools 整体搬出本仓库到 `E:\RocoTools`（独立仓库、独立对话维护），本仓库侧只把
  `auto_update.ps1` / `update_data.ps1` / `start_rocotools.ps1` / `scripts/gen_*.py` 的站点路径改成
  `ROCO_TOOLS_HOME`（默认 `E:\RocoTools`），并删掉 `.gitignore` 里的 `/RocoTools/`。
- 推送前照例确认 `恶魔叮.exe` 相关改动是否需要同步（衣柜纯 RocoTools，不涉及 exe）。

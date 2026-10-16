"""通过 pythonnet 调用 CUE4Parse 提取 Bin 配置"""
import os
import sys
from pathlib import Path

# 配置 pythonnet 使用 .NET Core
os.environ["DOTNET_ROOT"] = r"C:\Program Files\dotnet"
os.environ["PYTHONNET_RUNTIME"] = "coreclr"

import clr
from System import String, IntPtr
from System.Reflection import Assembly

# 找到 CUE4Parse 1.2.0 (net8.0) 的 DLL
cue4parse_dll = Path(os.environ["TEMP"]) / "cue4parse-1.2.0" / "lib" / "net8.0" / "CUE4Parse.dll"
print(f"Loading: {cue4parse_dll}")

# 加载 DLL
clr.AddReference(str(cue4parse_dll))

# 看看有哪些类型
asm = Assembly.LoadFile(str(cue4parse_dll))
types = asm.GetTypes()
egame_type = None
for t in types:
    if t.Name == "EGame":
        egame_type = t
        print(f"\nEGame values:")
        for name in [f.Name for f in t.GetFields() if f.IsLiteral]:
            print(f"  {name}")
        break

if not egame_type:
    print("EGame type not found!")
    sys.exit(1)

# 检查有没有 RocoKingdomWorld
has_roco = any("Roco" in f.Name for f in egame_type.GetFields() if f.IsLiteral)
print(f"\nHas RocoKingdomWorld: {has_roco}")

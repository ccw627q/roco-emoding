# -*- coding: utf-8 -*-
"""监听 debug 流,记录全部应用层消息(opcode/dir/name/len),用于定位大师局
加载界面(敌方 6 只精灵)数据的真实消息。战斗 opcode 行尾加 * 标记。
输出 E:\\rocom-capture\\pvp_all.log。断线自动重连。"""
import json
import time
import urllib.request

URL = "http://localhost:4939/api/stream?all=1&debug=1"
LOG = r"E:\rocom-capture\pvp_all.log"
BATTLE_OPS = {"0x131a", "0x1316", "0x1324", "0x13fc", "0x13f3", "0x132c"}


def ts():
    return time.strftime("%H:%M:%S")


def log(line):
    with open(LOG, "a", encoding="utf-8") as f:
        f.write(line + "\n")


def main():
    log(f"[{ts()}] ===== ALL WATCH START =====")
    while True:
        try:
            resp = urllib.request.urlopen(URL, timeout=30)
            buf = b""
            while True:
                chunk = resp.read(1)
                if not chunk:
                    break
                buf += chunk
                if buf.endswith(b"\n\n"):
                    line = buf.decode("utf-8", "replace").strip()
                    buf = b""
                    if not line.startswith("data: "):
                        continue
                    try:
                        msg = json.loads(line[6:])
                    except Exception:
                        continue
                    d = msg.get("data") or {}
                    op = d.get("opcode", "")
                    if not op:
                        continue
                    mark = " *" if op in BATTLE_OPS else ""
                    log(f"[{ts()}] {op} dir={d.get('dir')} name={d.get('name')} "
                        f"len={d.get('len')} acct={d.get('account','')}{mark}")
        except KeyboardInterrupt:
            return
        except Exception as e:
            log(f"[{ts()}] ! error: {e} (retry 2s)")
            time.sleep(2)


if __name__ == "__main__":
    main()

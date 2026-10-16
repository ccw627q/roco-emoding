# -*- coding: utf-8 -*-
"""监听 debug 流,确认 PVP 期间是否收到 0x131a(=4890 回合开始)及其它战斗 opcode。
输出 E:\\rocom-capture\\pvp_131a.log。断线自动重连。"""
import json
import time
import urllib.request

URL = "http://localhost:4939/api/stream?all=1&debug=1"
LOG = r"E:\rocom-capture\pvp_131a.log"
BATTLE_OPS = {"0x131a", "0x1316", "0x1324", "0x13fc", "0x13f3", "0x132c"}


def log(line):
    with open(LOG, "a", encoding="utf-8") as f:
        f.write(line + "\n")


def main():
    log(f"[{time.strftime('%H:%M:%S')}] ===== 131A WATCH START =====")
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
                    if op in BATTLE_OPS:
                        log(f"[{time.strftime('%H:%M:%S')}] {op} dir={d.get('dir')} name={d.get('name')} len={d.get('len')} acct={d.get('account','')}")
        except KeyboardInterrupt:
            return
        except Exception as e:
            log(f"[{time.strftime('%H:%M:%S')}] ! error: {e} (retry 2s)")
            time.sleep(2)


if __name__ == "__main__":
    main()

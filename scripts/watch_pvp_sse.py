# -*- coding: utf-8 -*-
"""实时订阅 rocom-capture 的 SSE(/api/stream?all=1),记录每回合敌方技能收集进度。

输出追加到 E:\\rocom-capture\\pvp_watch.log:
  - 每条 pvp 事件一行:时间 round state 敌方宠 技能数/技能名
  - round 递增时打「回合结束」汇总行(上一回合结束时敌方已集齐几个技能)
  - state=done 时打最终汇总
断线自动重连(必须全程保持订阅,Hub 无订阅者时不推消息)。
"""
import json
import sys
import time
import urllib.request

URL = "http://localhost:4939/api/stream?all=1"
LOG = r"E:\rocom-capture\pvp_watch.log"


def log(line: str):
    with open(LOG, "a", encoding="utf-8") as f:
        f.write(line + "\n")


def ts():
    return time.strftime("%H:%M:%S")


def foe_info(data):
    foe = data.get("foe") or {}
    pet = foe.get("pet") or {}
    skills = pet.get("skills") or []
    return pet.get("name", "?"), pet.get("petId", 0), [s.get("name") or s.get("id") for s in skills]


def main():
    log(f"[{ts()}] ===== WATCH START (subscribing {URL}) =====")
    last_round = None
    last_foe = ("?", 0, [])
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
                    if msg.get("type") != "pvp":
                        continue
                    data = msg.get("data") or {}
                    rnd = data.get("round", 0)
                    state = data.get("state", "")
                    name, pid, skills = foe_info(data)
                    log(f"[{ts()}] round={rnd} state={state} foe={name}(id={pid}) skills={len(skills)}/4 {skills}")
                    if last_round is not None and rnd > last_round:
                        ln, lp, ls = last_foe
                        log(f"[{ts()}] >>> 回合{last_round}结束: 敌方({ln})技能 {len(ls)}/4 {ls}"
                            + ("  [已集齐]" if len(ls) >= 4 else "  [缺" + str(4 - len(ls)) + "]"))
                    if state == "done":
                        log(f"[{ts()}] >>> 战斗结束: 敌方最终({name})技能 {len(skills)}/4 {skills}")
                        last_round = None
                    else:
                        last_round = rnd
                    last_foe = (name, pid, skills)
        except KeyboardInterrupt:
            log(f"[{ts()}] ===== WATCH STOP (ctrl-c) =====")
            return
        except Exception as e:
            log(f"[{ts()}] ! stream error: {e} (reconnect in 2s)")
            time.sleep(2)


if __name__ == "__main__":
    main()

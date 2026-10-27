// 实时 PVP 状态观察器:连接恶魔叮的 SSE,把 type=pvp 的完整状态按 JSONL 追加到文件。
// 用法: node tools/pvpwatch/watch_pvp_sse.mjs [输出文件]
// 默认输出 tools/tmp/pvp_sse_watch.log;需先启动 恶魔叮.exe 并开始抓包。
// SSE 没有历史回放,请在目标对局开始前运行。
import fs from 'node:fs'
import path from 'node:path'

const URL = process.env.PVP_STREAM_URL || 'http://127.0.0.1:4939/api/stream?all=1'
const outPath = process.argv[2] || path.join('tools', 'tmp', 'pvp_sse_watch.log')
fs.mkdirSync(path.dirname(outPath), { recursive: true })
const out = fs.createWriteStream(outPath, { flags: 'a' })

function line(o) {
  const d = o.data
  const pet = (t) => t?.pet ? `${t.pet.name || '?'} ${t.pet.hp ?? '?'}/${t.pet.maxHp ?? '?'}` : '—'
  const ts = new Date().toLocaleTimeString('zh-CN', { hour12: false })
  return `[${ts}] bid=${d.bid ?? '?'} r=${d.round ?? '?'} me=${pet(d.me)} foe=${pet(d.foe)}`
}

async function run() {
  for (;;) {
    try {
      const res = await fetch(URL, { headers: { Accept: 'text/event-stream' } })
      if (!res.ok || !res.body) throw new Error(`HTTP ${res.status}`)
      console.log(`[pvpwatch] connected ${URL} -> ${outPath}`)
      const dec = new TextDecoder()
      let buf = ''
      for await (const chunk of res.body) {
        buf += dec.decode(chunk, { stream: true })
        let i
        while ((i = buf.indexOf('\n\n')) >= 0) {
          const ev = buf.slice(0, i)
          buf = buf.slice(i + 2)
          if (!ev.startsWith('data: ')) continue
          let o
          try { o = JSON.parse(ev.slice(6)) } catch { continue }
          if (o.type !== 'pvp' || !o.data) continue
          out.write(JSON.stringify({ ts: Date.now(), ...o.data }) + '\n')
          console.log(line(o))
        }
      }
    } catch (e) {
      console.error(`[pvpwatch] ${e.message}; retry in 2s`)
    }
    await new Promise((r) => setTimeout(r, 2000))
  }
}

run()

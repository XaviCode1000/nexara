// Captures the mockup and checks each screen with Obscura (CDP).
// Usage: OBSCURA=/path/to/obscura node --experimental-websocket capture.mjs <output folder>
import { spawn } from 'node:child_process'
import { writeFileSync, mkdirSync, readFileSync } from 'node:fs'
import { createServer } from 'node:http'
import { build } from './build.mjs'
build()
const out = process.argv[2], CTL = process.env.CTL ?? '1', U = new URL('.', import.meta.url).pathname; mkdirSync(out, { recursive: true })
const web = createServer((_, r) => { r.setHeader('content-type', 'text/html; charset=utf-8'); r.end(readFileSync(U + 'mockup.html')) }).listen(8123, '127.0.0.1')
const o = spawn(process.env.OBSCURA ?? 'obscura', ['serve', '--port', '9333', '--allow-private-network'], { stdio: 'ignore' })
const sleep = ms => new Promise(r => setTimeout(r, ms))
let v; for (let i = 0; i < 40 && !v; i++) { await sleep(150); v = await fetch('http://127.0.0.1:9333/json/version').then(r => r.json()).catch(() => null) }
const ws = new WebSocket(v.webSocketDebuggerUrl); await new Promise((r, j) => { ws.onopen = r; ws.onerror = j })
let id = 0; const w = new Map()
ws.onmessage = e => { const m = JSON.parse(e.data); if (w.has(m.id)) { w.get(m.id)(m); w.delete(m.id) } }
const cdp = (method, params = {}, sessionId) => new Promise((r, j) => { const n = ++id; w.set(n, m => m.error ? j(Error(method + ': ' + m.error.message)) : r(m.result)); ws.send(JSON.stringify({ id: n, method, params, sessionId })) })
let n = 0; const failed = [], ok = (c, m) => { n++; if (!c) failed.push(m) }
ok(!/(margin|padding|border|inset)-(left|right)|text-align:\s*(left|right)|float:/.test(readFileSync(U + 'mockup.src.html', 'utf8')), 'physical CSS property')
const cases = []
for (const l of ['fr', 'ar', 'en']) for (const s of [['wide', 1280, 720], ['mobile', 390, 844]]) for (const [k, h] of [['map', 'view=map'], ['detail7', 'view=map&asset=7'], ['detail2', 'view=map&asset=2'], ['alerts', 'view=alerts'], ['disconnections', 'view=disconnections&scene=platform'], ['offline', 'view=map&scene=offline']]) cases.push([l, s, k, h])
try {
  for (const [l, [sn, W, H], k, h] of cases) {
    const { targetId } = await cdp('Target.createTarget', { url: 'about:blank' }), { sessionId: S } = await cdp('Target.attachToTarget', { targetId, flatten: true })
    await cdp('Emulation.setDeviceMetricsOverride', { width: W, height: H, deviceScaleFactor: 1, mobile: false }, S)
    await cdp('Page.enable', {}, S); await cdp('Page.navigate', { url: `http://127.0.0.1:8123/#ctl=${CTL}&lang=${l}&${h}` }, S); await sleep(250)
    const e = `JSON.stringify((()=>{const d=document,r=d.documentElement,all=[...d.querySelectorAll('body *')];return{dir:r.dir,lang:r.lang,w:innerWidth,over:r.scrollWidth-innerWidth,hasList:(d.querySelector('.list')||{getBoundingClientRect:()=>({height:0})}).getBoundingClientRect().height>0,rows:d.querySelectorAll('.row').length,txt:d.body.innerText||d.body.textContent,loose:[...d.querySelectorAll('main,#ban')].flatMap(m=>{const o=[],f=x=>{for(const c of x.childNodes)c.nodeType==3?/\\d/.test(c.data)&&!c.parentElement.closest('bdi,script')&&o.push(c.data):f(c)};f(m);return o}),clipped:all.filter(b=>b.tagName=="BUTTON"&&b.scrollWidth>b.clientWidth+1).map(b=>b.textContent+" +"+(b.scrollWidth-b.clientWidth)),small:all.filter(b=>b.tagName=='BUTTON'&&b.getBoundingClientRect().height>0&&b.getBoundingClientRect().height<40).length}})())`
    const r = JSON.parse((await cdp('Runtime.evaluate', { expression: e, returnByValue: true }, S)).result.value), id = `${l}_${sn}_${k}`
    ok(r.dir === (l === 'ar' ? 'rtl' : 'ltr') && r.lang === l, `${id}: dir/lang ${r.dir}/${r.lang}`)
    if (sn === 'mobile' && k.startsWith('detail')) ok(!r.hasList, `${id}: the list covers the detail panel`); ok(r.w === W, `${id}: width ${r.w}`); ok(r.over <= 0, `${id}: overflows by ${r.over}px`)
    ok(!/\{\w+\}|undefined|NaN|Invalid/.test(r.txt), `${id}: unresolved variable`)
    ok(!/\b[AP]M\b|[صم]\s*$/m.test(r.txt.replace(/\s/g, ' ')), `${id}: 12-hour time`)
    const loose = r.loose.filter(s => !/^(Silence 1 h|Silence for 1 h)$/.test(s)); ok(!loose.length, `${id}: unisolated number ${JSON.stringify(loose)}`)
    ok(!r.clipped.length, `${id}: clipped text ${r.clipped}`); ok(r.small === 0, `${id}: ${r.small} buttons shorter than 40 px`)
    const p = await cdp('Page.captureScreenshot', { format: 'png' }, S); writeFileSync(`${out}/${id}.png`, Buffer.from(p.data, 'base64'))
    await cdp('Target.closeTarget', { targetId })
  }
} finally { ws.close(); o.kill(); web.close() }
console.log(`${cases.length} screens; ${n - failed.length} of ${n} checks passed`); failed.forEach(m => console.log('FAIL', m)); process.exit(failed.length ? 1 : 0)

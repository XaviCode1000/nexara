// Captura la maqueta y comprueba cada pantalla con Obscura (CDP).
// Uso: OBSCURA=/ruta/obscura node --experimental-websocket capturar.mjs <carpeta de salida>
import { spawn } from 'node:child_process'
import { writeFileSync, mkdirSync, readFileSync } from 'node:fs'
import { createServer } from 'node:http'
import { construir } from './construir.mjs'
construir()
const out = process.argv[2], CTL = process.env.CTL ?? '1', U = new URL('.', import.meta.url).pathname; mkdirSync(out, { recursive: true })
const web = createServer((_, r) => { r.setHeader('content-type', 'text/html; charset=utf-8'); r.end(readFileSync(U + 'maqueta.html')) }).listen(8123, '127.0.0.1')
const o = spawn(process.env.OBSCURA ?? 'obscura', ['serve', '--port', '9333', '--allow-private-network'], { stdio: 'ignore' })
const sleep = ms => new Promise(r => setTimeout(r, ms))
let v; for (let i = 0; i < 40 && !v; i++) { await sleep(150); v = await fetch('http://127.0.0.1:9333/json/version').then(r => r.json()).catch(() => null) }
const ws = new WebSocket(v.webSocketDebuggerUrl); await new Promise((r, j) => { ws.onopen = r; ws.onerror = j })
let id = 0; const w = new Map()
ws.onmessage = e => { const m = JSON.parse(e.data); if (w.has(m.id)) { w.get(m.id)(m); w.delete(m.id) } }
const cdp = (method, params = {}, sessionId) => new Promise((r, j) => { const n = ++id; w.set(n, m => m.error ? j(Error(method + ': ' + m.error.message)) : r(m.result)); ws.send(JSON.stringify({ id: n, method, params, sessionId })) })
let n = 0; const mal = [], ok = (c, m) => { n++; if (!c) mal.push(m) }
ok(!/(margin|padding|border|inset)-(left|right)|text-align:\s*(left|right)|float:/.test(readFileSync(U + 'maqueta.src.html', 'utf8')), 'propiedad física de CSS')
const casos = []
for (const l of ['fr', 'ar', 'en']) for (const s of [['ancho', 1280, 720], ['movil', 390, 844]]) for (const [k, h] of [['mapa', 'view=map'], ['ficha7', 'view=map&asset=7'], ['ficha2', 'view=map&asset=2'], ['alertas', 'view=alerts'], ['cortes', 'view=disconnections&scene=platform'], ['offline', 'view=map&scene=offline']]) casos.push([l, s, k, h])
try {
  for (const [l, [sn, W, H], k, h] of casos) {
    const { targetId } = await cdp('Target.createTarget', { url: 'about:blank' }), { sessionId: S } = await cdp('Target.attachToTarget', { targetId, flatten: true })
    await cdp('Emulation.setDeviceMetricsOverride', { width: W, height: H, deviceScaleFactor: 1, mobile: false }, S)
    await cdp('Page.enable', {}, S); await cdp('Page.navigate', { url: `http://127.0.0.1:8123/#ctl=${CTL}&lang=${l}&${h}` }, S); await sleep(250)
    const e = `JSON.stringify((()=>{const d=document,r=d.documentElement,all=[...d.querySelectorAll('body *')];return{dir:r.dir,lang:r.lang,w:innerWidth,over:r.scrollWidth-innerWidth,lista:(d.querySelector('.list')||{getBoundingClientRect:()=>({height:0})}).getBoundingClientRect().height>0,filas:d.querySelectorAll('.row').length,txt:d.body.innerText||d.body.textContent,sueltos:[...d.querySelectorAll('main,#ban')].flatMap(m=>{const o=[],f=x=>{for(const c of x.childNodes)c.nodeType==3?/\\d/.test(c.data)&&!c.parentElement.closest('bdi,script')&&o.push(c.data):f(c)};f(m);return o}),corta:all.filter(b=>b.tagName=="BUTTON"&&b.scrollWidth>b.clientWidth+1).map(b=>b.textContent+" +"+(b.scrollWidth-b.clientWidth)),peq:all.filter(b=>b.tagName=='BUTTON'&&b.getBoundingClientRect().height>0&&b.getBoundingClientRect().height<40).length}})())`
    const r = JSON.parse((await cdp('Runtime.evaluate', { expression: e, returnByValue: true }, S)).result.value), id = `${l}_${sn}_${k}`
    ok(r.dir === (l === 'ar' ? 'rtl' : 'ltr') && r.lang === l, `${id}: dir/lang ${r.dir}/${r.lang}`)
    if (sn === 'movil' && k.startsWith('ficha')) ok(!r.lista, `${id}: la lista tapa la ficha`); ok(r.w === W, `${id}: ancho ${r.w}`); ok(r.over <= 0, `${id}: desborda ${r.over}px`)
    ok(!/\{\w+\}|undefined|NaN|Invalid/.test(r.txt), `${id}: variable sin resolver`)
    ok(!/\b[AP]M\b|[صم]\s*$/m.test(r.txt.replace(/\s/g, ' ')), `${id}: hora de 12 h`)
    const suel = r.sueltos.filter(s => !/^(Silence 1 h|Silence for 1 h)$/.test(s)); ok(!suel.length, `${id}: cifra sin aislar ${JSON.stringify(suel)}`)
    ok(!r.corta.length, `${id}: texto cortado ${r.corta}`); ok(r.peq === 0, `${id}: ${r.peq} botones de menos de 40 px`)
    const p = await cdp('Page.captureScreenshot', { format: 'png' }, S); writeFileSync(`${out}/${id}.png`, Buffer.from(p.data, 'base64'))
    await cdp('Target.closeTarget', { targetId })
  }
} finally { ws.close(); o.kill(); web.close() }
console.log(`${casos.length} pantallas; ${n - mal.length} de ${n} comprobaciones correctas`); mal.forEach(m => console.log('FALLA', m)); process.exit(mal.length ? 1 : 0)

// Embeds messages.json into the mockup so it can open without a server.
import { readFileSync, writeFileSync } from 'node:fs'
import { pathToFileURL } from 'node:url'
const U = new URL('.', import.meta.url).pathname
export const build = () => writeFileSync(U + 'mockup.html', readFileSync(U + 'mockup.src.html', 'utf8').replace('/*MESSAGES*/{}', () => JSON.stringify(JSON.parse(readFileSync(U + 'messages.json'))).replace(/</g, '\\u003c')))
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) build()

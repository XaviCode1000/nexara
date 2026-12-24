// Mete mensajes.json dentro de la maqueta para que se abra sin servidor.
import { readFileSync, writeFileSync } from 'node:fs'
const U = new URL('.', import.meta.url).pathname
export const construir = () => writeFileSync(U + 'maqueta.html', readFileSync(U + 'maqueta.src.html', 'utf8').replace('/*MENSAJES*/{}', () => JSON.stringify(JSON.parse(readFileSync(U + 'mensajes.json'))).replace(/</g, '\\u003c')))

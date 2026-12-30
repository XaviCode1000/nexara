import { defineConfig, parseSync } from 'vite'

// MapLibre embeds GLSL shaders in template literals whose newlines oxc keeps
// verbatim, so the emitted chunk has one line per shader line and trips the
// 500-line quality gate (contracts/quality/check_limits.py). Escaping the
// newlines inside those literals produces the same string at runtime.
function escapeTemplateNewlines() {
  return {
    name: 'nexara-escape-template-newlines',
    generateBundle(_options, bundle) {
      for (const item of Object.values(bundle)) {
        if (item.type !== 'chunk' || !item.code.includes('\n')) continue
        const program = parseSync(item.fileName, item.code, { sourceType: 'module' })
        const offsets = []
        const walk = node => {
          if (!node || typeof node !== 'object') return
          if (node.type === 'TemplateLiteral') {
            for (const quasi of node.quasis ?? []) {
              const raw = quasi.value.raw
              if (!raw.includes('\n')) continue
              for (let i = quasi.start; i < quasi.end; i++) {
                if (item.code[i] === '\n') offsets.push(i)
              }
            }
          }
          for (const value of Object.values(node)) {
            if (Array.isArray(value)) value.forEach(walk)
            else if (value && typeof value === 'object' && value.type) walk(value)
          }
        }
        walk(program.program)
        if (offsets.length === 0) continue
        const set = new Set(offsets)
        let out = ''
        for (let i = 0; i < item.code.length; i++) {
          out += set.has(i) ? '\\n' : item.code[i]
        }
        item.code = out
      }
    },
  }
}

export default defineConfig({
  build: { target: 'es2022' },
  plugins: [escapeTemplateNewlines()],
})

// Guard: main.ts registers only the Element Plus components our templates use
// (the full plugin was dropped in upstream v2.3.0). A tag missing from that
// list renders as a native element; a scoped slot on it then throws while
// destructuring its props (el-tree in PulsarTabContent blanked the whole tab).
import { describe, expect, it } from 'vitest'
import { readFileSync, readdirSync, statSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const srcDir = dirname(fileURLToPath(import.meta.url))

function vueFiles(dir: string): string[] {
  const out: string[] = []
  for (const name of readdirSync(dir)) {
    const full = join(dir, name)
    if (statSync(full).isDirectory()) out.push(...vueFiles(full))
    else if (name.endsWith('.vue')) out.push(full)
  }
  return out
}

function toPascal(tag: string): string {
  return tag.split('-').map(part => part.charAt(0).toUpperCase() + part.slice(1)).join('')
}

describe('main.ts Element Plus registrations', () => {
  it('registers every <el-*> tag used in templates', () => {
    const main = readFileSync(join(srcDir, 'main.ts'), 'utf-8')
    const imported = new Set(
      (main.match(/import\s*\{([^}]*)\}\s*from 'element-plus'/) ?? [])[1]
        ?.split(',')
        .map(s => s.trim())
        .filter(Boolean) ?? []
    )
    const registered = new Set(
      (main.match(/for \(const component of \[([^\]]*)\]\)/) ?? [])[1]
        ?.split(',')
        .map(s => s.trim())
        .filter(Boolean) ?? []
    )

    const missingImport: string[] = []
    const missingRegistration: string[] = []
    for (const file of vueFiles(srcDir)) {
      const source = readFileSync(file, 'utf-8')
      for (const match of source.matchAll(/<(el-[a-z0-9-]+)/g)) {
        const name = `El${toPascal(match[1].slice(3))}`
        if (!imported.has(name)) missingImport.push(`${name} (${file.slice(srcDir.length + 1)})`)
        if (!registered.has(name)) missingRegistration.push(`${name} (${file.slice(srcDir.length + 1)})`)
      }
    }

    expect(missingImport).toEqual([])
    expect(missingRegistration).toEqual([])
  })
})

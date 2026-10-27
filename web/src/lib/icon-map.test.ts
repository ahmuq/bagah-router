/**
 * Every icon name a view asks for must exist in the map.
 *
 * An unmapped name renders a neutral circle, which is safe at runtime and
 * invisible in a build: the page loads, the button works, and the glyph is
 * simply wrong. This test reads the map out of Icon.svelte and the names out of
 * every call site — literal `name="…"` and the string literals inside ternaries
 * — so a missing entry fails the suite instead of shipping as a dot.
 */
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'bun:test'

const SRC = join(import.meta.dirname, '..')

function walk(dir: string): string[] {
  const out: string[] = []
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry)
    if (statSync(full).isDirectory()) out.push(...walk(full))
    else if (entry.endsWith('.svelte')) out.push(full)
  }
  return out
}

function mappedNames(): Set<string> {
  const icon = readFileSync(join(SRC, 'lib/ui/Icon.svelte'), 'utf8')
  const names = new Set<string>()
  for (const match of icon.matchAll(/^\s{4}([a-z0-9_]+):/gm)) names.add(match[1])
  return names
}

function requestedNames(): { name: string; file: string }[] {
  const requested: { name: string; file: string }[] = []
  for (const file of walk(SRC)) {
    const source = readFileSync(file, 'utf8')
    // Static value: <Icon name="close" …>
    for (const match of source.matchAll(/<Icon\s+name="([a-z0-9_]+)"/g)) {
      requested.push({ name: match[1], file })
    }
    // Dynamic value: <Icon name={cond ? 'close' : 'check'}>
    for (const tag of source.matchAll(/<Icon\s+name=\{([^}]*)\}/g)) {
      // Comparison operands ('base' in `copied === 'base' ? …`) are values, not
      // icon names; drop them before reading the string literals.
      const expression = tag[1].replace(/[\w.$]+\s*===?\s*'[a-z0-9_]+'/g, '')
      for (const literal of expression.matchAll(/'([a-z0-9_]+)'/g)) {
        requested.push({ name: literal[1], file })
      }
    }
  }
  return requested
}

describe('icon map', () => {
  it('maps every name a view asks for', () => {
    const mapped = mappedNames()
    const missing = requestedNames().filter((entry) => !mapped.has(entry.name))
    const unique = [...new Set(missing.map((entry) => `${entry.name} (${entry.file.replace(SRC, '')})`))]
    expect(unique).toEqual([])
  })
})

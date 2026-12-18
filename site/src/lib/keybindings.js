// Reads KEYBINDINGS.md at build time, so the site lists the same keys as
// the repository's documentation.
import source from '../../../KEYBINDINGS.md?raw'

// splitKeys turns "`j` / `k`, `↓` / `↑`" into keycaps and the text between them.
export function splitKeys(cell) {
  const parts = []
  const pattern = /`([^`]+)`/g
  let last = 0
  let match
  while ((match = pattern.exec(cell))) {
    if (match.index > last) parts.push({ text: cell.slice(last, match.index) })
    parts.push({ key: match[1] })
    last = pattern.lastIndex
  }
  if (last < cell.length) parts.push({ text: cell.slice(last) })
  return parts
}

// plain removes Markdown links and code marks from a description.
export function plain(text) {
  return text.replace(/\[([^\]]+)\]\([^)]+\)/g, '$1').replace(/\*\*([^*]+)\*\*/g, '$1')
}

function cells(line) {
  return line
    .trim()
    .replace(/^\||\|$/g, '')
    .split(/(?<!\\)\|/)
    .map((cell) => cell.trim().replace(/\\\|/g, '|'))
}

// sections returns every table of the document with the heading above it.
// "Dialogs and overlays" has a third column, the place; an empty one
// continues the place of the row above.
export function sections(markdown = source) {
  const result = []
  let heading = ''
  let current = null
  for (const line of markdown.split('\n')) {
    const h = line.match(/^(#{2,3}) (.+)/)
    if (h) {
      heading = h[2]
      current = null
      continue
    }
    if (!line.startsWith('|')) {
      current = null
      continue
    }
    const row = cells(line)
    if (row.every((cell) => /^-+$/.test(cell))) continue
    if (!current) {
      current = { title: heading === 'How the keys work' ? 'Everywhere' : heading, rows: [], header: row }
      result.push(current)
      continue
    }
    if (row.length === 3) {
      const where = row[0] || current.rows.at(-1)?.where || ''
      current.rows.push({ where: plain(where), keys: splitKeys(row[1]), action: splitKeys(plain(row[2])) })
    } else {
      current.rows.push({ keys: splitKeys(row[0]), action: splitKeys(plain(row[1])) })
    }
  }
  return result
}

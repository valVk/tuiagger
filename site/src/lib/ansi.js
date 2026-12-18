// Turns the ANSI-colored screens of tuiagger into lines of styled runs.
// The app uses only SGR codes for bold, dim, reverse and the 16 colors.

const names = ['black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white']

function colorOf(code) {
  if (code >= 30 && code <= 37) return names[code - 30]
  if (code >= 90 && code <= 97) return 'bright-' + names[code - 90]
  return null
}

function backgroundOf(code) {
  if (code >= 40 && code <= 47) return names[code - 40]
  if (code >= 100 && code <= 107) return 'bright-' + names[code - 100]
  return null
}

function apply(state, params) {
  const codes = params === '' ? [0] : params.split(';').map(Number)
  for (const code of codes) {
    if (code === 0) Object.assign(state, { bold: false, dim: false, reverse: false, fg: null, bg: null })
    else if (code === 1) state.bold = true
    else if (code === 2) state.dim = true
    else if (code === 7) state.reverse = true
    else if (code === 22) state.bold = state.dim = false
    else if (code === 27) state.reverse = false
    else if (code === 39) state.fg = null
    else if (code === 49) state.bg = null
    else if (colorOf(code)) state.fg = colorOf(code)
    else if (backgroundOf(code)) state.bg = backgroundOf(code)
  }
}

function styleOf(state) {
  let fg = state.fg ? `var(--ansi-${state.fg})` : 'var(--term-fg)'
  let bg = state.bg ? `var(--ansi-${state.bg})` : null
  if (state.reverse) {
    ;[fg, bg] = [bg || 'var(--term-bg)', fg]
  }
  const style = { color: fg }
  if (bg) style.backgroundColor = bg
  if (state.bold) style.fontWeight = 700
  if (state.dim) style.opacity = 0.6
  return style
}

// parseScreen returns one array of { text, style } runs per line.
export function parseScreen(screen) {
  const state = { bold: false, dim: false, reverse: false, fg: null, bg: null }
  return screen.split('\n').map((line) => {
    const runs = []
    const pattern = /\x1b\[([0-9;]*)m/g
    let last = 0
    let match
    const push = (text) => {
      if (text) runs.push({ text, style: styleOf(state) })
    }
    while ((match = pattern.exec(line))) {
      push(line.slice(last, match.index))
      apply(state, match[1])
      last = pattern.lastIndex
    }
    push(line.slice(last))
    return runs
  })
}

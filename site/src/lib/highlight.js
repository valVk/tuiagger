// A small highlighter for the guides' examples: JavaScript, JSON and
// name=value lines, with {{variables}} marked in all of them. It uses the
// terminal palette, as tuiagger does for its own JSON.

const rules = [
  // Not the // of a URL.
  ['comment', /(?<![:\w])\/\/[^\n]*/y],
  ['variable', /\{\{[^}\n]+\}\}/y],
  ['string', /'(?:[^'\\\n]|\\.)*'|"(?:[^"\\\n{]|\\.|\{(?!\{))*"|`(?:[^`\\]|\\.)*`/y],
  ['keyword', /\b(?:const|let|var|function|return|if|else|true|false|null|undefined)\b/y],
  ['api', /\b(?:pm|console)(?:\.[A-Za-z_]\w*)*/y],
  ['number', /\b\d+(?:\.\d+)?\b/y],
  ['name', /^[A-Za-z_][\w-]*(?==)/my],
]

// highlight splits code into { text, kind } tokens; kind is null for plain text.
export function highlight(code) {
  const tokens = []
  let plain = ''
  let i = 0
  outer: while (i < code.length) {
    for (const [kind, pattern] of rules) {
      pattern.lastIndex = i
      const match = pattern.exec(code)
      if (match && match[0]) {
        if (plain) tokens.push({ text: plain, kind: null })
        plain = ''
        // A string may hold {{variables}}: mark them inside it too.
        if (kind === 'string' && match[0].includes('{{')) {
          for (const part of match[0].split(/(\{\{[^}]+\}\})/)) {
            if (part) tokens.push({ text: part, kind: part.startsWith('{{') ? 'variable' : 'string' })
          }
        } else {
          tokens.push({ text: match[0], kind })
        }
        i += match[0].length
        continue outer
      }
    }
    plain += code[i++]
  }
  if (plain) tokens.push({ text: plain, kind: null })
  return tokens
}

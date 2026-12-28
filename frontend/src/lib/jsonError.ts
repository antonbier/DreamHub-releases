// Where a piece of JSON text breaks. JSON.parse says "not valid JSON" and, in
// current engines, no longer says where; a person fixing a manifest by hand
// needs a line and a column. This is a small checker of the same grammar that
// returns the place of the first mistake (or null when the text is valid).
export interface JsonPlace {
  line: number
  column: number
}

export function jsonErrorPlace(src: string): JsonPlace | null {
  let i = 0
  const fail = (at = i): never => {
    throw at
  }
  const ws = () => {
    while (i < src.length && ' \t\n\r'.includes(src[i])) i++
  }
  const literal = (word: string) => {
    if (src.startsWith(word, i)) i += word.length
    else fail()
  }
  const string = () => {
    i++ // opening quote
    while (i < src.length) {
      const c = src[i]
      if (c === '"') {
        i++
        return
      }
      if (c === '\\') {
        const e = src[i + 1]
        if (e === 'u') {
          if (!/^[0-9a-fA-F]{4}$/.test(src.slice(i + 2, i + 6))) fail(i)
          i += 6
        } else if (e !== undefined && '"\\/bfnrt'.includes(e)) i += 2
        else fail(i)
      } else if (c < ' ') fail()
      else i++
    }
    fail(src.length)
  }
  const number = () => {
    const m = /^-?(0|[1-9]\d*)(\.\d+)?([eE][+-]?\d+)?/.exec(src.slice(i))
    if (!m) fail()
    i += m![0].length
  }
  const value = (): void => {
    ws()
    const c = src[i]
    if (c === '{') {
      i++
      ws()
      if (src[i] === '}') {
        i++
        return
      }
      for (;;) {
        ws()
        if (src[i] !== '"') fail()
        string()
        ws()
        if (src[i] !== ':') fail()
        i++
        value()
        ws()
        if (src[i] === ',') i++
        else if (src[i] === '}') {
          i++
          return
        } else fail()
      }
    } else if (c === '[') {
      i++
      ws()
      if (src[i] === ']') {
        i++
        return
      }
      for (;;) {
        value()
        ws()
        if (src[i] === ',') i++
        else if (src[i] === ']') {
          i++
          return
        } else fail()
      }
    } else if (c === '"') string()
    else if (c === 't') literal('true')
    else if (c === 'f') literal('false')
    else if (c === 'n') literal('null')
    else number()
  }
  try {
    value()
    ws()
    if (i < src.length) fail()
    return null
  } catch (at) {
    const pos = typeof at === 'number' ? Math.min(at, src.length) : 0
    const upTo = src.slice(0, pos)
    return { line: upTo.split('\n').length, column: pos - upTo.lastIndexOf('\n') }
  }
}

// Split text into plain/matched segments for search highlighting.
//
// Case-insensitive, literal matching (indexOf, no regex) so command text with
// regex metacharacters is safe. Matching mirrors the quick-commands search:
// surrounding whitespace in the query is ignored.

export interface HighlightPart {
  text: string
  match: boolean
}

export function splitHighlight(text: string, query: string): HighlightPart[] {
  if (!text) return []
  const q = (query || '').trim()
  if (!q) return [{ text, match: false }]

  const lowerText = text.toLowerCase()
  const lowerQuery = q.toLowerCase()
  const parts: HighlightPart[] = []
  let from = 0
  while (from <= text.length) {
    const idx = lowerText.indexOf(lowerQuery, from)
    if (idx < 0) break
    if (idx > from) parts.push({ text: text.slice(from, idx), match: false })
    parts.push({ text: text.slice(idx, idx + q.length), match: true })
    from = idx + q.length
  }
  if (!parts.length) return [{ text, match: false }]
  if (from < text.length) parts.push({ text: text.slice(from), match: false })
  return parts
}
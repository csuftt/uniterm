import { describe, expect, it } from 'vitest'
import { splitHighlight } from './highlightText'

describe('splitHighlight', () => {
  it('returns the whole text when the query is empty', () => {
    expect(splitHighlight('docker ps', '')).toEqual([{ text: 'docker ps', match: false }])
    expect(splitHighlight('docker ps', '   ')).toEqual([{ text: 'docker ps', match: false }])
  })

  it('marks a case-insensitive match', () => {
    expect(splitHighlight('Docker ps', 'dock')).toEqual([
      { text: 'Dock', match: true },
      { text: 'er ps', match: false },
    ])
  })

  it('marks every occurrence', () => {
    expect(splitHighlight('nginx nginx', 'nginx')).toEqual([
      { text: 'nginx', match: true },
      { text: ' ', match: false },
      { text: 'nginx', match: true },
    ])
  })

  it('handles matches at the start and end', () => {
    expect(splitHighlight('abc', 'a')).toEqual([
      { text: 'a', match: true },
      { text: 'bc', match: false },
    ])
    expect(splitHighlight('abc', 'c')).toEqual([
      { text: 'ab', match: false },
      { text: 'c', match: true },
    ])
  })

  it('treats regex metacharacters literally', () => {
    expect(splitHighlight('echo $HOME | grep *', '*')).toEqual([
      { text: 'echo $HOME | grep ', match: false },
      { text: '*', match: true },
    ])
  })

  it('returns no parts for empty text', () => {
    expect(splitHighlight('', 'x')).toEqual([])
  })
})
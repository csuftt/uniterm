import { describe, expect, it } from 'vitest'
import { parseCommandLines, splitRedisCommand } from './redisCommand'

describe('parseCommandLines', () => {
  it('reads one command per line and skips blanks and comments', () => {
    const file = '# a dump\nSET a 1\n\n  GET a  \n# end\n'
    expect(parseCommandLines(file)).toEqual([['SET', 'a', '1'], ['GET', 'a']])
  })

  it('accepts CRLF files and quoted values with spaces', () => {
    expect(parseCommandLines('SET k "a b"\r\nDEL k\r\n')).toEqual([['SET', 'k', 'a b'], ['DEL', 'k']])
  })

  it('joins a quoted value that spans lines', () => {
    expect(parseCommandLines('SET k "first\nsecond"')).toEqual([['SET', 'k', 'first\nsecond']])
  })

  it('refuses a file with an unterminated quote instead of running it', () => {
    expect(() => parseCommandLines('SET a 1\nGET "oops')).toThrow('unterminated quote')
    expect(() => parseCommandLines('SET a 1\nGET "oops\n')).toThrow('unterminated quote')
  })

  it('returns nothing for an empty file', () => {
    expect(parseCommandLines('')).toEqual([])
    expect(parseCommandLines('\n\n# only a comment\n')).toEqual([])
  })
})

describe('splitRedisCommand', () => {
  it('splits on whitespace and ignores extra spaces', () => {
    expect(splitRedisCommand('  GET   user:1 ')).toEqual(['GET', 'user:1'])
    expect(splitRedisCommand('')).toEqual([])
  })

  it('keeps quoted words together, including spaces and empty args', () => {
    expect(splitRedisCommand('SET k "hello world"')).toEqual(['SET', 'k', 'hello world'])
    expect(splitRedisCommand("SET k 'a  b'")).toEqual(['SET', 'k', 'a  b'])
    expect(splitRedisCommand('SET k ""')).toEqual(['SET', 'k', ''])
  })

  it('decodes backslash escapes outside and inside double quotes', () => {
    expect(splitRedisCommand('SET k a\\nb')).toEqual(['SET', 'k', 'a\nb'])
    expect(splitRedisCommand('SET k "line1\\nline2"')).toEqual(['SET', 'k', 'line1\nline2'])
    expect(splitRedisCommand('SET k "\\xe4\\xb8\\xad"')).toEqual(['SET', 'k', '中'])
    expect(splitRedisCommand('SET k "say \\"hi\\""')).toEqual(['SET', 'k', 'say "hi"'])
  })

  it('treats a backslash as literal inside single quotes (redis-cli rule)', () => {
    expect(splitRedisCommand("SET k 'a\\nb'")).toEqual(['SET', 'k', 'a\\nb'])
  })

  it('rejects an unterminated quote', () => {
    expect(() => splitRedisCommand('GET "oops')).toThrow('unterminated quote')
  })
})

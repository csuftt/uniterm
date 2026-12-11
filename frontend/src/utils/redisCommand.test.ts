import { describe, expect, it } from 'vitest'
import { splitRedisCommand } from './redisCommand'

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

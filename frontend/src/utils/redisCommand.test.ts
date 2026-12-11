import { describe, expect, it } from 'vitest'
import { parseCommandLines, splitRedisCommand, usageTip, usageTips } from './redisCommand'

describe('usageTip', () => {
  it('offers every command whose words start with the typed text, in any case', () => {
    expect(usageTip('GET', 'ge')).toBe(true)
    expect(usageTip('GET', 'GET')).toBe(true)
    expect(usageTip('CONFIG GET', 'co')).toBe(true)
    expect(usageTip('CONFIG GET', 'config g')).toBe(true)
    expect(usageTip('CLUSTER SLOTS', 'cluster sl')).toBe(true)
    expect(usageTip('XREADGROUP GROUP', 'xread')).toBe(true)
    expect(usageTip('SET', 'ge')).toBe(false)
    expect(usageTip('CLUSTER SHARDS', 'cluster sl')).toBe(false)
  })

  it('keeps reminding the usage right after the command words are complete', () => {
    expect(usageTip('GET', 'get ')).toBe(true)
    expect(usageTip('CONFIG GET', 'CONFIG GET ')).toBe(true)
    expect(usageTip('CONFIG SET', 'CONFIG GET ')).toBe(false)
    expect(usageTip('GETBIT', 'get ')).toBe(false)
    // all subcommands while the next word has not been typed
    expect(usageTip('CONFIG SET', 'config ')).toBe(true)
    expect(usageTip('GET', 'config ')).toBe(false)
  })

  it('stops offering the line once an argument is being typed', () => {
    expect(usageTip('GET', 'get mykey')).toBe(false)
    expect(usageTip('CONFIG GET', 'config get maxmemory')).toBe(false)
    expect(usageTip('CONFIG GET', 'config  get')).toBe(false)
    expect(usageTip('DBSIZE', '')).toBe(false)
  })
})

describe('usageTips', () => {
  const catalog = [
    { cmd: 'GEOADD', args: 'key [NX|XX] [CH] longitude latitude member' },
    { cmd: 'GETBIT', args: 'key offset' },
    { cmd: 'GET', args: 'key' },
    { cmd: 'CONFIG GET', args: 'parameter' },
    { cmd: 'CONFIG SET', args: 'parameter value' },
  ]
  it('lists the shortest command first, then alphabetical, and leaves the catalog alone', () => {
    expect(usageTips(catalog, 'ge').map(u => u.cmd)).toEqual(['GET', 'GEOADD', 'GETBIT'])
    expect(catalog[0].cmd).toBe('GEOADD')
  })

  it('narrows a subcommand by its first letters', () => {
    expect(usageTips(catalog, 'CONFIG ').map(u => u.cmd)).toEqual(['CONFIG GET', 'CONFIG SET'])
    expect(usageTips(catalog, 'CONFIG S').map(u => u.cmd)).toEqual(['CONFIG SET'])
  })
})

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

import { describe, expect, it } from 'vitest'
import { normalizeRedisPattern } from './redisPattern'

describe('normalizeRedisPattern', () => {
  it('wraps plain keywords as contains-match', () => {
    expect(normalizeRedisPattern('005')).toBe('*005*')
    expect(normalizeRedisPattern('user:1')).toBe('*user:1*')
    expect(normalizeRedisPattern('  status ')).toBe('*status*')
  })

  it('anchors with $: prefix, suffix and exact', () => {
    expect(normalizeRedisPattern('$005')).toBe('005*')
    expect(normalizeRedisPattern('005$')).toBe('*005')
    expect(normalizeRedisPattern('$005$')).toBe('005')
  })

  it('treats a middle $ as literal text', () => {
    expect(normalizeRedisPattern('a$b')).toBe('*a$b*')
  })

  it('passes explicit globs through and keeps * as-is', () => {
    expect(normalizeRedisPattern('*')).toBe('*')
    expect(normalizeRedisPattern('dev:*')).toBe('dev:*')
    expect(normalizeRedisPattern('v?_page')).toBe('v?_page')
    expect(normalizeRedisPattern('[abc]ache')).toBe('[abc]ache')
  })

  it('maps empty or bare anchors to match-all', () => {
    expect(normalizeRedisPattern('')).toBe('*')
    expect(normalizeRedisPattern('$')).toBe('*')
    expect(normalizeRedisPattern('$$')).toBe('*')
  })
})

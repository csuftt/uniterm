import { describe, expect, it } from 'vitest'
import { base64ToBytes, bufToHex, bytesToBase64, formatByteSize, hexToBytes, isJsonText, prettyJson, utf8Bytes } from './redisValue'

describe('bufToHex (ARDM bufToHex port)', () => {
  it('keeps printable ASCII literal', () => {
    expect(bufToHex(utf8Bytes('abc'))).toBe('abc')
    expect(bufToHex(utf8Bytes('a b{c}'))).toBe('a b{c}')
  })

  it('escapes non-printable and multibyte bytes as \\xNN', () => {
    expect(bufToHex(new Uint8Array([0x01, 0x7f, 0xff]))).toBe('\\x01\\x7f\\xff')
    // 中 = e4 b8 ad in UTF-8
    expect(bufToHex(utf8Bytes('中'))).toBe('\\xe4\\xb8\\xad')
  })

  it('round-trips through hexToBytes', () => {
    const original = 'dict值\x01\x02tail'
    expect(new TextDecoder().decode(hexToBytes(bufToHex(utf8Bytes(original))))).toBe(original)
  })

  it('hexToBytes parses \\xNN sequences and plain chars', () => {
    expect(new TextDecoder().decode(hexToBytes('a\\x01b'))).toBe('a\x01b')
  })
})

describe('base64 (UTF-8 both ways)', () => {
  it('round-trips multibyte text', () => {
    const text = '粉丝应援'
    expect(new TextDecoder().decode(base64ToBytes(bytesToBase64(utf8Bytes(text))))).toBe(text)
  })
})

describe('json detection', () => {
  it('accepts valid json', () => {
    expect(isJsonText('{"a":1}')).toBe(true)
    expect(isJsonText('[1,2]')).toBe(true)
    expect(isJsonText(' "str" ')).toBe(true)
  })
  it('rejects non-json', () => {
    expect(isJsonText('')).toBe(false)
    expect(isJsonText('{a:1}')).toBe(false)
    expect(isJsonText('plain text')).toBe(false)
  })
  it('prettyJson formats and nulls on invalid', () => {
    expect(prettyJson('{"a":1,"b":[2]}')).toBe('{\n  "a": 1,\n  "b": [\n    2\n  ]\n}')
    expect(prettyJson('nope')).toBeNull()
  })
})

describe('formatByteSize', () => {
  it('renders B/KB/MB', () => {
    expect(formatByteSize(805)).toBe('805 B')
    expect(formatByteSize(2048)).toBe('2.0 KB')
    expect(formatByteSize(3 * 1024 * 1024)).toBe('3.00 MB')
  })
})

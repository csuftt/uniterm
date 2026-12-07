import { describe, expect, it } from 'vitest'
import { fileTreeAncestors, fileTreeChildPath } from './fileTreePaths'

describe('fileTreeChildPath', () => {
  it('joins remote paths', () => {
    expect(fileTreeChildPath('/data', 'file')).toBe('/data/file')
    expect(fileTreeChildPath('/data/', 'file')).toBe('/data/file')
  })

  it('joins children of the remote root', () => {
    expect(fileTreeChildPath('/', 'data')).toBe('/data')
    expect(fileTreeChildPath('', 'data')).toBe('/data')
  })

  it('keeps drive entries absolute', () => {
    expect(fileTreeChildPath('/', 'C:')).toBe('C:')
  })

  it('joins drive-first local paths', () => {
    expect(fileTreeChildPath('C:', 'Users')).toBe('C:/Users')
    expect(fileTreeChildPath('C:/Users', 'x')).toBe('C:/Users/x')
  })
})

describe('fileTreeAncestors', () => {
  it('returns the remote ancestor chain root first', () => {
    expect(fileTreeAncestors('/data/file')).toEqual(['/', '/data'])
    expect(fileTreeAncestors('/data')).toEqual(['/'])
  })

  it('returns no ancestors for the root itself', () => {
    expect(fileTreeAncestors('/')).toEqual([])
    expect(fileTreeAncestors('')).toEqual([])
  })

  it('returns the drive-first ancestor chain for local paths', () => {
    expect(fileTreeAncestors('C:/Users/x')).toEqual(['/', 'C:', 'C:/Users'])
    expect(fileTreeAncestors('C:/Users')).toEqual(['/', 'C:'])
    expect(fileTreeAncestors('C:')).toEqual(['/'])
  })

  it('normalizes backslashes and trailing separators', () => {
    expect(fileTreeAncestors('C:\\Users\\x\\')).toEqual(['/', 'C:', 'C:/Users'])
    expect(fileTreeAncestors('/data/file/')).toEqual(['/', '/data'])
  })
})
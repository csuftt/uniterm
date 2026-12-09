import { describe, expect, it } from 'vitest'
import { inTableList, sqlStatementTables } from './useSqlCompletion'

describe('sqlStatementTables (column pool for bare-identifier completion)', () => {
  it('collects the FROM/JOIN tables of the statement', () => {
    expect(sqlStatementTables('SELECT * FROM base_account WHERE forbb')).toEqual(['base_account'])
    expect(sqlStatementTables('SELECT * FROM a ba JOIN b ON a.id = b.id')).toEqual(['a', 'b'])
    expect(sqlStatementTables('delete from t1;select 1')).toEqual(['t1'])
  })

  it('takes the last path segment of a qualified reference', () => {
    expect(sqlStatementTables('SELECT * FROM nacos.config_info')).toEqual(['config_info'])
  })

  it('handles backtick-quoted names', () => {
    expect(sqlStatementTables('SELECT * FROM `my table` JOIN `other`')).toEqual(['my table', 'other'])
  })

  it('dedups case-insensitively', () => {
    expect(sqlStatementTables('FROM T1 join t1')).toEqual(['T1'])
  })

  it('returns nothing without FROM/JOIN', () => {
    expect(sqlStatementTables('SELECT 1')).toEqual([])
  })
})

describe('inTableList (table vs column position)', () => {
  it('a cursor inside the FROM clause is a table position', () => {
    expect(inTableList('SELECT * FROM ')).toBe(true)
    expect(inTableList('SELECT * FROM base_account ba ')).toBe(true)
    expect(inTableList('SELECT * FROM a, b')).toBe(true)
    expect(inTableList('SELECT * FROM a,\nb')).toBe(true)
  })

  it('a cursor after a clause terminator is a column position', () => {
    expect(inTableList('SELECT * FROM base_account WHERE ')).toBe(false)
    expect(inTableList('SELECT * FROM a JOIN b ON ')).toBe(false)
    expect(inTableList('FROM a\nWHERE x\nGROUP BY ord')).toBe(false)
    expect(inTableList('SELECT * FROM (SELECT id FROM t WHERE ')).toBe(false)
    expect(inTableList('SELECT fo')).toBe(false)
    expect(inTableList('WHERE x ')).toBe(false)
  })

  it('no FROM/JOIN at all is a column position (keywords still complete)', () => {
    expect(inTableList('SELECT ')).toBe(false)
  })
})

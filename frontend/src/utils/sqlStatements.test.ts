import { describe, expect, it } from 'vitest'
import { firstSqlStatement, hasMultipleStatements, isQuerySql, splitSqlStatements, stripLeadingSqlComments } from './sqlStatements'

describe('splitSqlStatements', () => {
  it('splits on semicolons and drops the separators', () => {
    expect(splitSqlStatements('SELECT 1; UPDATE t SET a = 1;')).toEqual(['SELECT 1', ' UPDATE t SET a = 1'])
  })

  it('keeps a semicolon inside a literal', () => {
    expect(splitSqlStatements("SELECT ';'; INSERT INTO t VALUES ('a;b');")).toEqual(["SELECT ';'", " INSERT INTO t VALUES ('a;b')"])
  })

  it('keeps a semicolon inside a comment', () => {
    expect(splitSqlStatements('-- a;b\nSELECT 1 /* c;d */')).toEqual(['-- a;b\nSELECT 1 /* c;d */'])
    expect(splitSqlStatements("SELECT 1 -- note; more\nFROM t; SELECT 2")).toHaveLength(2)
  })

  it('handles backslash escapes and doubled quotes', () => {
    expect(splitSqlStatements("SELECT 'it\\'s;', 'a''b;'")).toEqual(["SELECT 'it\\'s;', 'a''b;'"])
  })

  it('drops empty fragments', () => {
    expect(splitSqlStatements('  ; SELECT 1;;  ')).toEqual([' SELECT 1'])
  })
})

describe('firstSqlStatement', () => {
  it('returns the first statement whole, comments included', () => {
    expect(firstSqlStatement('-- A\nSELECT 1; SELECT 2')).toBe('-- A\nSELECT 1')
    expect(firstSqlStatement('   ')).toBe('')
  })
})

describe('stripLeadingSqlComments', () => {
  it('removes the comments above the statement only', () => {
    expect(stripLeadingSqlComments('-- A\n/* block */\n\n# mysql\n  SELECT 1 -- tail')).toBe('SELECT 1 -- tail')
    expect(stripLeadingSqlComments('/* unterminated')).toBe('')
  })
})

describe('isQuerySql', () => {
  it('sees through the comment above the statement', () => {
    expect(isQuerySql('-- A. 最可疑：正式设备模型的状态\nSELECT id FROM t WHERE id = 1')).toBe(true)
    expect(isQuerySql('/* block */\nSHOW TABLES')).toBe(true)
    expect(isQuerySql('# mysql note\nSELECT 1')).toBe(true)
  })

  it('is not fooled by a verb that only appears in the comment', () => {
    expect(isQuerySql('-- SELECT\nUPDATE t SET a = 1')).toBe(false)
    expect(isQuerySql('/* SELECT */ DELETE FROM t')).toBe(false)
  })

  it('keeps the verb list', () => {
    expect(isQuerySql('with c as (select 1) select * from c')).toBe(true)
    expect(isQuerySql('DESC t')).toBe(true)
    expect(isQuerySql('EXPLAIN SELECT 1')).toBe(true)
    expect(isQuerySql('INSERT INTO t SELECT * FROM s')).toBe(false)
    expect(isQuerySql('')).toBe(false)
  })
})

describe('hasMultipleStatements', () => {
  it('counts statements, not semicolons in literals or comments', () => {
    expect(hasMultipleStatements('SELECT 1; SELECT 2')).toBe(true)
    expect(hasMultipleStatements('-- note; still one\nSELECT 1')).toBe(false)
    expect(hasMultipleStatements("SELECT 'a;b'")).toBe(false)
    expect(hasMultipleStatements('SELECT 1;')).toBe(false)
  })
})

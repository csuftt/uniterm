import { describe, expect, it } from 'vitest'
import { highlightSql } from './sqlHighlight'

describe('highlightSql', () => {
  it('wraps keywords and types', () => {
    const html = highlightSql('CREATE TABLE t (id bigint NOT NULL)')
    expect(html).toContain('<span class="sql-kw">CREATE</span>')
    expect(html).toContain('<span class="sql-kw">NOT</span>')
    expect(html).toContain('<span class="sql-type">bigint</span>')
    // Plain identifiers (field/table names) get .sql-id — one pink in every theme.
    expect(html).toContain('<span class="sql-id">id</span>')
  })

  it('highlights strings, comments, numbers and quoted identifiers', () => {
    const html = highlightSql("-- note\nCREATE TABLE `t` (a varchar(10) DEFAULT 'x', b int DEFAULT 0)")
    expect(html).toContain('<span class="sql-com">-- note</span>')
    expect(html).toContain('<span class="sql-id">`t`</span>')
    expect(html).toContain('<span class="sql-str">\'x\'</span>')
    expect(html).toContain('<span class="sql-num">10</span>')
    expect(html).toContain('<span class="sql-num">0</span>')
  })

  it('escapes markup so DDL content cannot inject HTML', () => {
    const html = highlightSql("COMMENT '<img src=x onerror=alert(1)>'")
    expect(html).toContain('&lt;img')
    expect(html).not.toContain('<img')
  })
})
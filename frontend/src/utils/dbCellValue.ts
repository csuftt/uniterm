// One cell value rendered the way the result grid shows it. Shared by the
// grid's column-filter value list (which groups rows by this string) and the
// editor's local filter (which matches rows by it), so a value selected in the
// popup always matches the rows whose cell displays that text.
export function fmtCellValue(v: unknown): string {
  if (v == null) return 'NULL'
  if (typeof v === 'object') return JSON.stringify(v)
  return String(v)
}
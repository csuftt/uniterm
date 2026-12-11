// Difference-based saving for the Redis collection editors. An editor loads
// pages of a hash / list / set / zset and keeps a snapshot of what it loaded
// (`orig`: identity → original value). The functions here compare the rows
// with that snapshot; anything never loaded has no snapshot entry and is
// therefore never reported — the unloaded part of the collection is left
// untouched by a save.
//
// Snapshot identities: hash → field, set → member, zset → member (value =
// score as text), list → index as text.

export interface ListRow { idx: number; value: string } // idx: absolute list index, -1 for rows added in the editor
export interface ListEdit { index: number; value: string }
export interface ZSetRow { member: string; score: number }
export interface HashRow { field: string; value: string }

// CollectionRowReply is one row as the backend returns it (see
// session.CollectionRow): hash → member + value; list → index + value;
// set → member; zset → member + score (text).
export interface CollectionRowReply { index?: number; member?: string; value?: string; score?: string }
export type CollectionKind = 'hash' | 'list' | 'set' | 'zset'

// isCollectionKind narrows a key type to the four paged collection types.
export function isCollectionKind(type: unknown): type is CollectionKind {
  return type === 'hash' || type === 'list' || type === 'set' || type === 'zset'
}

export interface CollectionDiff {
  hashUpsert: string[][]
  hashDel: string[]
  listSets: ListEdit[]
  listRemoved: number[]
  listAppend: string[]
  setAdd: string[]
  setDel: string[]
  zsetUpsert: ZSetRow[]
  zsetDel: string[]
}

export function emptyDiff(): CollectionDiff {
  return {
    hashUpsert: [], hashDel: [],
    listSets: [], listRemoved: [], listAppend: [],
    setAdd: [], setDel: [],
    zsetUpsert: [], zsetDel: [],
  }
}

// snapshotOf is the snapshot entry for one freshly loaded row.
export function snapshotOf(kind: CollectionKind, r: CollectionRowReply): [string, string] {
  switch (kind) {
    case 'hash': return [r.member ?? '', r.value ?? '']
    case 'set': return [r.member ?? '', '']
    case 'zset': return [r.member ?? '', String(Number(r.score))]
    default: return [String(r.index ?? 0), r.value ?? '']
  }
}

const removedBy = (orig: Map<string, string>, present: Set<string>) =>
  [...orig.keys()].filter(k => !present.has(k))

// A hash row with a blank field is an unfinished new row: not saved.
export function diffHash(rows: HashRow[], orig: Map<string, string>) {
  const present = new Set<string>()
  const upsert: string[][] = []
  for (const { field, value } of rows) {
    if (!field) continue
    present.add(field)
    if (orig.get(field) !== value) upsert.push([field, value])
  }
  return { upsert, del: removedBy(orig, present) }
}

export function diffSet(members: string[], orig: Map<string, string>) {
  const present = new Set<string>()
  const add: string[] = []
  for (const m of members) {
    if (!m) continue
    present.add(m)
    if (!orig.has(m)) add.push(m)
  }
  return { add, del: removedBy(orig, present) }
}

export function diffZset(rows: ZSetRow[], orig: Map<string, string>) {
  const present = new Set<string>()
  const upsert: ZSetRow[] = []
  for (const { member, score } of rows) {
    if (!member) continue
    present.add(member)
    if (orig.get(member) !== String(score)) upsert.push({ member, score })
  }
  return { upsert, del: removedBy(orig, present) }
}

// diffList compares list rows with their snapshot.
//
//  - contiguous (no search filter): the rows were loaded from index 0 and
//    keep that order, so position == index. Deleting or dragging a row
//    shifts its successors; every shifted position becomes one LSET and
//    positions past the end are removed.
//  - filtered: the rows are search hits with unrelated indices; each keeps
//    its own absolute index and is compared against it. Nothing shifts.
export function diffList(rows: ListRow[], orig: Map<string, string>, contiguous: boolean) {
  const sets: ListEdit[] = []
  const listRemoved: number[] = []
  const listAppend: string[] = []
  if (!contiguous) {
    const present = new Set<string>()
    for (const row of rows) {
      if (row.idx < 0) {
        listAppend.push(row.value)
        continue
      }
      const key = String(row.idx)
      present.add(key)
      if (orig.get(key) !== row.value) sets.push({ index: row.idx, value: row.value })
    }
    listRemoved.push(...removedBy(orig, present).map(Number))
    return { sets, listRemoved, listAppend }
  }
  const origLen = Math.max(0, ...[...orig.keys()].map(k => Number(k) + 1))
  for (let i = 0; i < Math.max(rows.length, origLen); i++) {
    const cur = i < rows.length ? rows[i].value : undefined
    const was = i < origLen ? orig.get(String(i)) : undefined
    if (cur === undefined) listRemoved.push(i)
    else if (was === undefined) listAppend.push(cur)
    else if (cur !== was) sets.push({ index: i, value: cur })
  }
  return { sets, listRemoved, listAppend }
}

export interface CollectionRows {
  hash: HashRow[]
  list: ListRow[]
  set: string[]
  zset: ZSetRow[]
}

// diffCollection runs the diff of the open collection's type; the other
// parts of the result stay empty.
export function diffCollection(type: string | undefined, rows: CollectionRows, orig: Map<string, string>, listContiguous: boolean): CollectionDiff {
  const diff = emptyDiff()
  if (type === 'hash') {
    const d = diffHash(rows.hash, orig)
    diff.hashUpsert = d.upsert
    diff.hashDel = d.del
  } else if (type === 'set') {
    const d = diffSet(rows.set, orig)
    diff.setAdd = d.add
    diff.setDel = d.del
  } else if (type === 'zset') {
    const d = diffZset(rows.zset, orig)
    diff.zsetUpsert = d.upsert
    diff.zsetDel = d.del
  } else if (type === 'list') {
    const d = diffList(rows.list, orig, listContiguous)
    diff.listSets = d.sets
    diff.listRemoved = d.listRemoved
    diff.listAppend = d.listAppend
  }
  return diff
}

export function hasCollectionChanges(diff: CollectionDiff): boolean {
  return Object.values(diff).some(list => list.length > 0)
}

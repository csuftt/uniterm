import { describe, expect, it } from 'vitest'
import { diffCollection, diffList, hasCollectionChanges, snapshotOf } from './redisCollection'

const snap = (entries: [string, string][]) => new Map(entries)
const list = (values: string[], from = 0) => values.map((value, i) => ({ idx: from + i, value }))
// rows as a contiguous page loads them: snapshot keyed by index
const snapList = (values: string[], from = 0) => snap(values.map((v, i) => [String(from + i), v]))

describe('diffList (contiguous: position == index)', () => {
  it('reports nothing for an untouched page', () => {
    const rows = list(['a', 'b', 'c'])
    expect(diffList(rows, snapList(['a', 'b', 'c']), true)).toEqual({ sets: [], listRemoved: [], listAppend: [] })
  })

  it('edits in place and appends new rows', () => {
    const rows = [...list(['A', 'b', 'c']), { idx: -1, value: 'new' }]
    expect(diffList(rows, snapList(['a', 'b', 'c']), true)).toEqual({
      sets: [{ index: 0, value: 'A' }], listRemoved: [], listAppend: ['new'],
    })
  })

  it('a deleted row shifts its successors: one LSET each plus one removal at the end', () => {
    // [a, b, c, d] with "b" removed → [a, c, d]
    expect(diffList(list(['a', 'c', 'd']), snapList(['a', 'b', 'c', 'd']), true)).toEqual({
      sets: [{ index: 1, value: 'c' }, { index: 2, value: 'd' }], listRemoved: [3], listAppend: [],
    })
  })

  it('a dragged row rewrites only the positions whose value changed', () => {
    // [a, b, c] with "c" dragged to the front → [c, a, b]
    expect(diffList(list(['c', 'a', 'b']), snapList(['a', 'b', 'c']), true)).toEqual({
      sets: [{ index: 0, value: 'c' }, { index: 1, value: 'a' }, { index: 2, value: 'b' }], listRemoved: [], listAppend: [],
    })
  })

  it('never reports positions that were not loaded', () => {
    // only the first two of a longer list were loaded
    expect(diffList(list(['a', 'b']), snapList(['a', 'b']), true)).toEqual({ sets: [], listRemoved: [], listAppend: [] })
  })

  it('equal neighbours: deleting the first of two identical values still ends up right', () => {
    // [a, a, b] with the first "a" removed → [a, b]: position 1 is rewritten
    // and the last position removed, which yields exactly [a, b].
    expect(diffList(list(['a', 'b']), snapList(['a', 'a', 'b']), true)).toEqual({
      sets: [{ index: 1, value: 'b' }], listRemoved: [2], listAppend: [],
    })
  })
})

describe('diffList (filtered: each row keeps its absolute index)', () => {
  it('edits and removes by absolute index without shifting', () => {
    const rows = [{ idx: 4, value: 'x9' }, { idx: 7, value: 'h8' }, { idx: -1, value: 'tail' }]
    expect(diffList(rows, snap([['4', 'x4'], ['7', 'h7'], ['9', 'h9']]), false)).toEqual({
      sets: [{ index: 4, value: 'x9' }, { index: 7, value: 'h8' }], listRemoved: [9], listAppend: ['tail'],
    })
  })
})

describe('hash / set / zset diffs', () => {
  it('hash: changed, renamed and blank rows', () => {
    const rows = [{ field: 'a', value: '1' }, { field: 'b2', value: '2' }, { field: '', value: 'draft' }]
    const d = diffCollection('hash', { hash: rows, list: [], set: [], zset: [] }, snap([['a', '0'], ['b', '2']]), true)
    expect(d.hashUpsert).toEqual([['a', '1'], ['b2', '2']])
    expect(d.hashDel).toEqual(['b'])
  })

  it('set: added, removed and an empty new member', () => {
    const d = diffCollection('set', { hash: [], list: [], set: ['a', 'c', ''], zset: [] }, snap([['a', ''], ['b', '']]), true)
    expect(d.setAdd).toEqual(['c'])
    expect(d.setDel).toEqual(['b'])
  })

  it('zset: a changed score, a renamed member and a removal', () => {
    const rows = [{ member: 'a', score: 2 }, { member: 'c', score: 3 }]
    const d = diffCollection('zset', { hash: [], list: [], set: [], zset: rows }, snap([['a', '1'], ['b', '5']]), true)
    expect(d.zsetUpsert).toEqual([{ member: 'a', score: 2 }, { member: 'c', score: 3 }])
    expect(d.zsetDel).toEqual(['b'])
  })

  it('other types stay empty and an unknown type reports nothing', () => {
    expect(hasCollectionChanges(diffCollection('stream', { hash: [], list: [], set: [], zset: [] }, new Map(), true))).toBe(false)
  })
})

describe('snapshotOf', () => {
  it('keys each kind by its identity', () => {
    expect(snapshotOf('hash', { member: 'f', value: 'v' })).toEqual(['f', 'v'])
    expect(snapshotOf('set', { member: 'm' })).toEqual(['m', ''])
    expect(snapshotOf('zset', { member: 'm', score: '1.50' })).toEqual(['m', '1.5'])
    expect(snapshotOf('list', { index: 7, value: 'x' })).toEqual(['7', 'x'])
  })
})

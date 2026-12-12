export interface ScanResult {
    keys: RedisKeyInfo[]
    cursor: number
    scanCount: number
}

// Full-keyspace search outcome (Another-Redis-Desktop-style search).
export interface ScanAllResult {
    keys: RedisKeyInfo[]
    truncated: boolean
}

export interface RedisKeyInfo {
    name: string
    type: 'string' | 'hash' | 'list' | 'set' | 'zset' | 'stream'
    ttl: number
}

// Tree node for the namespace view, shared by RedisTabContent (builds the
// tree) and RedisKeyTreeItem (renders one row + recurses). Empty children =
// a leaf key; otherwise a folder aggregating namespaces.
export interface KeyNode {
    id: string          // full path from root, e.g. "app:cache"
    label: string       // last segment
    count: number       // leaf keys under this node (recursive)
    children: KeyNode[] // empty array = leaf key
    keyName?: string    // leaf only: full redis key
    keyType?: RedisKeyInfo['type']  // leaf only
}

export interface FieldEntry {
    field: string
    value: string
}

export interface ScoredMember {
    score: number
    member: string
}

// One tab of the Redis tab's right pane (ARDM-style). A value tab is
// identified by its key — opening the same key again only activates it;
// info and slowlog are single fixed tabs; console and folder-tool tabs get
// a fresh id on every click, so each click opens another one.
export type RedisRightTab =
    | { id: string; kind: 'value'; keyName: string; keyType?: RedisKeyInfo['type'] }
    | { id: string; kind: 'cli' }
    | { id: string; kind: 'info' }
    | { id: string; kind: 'slowlog' }
    | { id: string; kind: 'tools'; mode: 'delete' | 'memory'; pattern: string }

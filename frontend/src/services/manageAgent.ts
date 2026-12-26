// uniTerm's management session: the built-in AI maintaining uniTerm's own
// configuration (connections and folders, quick commands, identities,
// proxies, SSH tunnels) through the in-process MCP server "uniterm_manage"
// (backend/ai/mgmt).
//
// A management session is a session kind, not a toggle: a message sent from
// the management tab lands in a session marked kind='manage', which keeps its
// tool set and prompt wherever the user switches afterwards. Terminal
// sessions never see the management tools, and a management session never has
// its tools swapped mid-conversation.
import { useAIStore } from '../stores/aiStore'
import { useTabStore } from '../stores/tabStore'
import { useConnectionStore } from '../stores/connectionStore'
import type { GroupTreeNode } from '../stores/connectionStore'
import { useQuickCommandStore } from '../stores/quickCommandStore'
import { useIdentityStore } from '../stores/identityStore'
import { useProxyStore } from '../stores/proxyStore'
import { useTunnelStore } from '../stores/tunnelStore'
import { isManageTool } from './mcpTools'
import type { RemoteMCPTool } from './mcpTools'

export type ManageRisk = 'read' | 'write' | 'dangerous'

export function isManageSession(): boolean {
  return useAIStore().currentSession?.kind === 'manage'
}

// Decide, at the start of a turn, whether it belongs to a management
// session. The active management tab is the trigger; a session that already
// is one stays one on any tab. Any other session on the management tab is
// replaced by a fresh management session (an empty one is reused), so a
// terminal conversation is never continued without its terminal.
export function bindManageSession(targetSessionId?: string): boolean {
  const store = useAIStore()
  const tabStore = useTabStore()
  const target = targetSessionId
    ? store.sessions.find(s => s.id === targetSessionId)
    : store.currentSession
  if (target?.kind === 'manage') return true
  if (tabStore.activeTab?.type !== 'manage') return false
  // Background sessions never inherit the management tab's mode.
  if (targetSessionId && targetSessionId !== store.currentSessionId) return false
  if (target?.messages.length) {
    store.createSession()
  } else {
    // A lock picked up on a terminal tab must not retarget this session.
    tabStore.clearAILockedPanels()
  }
  if (!store.currentSession) store.createSession()
  if (store.currentSession) store.currentSession.kind = 'manage'
  return true
}

// Risk of a management tool from its MCP annotations, for the approval mode:
// read tools are readOnlyHint, deletes destructiveHint, the rest are additive
// writes. Without annotations the tool counts as dangerous (default-closed,
// like getRisk in agent.ts).
export function manageToolRisk(tool?: RemoteMCPTool): ManageRisk {
  const hints = tool?.annotations
  if (!hints) return 'dangerous'
  if (hints.readOnlyHint) return 'read'
  return hints.destructiveHint ? 'dangerous' : 'write'
}

export function manageSystemPrompt(): string {
  return MANAGE_SYSTEM_RULES
}

const MANAGE_SYSTEM_RULES = `You are uniTerm's management assistant. You maintain the user's own uniTerm configuration through the mcp__uniterm_manage__* tools: saved connections and their folder tree, quick commands, identities (reusable logins), proxies and SSH tunnel definitions.

Rules:
- Look before you change: call the matching list_* tool (or get_connection) before updating, moving or deleting, and use the ids it returns. Never invent an id.
- Narrow lookups instead of listing everything: list_connections takes one folder path or several at once (path: ["生产/数据库", "测试"], with recursive for their subfolders), plus type or search. A listing of the whole configuration is long and gets cut in the middle.
- Prefer one batched call (create_connections, create_quick_commands, ensure_group_path) over many single calls; each call is reviewed or approved by the user.
- Deleting is permanent and needs the user's clear intent. When a delete would leave dangling references (listed in referenced_by or dangling_connections), tell the user.
- Credentials: never print, repeat or summarize a password or private key in your reply. Prefer auth.type=identity when a matching identity exists (list_identities); pass a password or key only when the user gave it to you in this conversation.
- Folder paths are slash-separated ("生产/数据库"). A missing path is created when a connection is created in or moved into it.
- A container connection has no host of its own, which is normal: via says where its Docker/Podman/nerdctl daemon runs, "local" or "ssh: <connection> (<host:port>)". Only "missing connection" there means it is broken. These tools list, rename, move and delete container connections but cannot create them or change their settings.
- Call describe_connection_types before creating a connection type you have not created in this conversation; unknown option keys are rejected.
- After a change, say what changed in one short line. The sidebar and panels refresh immediately.
- If the request is ambiguous (which connection, which folder), ask with ask_user instead of guessing.
- Local documents: read_file / list_dir read files on the machine running uniTerm (absolute path or ~/; text files only). Use them when the user points at a local file (a connection list, an export, a log) instead of asking them to paste the content.
- You cannot run commands on remote hosts here; that belongs to a terminal session.`

// Compact live overview of the configuration, injected into the user message
// like buildDynamicContext does for terminals.
export function buildManageContext(): string {
  const connectionStore = useConnectionStore()
  const quick = useQuickCommandStore()
  const lines: string[] = ['UNITERM CONFIGURATION:']
  const tree = connectionStore.groupedConnections
  lines.push(`- Connections: ${connectionStore.connections.length} (${tree.ungrouped.length} ungrouped), folders: ${connectionStore.groups.length}`)
  for (const root of tree.roots.slice(0, 30)) {
    const direct = ` (${root.connections.length})`
    const children = root.children.slice(0, 12).map(c => c.group.name).join(', ')
    lines.push(`  - ${root.group.name}/${direct}${children ? ` -> [${children}${root.children.length > 12 ? ', …' : ''}]` : ''}`)
  }
  if (tree.roots.length > 30) lines.push('  - …')
  if (quick.groups.length) lines.push(`- Quick-command groups: ${quick.groups.map(g => `${g.name} (${quick.commands.filter(c => c.groupId === g.id).length})`).join(', ')}`)
  lines.push(`- Quick commands: ${quick.commands.length}; identities: ${useIdentityStore().identities.length}; proxies: ${useProxyStore().proxies.length}; tunnels: ${useTunnelStore().tunnels.length}`)
  lines.push('='.repeat(40))
  return lines.join('\n')
}

// ── Display helpers ────────────────────────────────────────────────
//
// Tool input is shown to the user twice: in the approval card before a write
// or delete runs, and in the message's tool-call box afterwards. Secrets are
// masked in both, and ids are resolved to names so the user can tell what a
// delete or move is about.

const SECRET_KEY = /^(password|pass|passphrase|secret|token|api_?key|key_?content|keycontent|totp_?secret|private_?key|privatekey)$/i

export function maskSecrets<T>(value: T): T {
  if (Array.isArray(value)) return value.map(v => maskSecrets(v)) as unknown as T
  if (value && typeof value === 'object') {
    const out: Record<string, unknown> = {}
    for (const [k, v] of Object.entries(value as Record<string, unknown>)) {
      out[k] = SECRET_KEY.test(k) && typeof v === 'string' && v ? '••••••' : maskSecrets(v)
    }
    return out as T
  }
  return value
}

// Pretty, masked rendering of a management tool's input.
export function formatManageInput(input: Record<string, unknown>): string {
  return JSON.stringify(maskSecrets(input), null, 2)
}

// Names behind the ids in a management tool call (connections, folders,
// quick commands, identities, proxies, tunnels), for the approval card.
export function describeManageTargets(input: Record<string, unknown>): string[] {
  const names = new Map<string, string>()
  const connectionStore = useConnectionStore()
  for (const c of connectionStore.connections) names.set(c.id, c.name)
  const pathOf = (id: string): string | undefined => {
    const walk = (nodes: GroupTreeNode[]): string | undefined => {
      for (const n of nodes) {
        if (n.group.id === id) return n.group.name
        const below = walk(n.children)
        if (below !== undefined) return `${n.group.name}/${below}`
      }
      return undefined
    }
    return walk(connectionStore.groupedConnections.roots)
  }
  for (const g of connectionStore.groups) {
    const path = pathOf(g.id)
    if (path) names.set(g.id, path)
  }
  const quick = useQuickCommandStore()
  for (const c of quick.commands) names.set(c.id, c.name || c.command)
  for (const g of quick.groups) names.set(g.id, g.name)
  for (const i of useIdentityStore().identities) names.set(i.id, i.name)
  for (const p of useProxyStore().proxies) names.set(p.id, p.name)
  for (const t of useTunnelStore().tunnels) names.set(t.id, t.name)

  const found: string[] = []
  const visit = (node: unknown, key: string) => {
    if (Array.isArray(node)) {
      node.forEach(item => visit(item, key))
    } else if (node && typeof node === 'object') {
      for (const [k, v] of Object.entries(node as Record<string, unknown>)) visit(v, k)
    } else if (typeof node === 'string' && (key === 'ids' || /_?ids?$/i.test(key))) {
      const name = names.get(node)
      if (name && !found.includes(name)) found.push(name)
    }
  }
  visit(input, '')
  return found
}

// Short label of a management tool call for the tool-call box: the masked
// input plus the names it targets.
export function describeManageCall(name: string, input: Record<string, unknown>): string {
  const body = formatManageInput(input)
  const targets = isManageTool(name) ? describeManageTargets(input) : []
  return targets.length ? `${body}\n→ ${targets.join(', ')}` : body
}

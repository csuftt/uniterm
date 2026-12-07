<template>
  <div class="file-tree" :class="'density-' + rowDensity" role="tree">
    <div v-if="rootLoading" class="ft-status">{{ t('sftp.loading') }}</div>
    <div v-else-if="rootFailed" class="ft-status">
      <span>{{ t('sftp.error') }}</span>
      <button class="ft-retry" @click="loadDir('/', true)">{{ t('sftp.retryConnect') }}</button>
    </div>
    <template v-else>
      <div
        v-for="node in visibleNodes"
        :key="node.path"
        class="ft-row"
        :class="{ selected: node.path === normalizedCwd }"
        :style="{ paddingLeft: rowIndent(node.depth) }"
        role="treeitem"
        :aria-expanded="expanded[node.path] ? 'true' : 'false'"
        @click="onRowClick(node)"
        @contextmenu.prevent.stop="onRowContextMenu(node, $event)"
      >
        <button class="ft-caret" :aria-label="t('sftp.folder')" @click.stop="onCaretClick(node)">
          <el-icon>
            <ChevronRight v-if="!expanded[node.path]" :size="'0.75rem'" />
            <ChevronDown v-else :size="'0.75rem'" />
          </el-icon>
        </button>
        <el-icon class="ft-icon">
          <Link2 v-if="node.isLink" :size="'0.8125rem'" />
          <Folder v-else :size="'0.8125rem'" />
        </el-icon>
        <span class="ft-name" :title="node.path">{{ node.name }}</span>
        <el-icon v-if="loading[node.path]" class="ft-spin">
          <LoaderCircle :size="'0.75rem'" />
        </el-icon>
        <el-icon v-else-if="failed[node.path]" class="ft-warn" :title="t('sftp.error')">
          <TriangleAlert :size="'0.75rem'" />
        </el-icon>
      </div>
      <div v-if="!visibleNodes.length && rootLoaded" class="ft-status">{{ t('sftp.emptyFolder') }}</div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ChevronDown, ChevronRight, Folder, Link2, LoaderCircle, TriangleAlert } from '@lucide/vue'
import { SftpListRemote } from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { useLocalStateStore } from '../stores/localStateStore'
import { fileTreeAncestors, fileTreeChildPath } from '../utils/fileTreePaths'
import type { FileItem } from './FileList.vue'

interface TreeNode {
  name: string
  path: string
  isLink: boolean
  mode: string
  owner: string
  group: string
}

interface FileTreeContextMenuPayload {
  name: string
  path: string
  mode: string
  owner: string
  group: string
  isLink: boolean
  x: number
  y: number
}

const props = defineProps<{
  sessionId?: string
  cwd: string
  /** Directory listings use the same calls for remote and local companions;
   *  the mode only selects which show-hidden preference the tree follows. */
  mode: 'local' | 'remote'
  /** Bumped by the host after a listing refresh, so new/removed directories
   *  show up without collapsing the tree. */
  refreshToken?: number
}>()

const emit = defineEmits<{
  navigate: [path: string]
  contextmenu: [payload: FileTreeContextMenuPayload]
}>()

const { t } = useI18n()
const localStateStore = useLocalStateStore()

const showHidden = computed(() => props.mode === 'local'
  ? !!localStateStore.state.sftpShowHiddenLocal
  : !!localStateStore.state.sftpShowHiddenRemote)

// The tree rows follow the same row-density preference as the file list.
const rowDensity = computed(() => {
  const value = localStateStore.state.fileRowDensity
  return value === 'standard' || value === 'relaxed' ? value : 'compact'
})

const children = ref<Record<string, TreeNode[]>>({})
const expanded = ref<Record<string, boolean>>({})
const loading = ref<Record<string, boolean>>({})
const failed = ref<Record<string, boolean>>({})
const rootLoading = ref(false)
// One in-flight listing per directory; FileList navigation and tree expansion
// can request the same path concurrently.
const inflight = new Map<string, Promise<void>>()
let revealVersion = 0
let reloadTimer: ReturnType<typeof setTimeout> | null = null

const rootFailed = computed(() => !!failed.value['/'] && children.value['/'] !== undefined)
const rootLoaded = computed(() => children.value['/'] !== undefined)
const normalizedCwd = computed(() => (props.cwd || '').replace(/\/+$/, '') || '/')

function rowIndent(depth: number): string {
  return `calc(0.25rem + ${depth} * 0.85rem)`
}

async function listDirs(dir: string): Promise<TreeNode[]> {
  const res: any = await SftpListRemote(props.sessionId || '', dir)
  const files = (res?.files ?? []) as FileItem[]
  return files
    // The backend resolves symlink targets while listing, so isDir is already
    // true for links to directories (e.g. /bin -> /usr/bin) and false for
    // links to files — filtering on isDir alone keeps the tree clean.
    .filter(f => f.isDir)
    .filter(f => showHidden.value || !f.isHidden)
    .map(f => ({
      name: f.name,
      path: fileTreeChildPath(dir, f.name),
      isLink: String(f.mode || '').toLowerCase().startsWith('l'),
      mode: f.mode || '',
      owner: f.owner || '',
      group: f.group || '',
    }))
    .sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' }))
}

async function loadDir(dir: string, force = false): Promise<void> {
  if (!props.sessionId) return
  // A failed first load records an empty listing so the caret stops spinning;
  // treat it as unloaded so expanding the node again retries.
  if (!force && children.value[dir] !== undefined && !failed.value[dir]) return
  const running = inflight.get(dir)
  if (running) return running

  loading.value = { ...loading.value, [dir]: true }
  const task = (async () => {
    try {
      const nodes = await listDirs(dir)
      children.value = { ...children.value, [dir]: nodes }
      failed.value = { ...failed.value, [dir]: false }
    } catch {
      // Keep an existing listing when a refresh fails; on a first load mark
      // the directory as loaded-but-empty so the caret stops spinning and the
      // warning icon offers a retry.
      failed.value = { ...failed.value, [dir]: true }
      if (children.value[dir] === undefined) {
        children.value = { ...children.value, [dir]: [] }
      }
    } finally {
      const next = { ...loading.value }
      delete next[dir]
      loading.value = next
      inflight.delete(dir)
    }
  })()
  inflight.set(dir, task)
  return task
}

/** Expand every ancestor of `path` and load it, revealing the current
 *  directory in the tree (the tree root itself is implicit). */
async function reveal(path: string): Promise<void> {
  const version = ++revealVersion
  for (const dir of fileTreeAncestors(path)) {
    if (version !== revealVersion) return
    await loadDir(dir)
    if (version !== revealVersion) return
    expanded.value = { ...expanded.value, [dir]: true }
  }
}

async function reloadLoaded(): Promise<void> {
  // Only expanded directories are visible; collapsed subtrees are dropped on
  // collapse (dropSubtree), so they reload lazily when expanded again.
  const paths = ['/', ...Object.keys(expanded.value)]
  await Promise.all([...new Set(paths)].map(dir => loadDir(dir, true)))
  await reveal(props.cwd)
}

function scheduleReload(): void {
  if (reloadTimer) clearTimeout(reloadTimer)
  reloadTimer = setTimeout(() => {
    reloadTimer = null
    void reloadLoaded()
  }, 300)
}

function reset(): void {
  children.value = {}
  expanded.value = {}
  loading.value = {}
  failed.value = {}
  inflight.clear()
}

function onRowClick(node: TreeNode): void {
  emit('navigate', node.path)
  if (!expanded.value[node.path]) {
    expanded.value = { ...expanded.value, [node.path]: true }
    void loadDir(node.path)
  }
}

function onRowContextMenu(node: TreeNode, event: MouseEvent): void {
  emit('contextmenu', {
    name: node.name,
    path: node.path,
    mode: node.mode,
    owner: node.owner,
    group: node.group,
    isLink: node.isLink,
    x: event.clientX,
    y: event.clientY,
  })
}

/** Drop a collapsed subtree's cached listings so expanding it again reloads
 *  from the server instead of showing a stale snapshot. */
function dropSubtree(path: string): void {
  const prefix = path.endsWith('/') ? path : path + '/'
  const keep = (p: string) => p !== path && !p.startsWith(prefix)
  children.value = Object.fromEntries(
    Object.entries(children.value).filter(([p]) => keep(p)))
  expanded.value = Object.fromEntries(
    Object.keys(expanded.value).filter(keep).map(p => [p, true]))
  failed.value = Object.fromEntries(
    Object.entries(failed.value).filter(([p]) => keep(p)))
}

function onCaretClick(node: TreeNode): void {
  if (expanded.value[node.path]) {
    const next = { ...expanded.value }
    delete next[node.path]
    expanded.value = next
    dropSubtree(node.path)
    return
  }
  expanded.value = { ...expanded.value, [node.path]: true }
  void loadDir(node.path)
}

const visibleNodes = computed(() => {
  const out: Array<TreeNode & { depth: number }> = []
  const walk = (dir: string, depth: number) => {
    for (const node of children.value[dir] || []) {
      out.push({ ...node, depth })
      if (expanded.value[node.path]) walk(node.path, depth + 1)
    }
  }
  walk('/', 0)
  return out
})

onMounted(async () => {
  rootLoading.value = true
  await loadDir('/')
  rootLoading.value = false
  await reveal(props.cwd)
})

watch(() => props.sessionId, async (sid) => {
  reset()
  if (!sid) return
  rootLoading.value = true
  await loadDir('/')
  rootLoading.value = false
  await reveal(props.cwd)
})

watch(() => props.cwd, (path) => {
  void reveal(path)
})

watch(showHidden, () => {
  void reloadLoaded()
})

watch(() => props.refreshToken, () => {
  scheduleReload()
})

onBeforeUnmount(() => {
  if (reloadTimer) clearTimeout(reloadTimer)
  revealVersion++
})
</script>

<style scoped>
.file-tree {
  height: 100%;
  width: 100%;
  overflow: auto;
  padding: 0.25rem 0;
}
.ft-row {
  display: flex;
  align-items: center;
  gap: 0.25rem;
  height: 1.5rem;
  padding-right: 0.25rem;
  font-size: 0.75rem;
  color: var(--text-primary);
  white-space: nowrap;
  cursor: default;
}
/* Row density follows the file list's setting (compact / standard / relaxed). */
.file-tree.density-compact .ft-row {
  height: 1.25rem;
}
.file-tree.density-standard .ft-row {
  height: 1.875rem;
}
.file-tree.density-relaxed .ft-row {
  height: 2.375rem;
}
.ft-row:hover {
  background: var(--bg-hover);
}
.ft-row.selected {
  background: var(--accent-subtle);
}
.ft-caret {
  width: 1rem;
  height: 1rem;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  border: none;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-muted);
  flex-shrink: 0;
}
.ft-caret:hover {
  color: var(--text-primary);
  background: var(--bg-hover);
}
.ft-icon {
  color: var(--accent);
  flex-shrink: 0;
}
.ft-name {
  overflow: hidden;
  text-overflow: ellipsis;
}
.ft-spin {
  color: var(--text-muted);
  flex-shrink: 0;
  animation: ft-spin 1s linear infinite;
}
.ft-warn {
  color: var(--warning, #e6a23c);
  flex-shrink: 0;
}
.ft-status {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding: 0.5rem;
  font-size: 0.6875rem;
  color: var(--text-muted);
}
.ft-retry {
  padding: 0;
  border: none;
  background: transparent;
  color: var(--accent);
  font-size: 0.6875rem;
  cursor: pointer;
  text-decoration: underline;
}
@keyframes ft-spin {
  to { transform: rotate(360deg); }
}
</style>
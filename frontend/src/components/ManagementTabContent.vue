<template>
  <div class="manage-content">
    <div class="manage-head">
      <div class="manage-badge"><el-icon><Bot /></el-icon></div>
      <h1 class="manage-title">{{ t('manage.title') }}</h1>
      <p class="manage-subtitle">{{ t('manage.subtitle') }}</p>
    </div>

    <section class="manage-section">
      <h2 class="manage-section-title">{{ t('manage.sectionExamples') }}</h2>
      <div class="manage-chips">
        <button v-for="example in examples" :key="example.text" class="manage-chip" @click="ask(example.text)">
          <el-icon><component :is="example.icon" :size="15" /></el-icon>
          <span>{{ example.text }}</span>
        </button>
      </div>
    </section>

    <section class="manage-section">
      <h2 class="manage-section-title">{{ t('manage.sectionEntries') }}</h2>
      <div class="manage-chips">
        <button class="manage-chip" @click="emit('new-connection')">
          <el-icon><Plus :size="15" /></el-icon>
          <span>{{ t('header.newConnection') }}</span>
        </button>
        <button v-for="entry in entries" :key="entry.category" class="manage-chip" @click="emit('open-settings', entry.category)">
          <el-icon><component :is="entry.icon" :size="15" /></el-icon>
          <span>{{ t(entry.labelKey) }}</span>
        </button>
      </div>
    </section>

    <section class="manage-section">
      <h2 class="manage-section-title">
        {{ t('manage.sectionChanges') }}
        <button v-if="changes.length" class="manage-clear" @click="manageStore.clear()">{{ t('manage.clear') }}</button>
      </h2>
      <p v-if="!changes.length" class="manage-empty">{{ t('manage.noChanges') }}</p>
      <ul v-else class="manage-changes">
        <li v-for="(change, i) in changes" :key="change.time + i" class="manage-change">
          <span class="manage-change-time">{{ clock(change.time) }}</span>
          <span class="manage-change-verb" :class="{ danger: change.tool.startsWith('delete') }">{{ verb(change) }}</span>
          <span class="manage-change-detail">{{ detail(change) }}</span>
        </li>
      </ul>
    </section>
  </div>
</template>

<script setup lang="ts">
// The management tab: the home of a management session, where the built-in AI
// edits uniTerm's own configuration (see services/manageAgent.ts). The
// conversation itself lives in the AI panel; this page offers example
// requests, shortcuts to the related settings and the change log.
import { computed } from 'vue'
import { Bot, Plus, FolderTree, FolderInput, Database, ListChecks, Search, KeyRound, Network, ArrowRightLeft } from '@lucide/vue'
import { useI18n } from '../i18n'
import { useManageStore } from '../stores/manageStore'
import type { ManageChange } from '../stores/manageStore'

const emit = defineEmits<{
  'new-connection': []
  'open-settings': [category: string]
}>()

const { t } = useI18n()
const manageStore = useManageStore()
const changes = computed(() => manageStore.changes)

// Example requests; clicking one puts it into the AI composer.
const examples = computed(() => [
  { icon: FolderTree, text: t('manage.example.overview') },
  { icon: Database, text: t('manage.example.create') },
  { icon: ListChecks, text: t('manage.example.quick') },
  { icon: FolderInput, text: t('manage.example.move') },
  { icon: Search, text: t('manage.example.audit') },
])

const entries = [
  { icon: KeyRound, category: 'identities', labelKey: 'settings.identities' },
  { icon: Network, category: 'proxies', labelKey: 'settings.proxies' },
  { icon: ArrowRightLeft, category: 'tunnels', labelKey: 'settings.tunnels' },
]

// The AI panel's own intake (the terminal's "ask AI" uses it too): fills the
// composer and brings the panel up; the user still presses send.
function ask(text: string) {
  window.dispatchEvent(new CustomEvent('ai:ask', { detail: text }))
}

// Change records are "<english verb> ...: <what>" (built in the Go process).
// The verb is localized by the tool's leading word; the rest is shown as is.
function verb(change: ManageChange): string {
  const key = `manage.verb.${change.tool.replace(/_.*$/, '')}`
  return t(key) !== key ? t(key) : change.tool
}

function detail(change: ManageChange): string {
  const at = change.summary.indexOf(': ')
  return at > 0 ? change.summary.slice(at + 2) : change.summary
}

function clock(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  return [d.getHours(), d.getMinutes(), d.getSeconds()].map(n => String(n).padStart(2, '0')).join(':')
}
</script>

<style scoped>
.manage-content {
  height: 100%;
  overflow-y: auto;
  padding: 3rem 1.5rem 2rem;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 1.75rem;
  color: var(--text-primary);
}
.manage-head {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  max-width: 38rem;
}
.manage-badge {
  width: 3rem;
  height: 3rem;
  font-size: 1.5rem;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  background: color-mix(in srgb, var(--accent) 18%, transparent);
  color: var(--accent);
}
.manage-title {
  margin: 0.75rem 0 0.375rem;
  font-size: 1.375rem;
  font-weight: 600;
}
.manage-subtitle {
  margin: 0;
  font-size: 0.8125rem;
  line-height: 1.6;
  color: var(--text-muted);
}
.manage-section {
  width: 100%;
  max-width: 38rem;
}
.manage-section-title {
  margin: 0 0 0.625rem;
  font-size: 0.75rem;
  font-weight: 600;
  letter-spacing: 0.04em;
  text-transform: uppercase;
  color: var(--text-muted);
  display: flex;
  align-items: center;
  gap: 0.5rem;
}
.manage-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem;
}
.manage-chip {
  display: inline-flex;
  align-items: center;
  gap: 0.375rem;
  padding: 0.4rem 0.75rem;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-surface);
  color: var(--text-secondary);
  font-size: 0.8125rem;
  text-align: left;
  cursor: pointer;
  transition: background 0.15s, border-color 0.15s;
}
.manage-chip:hover {
  background: var(--bg-hover);
  border-color: var(--accent);
  color: var(--text-primary);
}
.manage-clear {
  margin-left: auto;
  padding: 0;
  border: none;
  background: none;
  color: var(--text-muted);
  font-size: 0.75rem;
  text-transform: none;
  letter-spacing: 0;
  cursor: pointer;
}
.manage-clear:hover {
  color: var(--text-primary);
}
.manage-empty {
  margin: 0;
  font-size: 0.8125rem;
  color: var(--text-muted);
}
.manage-changes {
  margin: 0;
  padding: 0;
  list-style: none;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-surface);
}
.manage-change {
  display: flex;
  align-items: baseline;
  gap: 0.625rem;
  padding: 0.4rem 0.75rem;
  font-size: 0.8125rem;
  border-bottom: 1px solid var(--border-subtle);
}
.manage-change:last-child {
  border-bottom: none;
}
.manage-change-time {
  flex-shrink: 0;
  font-variant-numeric: tabular-nums;
  color: var(--text-muted);
  font-size: 0.75rem;
}
.manage-change-verb {
  flex-shrink: 0;
  min-width: 3.5rem;
  font-weight: 600;
  color: var(--accent);
}
.manage-change-verb.danger {
  color: var(--error);
}
.manage-change-detail {
  word-break: break-word;
}
</style>

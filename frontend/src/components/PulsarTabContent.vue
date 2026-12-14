<template>
  <div class="pulsar-tab-content">
    <div class="pulsar-main" :class="{ 'm-tree-host': isNarrowScreen }">
      <!-- Left panel: tenant → namespace → topic tree, preloaded in full so
           search and expand/collapse run locally. -->
      <div v-if="isNarrowScreen && treeOpen" class="m-tree-overlay" @click="treeOpen = false" />
      <div
        v-show="isNarrowScreen || treeOpen"
        class="pulsar-left"
        :class="{ 'm-tree': isNarrowScreen, 'm-tree-open': isNarrowScreen && treeOpen }"
        :style="isNarrowScreen ? {} : { width: leftWidth + 'px' }"
      >
        <div class="pulsar-toolbar">
          <span class="toolbar-title">{{ t('pulsar.resourceTree') }}</span>
          <span style="flex: 1" />
          <el-dropdown trigger="click" @command="onCreateCommand">
            <button class="btn btn-ghost btn-icon btn-sm" :title="t('pulsar.newResource')">
              <Plus :size="'0.875rem'" />
            </button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="tenant">{{ t('pulsar.newTenant') }}</el-dropdown-item>
                <el-dropdown-item command="namespace">{{ t('pulsar.newNamespace') }}</el-dropdown-item>
                <el-dropdown-item command="topic">{{ t('pulsar.newTopic') }}</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
          <button
            class="btn btn-ghost btn-icon btn-sm"
            :title="allExpanded ? t('pulsar.collapseAll') : t('pulsar.expandAll')"
            @click="toggleExpandAll"
          >
            <ChevronsDownUp v-if="allExpanded" :size="'0.875rem'" />
            <ChevronsUpDown v-else :size="'0.875rem'" />
          </button>
          <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.refresh')" @click="reloadTree">
            <RefreshCw :size="'0.875rem'" :class="{ spinning: treeLoading }" />
          </button>
        </div>
        <div class="pulsar-search-row">
          <el-input
            v-model="treeKeyword"
            size="small"
            clearable
            :prefix-icon="SearchIcon"
            :placeholder="t('pulsar.searchPlaceholder')"
          />
        </div>
        <el-tree
          v-if="sessionId"
          ref="treeRef"
          class="pulsar-tree"
          :data="treeData"
          node-key="key"
          :props="treeProps"
          :expand-on-click-node="false"
          :filter-node-method="filterNode"
          @node-click="onNodeClick"
        >
          <template #default="{ data }">
            <span class="tree-node" :class="'kind-' + data.kind">
              <component :is="nodeIcon(data.kind)" class="node-icon" :size="'0.875rem'" />
              <span class="node-label" :title="data.label">{{ data.label }}</span>
              <span v-if="data.kind === 'topic' && data.partitioned" class="part-badge">{{ data.partitions }}p</span>
            </span>
          </template>
        </el-tree>
        <div v-if="sessionId && !treeData.length && !treeLoading" class="pulsar-placeholder">{{ t('pulsar.noResources') }}</div>
      </div>

      <!-- Right pane tabs (Redis panel's mechanism): every tenant, namespace,
           topic and partition opens its own tab; all stay mounted. -->
      <div class="pulsar-right">
        <div class="pulsar-right-tabs" @wheel.prevent="onTabsWheel">
          <button
            class="btn btn-ghost btn-icon btn-sm m-tree-toggle"
            :title="treeOpen ? t('common.collapse') : t('common.expand')"
            @click="treeOpen = !treeOpen"
          >
            <PanelLeft :size="'0.875rem'" />
          </button>
          <div class="right-tab-list">
            <div
              v-for="tab in rightTabs"
              :key="tab.id"
              class="right-tab"
              :class="{ active: tab.id === activeRightId }"
              :title="tabTitle(tab)"
              @click="activateRightTab(tab.id)"
              @mousedown.middle.prevent.stop="closeRightTab(tab.id)"
            >
              <component :is="tabIcon(tab)" class="right-tab-icon" :size="'0.875rem'" />
              <span class="right-tab-label">{{ tab.tabName }}</span>
              <X v-if="tab.kind !== 'overview'" class="right-tab-close" :size="'0.75rem'" @click.stop="closeRightTab(tab.id)" />
            </div>
          </div>
        </div>

        <template v-for="tab in rightTabs" :key="tab.id">
          <div v-show="tab.id === activeRightId" class="pulsar-right-body">
            <!-- Cluster overview -->
            <template v-if="tab.kind === 'overview'">
              <div class="panel-head">
                <span class="panel-title">{{ t('pulsar.clusterOverview') }}</span>
                <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.refresh')" @click="loadClusterInfos(tab)">
                  <RefreshCw :size="'0.875rem'" :class="{ spinning: tab.loading }" />
                </button>
              </div>
              <div class="metrics-row">
                <div class="metric-card">
                  <span class="metric-value">{{ tab.clusters?.length ?? '—' }}</span>
                  <span class="metric-label">{{ t('pulsar.clusters') }}</span>
                </div>
                <div class="metric-card">
                  <span class="metric-value">{{ totalBrokers(tab) ?? '—' }}</span>
                  <span class="metric-label">{{ t('pulsar.brokersTotal') }}</span>
                </div>
              </div>
              <el-table :data="tab.clusters ?? []" size="small" class="panel-table" height="100%">
                <el-table-column type="expand">
                  <template #default="{ row }">
                    <div v-if="row.brokers?.length" class="broker-detail">
                      <div class="broker-head-row">
                        <span>HTTP</span><span>Binary</span><span>{{ t('pulsar.protocols') }}</span>
                      </div>
                      <div v-for="(b, bi) in row.brokers" :key="bi" class="broker-row">
                        <span class="mono">{{ b.webUrl || '—' }}</span>
                        <span class="mono">{{ b.binaryUrl || '—' }}</span>
                        <span class="mono">{{ (b.protocols ?? []).join(', ') || '—' }}</span>
                      </div>
                    </div>
                    <div v-else class="broker-detail empty">{{ t('pulsar.noActiveBrokers') }}</div>
                  </template>
                </el-table-column>
                <el-table-column prop="name" :label="t('pulsar.clusterName')" min-width="130" show-overflow-tooltip />
                <el-table-column :label="t('pulsar.serviceUrl')" min-width="170" show-overflow-tooltip>
                  <template #default="{ row }"><span class="mono">{{ row.serviceUrl || '—' }}</span></template>
                </el-table-column>
                <el-table-column :label="t('pulsar.brokerServiceUrl')" min-width="170" show-overflow-tooltip>
                  <template #default="{ row }"><span class="mono">{{ row.brokerServiceUrl || '—' }}</span></template>
                </el-table-column>
                <el-table-column :label="t('pulsar.brokerCount')" width="90" align="right">
                  <template #default="{ row }">{{ row.brokers?.length ?? 0 }}</template>
                </el-table-column>
              </el-table>
            </template>

            <!-- Tenant: its namespaces, and its configuration -->
            <PulsarTenantTab
              v-else-if="tab.kind === 'tenant'"
              :session-id="props.sessionId"
              :tenant="tab.tenant ?? ''"
              :namespaces="tenantNamespaces(tab.tenant ?? '')"
              @open-namespace="openNamespaceTab(tab.tenant ?? '', $event)"
              @create-namespace="openCreate('namespace', { tenant: tab.tenant })"
              @namespace-deleted="onNamespaceDeleted(tab.tenant ?? '', $event)"
              @deleted="onTenantDeleted(tab.tenant ?? '')"
            />

            <!-- Namespace: topic list, bundles and policies -->
            <PulsarNamespaceTab
              v-else-if="tab.kind === 'namespace'"
              :session-id="props.sessionId"
              :tenant="tab.tenant ?? ''"
              :namespace="tab.namespace ?? ''"
              @open-topic="openTopicTab(tab.tenant ?? '', tab.namespace ?? '', $event)"
              @create-topic="openCreate('topic', { tenant: tab.tenant, namespace: tab.namespace })"
              @deleted="onNamespaceDeleted(tab.tenant ?? '', tab.namespace ?? '')"
            />

            <!-- Topic: overview, messages and policies -->
            <PulsarTopicTab
              v-else-if="tab.kind === 'topic'"
              :session-id="props.sessionId"
              :tenant="tab.tenant ?? ''"
              :namespace="tab.namespace ?? ''"
              :topic="tab.topic ?? ''"
              :persistent="tab.persistent ?? true"
              :partitioned="tab.partitioned ?? false"
              :partitions="tab.partitions ?? 0"
              @open-partition="openPartitionTab(tab, $event)"
              @deleted="onTopicDeleted(tab)"
            />

            <!-- Partition: one tab per topic, the switcher moves it -->
            <PulsarPartitionPanel
              v-else-if="tab.kind === 'partition'"
              :session-id="props.sessionId"
              :tenant="tab.tenant ?? ''"
              :namespace="tab.namespace ?? ''"
              :topic="tab.topic ?? ''"
              :persistent="tab.persistent ?? true"
              :partitioned="true"
              :partitions="tab.partitions ?? 0"
              :partition="tab.partition ?? 0"
              switchable
              :focus-subscription="tab.subscription"
              @switch="switchPartition(tab, $event)"
            />
          </div>
        </template>
        <div v-if="rightTabs.length === 0" class="pulsar-placeholder full">{{ t('pulsar.selectTopic') }}</div>
      </div>
    </div>

    <PulsarCreateDialogs
      ref="createRef"
      :session-id="props.sessionId"
      :tenants="tenantList"
      :namespace-map="namespaceMap"
      @created="onCreated"
    />
  </div>
</template>

<script setup lang="ts">
// Pulsar management panel. Left: the full tenant → namespace → topic tree
// (preloaded, searched and expanded locally). Right: one tab per cluster
// overview, tenant, namespace, topic and partition, mirroring the drill-down
// pages of the reference admin UI — every level of the tree opens its own
// panel, and a subscription's partition rows lead to the partition tab.
import { computed, nextTick, ref, watch } from 'vue'
import {
  Building, ChevronsDownUp, ChevronsUpDown, FolderTree, Layers, Network, PanelLeft, Plus, Radio,
  RefreshCw, Search as SearchIcon, X,
} from '@lucide/vue'
import { msg } from '../services/message'
import { useI18n } from '../i18n'
import { isNarrowScreen } from '../utils/platform'
import { PulsarGetClusterInfo, PulsarGetResourceTree, PulsarListTenants } from '../../bindings/github.com/ys-ll/uniterm/app'
import type {
  PulsarClusterInfo, PulsarCreatedResource, PulsarNamespaceTopics, PulsarOpenPartition,
  PulsarTenantTree, PulsarTopicInfo,
} from '../types/mq'
import PulsarCreateDialogs from './PulsarCreateDialogs.vue'
import PulsarNamespaceTab from './PulsarNamespaceTab.vue'
import PulsarPartitionPanel from './PulsarPartitionPanel.vue'
import PulsarTenantTab from './PulsarTenantTab.vue'
import PulsarTopicTab from './PulsarTopicTab.vue'

const props = defineProps<{ sessionId: string }>()
const { t } = useI18n()

// ---------- resource tree ----------

const treeOpen = ref(!isNarrowScreen.value)
const leftWidth = ref(280)
const treeRef = ref()
const treeData = ref<TreeNode[]>([])
const treeKeyword = ref('')
const treeLoading = ref(false)
const allExpanded = ref(false)

interface TreeNode {
  key: string
  label: string
  kind: 'tenant' | 'ns' | 'topic'
  tenant?: string
  ns?: string
  fullTopic?: string
  persistent?: boolean
  partitioned?: boolean
  partitions?: number
  leaf?: boolean
  children?: TreeNode[]
}

const treeProps = {
  label: 'label',
  children: 'children',
  isLeaf: (data: TreeNode) => data.leaf === true,
}

function nodeIcon(kind: string) {
  if (kind === 'tenant') return Building
  if (kind === 'ns') return FolderTree
  return Radio
}

// Instant tenants skeleton, then the full tree snapshot replaces it (the
// aggregated fetch walks every namespace, so this takes a few seconds on
// large environments).
async function loadTenantSkeleton() {
  try {
    const tenants = await PulsarListTenants(props.sessionId)
    if (!treeData.value.length) {
      treeData.value = (tenants ?? []).map((name: string) => ({ key: `t:${name}`, label: name, kind: 'tenant', tenant: name, children: [] }))
    }
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  }
}

async function loadTree() {
  if (!props.sessionId) return
  treeLoading.value = true
  try {
    const tree = (await PulsarGetResourceTree(props.sessionId)) ?? []
    treeData.value = tree.map((tenant: PulsarTenantTree) => ({
      key: `t:${tenant.tenant}`,
      label: tenant.tenant,
      kind: 'tenant' as const,
      tenant: tenant.tenant,
      children: (tenant.namespaces ?? []).map((nsObj: PulsarNamespaceTopics) => ({
        key: `n:${tenant.tenant}/${nsObj.ns}`,
        label: nsObj.ns,
        kind: 'ns' as const,
        tenant: tenant.tenant,
        ns: nsObj.ns,
        children: (nsObj.topics ?? []).map((topic: PulsarTopicInfo) => ({
          key: `p:${tenant.tenant}/${nsObj.ns}/${topic.name}`,
          label: topic.name,
          kind: 'topic' as const,
          tenant: tenant.tenant,
          ns: nsObj.ns,
          fullTopic: topic.name,
          persistent: topic.persistent,
          partitioned: topic.partitioned,
          partitions: topic.partitions,
          leaf: true,
        })),
      })),
    }))
    allExpanded.value = false
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  } finally {
    treeLoading.value = false
  }
}

function reloadTree() {
  treeData.value = []
  loadTenantSkeleton()
  loadTree()
}

// Local keyword filter: a node matches by its own label; el-tree keeps the
// ancestors of matching leaves visible, so topic hits reveal their path.
function filterNode(value: string, data: TreeNode) {
  if (!value) return true
  return data.label.toLowerCase().includes(value.toLowerCase())
}

watch(treeKeyword, (val) => {
  treeRef.value?.filter(val)
  if (val) nextTick(() => expandVisibleGroups())
})

function walkTreeNodes(fn: (node: any) => void) {
  const walk = (node: any) => {
    if (node !== treeRef.value?.root) fn(node)
    for (const child of node.childNodes ?? []) walk(child)
  }
  if (treeRef.value?.root) walk(treeRef.value.root)
}

function expandVisibleGroups() {
  walkTreeNodes((node) => {
    if (node.visible && node.childNodes?.length && !node.expanded) node.expand()
  })
}

function toggleExpandAll() {
  if (!treeRef.value?.root) return
  if (allExpanded.value) {
    walkTreeNodes((node) => {
      if (node.childNodes?.length && node.expanded) node.collapse()
    })
    allExpanded.value = false
  } else {
    walkTreeNodes((node) => {
      if (node.childNodes?.length && !node.expanded) node.expand()
    })
    allExpanded.value = true
  }
}

// Namespaces of a tenant straight from the loaded tree — the tenant tab and
// the create dialog need no request of their own.
function tenantNamespaces(tenant: string): { ns: string; topicCount: number }[] {
  const node = treeData.value.find(n => n.kind === 'tenant' && n.tenant === tenant)
  return (node?.children ?? []).map(ns => ({ ns: ns.ns ?? ns.label, topicCount: ns.children?.length ?? 0 }))
}

const tenantList = computed(() => treeData.value.map(n => n.tenant ?? n.label))
const namespaceMap = computed<Record<string, string[]>>(() =>
  Object.fromEntries(treeData.value.map(n => [n.tenant ?? n.label, (n.children ?? []).map(ns => ns.ns ?? ns.label)])),
)

// ---------- right tabs ----------

interface TopicRef {
  name: string
  persistent: boolean
  partitioned: boolean
  partitions: number
}

interface PulsarRightTab extends TopicRef {
  id: string
  kind: 'overview' | 'tenant' | 'namespace' | 'topic' | 'partition'
  // Display name; a partition tab's name follows the partition on show.
  tabName: string
  loading?: boolean
  clusters?: PulsarClusterInfo[]
  tenant?: string
  namespace?: string
  // Base topic name of topic / partition tabs, and the tab identity.
  topic?: string
  topicKey?: string
  // Partition tabs: the partition on show and the subscription to focus.
  partition?: number
  subscription?: string
}

const rightTabs = ref<PulsarRightTab[]>([])
const activeRightId = ref('')

function tabIcon(tab: PulsarRightTab) {
  if (tab.kind === 'overview') return Network
  if (tab.kind === 'tenant') return Building
  if (tab.kind === 'namespace') return FolderTree
  if (tab.kind === 'partition') return Layers
  return Radio
}

function tabTitle(tab: PulsarRightTab) {
  if (tab.kind === 'topic' || tab.kind === 'partition') return `${tab.tenant}/${tab.namespace}/${tab.tabName}`
  if (tab.kind === 'namespace') return `${tab.tenant}/${tab.namespace}`
  return tab.tabName
}

function onTabsWheel(e: WheelEvent) {
  const list = (e.currentTarget as HTMLElement).querySelector('.right-tab-list') as HTMLElement | null
  if (list) list.scrollLeft += e.deltaY
}

function activateRightTab(id: string) {
  activeRightId.value = id
}

function closeRightTab(id: string) {
  const idx = rightTabs.value.findIndex(tb => tb.id === id)
  if (idx < 0) return
  rightTabs.value.splice(idx, 1)
  if (activeRightId.value === id) {
    const next = rightTabs.value[idx] ?? rightTabs.value[idx - 1]
    activeRightId.value = next?.id ?? ''
  }
}

const rand = () => Math.random().toString(36).slice(2, 8)

// Removes every tab pred accepts, keeping one active: the active tab is kept
// when it survives, otherwise prefer() names the tab to land on (a deleted
// resource lands on its parent), failing that the last remaining tab.
function dropTabs(pred: (tb: PulsarRightTab) => boolean, prefer?: (tabs: PulsarRightTab[]) => PulsarRightTab | undefined) {
  const activeId = activeRightId.value
  rightTabs.value = rightTabs.value.filter((tb) => !pred(tb))
  if (rightTabs.value.some((tb) => tb.id === activeId)) return
  activeRightId.value = (prefer?.(rightTabs.value) ?? rightTabs.value[rightTabs.value.length - 1])?.id ?? ''
}

// Every tab goes through this helper: it returns the REACTIVE proxy of the
// new tab. Mutating the raw object that was pushed into the ref array
// bypasses Vue's set trap and never re-renders the panel.
function addTab(tab: PulsarRightTab): PulsarRightTab {
  rightTabs.value.push(tab)
  const created = rightTabs.value[rightTabs.value.length - 1]
  activeRightId.value = created.id
  return created
}

const blankTopic: TopicRef = { name: '', persistent: true, partitioned: false, partitions: 0 }

function ensureOverviewTab(): PulsarRightTab {
  const existing = rightTabs.value.find(tb => tb.kind === 'overview')
  if (existing) return existing
  return addTab({ ...blankTopic, id: `overview_${props.sessionId}`, kind: 'overview', tabName: t('pulsar.clusterOverview') })
}

function openTenantTab(tenant: string) {
  const existing = rightTabs.value.find(tb => tb.kind === 'tenant' && tb.tenant === tenant)
  if (existing) {
    activeRightId.value = existing.id
    return
  }
  addTab({ ...blankTopic, id: `tenant_${tenant}`, kind: 'tenant', tabName: tenant, tenant })
}

function openNamespaceTab(tenant: string, namespace: string) {
  const existing = rightTabs.value.find(tb => tb.kind === 'namespace' && tb.tenant === tenant && tb.namespace === namespace)
  if (existing) {
    activeRightId.value = existing.id
    return
  }
  addTab({ ...blankTopic, id: `ns_${tenant}/${namespace}`, kind: 'namespace', tabName: `${tenant}/${namespace}`, tenant, namespace })
}

function openTopicTab(tenant: string, namespace: string, topic: TopicRef) {
  const key = `${tenant}/${namespace}/${topic.name}`
  const existing = rightTabs.value.find(tb => tb.kind === 'topic' && tb.topicKey === key)
  if (existing) {
    activeRightId.value = existing.id
    return
  }
  addTab({
    id: `topic_${key}_${rand()}`,
    kind: 'topic',
    tabName: topic.name,
    tenant,
    namespace,
    topic: topic.name,
    topicKey: key,
    ...topic,
  })
}

function partitionTabName(topic: TopicRef, partition: number): string {
  return topic.partitioned ? `${topic.name}-partition-${partition}` : topic.name
}

function switchPartition(tab: PulsarRightTab, partition: number) {
  tab.partition = partition
  tab.tabName = partitionTabName(tab, partition)
  activeRightId.value = tab.id
}

// One partition tab per topic: reopening another partition of the same
// topic moves the existing tab instead of piling up tabs.
function openPartitionTab(from: PulsarRightTab, target: PulsarOpenPartition) {
  const key = `${from.tenant ?? ''}/${from.namespace ?? ''}/${from.name}`
  const existing = rightTabs.value.find(tb => tb.kind === 'partition' && tb.topicKey === key)
  if (existing) {
    switchPartition(existing, target.partition)
    existing.subscription = target.subscription
    return
  }
  addTab({
    id: `part_${key}_${rand()}`,
    kind: 'partition',
    tabName: partitionTabName(from, target.partition),
    tenant: from.tenant,
    namespace: from.namespace,
    topic: from.name,
    topicKey: key,
    partition: target.partition,
    subscription: target.subscription,
    ...blankTopic,
    name: from.name,
    persistent: from.persistent,
    partitioned: true,
    partitions: from.partitions,
  })
}

// Clicking a tenant or namespace opens its panel and reveals its children;
// the arrow stays the way to collapse a branch.
function onNodeClick(data: TreeNode, node: any) {
  if ((data.kind === 'tenant' || data.kind === 'ns') && node && !node.expanded) node.expand()
  if (data.kind === 'tenant' && data.tenant) {
    openTenantTab(data.tenant)
  } else if (data.kind === 'ns' && data.tenant) {
    openNamespaceTab(data.tenant, data.ns ?? '')
  } else if (data.kind === 'topic' && data.tenant) {
    openTopicTab(data.tenant, data.ns ?? '', {
      name: data.fullTopic ?? data.label,
      persistent: !!data.persistent,
      partitioned: !!data.partitioned,
      partitions: data.partitions ?? 0,
    })
  }
}

// ---------- create ----------

const createRef = ref<InstanceType<typeof PulsarCreateDialogs>>()

function openCreate(mode: 'tenant' | 'namespace' | 'topic', preset?: { tenant?: string; namespace?: string }) {
  createRef.value?.open(mode, preset)
}

function onCreateCommand(cmd: string | number | object) {
  if (cmd === 'tenant' || cmd === 'namespace' || cmd === 'topic') openCreate(cmd)
}

async function onCreated(resource: PulsarCreatedResource) {
  await loadTree()
  if (resource.mode === 'tenant') {
    openTenantTab(resource.tenant)
  } else if (resource.mode === 'namespace') {
    openNamespaceTab(resource.tenant, resource.namespace ?? '')
  } else if (resource.topic) {
    openTopicTab(resource.tenant, resource.namespace ?? '', resource.topic)
  }
}

// A deleted namespace takes its own tabs with it (the topic and partition
// tabs under it included), lands on the tenant tab and refreshes the tree.
function onNamespaceDeleted(tenant: string, ns: string) {
  dropTabs(
    (tb) => tb.tenant === tenant && tb.namespace === ns,
    (tabs) => tabs.find((tb) => tb.kind === 'tenant' && tb.tenant === tenant),
  )
  loadTree()
}

// A deleted topic takes its own tab and its partition tabs with it, and
// lands on the namespace tab.
function onTopicDeleted(tab: PulsarRightTab) {
  const key = tab.topicKey
  dropTabs(
    (tb) => tb.topicKey === key && (tb.kind === 'topic' || tb.kind === 'partition'),
    (tabs) => tabs.find((tb) => tb.kind === 'namespace' && tb.tenant === tab.tenant && tb.namespace === tab.namespace),
  )
  loadTree()
}

// A deleted tenant takes every tab under it with it.
function onTenantDeleted(tenant: string) {
  dropTabs((tb) => tb.tenant === tenant)
  loadTree()
}

// ---------- cluster overview ----------

async function loadClusterInfos(tab: PulsarRightTab) {
  tab.loading = true
  try {
    tab.clusters = (await PulsarGetClusterInfo(props.sessionId)) ?? []
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  } finally {
    tab.loading = false
  }
}

function totalBrokers(tab: PulsarRightTab): number | null {
  if (!tab.clusters) return null
  return tab.clusters.reduce((sum, c) => sum + (c.brokers?.length ?? 0), 0)
}

// The tab mounts before the session exists: first load fires on the session
// id landing (Redis panel's deferred-start behavior).
watch(
  () => props.sessionId,
  (id, old) => {
    if (id && !old) {
      const overview = ensureOverviewTab()
      if (rightTabs.value.length === 1) activeRightId.value = overview.id
      loadClusterInfos(overview)
      // Instant tenant list, then the full snapshot fills in behind it.
      loadTenantSkeleton()
      loadTree()
    }
  },
  { immediate: true },
)
</script>

<style scoped>
.pulsar-tab-content {
  height: 100%;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.pulsar-main {
  flex: 1;
  display: flex;
  min-height: 0;
}

.pulsar-left {
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  border-right: 1px solid var(--border-subtle);
  min-width: 0;
}

.pulsar-toolbar {
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 6px 8px;
  border-bottom: 1px solid var(--border-subtle);
}

.toolbar-title {
  font-size: 12px;
  font-weight: 600;
}

.pulsar-search-row {
  padding: 6px 8px;
  border-bottom: 1px solid var(--border-subtle);
}

.pulsar-tree {
  flex: 1;
  overflow: auto;
  font-size: 12px;
}

.tree-node {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
}

.node-icon {
  flex-shrink: 0;
  color: var(--cat-mq);
}

.node-label {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.part-badge {
  flex-shrink: 0;
  font-size: 10px;
  padding: 0 4px;
  border-radius: 3px;
  background: var(--border-hover);
  color: var(--text-secondary, var(--text-2, #999));
}

.pulsar-right {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.pulsar-right-tabs {
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 4px 8px;
  border-bottom: 1px solid var(--border-subtle);
  flex-shrink: 0;
}

.right-tab-list {
  display: flex;
  align-items: center;
  gap: 2px;
  overflow-x: auto;
  scrollbar-width: none;
  min-width: 0;
}

.right-tab-list::-webkit-scrollbar {
  display: none;
}

.right-tab {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 8px;
  border-radius: 4px;
  font-size: 12px;
  cursor: pointer;
  white-space: nowrap;
  max-width: 240px;
  flex-shrink: 0;
}

.right-tab:hover {
  background: var(--border-subtle);
}

.right-tab.active {
  background: var(--border-hover);
}

.right-tab-icon {
  flex-shrink: 0;
}

.right-tab-label {
  overflow: hidden;
  text-overflow: ellipsis;
}

.right-tab-close {
  flex-shrink: 0;
  opacity: 0.5;
}

.right-tab-close:hover {
  opacity: 1;
}

.pulsar-right-body {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-height: 0;
  padding: 8px 10px;
  gap: 8px;
  overflow: hidden;
}

.panel-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.panel-title {
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.metrics-row {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  flex-shrink: 0;
}

.metric-card {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 8px 12px;
  border: 1px solid var(--border-subtle);
  border-radius: 6px;
  min-width: 90px;
}

.metric-value {
  font-size: 16px;
  font-weight: 600;
}

.metric-label {
  font-size: 11px;
  color: var(--text-secondary);
}

.panel-table {
  flex: 1;
  min-height: 0;
}

.broker-detail {
  padding: 6px 12px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.broker-detail.empty {
  color: var(--text-secondary);
}

.broker-head-row,
.broker-row {
  display: grid;
  grid-template-columns: 1fr 1fr 160px;
  gap: 12px;
  font-size: 12px;
}

.broker-head-row {
  color: var(--text-secondary);
  font-size: 11px;
}

.mono {
  font-family: var(--font-mono, ui-monospace, monospace);
  overflow-wrap: anywhere;
}

.pulsar-placeholder {
  padding: 20px;
  text-align: center;
  font-size: 12px;
  color: var(--text-secondary);
}

.pulsar-placeholder.full {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

.spinning {
  animation: spin 1s linear infinite;
}

/* Narrow-screen overlay tree (mirrors the Redis panel's mobile behavior) */
.m-tree-overlay {
  position: absolute;
  inset: 0;
  background: rgba(0, 0, 0, 0.4);
  z-index: 10;
}

.m-tree {
  position: absolute;
  z-index: 11;
  top: 0;
  bottom: 0;
  left: 0;
  width: 280px !important;
  transform: translateX(-100%);
  transition: transform 0.15s ease;
  background: var(--panel-bg, var(--bg, #222));
}

.m-tree-open {
  transform: translateX(0);
}
</style>

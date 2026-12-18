<template>
  <div class="kafka-tab-content">
    <div class="kafka-main" :class="{ 'm-tree-host': isNarrowScreen }">
      <!-- Left panel: topic list -->
      <div v-if="isNarrowScreen && treeOpen" class="m-tree-overlay" @click="treeOpen = false" />
      <div
        v-show="isNarrowScreen || treeOpen"
        class="kafka-left"
        :class="{ 'm-tree': isNarrowScreen, 'm-tree-open': isNarrowScreen && treeOpen }"
        :style="isNarrowScreen ? {} : { width: leftWidth + 'px' }"
      >
        <div class="kafka-toolbar">
          <el-input
            v-model="topicSearch"
            size="small"
            clearable
            :placeholder="t('kafka.searchPlaceholder')"
            style="flex: 1; min-width: 5rem"
            @keyup.enter="onSearch"
          />
          <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.refresh')" @click="onSearch" style="flex-shrink: 0">
            <RefreshCw :size="'0.875rem'" />
          </button>
          <button
            class="btn btn-ghost btn-icon btn-sm"
            :class="{ active: includeInternal }"
            :title="t('kafka.showInternal')"
            @click="includeInternal = !includeInternal"
            style="flex-shrink: 0"
          >
            <Eye :size="'0.875rem'" />
          </button>
          <button class="btn btn-ghost btn-icon btn-sm" :title="t('kafka.create.title')" style="flex-shrink: 0" @click="createOpen = true">
            <Plus :size="'0.875rem'" />
          </button>
        </div>

        <!-- Each section expands to its resources. Brokers also opens the overview. -->
        <div class="kafka-topic-list">
          <div class="nav-item" :class="{ active: activeRightTab?.kind === 'overview' }" @click="toggleBrokers">
            <Server :size="'0.875rem'" class="nav-icon" />
            <span class="nav-label">{{ t('kafka.navBrokers') }}</span>
            <ChevronDown :size="'0.875rem'" class="nav-chevron" :class="{ open: brokersOpen }" />
          </div>
          <div v-show="brokersOpen" class="nav-sub">
            <div v-if="(clusterInfo?.brokers ?? []).length === 0 && clusterLoading" class="kafka-placeholder">{{ t('kafka.loadingNodes') }}</div>
            <div
              v-for="b in clusterInfo?.brokers ?? []"
              :key="b.nodeId"
              class="kafka-topic-row broker-entry"
              :class="{ active: activeRightTab?.kind === 'broker' && activeRightTab.nodeId === b.nodeId }"
              :title="`${b.host}:${b.port}`"
              @click="openBrokerTab(b.nodeId)"
            >
              <span class="topic-name">
                {{ t('kafka.brokerId') }} {{ b.nodeId }}
                <span v-if="b.nodeId === clusterInfo?.controllerId" class="controller-badge" :title="t('kafka.controller')">✔</span>
              </span>
              <span class="topic-meta">
                <span class="meta-frag">{{ b.host }}:{{ b.port }}</span>
              </span>
            </div>
          </div>

          <div class="nav-item" :class="{ expanded: topicsOpen }" @click="topicsOpen = !topicsOpen">
            <ListTree :size="'0.875rem'" class="nav-icon" />
            <span class="nav-label">{{ t('kafka.navTopics') }}</span>
            <ChevronDown :size="'0.875rem'" class="nav-chevron" :class="{ open: topicsOpen }" />
          </div>
          <div v-show="topicsOpen" class="nav-sub">
            <div v-if="topics.length === 0 && !loadingTopics" class="kafka-placeholder">{{ t('kafka.noTopics') }}</div>
            <div
              v-for="topic in topics"
              :key="topic.name"
              class="kafka-topic-row topic-entry"
              :class="{ active: activeRightTab?.kind === 'topic' && activeRightTab.topic === topic.name }"
              :title="topic.name"
              @click="openTopicTab(topic.name)"
            >
              <span class="topic-name">{{ topic.name }}</span>
              <span class="topic-meta">
                <span v-if="topic.internal" class="internal-badge">{{ t('kafka.internal') }}</span>
                <span class="meta-frag">{{ topic.partitions }}p · RF{{ topic.replicationFactor }}</span>
              </span>
            </div>
          </div>

          <div class="nav-item" :class="{ expanded: consumersOpen }" @click="toggleConsumers">
            <Users :size="'0.875rem'" class="nav-icon" />
            <span class="nav-label">{{ t('kafka.navConsumers') }}</span>
            <ChevronDown :size="'0.875rem'" class="nav-chevron" :class="{ open: consumersOpen }" />
          </div>
          <div v-show="consumersOpen" class="nav-sub">
            <div v-if="groups.length === 0 && !loadingGroups" class="kafka-placeholder">{{ t('kafka.noGroups') }}</div>
            <div
              v-for="g in groups"
              :key="g.group"
              class="kafka-topic-row group-entry"
              :class="{ active: activeRightTab?.kind === 'group' && activeRightTab.group === g.group }"
              :title="g.group"
              @click="openGroupTab(g.group)"
            >
              <span class="topic-name">{{ g.group }}</span>
              <span class="topic-meta">
                <span class="meta-frag">{{ g.state }} · lag {{ Number(g.totalLag).toLocaleString() }}</span>
              </span>
            </div>
          </div>
        </div>
      </div>

      <!-- Right pane tabs (Redis panel's mechanism): overview + consumer
           groups are fixed tabs, topics open their own tabs -->
      <div class="kafka-right">
        <div class="kafka-right-tabs" @wheel.prevent="onTabsWheel">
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
              :title="tab.name"
              @click="activateRightTab(tab.id)"
              @mousedown.middle.prevent.stop="closeRightTab(tab.id)"
              @contextmenu.prevent.stop="openTabCtx(tab.id, $event)"
            >
              <component :is="tabIcon(tab)" class="right-tab-icon" :size="'0.875rem'" />
              <span class="right-tab-label">{{ tab.name }}</span>
              <X class="right-tab-close" :size="'0.75rem'" @click.stop="closeRightTab(tab.id)" />
            </div>
          </div>
        </div>

        <template v-for="tab in rightTabs" :key="tab.id">
          <div v-show="tab.id === activeRightId" class="kafka-right-body">
            <!-- Cluster overview -->
            <template v-if="tab.kind === 'overview'">
              <div class="panel-head">
                <span class="panel-title">{{ t('kafka.clusterOverview') }}</span>
                <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.refresh')" @click="loadClusterInfo">
                  <RefreshCw :size="'0.875rem'" :class="{ spinning: clusterLoading }" />
                </button>
              </div>
              <div v-if="clusterInfo" class="metrics-row">
                <div class="metric-card">
                  <span class="metric-value">{{ clusterInfo.brokers.length }}</span>
                  <span class="metric-label">{{ t('kafka.brokers') }}</span>
                </div>
                <div class="metric-card">
                  <span class="metric-value">{{ clusterInfo.controllerId }}</span>
                  <span class="metric-label">{{ t('kafka.controller') }}</span>
                </div>
                <div class="metric-card">
                  <span class="metric-value">{{ clusterInfo.topicCount }}</span>
                  <span class="metric-label">{{ t('kafka.topicCount') }}</span>
                </div>
                <div class="metric-card">
                  <span class="metric-value">{{ Number(clusterInfo.online).toLocaleString() }} <span class="metric-dim">/ {{ Number(clusterInfo.partitionTotal).toLocaleString() }}</span></span>
                  <span class="metric-label">{{ t('kafka.onlinePartitions') }}</span>
                </div>
                <div class="metric-card" :class="{ 'metric-warn': clusterInfo.urp > 0 }">
                  <span class="metric-value">{{ Number(clusterInfo.urp).toLocaleString() }}</span>
                  <span class="metric-label">{{ t('kafka.urp') }}</span>
                </div>
                <div class="metric-card">
                  <span class="metric-value">{{ Number(clusterInfo.inSyncReplicas).toLocaleString() }}</span>
                  <span class="metric-label">{{ t('kafka.inSyncReplicas') }}</span>
                </div>
                <div class="metric-card" :class="{ 'metric-warn': clusterInfo.outOfSyncReplicas > 0 }">
                  <span class="metric-value">{{ Number(clusterInfo.outOfSyncReplicas).toLocaleString() }}</span>
                  <span class="metric-label">{{ t('kafka.outOfSyncReplicas') }}</span>
                </div>
                <div class="metric-card wide">
                  <span class="metric-value mono">{{ clusterInfo.clusterId || '—' }}</span>
                  <span class="metric-label">Cluster ID</span>
                </div>
              </div>
              <el-table
                :data="clusterInfo?.brokers ?? []"
                size="small"
                class="panel-table"
                height="100%"
                @row-click="(row: KafkaBrokerInfo) => openBrokerTab(row.nodeId)"
              >
                <el-table-column width="110" :label="t('kafka.brokerId')">
                  <template #default="{ row }">
                    <span class="mono">{{ row.nodeId }}</span>
                    <span v-if="row.nodeId === clusterInfo?.controllerId" class="controller-badge" :title="t('kafka.controller')">✔</span>
                  </template>
                </el-table-column>
                <el-table-column prop="host" label="Host" min-width="140" show-overflow-tooltip />
                <el-table-column prop="port" label="Port" width="70" />
                <el-table-column :label="t('kafka.diskUsage')" min-width="150" show-overflow-tooltip>
                  <template #default="{ row }">
                    <span v-if="row.diskUsage > 0" class="mono" :title="logDirsTitle(row)">{{ fmtBytes(row.diskUsage) }} · {{ t('kafka.logDirsCount', { n: (row.logDirs ?? []).length }) }}</span>
                    <span v-else class="metric-dim">—</span>
                  </template>
                </el-table-column>
                <el-table-column prop="leaders" :label="t('kafka.leaders')" width="80" align="right">
                  <template #default="{ row }">
                    {{ Number(row.leaders).toLocaleString() }}<span v-if="row.leadersSkew !== 0" class="metric-dim"> ({{ row.leadersSkew > 0 ? '+' : '' }}{{ row.leadersSkew }})</span>
                  </template>
                </el-table-column>
                <el-table-column :label="t('kafka.replicasCol')" width="150" align="right">
                  <template #default="{ row }">
                    {{ Number(row.inSync).toLocaleString() }} / {{ Number(row.replicas).toLocaleString() }}<span v-if="row.replicasSkew !== 0" class="metric-dim"> ({{ row.replicasSkew > 0 ? '+' : '' }}{{ row.replicasSkew }})</span>
                  </template>
                </el-table-column>
                <el-table-column prop="rack" :label="t('kafka.rack')" min-width="70" show-overflow-tooltip />
              </el-table>
            </template>

            <!-- Topic detail: sub-tabs for overview vs message browse -->
            <template v-else-if="tab.kind === 'topic'">
              <div class="panel-head">
                <span class="panel-title mono">{{ tab.topic }}</span>
                <span v-if="tab.topicInfo" class="head-meta">{{ t('kafka.messagesCount', { n: Number(tab.topicInfo.totalMessages).toLocaleString() }) }}</span>
                <el-radio-group v-model="tab.subTab" size="small" class="sub-tab-radio">
                  <el-radio-button value="overview">{{ t('kafka.tabOverview') }}</el-radio-button>
                  <el-radio-button value="messages">{{ t('kafka.tabMessages') }}</el-radio-button>
                  <el-radio-button value="config">{{ t('kafka.tabConfig') }}</el-radio-button>
                </el-radio-group>
                <span style="flex: 1" />
                <button
                  v-if="tab.subTab === 'overview'"
                  class="btn btn-ghost btn-icon btn-sm"
                  :title="t('common.refresh')"
                  @click="loadTopicDetail(tab)"
                >
                  <RefreshCw :size="'0.875rem'" :class="{ spinning: tab.loading }" />
                </button>
              </div>

              <!-- Config management: overrides, partition growth, danger zone -->
              <div v-if="tab.subTab === 'config'" class="config-wrap">
                <KafkaTopicConfig
                  :session-id="props.sessionId"
                  :topic="tab.topic ?? ''"
                  :partitions="tab.topicInfo?.partitions ?? 0"
                  @deleted="onTopicDeleted(tab.topic ?? '')"
                  @recreated="loadTopicDetail(tab)"
                />
              </div>

              <div v-else-if="tab.subTab !== 'messages'" class="topic-sections">
                <div class="topic-section">
                  <div class="section-title">{{ t('kafka.partitions') }}</div>
                  <el-table :data="tab.topicInfo?.partitionsDetail ?? []" size="small" class="panel-table" height="100%">
                    <el-table-column prop="partition" :label="t('kafka.partition')" width="80" />
                    <el-table-column prop="leader" :label="t('kafka.leader')" width="80" />
                    <el-table-column :label="t('kafka.replicas')" min-width="100">
                      <template #default="{ row }"><span class="mono">{{ (row.replicas ?? []).join(',') }}</span></template>
                    </el-table-column>
                    <el-table-column :label="t('kafka.isr')" min-width="100">
                      <template #default="{ row }"><span class="mono">{{ (row.isr ?? []).join(',') }}</span></template>
                    </el-table-column>
                    <el-table-column :label="t('kafka.startOffset')" width="110" align="right">
                      <template #default="{ row }">{{ Number(row.startOffset).toLocaleString() }}</template>
                    </el-table-column>
                    <el-table-column :label="t('kafka.endOffset')" width="110" align="right">
                      <template #default="{ row }">{{ Number(row.endOffset).toLocaleString() }}</template>
                    </el-table-column>
                    <el-table-column :label="t('kafka.messages')" width="110" align="right">
                      <template #default="{ row }">{{ Number(row.messageCount).toLocaleString() }}</template>
                    </el-table-column>
                  </el-table>
                </div>
                <div class="topic-section">
                  <div class="section-title">{{ t('kafka.settings') }}</div>
                  <el-table :data="tab.configs ?? []" size="small" class="panel-table" height="100%">
                    <el-table-column prop="name" :label="t('kafka.configName')" min-width="180" show-overflow-tooltip />
                    <el-table-column :label="t('kafka.configValue')" min-width="140" show-overflow-tooltip>
                      <template #default="{ row }">
                        <span v-if="row.sensitive" class="config-masked">••••</span>
                        <span v-else class="mono">{{ row.value }}</span>
                      </template>
                    </el-table-column>
                    <el-table-column :label="t('kafka.configSource')" width="110">
                      <template #default="{ row }">
                        <span v-if="!row.isDefault" class="override-badge">{{ t('kafka.overridden') }}</span>
                        <span v-else class="default-badge">{{ t('kafka.default') }}</span>
                      </template>
                    </el-table-column>
                  </el-table>
                </div>
              </div>

              <!-- Messages browse + send -->
              <div v-else class="messages-wrap">
                <div class="msg-toolbar">
                  <el-select v-model="tab.msgPartition" size="small" class="msg-partition-select">
                    <el-option :label="t('kafka.allPartitions')" :value="-1" />
                    <el-option v-for="p in (tab.topicInfo?.partitionsDetail ?? []).map(d => d.partition)" :key="p" :label="t('kafka.partition') + ' ' + p" :value="p" />
                  </el-select>
                  <el-select v-model="tab.msgMode" size="small" class="msg-mode-select" @change="onModeChange(tab)">
                    <el-option :label="t('kafka.modeLatest')" value="latest" />
                    <el-option :label="t('kafka.modeEarliest')" value="earliest" />
                    <el-option :label="t('kafka.modeOffset')" value="offset" />
                    <el-option :label="t('kafka.modeTimestamp')" value="timestamp" />
                  </el-select>
                  <el-input-number v-if="tab.msgMode === 'offset'" v-model="tab.msgOffset" size="small" :min="0" controls-position="right" class="msg-num-input" />
                  <el-date-picker
                    v-if="tab.msgMode === 'timestamp'"
                    v-model="tab.msgTimestamp"
                    size="small"
                    type="datetime"
                    class="msg-ts-input"
                    :placeholder="t('kafka.timestampPlaceholder')"
                  />
                  <el-input-number v-model="tab.msgLimit" size="small" :min="1" :max="5000" controls-position="right" class="msg-limit-input" />
                  <el-input
                    v-model="tab.msgFilter"
                    size="small"
                    clearable
                    class="msg-filter-input"
                    :placeholder="t('kafka.filterPlaceholder')"
                  />
                  <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.refresh')" @click="fetchMessages(tab)">
                    <RefreshCw :size="'0.875rem'" :class="{ spinning: tab.msgLoading }" />
                  </button>
                  <span style="flex: 1" />
                  <el-button size="small" type="primary" @click="tab.sendOpen = true">
                    <Plus :size="'0.875rem'" style="margin-right: 4px" />{{ t('kafka.sendMessage') }}
                  </el-button>
                </div>
                <div v-if="tab.msgError" class="msg-error">{{ tab.msgError }}</div>
                <el-table :data="tab.messages ?? []" size="small" class="panel-table msg-table" height="100%">
                  <el-table-column type="expand">
                    <template #default="{ row }">
                      <div class="msg-detail">
                        <div class="msg-detail-row">
                          <span class="msg-detail-label">
                            Key
                            <Copy class="msg-copy-icon" :size="'0.75rem'" :title="t('common.copy')" @click.stop="copyText(renderBytes(row.key, row.view))" />
                          </span>
                          <pre class="msg-payload">{{ renderBytes(row.key, row.view) }}</pre>
                        </div>
                        <div class="msg-detail-row">
                          <span class="msg-detail-label">
                            Value
                            <Copy class="msg-copy-icon" :size="'0.75rem'" :title="t('common.copy')" @click.stop="copyText(renderBytes(row.value, row.view))" />
                          </span>
                          <pre class="msg-payload">{{ renderBytes(row.value, row.view) }}</pre>
                        </div>
                        <div v-if="row.headers?.length" class="msg-detail-row">
                          <span class="msg-detail-label">{{ t('kafka.headers') }}</span>
                          <div class="msg-headers">
                            <div v-for="(h, hi) in row.headers" :key="hi" class="msg-header-row">
                              <span class="mono">{{ h.key }}</span>
                              <span class="mono">{{ renderBytes(h.value, row.view) }}</span>
                            </div>
                          </div>
                        </div>
                      </div>
                    </template>
                  </el-table-column>
                  <el-table-column prop="partition" :label="t('kafka.partition')" width="80" />
                  <el-table-column prop="offset" :label="t('kafka.offset')" width="130">
                    <template #default="{ row }"><span class="mono">{{ row.offset }}</span></template>
                  </el-table-column>
                  <el-table-column :label="t('kafka.timestampCol')" width="170">
                    <template #default="{ row }">{{ fmtTime(row.timestamp) }}</template>
                  </el-table-column>
                  <el-table-column :label="t('kafka.keyCol')" min-width="160" show-overflow-tooltip>
                    <template #default="{ row }">
                      <span class="mono">{{ previewBytes(row.key) }}</span>
                    </template>
                  </el-table-column>
                  <el-table-column :label="t('kafka.valueCol')" min-width="280" show-overflow-tooltip>
                    <template #default="{ row }">
                      <span class="mono">{{ previewBytes(row.value) }}</span>
                    </template>
                  </el-table-column>
                  <el-table-column :label="t('kafka.valueView')" width="110">
                    <template #default="{ row }">
                      <el-select :model-value="row.view" size="small" @update:model-value="(v: string) => { row.view = v }">
                        <el-option label="Text" value="text" />
                        <el-option label="Base64" value="base64" />
                        <el-option label="Hex" value="hex" />
                      </el-select>
                    </template>
                  </el-table-column>
                  <el-table-column width="90" :label="t('kafka.ops.title')">
                    <template #default="{ row }">
                      <el-button size="small" link type="danger" :title="t('kafka.ops.truncateHint')" @click="truncateBefore(tab, row)">
                        {{ t('kafka.ops.truncate') }}
                      </el-button>
                    </template>
                  </el-table-column>
                </el-table>
              </div>
            </template>

            <!-- Consumer group detail: members, offsets/lag, reset, delete -->
            <template v-else-if="tab.kind === 'group'">
              <KafkaGroupDetail :session-id="props.sessionId" :group="tab.group ?? ''" @deleted="onGroupDeleted(tab)" />
            </template>

            <!-- Broker config (read only) -->
            <template v-else-if="tab.kind === 'broker'">
              <div class="panel-head">
                <span class="panel-title">{{ t('kafka.brokerConfigTitle', { id: tab.nodeId ?? '?' }) }}</span>
                <span style="flex: 1" />
                <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.refresh')" @click="loadBrokerConfig(tab)">
                  <RefreshCw :size="'0.875rem'" :class="{ spinning: tab.loading }" />
                </button>
              </div>
              <div class="broker-config-wrap">
                <el-table :data="tab.configs ?? []" size="small" class="panel-table" height="100%">
                  <el-table-column prop="name" :label="t('kafka.configName')" min-width="220" show-overflow-tooltip>
                    <template #default="{ row }"><span class="mono">{{ row.name }}</span></template>
                  </el-table-column>
                  <el-table-column :label="t('kafka.configValue')" min-width="180" show-overflow-tooltip>
                    <template #default="{ row }">
                      <span v-if="row.sensitive" class="config-masked">••••</span>
                      <span v-else class="mono">{{ row.value }}</span>
                    </template>
                  </el-table-column>
                  <el-table-column :label="t('kafka.configSource')" width="110">
                    <template #default="{ row }">
                      <span v-if="!row.isDefault" class="override-badge">{{ t('kafka.overridden') }}</span>
                      <span v-else class="default-badge">{{ t('kafka.default') }}</span>
                    </template>
                  </el-table-column>
                </el-table>
              </div>
            </template>
          </div>
        </template>
        <div v-if="rightTabs.length === 0" class="kafka-placeholder full">{{ t('kafka.selectTopic') }}</div>
      </div>
    </div>

    <!-- Tab context menu: close this / other / left / right tabs. -->
    <div
      v-if="tabCtx.visible"
      class="kafka-ctx-menu"
      :style="{ left: tabCtx.x + 'px', top: tabCtx.y + 'px' }"
    >
      <div class="kafka-ctx-item" @click="ctxTabClose">{{ t('common.close') }}</div>
      <div class="kafka-ctx-item" @click="ctxTabCloseMany('others')">{{ t('tab.closeOther') }}</div>
      <div class="kafka-ctx-item" @click="ctxTabCloseMany('left')">{{ t('tab.closeLeft') }}</div>
      <div class="kafka-ctx-item" @click="ctxTabCloseMany('right')">{{ t('tab.closeRight') }}</div>
    </div>

    <!-- Send message drawer (one per topic tab) -->
    <el-drawer
      v-for="tab in rightTabs.filter(tb => tb.kind === 'topic')"
      :key="'send-' + tab.id"
      v-model="tab.sendOpen"
      :title="t('kafka.sendMessage') + ' — ' + tab.topic"
      size="420px"
      class="kafka-send-drawer"
    >
      <div class="send-form">
        <el-form label-position="top" size="small">
          <el-form-item :label="t('kafka.partition')">
            <el-select v-model="tab.sendPartition">
              <el-option :label="t('kafka.autoPartition')" :value="-1" />
              <el-option v-for="p in (tab.topicInfo?.partitionsDetail ?? []).map(d => d.partition)" :key="p" :label="t('kafka.partition') + ' ' + p" :value="p" />
            </el-select>
          </el-form-item>
          <el-form-item label="Key">
            <el-input v-model="tab.sendKey" type="textarea" :rows="2" :placeholder="t('kafka.keyPlaceholder')" />
          </el-form-item>
          <el-form-item label="Value" required>
            <el-input v-model="tab.sendValue" type="textarea" :rows="10" :placeholder="t('kafka.valuePlaceholder')" />
          </el-form-item>
          <el-form-item :label="t('kafka.headers')">
            <el-input v-model="tab.sendHeaders" type="textarea" :rows="3" :placeholder="t('kafka.headersPlaceholder')" />
          </el-form-item>
        </el-form>
        <div class="send-actions">
          <el-button size="small" :loading="tab.sending" type="primary" @click="sendMessage(tab)">{{ t('kafka.sendNow') }}</el-button>
          <span v-if="tab.sendResult" class="send-result">{{ t('kafka.sentTo', { p: tab.sendResult.partition, o: tab.sendResult.offset }) }}</span>
        </div>
      </div>
    </el-drawer>

    <!-- New topic dialog (toolbar + button) -->
    <KafkaCreateTopic v-model:visible="createOpen" :session-id="props.sessionId" @created="onTopicCreated" />
  </div>
</template>

<script setup lang="ts">
// Kafka management panel with a kafbat-style left navigation: Brokers opens
// the cluster overview, Topics and Consumers expand second-level lists whose
// entries open the existing detail tabs. The right-tab mechanics mirror
// RedisTabContent (all tabs stay mounted, v-show switches, middle-click
// closes, wheel scrolls the strip).
import { computed, ref, watch } from 'vue'
import { ChevronDown, Copy, Eye, ListTree, PanelLeft, Plus, RefreshCw, Server, Users, X } from '@lucide/vue'
import { ElMessageBox } from 'element-plus'
import { msg } from '../services/message'
import { useI18n } from '../i18n'
import { isNarrowScreen } from '../utils/platform'
import { base64ToBytes, bytesToBase64, utf8Bytes } from '../utils/redisValue'
import KafkaCreateTopic from './KafkaCreateTopic.vue'
import KafkaGroupDetail from './KafkaGroupDetail.vue'
import KafkaTopicConfig from './KafkaTopicConfig.vue'
import {
  KafkaDeleteRecords,
  KafkaFetchMessages,
  KafkaGetBrokerConfig,
  KafkaGetClusterInfo,
  KafkaGetTopicConfig,
  KafkaGetTopicDetail,
  KafkaListConsumerGroups,
  KafkaListTopics,
  KafkaProduceMessage,
} from '../../bindings/github.com/ys-ll/uniterm/app'
import type { KafkaBrokerInfo, KafkaClusterInfo, KafkaConfigEntry, KafkaGroupInfo, KafkaMessageView, KafkaProduceResult, KafkaTopicInfo, KafkaTopicSummary } from '../types/mq'

const props = defineProps<{ sessionId: string }>()
const { t } = useI18n()

interface KafkaRightTab {
  id: string
  kind: 'overview' | 'topic' | 'group' | 'broker'
  name: string
  // topic tabs
  topic?: string
  loading?: boolean
  subTab: 'overview' | 'messages' | 'config'
  // consumer group tabs
  group?: string
  // broker config tabs
  nodeId?: number
  // message browse state
  msgPartition: number
  msgMode: 'latest' | 'earliest' | 'offset' | 'timestamp'
  msgOffset: number
  msgTimestamp: number | null
  msgLimit: number
  msgFilter: string
  msgLoading: boolean
  msgError?: string
  messages?: (KafkaMessageView & { view: string })[]
  // send state
  sendOpen: boolean
  sendPartition: number
  sendKey: string
  sendValue: string
  sendHeaders: string
  sending: boolean
  sendResult?: KafkaProduceResult
  topicInfo?: KafkaTopicInfo
  configs?: KafkaConfigEntry[]
}

// Narrow screens collapse the left tree into an overlay (Redis panel parity).
const treeOpen = ref(!isNarrowScreen.value)
const leftWidth = ref(260)
const topicSearch = ref('')
const includeInternal = ref(false)
const topics = ref<KafkaTopicSummary[]>([])
const loadingTopics = ref(false)
// Left navigation: Topics list expanded by default, consumers collapsed.
const topicsOpen = ref(true)
const consumersOpen = ref(false)
const groups = ref<KafkaGroupInfo[]>([])
const loadingGroups = ref(false)
// The broker list stays available even when the overview tab is closed.
const brokersOpen = ref(false)
const clusterInfo = ref<KafkaClusterInfo>()
const clusterLoading = ref(false)

const rightTabs = ref<KafkaRightTab[]>([])
const activeRightId = ref('')
const activeRightTab = computed(() => rightTabs.value.find(tb => tb.id === activeRightId.value))

// Left pane width drag is a phase-2 nicety; a fixed draggable-free width
// keeps phase 1 reviewable (Redis grew its splitter the same way later).

function tabIcon(tab: KafkaRightTab) {
  if (tab.kind === 'overview' || tab.kind === 'broker') return Server
  if (tab.kind === 'group') return Users
  return Server
}

function toggleConsumers() {
  consumersOpen.value = !consumersOpen.value
  if (consumersOpen.value) void loadGroups()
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

const tabCtx = ref({ visible: false, id: '', x: 0, y: 0 })
function openTabCtx(id: string, ev: MouseEvent) {
  tabCtx.value = { visible: true, id, x: ev.clientX, y: ev.clientY }
  document.addEventListener('click', closeTabCtx, { once: true })
}
function closeTabCtx() {
  tabCtx.value.visible = false
  document.removeEventListener('click', closeTabCtx)
}
function ctxTabClose() {
  const id = tabCtx.value.id
  closeTabCtx()
  closeRightTab(id)
}
// 'others' keeps only the menu's tab; 'left' / 'right' drop the tabs on
// that side of it. The menu's tab becomes the active one.
function ctxTabCloseMany(which: 'others' | 'left' | 'right') {
  const id = tabCtx.value.id
  closeTabCtx()
  const i = rightTabs.value.findIndex(tb => tb.id === id)
  if (i < 0) return
  if (which === 'others') rightTabs.value = rightTabs.value.filter(tb => tb.id === id)
  else if (which === 'left') rightTabs.value = rightTabs.value.slice(i)
  else rightTabs.value = rightTabs.value.slice(0, i + 1)
  activateRightTab(id)
}

function toggleBrokers() {
  brokersOpen.value = !brokersOpen.value
  openOverview()
}

function openOverview() {
  if (!props.sessionId) return
  void loadClusterInfo()
  const existing = rightTabs.value.find(tb => tb.kind === 'overview')
  if (existing) {
    activeRightId.value = existing.id
    return
  }
  rightTabs.value.push({
    id: `overview_${props.sessionId}`,
    kind: 'overview',
    name: t('kafka.clusterOverview'),
    loading: false,
    subTab: 'overview',
    group: '',
    nodeId: -1,
    msgPartition: -1,
    msgMode: 'latest',
    msgOffset: 0,
    msgTimestamp: null,
    msgLimit: 100,
    msgFilter: '',
    msgLoading: false,
    sendOpen: false,
    sendPartition: -1,
    sendKey: '',
    sendValue: '',
    sendHeaders: '',
    sending: false,
  })
  activeRightId.value = rightTabs.value[rightTabs.value.length - 1].id
}

function openTopicTab(topic: string, alwaysNew = false) {
  const existing = rightTabs.value.find(tb => tb.kind === 'topic' && tb.topic === topic)
  if (existing && !alwaysNew) {
    activeRightId.value = existing.id
    return
  }
  rightTabs.value.push({
    id: `topic_${topic}_${Math.random().toString(36).slice(2, 8)}`,
    kind: 'topic',
    name: topic,
    topic,
    loading: false,
    subTab: 'overview',
    group: '',
    nodeId: -1,
    msgPartition: -1,
    msgMode: 'latest',
    msgOffset: 0,
    msgTimestamp: null,
    msgLimit: 100,
    msgFilter: '',
    msgLoading: false,
    sendOpen: false,
    sendPartition: -1,
    sendKey: '',
    sendValue: '',
    sendHeaders: '',
    sending: false,
  })
  const tab = rightTabs.value[rightTabs.value.length - 1]
  activeRightId.value = tab.id
  loadTopicDetail(tab)
}

// One detail tab per group (re-opening activates the existing tab).
function openGroupTab(group: string) {
  const existing = rightTabs.value.find(tb => tb.kind === 'group' && tb.group === group)
  if (existing) {
    activeRightId.value = existing.id
    return
  }
  rightTabs.value.push({
    id: `group_${group}_${Math.random().toString(36).slice(2, 8)}`,
    kind: 'group',
    name: group,
    group,
    loading: false,
    subTab: 'overview',
    topic: '',
    nodeId: -1,
    msgPartition: -1,
    msgMode: 'latest',
    msgOffset: 0,
    msgTimestamp: null,
    msgLimit: 100,
    msgFilter: '',
    msgLoading: false,
    sendOpen: false,
    sendPartition: -1,
    sendKey: '',
    sendValue: '',
    sendHeaders: '',
    sending: false,
  })
  const tab = rightTabs.value[rightTabs.value.length - 1]
  activeRightId.value = tab.id
}

function openBrokerTab(nodeId: number) {
  const existing = rightTabs.value.find(tb => tb.kind === 'broker' && tb.nodeId === nodeId)
  if (existing) {
    activeRightId.value = existing.id
    return
  }
  rightTabs.value.push({
    id: `broker_${nodeId}_${Math.random().toString(36).slice(2, 8)}`,
    kind: 'broker',
    name: t('kafka.brokerConfigTitle', { id: nodeId }),
    nodeId,
    loading: false,
    subTab: 'overview',
    topic: '',
    group: '',
    msgPartition: -1,
    msgMode: 'latest',
    msgOffset: 0,
    msgTimestamp: null,
    msgLimit: 100,
    msgFilter: '',
    msgLoading: false,
    sendOpen: false,
    sendPartition: -1,
    sendKey: '',
    sendValue: '',
    sendHeaders: '',
    sending: false,
  })
  const tab = rightTabs.value[rightTabs.value.length - 1]
  activeRightId.value = tab.id
  loadBrokerConfig(tab)
}

async function loadBrokerConfig(tab: KafkaRightTab) {
  if (tab.nodeId == null || tab.nodeId < 0) return
  tab.loading = true
  try {
    tab.configs = (await KafkaGetBrokerConfig(props.sessionId, tab.nodeId)) ?? []
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  } finally {
    tab.loading = false
  }
}

async function onSearch() {
  if (!props.sessionId) return
  loadingTopics.value = true
  try {
    topics.value = (await KafkaListTopics(props.sessionId, topicSearch.value, includeInternal.value, 500)) ?? []
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  } finally {
    loadingTopics.value = false
  }
}

async function loadClusterInfo() {
  if (!props.sessionId || clusterLoading.value) return
  clusterLoading.value = true
  try {
    clusterInfo.value = (await KafkaGetClusterInfo(props.sessionId)) ?? undefined
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  } finally {
    clusterLoading.value = false
  }
}

// Feeds the left Consumers list (no tab involved anymore).
async function loadGroups() {
  if (!props.sessionId || loadingGroups.value) return
  loadingGroups.value = true
  try {
    groups.value = (await KafkaListConsumerGroups(props.sessionId, '')) ?? []
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  } finally {
    loadingGroups.value = false
  }
}

async function loadTopicDetail(tab: KafkaRightTab) {
  if (!tab.topic) return
  tab.loading = true
  try {
    const [info, configs] = await Promise.all([
      KafkaGetTopicDetail(props.sessionId, tab.topic),
      KafkaGetTopicConfig(props.sessionId, tab.topic),
    ])
    tab.topicInfo = info ?? undefined
    tab.configs = configs ?? []
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  } finally {
    tab.loading = false
  }
}

// ---------- message browse + send ----------

function onModeChange(tab: KafkaRightTab) {
  tab.msgError = undefined
  if (tab.msgMode === 'timestamp' && tab.msgTimestamp == null) {
    tab.msgTimestamp = Date.now()
  }
}

async function fetchMessages(tab: KafkaRightTab) {
  if (!tab.topic || tab.msgLoading) return
  tab.msgLoading = true
  tab.msgError = undefined
  try {
    const partitions = tab.msgPartition >= 0 ? [tab.msgPartition] : []
    const ts = tab.msgMode === 'timestamp' ? (tab.msgTimestamp ?? Date.now()) : 0
    const list = (await KafkaFetchMessages(props.sessionId, tab.topic, partitions, tab.msgMode, tab.msgOffset, ts, tab.msgLimit, tab.msgFilter)) ?? []
    tab.messages = list.map((m: KafkaMessageView) => ({ ...m, view: 'text' }))
  } catch (e) {
    tab.msgError = String((e as any)?.message || e)
  } finally {
    tab.msgLoading = false
  }
}

function bytesOf(b64: string): Uint8Array {
  return base64ToBytes(b64 || '')
}

function renderBytes(b64: string, view: string): string {
  const bytes = bytesOf(b64)
  if (view === 'base64') return b64 || ''
  if (view === 'hex') {
    return Array.from(bytes).map(b => b.toString(16).padStart(2, '0')).join(' ')
  }
  return new TextDecoder('utf-8', { fatal: false }).decode(bytes)
}

function previewBytes(b64: string): string {
  const text = renderBytes(b64, 'text')
  return text.length > 120 ? text.slice(0, 120) + '…' : text
}

function fmtTime(ms: number): string {
  if (!ms) return '—'
  return new Date(ms).toLocaleString()
}

function fmtBytes(n: number): string {
  if (!n || n < 0) return '—'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let v = n
  let u = 0
  while (v >= 1024 && u < units.length - 1) {
    v /= 1024
    u++
  }
  return `${v >= 100 ? Math.round(v) : v.toFixed(1)} ${units[u]}`
}

// Tooltip for the disk-usage cell: one line per log directory.
function logDirsTitle(row: KafkaBrokerInfo): string {
  return (row.logDirs ?? [])
    .map(d => {
      const base = `${d.path} — ${fmtBytes(d.sizeBytes)} (${d.partitions})`
      return d.error ? `${base} — ${d.error}` : base
    })
    .join('\n')
}

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    msg.success(t('common.copied'))
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  }
}

function parseSendHeaders(raw: string): { ok: true; headers: { key: string; value: string }[] } | { ok: false; error: string } {
  const trimmed = (raw || '').trim()
  if (!trimmed) return { ok: true, headers: [] }
  try {
    const parsed = JSON.parse(trimmed)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return { ok: false, error: t('kafka.headersInvalid') }
    }
    return { ok: true, headers: Object.entries(parsed).map(([k, v]) => ({ key: k, value: String(v) })) }
  } catch (_) {
    return { ok: false, error: t('kafka.headersInvalid') }
  }
}

async function sendMessage(tab: KafkaRightTab) {
  if (!tab.topic || tab.sending) return
  if (!tab.sendValue) {
    msg.error(t('kafka.valueRequired'))
    return
  }
  const parsed = parseSendHeaders(tab.sendHeaders)
  if (!parsed.ok) {
    msg.error(parsed.error)
    return
  }
  tab.sending = true
  try {
    const result = await KafkaProduceMessage(
      props.sessionId,
      tab.topic,
      tab.sendPartition,
      bytesToBase64(utf8Bytes(tab.sendKey || '')),
      bytesToBase64(utf8Bytes(tab.sendValue)),
      parsed.headers.map(h => ({ key: h.key, value: bytesToBase64(utf8Bytes(h.value)) })),
    )
    tab.sendResult = result ?? undefined
    msg.success(t('kafka.sentTo', { p: result?.partition ?? 0, o: result?.offset ?? 0 }))
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  } finally {
    tab.sending = false
  }
}

// The tab mounts before the session exists (App.vue's deferred-start flow):
// first load fires when the session id lands.
watch(
  () => props.sessionId,
  (id, old) => {
    if (id && !old) {
      openOverview()
      void onSearch()
      void loadGroups()
    }
  },
  { immediate: true },
)

// ---------- management operations (phase 6) ----------

const createOpen = ref(false)

// Closes every right tab matching the predicate, preferring `prefer` as the
// tab to fall back to (the Pulsar panel's dropTabs behavior).
function dropTabs(pred: (tb: KafkaRightTab) => boolean, prefer?: string) {
  for (let i = rightTabs.value.length - 1; i >= 0; i--) {
    if (pred(rightTabs.value[i])) closeRightTab(rightTabs.value[i].id)
  }
  if (prefer && !rightTabs.value.some(tb => tb.id === prefer)) {
    const fallback = rightTabs.value.find(tb => tb.id === prefer)
    if (fallback) activeRightId.value = fallback.id
  }
  if (activeRightId.value === '') {
    activeRightId.value = rightTabs.value[rightTabs.value.length - 1]?.id ?? ''
  }
}

function onTopicCreated(topic: string) {
  void onSearch()
  openTopicTab(topic)
}

function onTopicDeleted(topic: string) {
  dropTabs(tb => tb.kind === 'topic' && tb.topic === topic)
  void onSearch()
}

function onGroupDeleted(tab: KafkaRightTab) {
  const group = tab.group ?? ''
  dropTabs(tb => tb.kind === 'group' && tb.group === group)
  void loadGroups()
}

async function confirmBox(message: string, title: string, danger = true): Promise<boolean> {
  try {
    await ElMessageBox.confirm(message, title, {
      type: 'warning',
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
      confirmButtonClass: danger ? 'el-button--danger' : '',
    })
    return true
  } catch (_) {
    return false
  }
}

// Truncates the row's partition through the row's offset (records below
// offset+1 are deleted; the row itself and everything before it go away).
async function truncateBefore(tab: KafkaRightTab, row: KafkaMessageView & { view: string }) {
  if (!tab.topic || tab.msgLoading) return
  const ok = await confirmBox(
    t('kafka.ops.truncateConfirm', { topic: tab.topic, p: row.partition, o: Number(row.offset).toLocaleString() }),
    t('kafka.ops.truncate'),
  )
  if (!ok) return
  tab.msgLoading = true
  try {
    await KafkaDeleteRecords(props.sessionId, tab.topic, row.partition, row.offset + 1)
    msg.success(t('kafka.ops.truncateDone'))
    await fetchMessages(tab)
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  } finally {
    tab.msgLoading = false
  }
}
</script>

<style scoped>
.kafka-tab-content {
  height: 100%;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.kafka-main {
  flex: 1;
  display: flex;
  min-height: 0;
}

.kafka-left {
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  border-right: 1px solid var(--border-subtle);
  background: var(--panel-bg, transparent);
  min-width: 0;
}

.kafka-toolbar {
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 6px 8px;
  border-bottom: 1px solid var(--border-subtle);
}

.kafka-topic-list {
  flex: 1;
  overflow-y: auto;
  padding: 4px;
}

/* kafbat-style left navigation: three items, Topics/Consumers expand a
   second-level list of entries that open the existing detail tabs */
.nav-item {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 6px 8px;
  border-radius: 4px;
  cursor: pointer;
  font-size: 12px;
  font-weight: 600;
  min-width: 0;
  user-select: none;
}

.nav-item:hover {
  background: var(--border-subtle);
}

.nav-item.active {
  background: var(--border-hover);
}

.nav-icon {
  flex-shrink: 0;
  opacity: 0.75;
}

.nav-label {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.nav-chevron {
  flex-shrink: 0;
  opacity: 0.55;
  transition: transform 0.15s ease;
}

.nav-chevron.open {
  transform: rotate(180deg);
}

.nav-sub {
  margin: 2px 0 6px;
}

.kafka-topic-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 5px 8px;
  border-radius: 4px;
  cursor: pointer;
  min-width: 0;
}

.kafka-topic-row:hover {
  background: var(--border-subtle);
}

.kafka-topic-row.active {
  background: var(--border-hover);
}

.topic-name {
  font-size: 12px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  min-width: 0;
}

.topic-meta {
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
  color: var(--text-secondary, var(--text-2, #999));
}

.internal-badge {
  font-size: 10px;
  padding: 0 4px;
  border-radius: 3px;
  background: var(--border-hover);
  color: var(--text-secondary, var(--text-2, #999));
}

.kafka-right {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.kafka-right-tabs {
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
  max-width: 220px;
  flex-shrink: 0;
}

.right-tab:hover {
  background: var(--border-subtle);
}

.right-tab.active {
  background: var(--border-hover);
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

.kafka-right-body {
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

.head-meta {
  font-size: 12px;
  color: var(--text-secondary, var(--text-2, #999));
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

.metric-card.wide {
  flex: 1;
}

.metric-value {
  font-size: 16px;
  font-weight: 600;
}

.metric-value.mono {
  font-family: var(--font-mono, ui-monospace, monospace);
  font-size: 13px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.metric-label {
  font-size: 11px;
  color: var(--text-secondary, var(--text-2, #999));
}

.metric-dim {
  color: var(--text-secondary, var(--text-2, #999));
  font-size: 11px;
}

.metric-warn .metric-value {
  color: var(--error);
}

.controller-badge {
  color: var(--success, #67c23a);
  margin-left: 4px;
}

.panel-table {
  flex: 1;
  min-height: 0;
}

.topic-sections {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 0;
}

.topic-section {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-height: 0;
  gap: 6px;
}

.section-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary, var(--text-2, #999));
}

.lag-detail {
  padding: 4px 12px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.lag-detail.empty {
  color: var(--text-secondary, var(--text-2, #999));
}

.lag-row {
  display: flex;
  justify-content: space-between;
  font-size: 12px;
}

.mono {
  font-family: var(--font-mono, ui-monospace, monospace);
}

.config-masked {
  color: var(--text-secondary, var(--text-2, #999));
}

.override-badge,
.default-badge {
  font-size: 10px;
  padding: 0 4px;
  border-radius: 3px;
}

.override-badge {
  background: var(--border-hover);
}

.default-badge {
  color: var(--text-secondary, var(--text-2, #999));
}

.kafka-placeholder {
  padding: 20px;
  text-align: center;
  font-size: 12px;
  color: var(--text-secondary, var(--text-2, #999));
}

.kafka-placeholder.full {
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

.sub-tab-radio {
  margin-left: 8px;
}

.messages-wrap {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-height: 0;
}

.msg-toolbar {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  flex-shrink: 0;
}

.msg-partition-select {
  width: 130px;
}

.msg-mode-select {
  width: 130px;
}

.msg-num-input {
  width: 150px;
}

.msg-ts-input {
  width: 200px;
}

.msg-limit-input {
  width: 110px;
}

.msg-filter-input {
  flex: 1;
  min-width: 160px;
}

.msg-error {
  font-size: 12px;
  color: var(--error, #f56c6c);
  padding: 4px 8px;
  border: 1px solid var(--error, #f56c6c);
  border-radius: 4px;
}

.msg-table {
  flex: 1;
  min-height: 0;
}

/* The frameless shell disables text selection globally (body user-select:
   none) — the expanded message payload must stay freely copyable. */
.msg-detail {
  user-select: text;
  -webkit-user-select: text;
  cursor: text;
  padding: 6px 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.msg-copy-icon {
  cursor: pointer;
  opacity: 0.55;
  vertical-align: -2px;
  margin-left: 4px;
}

.msg-copy-icon:hover {
  opacity: 1;
}

.msg-detail-row {
  display: flex;
  gap: 10px;
  min-width: 0;
}

.msg-detail-label {
  flex-shrink: 0;
  width: 70px;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary, var(--text-2, #999));
  padding-top: 2px;
}

.msg-payload {
  flex: 1;
  margin: 0;
  font-family: var(--font-mono, ui-monospace, monospace);
  font-size: 12px;
  white-space: pre-wrap;
  word-break: break-all;
  background: var(--border-subtle);
  border-radius: 4px;
  padding: 6px 8px;
  max-height: 260px;
  overflow: auto;
}

.msg-headers {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.msg-header-row {
  display: flex;
  gap: 10px;
  font-size: 12px;
}

/* The global .el-form-item rule (style.css) forces a row layout with
   !important, which fights Element Plus' label-position="top" and leaves the
   labels beside their controls (vertically centered — a tall textarea's
   label lands mid-height). Re-stack the send form: label above control, both
   full width. Scoped :deep selectors out-rank the global rules. */
.send-form :deep(.el-form-item) {
  display: block !important;
  margin-bottom: 10px !important;
}

.send-form :deep(.el-form-item__label) {
  display: flex !important;
  justify-content: flex-start;
  width: 100%;
  height: auto !important;
  line-height: 1.3 !important;
  padding: 0 !important;
  margin-bottom: 4px;
  text-align: left;
}

.send-form :deep(.el-form-item__content) {
  display: block !important;
  line-height: normal;
}

.send-form :deep(.el-select) {
  width: 100%;
}

.send-form {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.send-actions {
  display: flex;
  align-items: center;
  gap: 10px;
}

.send-result {
  font-size: 12px;
  color: var(--success, #67c23a);
}

.group-link {
  cursor: pointer;
  color: var(--accent);
}

.group-link:hover {
  text-decoration: underline;
}

.config-wrap {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.broker-config-wrap {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-height: 0;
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

.kafka-ctx-menu {
  position: fixed;
  z-index: 3000;
  min-width: 11rem;
  background: var(--bg-overlay);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  box-shadow: 0 0.35rem 1rem rgba(0, 0, 0, 0.35);
  padding: 0.25rem 0;
}
.kafka-ctx-item {
  padding: 0.3rem 0.85rem;
  font-family: var(--font-ui);
  font-size: 0.78rem;
  color: var(--text-primary);
  cursor: pointer;
  white-space: nowrap;
}
.kafka-ctx-item:hover { background: var(--bg-hover); }
</style>

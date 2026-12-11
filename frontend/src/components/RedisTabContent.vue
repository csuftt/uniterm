<template>
  <div class="redis-tab-content">
    <div class="redis-main" :class="{ 'm-tree-host': isNarrowScreen }">
      <!-- Left Panel: Key List -->
      <div v-if="isNarrowScreen && treeOpen" class="m-tree-overlay" @click="treeOpen = false" />
      <div
        v-show="isNarrowScreen || treeOpen"
        class="redis-left"
        :class="{ 'm-tree': isNarrowScreen, 'm-tree-open': isNarrowScreen && treeOpen }"
        :style="isNarrowScreen ? {} : { width: leftWidth + 'px' }"
      >
        <!-- Controls row -->
        <div class="redis-toolbar">
          <el-select v-model="currentDb" size="small" style="width: 8rem; flex-shrink: 0" @change="onSwitchDB">
            <el-option v-for="n in dbCount" :key="n-1" :label="`${n-1} (${dbSizes[n-1] ?? '?'})`" :value="n-1" />
          </el-select>
          <el-input ref="searchInputRef" v-model="scanPattern" size="small" :placeholder="t('redis.searchPlaceholder')" style="flex: 1; min-width: 5.0rem" @keyup.enter="onScan" />
          <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.refresh')" @click="onScan" style="flex-shrink: 0"><RefreshCw :size="'0.875rem'" /></button>
          <span class="toolbar-break" />
          <button class="btn btn-ghost btn-icon btn-sm" :title="treeMode ? t('redis.flatView') : t('redis.treeView')" @click="treeMode = !treeMode" style="flex-shrink: 0">
            <FolderTree :size="'0.875rem'" v-if="!treeMode" />
            <List :size="'0.875rem'" v-else />
          </button>
          <button class="btn btn-ghost btn-icon btn-sm" :class="{ active: rightView === 'info' }" :title="t('redis.infoPanel')" @click="rightView = rightView === 'info' ? 'value' : 'info'" style="flex-shrink: 0">
            <Info :size="'0.875rem'" />
          </button>
          <button class="btn btn-ghost btn-icon btn-sm" :class="{ active: rightView === 'slowlog' }" :title="t('redis.slowLog')" @click="rightView = rightView === 'slowlog' ? 'value' : 'slowlog'" style="flex-shrink: 0">
            <History :size="'0.875rem'" />
          </button>
          <button class="btn btn-ghost btn-icon btn-sm" :class="{ active: rightView === 'cli' }" :title="t('redis.cliConsole')" @click="rightView = rightView === 'cli' ? 'value' : 'cli'" style="flex-shrink: 0">
            <SquareTerminal :size="'0.875rem'" />
          </button>
          <span style="flex: 1" />
          <button class="btn btn-ghost btn-icon btn-sm" :title="t('redis.newKey')" @click="onShowNewKeyDialog" style="flex-shrink: 0"><Plus :size="'0.875rem'" /></button>
        </div>

        <!-- Multi-select mode (entered from the context menu): the batch
             actions sit above the list, a checkbox in front of every row. -->
        <div v-if="multiSelectMode" class="multi-bar">
          <input
            type="checkbox"
            class="row-check"
            :checked="allSelectedState === 'all'"
            :indeterminate="allSelectedState === 'some'"
            :disabled="keys.length === 0"
            :title="t('redis.selectAll')"
            @change="toggleSelectAll"
          />
          <el-button size="small" :disabled="selectionCount === 0" @click="copySelectedNames">{{ t('common.copy') }}</el-button>
          <el-button size="small" type="primary" :disabled="selectionCount === 0" @click="exportSelectedKeys">{{ t('redis.ctxExportKey') }}</el-button>
          <el-button size="small" type="danger" :disabled="selectionCount === 0 || deleting" @click="deleteSelectedKeys">{{ t('common.delete') }}</el-button>
          <el-button size="small" plain @click="exitMultiSelect">{{ t('common.cancel') }}</el-button>
          <span class="sel-count">{{ t('redis.selectedCount', { n: selectionCount }) }}</span>
        </div>

        <!-- Key tree / flat list -->
        <div ref="keyListEl" class="redis-key-list" tabindex="0" @keydown="onKeyListKeydown">
          <div v-if="keys.length === 0 && !scanning && !loading" class="redis-placeholder">{{ t('redis.noKeys') }}</div>
          <template v-else-if="treeMode">
            <!-- Rows render directly in the template (the DB tree's mode) so
                 the scoped .db-header/.table-item styles actually reach them.
                 visibleTreeRows is the tree flattened depth-first to the
                 folders currently expanded; indentation is a per-depth pad. -->
            <template v-for="(row, navIdx) in visibleTreeRows" :key="row.node.id">
              <div
                v-if="row.node.children.length > 0"
                class="db-header"
                :class="{ 'nav-cursor': navIndex === navIdx }"
                :data-nav="navIdx"
                :style="{ paddingLeft: (8 + row.depth * 18) + 'px' }"
                @click="onFolderRowClick(row.node)"
                @contextmenu.prevent="openFolderCtx(row.node, $event)"
              >
                <input
                  v-if="multiSelectMode"
                  type="checkbox"
                  class="row-check"
                  :checked="folderSelectionState(row.node) === 'all'"
                  :indeterminate="folderSelectionState(row.node) === 'some'"
                  @click.stop="toggleFolderSelect(row.node)"
                />
                <span class="db-arrow" @click.stop="onToggleFolder(row.node.id)">
                  <component :is="expandedFolders.has(row.node.id) ? ChevronDown : ChevronRight" :size="'0.75rem'" />
                </span>
                <Folder class="db-icon" :size="'0.875rem'" />
                <span class="db-name">{{ row.node.label }}</span>
                <span class="db-key-count">({{ row.node.count }})</span>
              </div>
              <div
                v-else
                class="table-item"
                :class="{ selected: selectedKey === row.node.keyName, 'nav-cursor': navIndex === navIdx }"
                :data-nav="navIdx"
                :style="{ paddingLeft: (8 + row.depth * 18) + 'px' }"
                @click="onKeyRowClick(row.node.keyName ?? '', () => onSelectTreeKey(row.node))"
                @contextmenu.prevent="openKeyCtx(row.node, $event)"
              >
                <input
                  v-if="multiSelectMode"
                  type="checkbox"
                  class="row-check"
                  :checked="row.node.keyName != null && selectedKeys.has(row.node.keyName)"
                  @click.stop="toggleKeySelect(row.node.keyName ?? '')"
                />
                <span class="table-icon-spacer" />
                <component :is="typeIcon(row.node.keyType)" class="table-icon" :size="'0.875rem'" />
                <span class="table-name">{{ row.node.label && row.node.label.trim() ? row.node.label : t('redis.blankKey') }}</span>
              </div>
            </template>
          </template>
          <template v-else>
            <div
              v-for="(keyInfo, navIdx) in keys"
              :key="keyInfo.name"
              class="table-item"
              :class="{ selected: selectedKey === keyInfo.name, 'nav-cursor': navIndex === navIdx }"
              :data-nav="navIdx"
              @click="onKeyRowClick(keyInfo.name, () => onSelectKey(keyInfo))"
              @contextmenu.prevent="openKeyCtx({ id: keyInfo.name, label: keyInfo.name, count: 1, children: [], keyName: keyInfo.name, keyType: keyInfo.type } as KeyNode, $event)"
            >
              <input
                v-if="multiSelectMode"
                type="checkbox"
                class="row-check"
                :checked="selectedKeys.has(keyInfo.name)"
                @click.stop="toggleKeySelect(keyInfo.name)"
              />
              <span class="table-icon-spacer" />
              <component :is="typeIcon(keyInfo.type)" class="table-icon" :size="'0.875rem'" />
              <span class="table-name">{{ keyInfo.name }}</span>
            </div>
          </template>
        </div>

        <!-- Result summary (full-keyspace search; no cursor pagination) -->
        <div class="redis-pagination" :title="t('redis.hotkeysHint')">
          <span class="result-count">{{ t('redis.scanCount', { n: keys.length }) }}</span>
          <span v-if="scanning" class="scan-truncated">{{ t('redis.toolsScanning') }}</span>
          <span v-if="scanTruncated" class="scan-truncated">{{ t('redis.scanTruncated', { n: SCAN_MAX }) }}</span>
        </div>
      </div>

      <!-- Resizer -->
      <div v-if="!isNarrowScreen && treeOpen" class="redis-resizer" @mousedown="onResizeStart" />

      <!-- Right Panel: Value Editor -->
      <div class="redis-right">
        <!-- Server info dashboard / folder tools (delete list, memory scan) -->
        <RedisInfoPanel v-if="rightView === 'info'" :session-id="props.sessionId" />
        <RedisSlowLogPanel v-else-if="rightView === 'slowlog'" :session-id="props.sessionId" />
        <RedisCliPanel v-else-if="rightView === 'cli'" :session-id="props.sessionId" />
        <RedisFolderTools
          v-else-if="rightView === 'tools'"
          :session-id="props.sessionId"
          :mode="toolsMode"
          :pattern="toolsPattern"
          :max-keys="50000"
          @close="rightView = 'value'"
          @deleted="doScanAll()"
        />
        <template v-else-if="selectedKey !== null">
          <div class="key-meta">
            <button
              class="btn btn-ghost btn-icon btn-sm m-tree-toggle"
              :title="treeOpen ? t('common.collapse') : t('common.expand')"
              @click="treeOpen = !treeOpen"
            >
              <PanelLeft :size="'0.875rem'" />
            </button>
            <div class="meta-row"><span class="meta-label">{{ t('redis.keyName') }}</span><span class="meta-value">{{ selectedKey === '' ? t('redis.blankKey') : selectedKey }}</span></div>
            <div class="meta-row"><span class="meta-label">{{ t('redis.type') }}</span><span class="meta-value">{{ selectedKeyInfo?.type || '-' }}</span></div>
            <div class="meta-row">
              <span class="meta-label">{{ t('redis.ttl') }}</span>
              <span class="meta-value ttl-row">
                <el-input-number v-model="editTTL" size="small" style="width: 6.25rem" :min="-1" controls-position="right" />
                <el-button size="small" @click="onSetTTL">{{ t('redis.setTTL') }}</el-button>
                <span style="font-size:0.6875rem;color:var(--text-muted)">{{ t('redis.ttlHint') }}</span>
              </span>
            </div>
          </div>

          <div class="redis-right-content" v-loading="keyLoading">
            <!-- String Editor -->
            <template v-if="selectedKeyInfo?.type === 'string'">
              <div class="value-format-bar">
                <el-select v-model="valueFormat" size="small" style="width: 7rem">
                  <el-option v-for="f in valueFormats" :key="f" :label="f" :value="f" />
                </el-select>
                <span class="value-size">{{ valueSizeText }}</span>
                <span v-if="valueFormat === 'Json' && !valueIsJson" class="format-warn">{{ t('redis.notJson') }}</span>
                <span style="flex: 1" />
                <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.copy')" @click="copyValue">
                  <Copy :size="'0.875rem'" />
                </button>
              </div>
              <el-input v-if="valueFormat === 'Text'" v-model="stringValue" type="textarea" rows="10" />
              <!-- Json view: editable code editor — transparent textarea over a
                   live-highlighted mirror (ARDM-style), saved as pretty JSON. -->
              <div v-else-if="valueFormat === 'Json'" class="code-editor-stack redis-value-preview">
                <pre ref="highlightLayer" class="code-highlight-layer" aria-hidden="true"><code v-html="jsonPreviewHtml + '\n'" /></pre>
                <textarea v-model="stringValue" class="code-input-layer" spellcheck="false" wrap="off" @scroll="syncEditorScroll" />
              </div>
              <pre v-else class="value-preview">{{ formattedValue }}</pre>
            </template>

            <!-- Hash Editor -->
            <template v-else-if="selectedKeyInfo?.type === 'hash'">
              <RedisCollectionBar v-model:pattern="colSearch" :total="col.total" :loaded="hashEntries.length" :done="col.done" :loading="col.loading" @search="onColSearch" @load-more="onColLoadMore" />
              <el-table :data="hashEntries" border size="small">
                <el-table-column type="index" label="#" :width="uiPx(40)" />
                <el-table-column prop="field" :label="t('redis.field')">
                  <template #default="{ $index }">
                    <el-input v-model="hashEntries[$index].field" size="small" type="textarea" :rows="1" autosize />
                  </template>
                </el-table-column>
                <el-table-column prop="value" :label="t('redis.value')">
                  <template #default="{ $index }">
                    <el-input v-model="hashEntries[$index].value" size="small" type="textarea" :rows="1" autosize />
                  </template>
                </el-table-column>
                <el-table-column v-if="hashTTLSupported" :label="t('redis.hashFieldTtl')" :width="uiPx(110)">
                  <template #default="{ $index }">
                    <button class="hash-ttl" :title="t('redis.hashFieldTtlSet')" :disabled="!hashEntries[$index].field" @click="onEditFieldTTL($index)">
                      {{ fieldTTLText(hashEntries[$index].field) }}
                    </button>
                  </template>
                </el-table-column>
                <el-table-column :width="uiPx(50)">
                  <template #default="{ $index }">
                    <button class="btn btn-ghost btn-icon btn-sm danger" title="Delete" @click="hashEntries.splice($index, 1)"><Trash2 :size="'0.875rem'" /></button>
                  </template>
                </el-table-column>
              </el-table>
              <el-button size="small" style="margin-top: 0.25rem" @click="hashEntries.push({ field: '', value: '' })"><Plus :size="'0.875rem'" /></el-button>
            </template>

            <!-- List Editor -->
            <template v-else-if="selectedKeyInfo?.type === 'list'">
              <RedisCollectionBar v-model:pattern="colSearch" :total="col.total" :loaded="listEntries.length" :done="col.done" :loading="col.loading" @search="onColSearch" @load-more="onColLoadMore" />
              <el-table :data="listEntries" border size="small">
                <el-table-column :width="uiPx(26)" class-name="drag-col">
                  <template #default="{ $index }">
                    <span class="drag-handle" draggable="true" @dragstart="onListDragStart($index)" @dragover.prevent="onListDragOver($index)" @drop="onListDrop($index)"><GripVertical :size="'0.875rem'" /></span>
                  </template>
                </el-table-column>
                <el-table-column label="#" :width="uiPx(60)">
                  <template #default="{ $index }">{{ listEntries[$index].idx >= 0 ? listEntries[$index].idx : '+' }}</template>
                </el-table-column>
                <el-table-column :label="t('redis.value')">
                  <template #default="{ $index }">
                    <el-input v-model="listEntries[$index].value" size="small" type="textarea" :rows="1" autosize />
                  </template>
                </el-table-column>
                <el-table-column :width="uiPx(50)">
                  <template #default="{ $index }">
                    <button class="btn btn-ghost btn-icon btn-sm danger" title="Delete" @click="listEntries.splice($index, 1)"><Trash2 :size="'0.875rem'" /></button>
                  </template>
                </el-table-column>
              </el-table>
              <el-button size="small" style="margin-top: 0.25rem" @click="addListItem"><Plus :size="'0.875rem'" /></el-button>
            </template>

            <!-- Set Editor -->
            <template v-else-if="selectedKeyInfo?.type === 'set'">
              <RedisCollectionBar v-model:pattern="colSearch" :total="col.total" :loaded="setEntries.length" :done="col.done" :loading="col.loading" @search="onColSearch" @load-more="onColLoadMore" />
              <el-table :data="setEntries" border size="small">
                <el-table-column type="index" label="#" :width="uiPx(40)" />
                <el-table-column :label="t('redis.member')">
                  <template #default="{ $index }">
                    <el-input v-model="setEntries[$index]" size="small" type="textarea" :rows="1" autosize />
                  </template>
                </el-table-column>
                <el-table-column :width="uiPx(50)">
                  <template #default="{ $index }">
                    <button class="btn btn-ghost btn-icon btn-sm danger" title="Delete" @click="setEntries.splice($index, 1)"><Trash2 :size="'0.875rem'" /></button>
                  </template>
                </el-table-column>
              </el-table>
              <el-button size="small" style="margin-top: 0.25rem" @click="setEntries.push('')"><Plus :size="'0.875rem'" /></el-button>
            </template>

            <!-- ZSet Editor -->
            <template v-else-if="selectedKeyInfo?.type === 'zset'">
              <RedisCollectionBar v-model:pattern="colSearch" :total="col.total" :loaded="zsetEntries.length" :done="col.done" :loading="col.loading" @search="onColSearch" @load-more="onColLoadMore" />
              <el-table :data="zsetEntries" border size="small">
                <el-table-column type="index" label="#" :width="uiPx(40)" />
                <el-table-column :label="t('redis.member')">
                  <template #default="{ $index }">
                    <el-input v-model="zsetEntries[$index].member" size="small" type="textarea" :rows="1" autosize />
                  </template>
                </el-table-column>
                <el-table-column :label="t('redis.score')" :width="uiPx(100)">
                  <template #default="{ $index }">
                    <el-input-number v-model="zsetEntries[$index].score" size="small" controls-position="right" style="width: 100%" />
                  </template>
                </el-table-column>
                <el-table-column :width="uiPx(50)">
                  <template #default="{ $index }">
                    <button class="btn btn-ghost btn-icon btn-sm danger" title="Delete" @click="zsetEntries.splice($index, 1)"><Trash2 :size="'0.875rem'" /></button>
                  </template>
                </el-table-column>
              </el-table>
              <el-button size="small" style="margin-top: 0.25rem" @click="zsetEntries.push({ member: '', score: 0 })"><Plus :size="'0.875rem'" /></el-button>
            </template>

            <!-- Stream Editor: entries and consumer groups; changes apply
                 immediately, so there is no save / revert for streams. -->
            <template v-else-if="selectedKeyInfo?.type === 'stream'">
              <RedisStreamEditor :session-id="props.sessionId" :key-name="selectedKey" />
            </template>

            <!-- Action buttons -->
            <div class="value-actions">
              <el-button v-if="selectedKeyInfo?.type !== 'stream'" type="primary" size="small" @click="onSave" :loading="saving">{{ t('common.save') }}</el-button>
              <el-button type="danger" size="small" @click="onDeleteKey" :loading="deleting">{{ t('common.delete') }}</el-button>
              <el-button v-if="valueDirty && selectedKeyInfo?.type !== 'stream'" size="small" @click="onRevert">{{ t('redis.revert') }}</el-button>
            </div>
          </div>
        </template>
        <div v-else class="redis-placeholder full">
          <button
            class="btn btn-ghost btn-icon btn-sm m-tree-toggle"
            :title="treeOpen ? t('common.collapse') : t('common.expand')"
            @click="treeOpen = !treeOpen"
          >
            <PanelLeft :size="'0.875rem'" />
          </button>
          {{ t('redis.selectKey') }}
        </div>
      </div>
    </div>

    <!-- Tree context menu (ARDM-style: copy/delete/multi-select/export for
         keys, multi-select/load/memory/scan-delete for folders) -->
    <div
      v-if="ctxMenu.visible"
      class="redis-ctx-menu"
      :style="{ left: ctxMenu.x + 'px', top: ctxMenu.y + 'px' }"
    >
      <template v-if="ctxMenu.kind === 'key'">
        <div class="redis-ctx-item" @click="ctxCopyKey">{{ t('common.copy') }}</div>
        <div class="redis-ctx-item danger" @click="ctxDeleteKey">{{ t('common.delete') }}</div>
        <div v-if="!multiSelectMode" class="redis-ctx-item" @click="ctxMultiSelect">{{ t('redis.ctxMultiSelect') }}</div>
        <div class="redis-ctx-item" @click="ctxExportKey">{{ t('redis.ctxExportKey') }}</div>
      </template>
      <template v-else>
        <div v-if="!multiSelectMode" class="redis-ctx-item" @click="ctxMultiSelect">{{ t('redis.ctxMultiSelect') }}</div>
        <div class="redis-ctx-item" @click="ctxLoadFolder">{{ t('redis.ctxLoadFolder') }}</div>
        <div class="redis-ctx-item" @click="ctxMemoryScan">{{ t('redis.ctxMemoryScan') }}</div>
        <div class="redis-ctx-item danger" @click="ctxDeleteFolder">{{ t('redis.ctxDeleteFolder') }}</div>
      </template>
    </div>

    <!-- New Key Dialog -->
    <el-dialog append-to-body v-model="showNewKeyDialog" :title="t('redis.newKey')" width="31.25rem">
      <el-form label-width="5rem">
        <el-form-item :label="t('redis.keyName')">
          <el-input v-model="newKeyName" />
        </el-form-item>
        <el-form-item :label="t('redis.ttl')" v-if="newKeyType">
          <el-input-number v-model="newKeyTTL" :min="-1" controls-position="right" style="width: 7.5rem" />
          <span style="font-size:0.6875rem;color:var(--text-muted);margin-left:0.5rem">{{ t('redis.ttlHint') }}</span>
        </el-form-item>
        <el-form-item :label="t('redis.type')">
          <el-radio-group v-model="newKeyType" @change="onNewKeyTypeChange">
            <el-radio-button value="string">String</el-radio-button>
            <el-radio-button value="hash">Hash</el-radio-button>
            <el-radio-button value="list">List</el-radio-button>
            <el-radio-button value="set">Set</el-radio-button>
            <el-radio-button value="zset">ZSet</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <!-- String: value -->
        <el-form-item v-if="newKeyType === 'string'" :label="t('redis.entryValue')">
          <el-input v-model="newStringValue" type="textarea" rows="10" />
        </el-form-item>
        <!-- Hash: field/value table -->
        <template v-if="newKeyType === 'hash'">
          <el-form-item :label="t('redis.entryValue')">
            <el-table :data="newHashEntries" border size="small">
              <el-table-column prop="field" :label="t('redis.field')">
                <template #default="{ $index }"><el-input v-model="newHashEntries[$index].field" size="small" type="textarea" :rows="1" autosize /></template>
              </el-table-column>
              <el-table-column prop="value" :label="t('redis.value')">
                <template #default="{ $index }"><el-input v-model="newHashEntries[$index].value" size="small" type="textarea" :rows="1" autosize /></template>
              </el-table-column>
              <el-table-column :width="uiPx(50)">
                <template #default="{ $index }"><button class="btn btn-ghost btn-icon btn-sm danger" title="Delete" @click="newHashEntries.splice($index, 1)"><Trash2 :size="'0.875rem'" /></button></template>
              </el-table-column>
            </el-table>
            <el-button size="small" style="margin-top: 0.25rem" @click="newHashEntries.push({ field: '', value: '' })"><Plus :size="'0.875rem'" /></el-button>
          </el-form-item>
        </template>
        <!-- List: value table -->
        <template v-if="newKeyType === 'list'">
          <el-form-item :label="t('redis.entryValue')">
            <el-table :data="newListEntries" border size="small">
              <el-table-column :width="uiPx(26)" class-name="drag-col">
                <template #default="{ $index }">
                  <span class="drag-handle" draggable="true" @dragstart="onNewListDragStart($index)" @dragover.prevent="onNewListDragOver($index)" @drop="onNewListDrop($index)"><GripVertical :size="'0.875rem'" /></span>
                </template>
              </el-table-column>
              <el-table-column type="index" label="#" :width="uiPx(40)" />
              <el-table-column :label="t('redis.value')">
                <template #default="{ $index }"><el-input v-model="newListEntries[$index]" size="small" type="textarea" :rows="1" autosize /></template>
              </el-table-column>
              <el-table-column :width="uiPx(50)">
                <template #default="{ $index }"><button class="btn btn-ghost btn-icon btn-sm danger" title="Delete" @click="newListEntries.splice($index, 1)"><Trash2 :size="'0.875rem'" /></button></template>
              </el-table-column>
            </el-table>
            <el-button size="small" style="margin-top: 0.25rem" @click="newListEntries.push('')"><Plus :size="'0.875rem'" /></el-button>
          </el-form-item>
        </template>
        <!-- Set: member table -->
        <template v-if="newKeyType === 'set'">
          <el-form-item :label="t('redis.entryValue')">
            <el-table :data="newSetEntries" border size="small">
              <el-table-column type="index" label="#" :width="uiPx(40)" />
              <el-table-column :label="t('redis.member')">
                <template #default="{ $index }"><el-input v-model="newSetEntries[$index]" size="small" type="textarea" :rows="1" autosize /></template>
              </el-table-column>
              <el-table-column :width="uiPx(50)">
                <template #default="{ $index }"><button class="btn btn-ghost btn-icon btn-sm danger" title="Delete" @click="newSetEntries.splice($index, 1)"><Trash2 :size="'0.875rem'" /></button></template>
              </el-table-column>
            </el-table>
            <el-button size="small" style="margin-top: 0.25rem" @click="newSetEntries.push('')"><Plus :size="'0.875rem'" /></el-button>
          </el-form-item>
        </template>
        <!-- ZSet: member/score table -->
        <template v-if="newKeyType === 'zset'">
          <el-form-item :label="t('redis.entryValue')">
            <el-table :data="newZSetEntries" border size="small">
              <el-table-column prop="member" :label="t('redis.member')">
                <template #default="{ $index }"><el-input v-model="newZSetEntries[$index].member" size="small" type="textarea" :rows="1" autosize /></template>
              </el-table-column>
              <el-table-column prop="score" :label="t('redis.score')" :width="uiPx(100)">
                <template #default="{ $index }"><el-input-number v-model="newZSetEntries[$index].score" size="small" controls-position="right" style="width: 100%" /></template>
              </el-table-column>
              <el-table-column :width="uiPx(50)">
                <template #default="{ $index }"><button class="btn btn-ghost btn-icon btn-sm danger" title="Delete" @click="newZSetEntries.splice($index, 1)"><Trash2 :size="'0.875rem'" /></button></template>
              </el-table-column>
            </el-table>
            <el-button size="small" style="margin-top: 0.25rem" @click="newZSetEntries.push({ member: '', score: 0 })"><Plus :size="'0.875rem'" /></el-button>
          </el-form-item>
        </template>
      </el-form>
      <template #footer>
        <el-button @click="showNewKeyDialog = false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" @click="onCreateKey">{{ t('redis.create') }}</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, watch, computed, nextTick, onUnmounted } from 'vue'
import { Events } from '@wailsio/runtime'
import { ElMessageBox } from 'element-plus'
import { msg } from '../services/message'
import { Trash2, Plus, GripVertical, RefreshCw, ChevronRight, ChevronDown, Folder, FolderTree, List, Type, TableProperties, ListMinus, ListOrdered, PanelLeft, Info, Copy, History, SquareTerminal, Waves } from '@lucide/vue'
import { isNarrowScreen } from '../utils/platform'
import { normalizeRedisPattern } from '../utils/redisPattern'
import { diffCollection, hasCollectionChanges, isCollectionKind, snapshotOf, type ListRow } from '../utils/redisCollection'
import { highlightJSON } from '../utils/jsonHighlight'
import { bufToHex, bytesToBase64, formatByteSize, isJsonText, prettyJson, utf8Bytes } from '../utils/redisValue'
import { SaveFileDialog, WriteFileBase64 } from '../../bindings/github.com/ys-ll/uniterm/app'
import RedisInfoPanel from './RedisInfoPanel.vue'
import RedisFolderTools from './RedisFolderTools.vue'
import RedisSlowLogPanel from './RedisSlowLogPanel.vue'
import RedisCollectionBar from './RedisCollectionBar.vue'
import RedisStreamEditor from './RedisStreamEditor.vue'
import RedisCliPanel from './RedisCliPanel.vue'
import { useI18n } from '../i18n'
import { useLocalStateStore } from '../stores/localStateStore'
import { uiPx } from '../utils/uiScale'
import {
  RedisScanAllKeysStream,
  RedisDeleteKeys,
  RedisScanCollection,
  RedisStreamRange,
  RedisHashSetMany,
  RedisHashFieldTTL,
  RedisHashFieldExpire,
  RedisApplyListEdits,
  RedisGetKeyInfo,
  RedisGetString,
  RedisSetString,
  RedisGetHashAll,
  RedisHashSet,
  RedisHashDel,
  RedisGetListRange,
  RedisListPush,
  RedisGetSetAll,
  RedisSetAdd,
  RedisSetRemove,
  RedisGetSortedSetRange,
  RedisZSetAdd,
  RedisZSetRemove,
  RedisDeleteKey,
  RedisSetKeyTTL,
  RedisSwitchDB,
  RedisKeyspaceInfo,
  RedisDBCount,
} from '../../bindings/github.com/ys-ll/uniterm/app'
import type { RedisKeyInfo, FieldEntry, ScoredMember, KeyNode } from '../types/redis'

const props = defineProps<{ sessionId: string; keySeparator?: string }>()
const { t } = useI18n()

// Separator for tree grouping; defaults to ":" when empty — the namespace
// convention shared by every Redis GUI. Grouping only reflects the currently
// scanned page (SCAN is random-order), so folder contents are a lower bound.
const separator = computed(() => (props.keySeparator ?? '').length === 1 ? props.keySeparator! : ':')
const treeMode = ref(true)
const keyTree = computed(() => treeMode.value ? buildKeyTree(keys.value, separator.value) : [])

// ── Key tree building ──
// Nodes are built from the currently scanned page of keys by splitting names
// on the separator. Folder counts are recursive sums over loaded keys only —
// the same approximation every Redis GUI makes.

function buildKeyTree(keys: RedisKeyInfo[], sep: string): KeyNode[] {
  interface RawNode { children: Map<string, RawNode>; key?: RedisKeyInfo }
  const root: RawNode = { children: new Map(), key: undefined }

  for (const info of keys) {
    const parts = info.name.split(sep)
    let cur = root
    for (let i = 0; i < parts.length; i++) {
      if (i === parts.length - 1) {
        // Leaf slot keyed by the last segment (unique within its folder); the
        // marker prefix keeps it distinct from a same-named folder slot —
        // keys "app" and "app:cache" really do coexist in Redis.
        cur.children.set('\x00' + parts[i], { children: new Map(), key: info })
      } else {
        let next = cur.children.get(parts[i])
        if (!next) {
          next = { children: new Map(), key: undefined }
          cur.children.set(parts[i], next)
        }
        cur = next
      }
    }
  }

  // Convert nested maps to display nodes.
  const toNodes = (raw: RawNode, path: string): KeyNode[] => {
    const nodes: KeyNode[] = []
    for (const [seg, child] of raw.children) {
      if (seg.startsWith('\x00')) {
        const info = child.key!
        // A trailing separator or whitespace-only tail ("user:", "user: ")
        // must not render a blank row — fall back to the full key name.
        const leafLabel = seg.slice(1).trim() || info.name
        nodes.push({ id: info.name, label: leafLabel, count: 1, children: [], keyName: info.name, keyType: info.type })
        continue
      }
      const childPath = path ? path + sep + seg : seg
      const grandchildren = toNodes(child, childPath)
      nodes.push({
        id: childPath,
        label: seg.trim() || childPath || ':',
        count: grandchildren.reduce((a, n) => a + n.count, 0),
        children: grandchildren,
      })
    }
    return nodes.sort((a, b) => {
      // Folders before keys, then alphabetical within each group. A folder is
      // "has children", so compare that explicitly — comparing children.length
      // directly would order two folders by descendant count instead.
      const af = a.children.length > 0
      const bf = b.children.length > 0
      if (af !== bf) return af ? -1 : 1
      return a.label.localeCompare(b.label)
    })
  }
  return toNodes(root, '')
}

const expandedFolders = ref(new Set<string>())

function onToggleFolder(id: string) {
  const next = new Set(expandedFolders.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  expandedFolders.value = next
}

function onSelectTreeKey(node: KeyNode) {
  closeTree()
  rightView.value = 'value'
  if (node.keyName) {
    onSelectKey({ name: node.keyName, type: node.keyType || 'string', ttl: -1 } as RedisKeyInfo)
  }
}

// In multi-select mode a click on a row ticks it instead of opening the key
// or folding the folder (ARDM's check-on-click-node); the arrow still folds.
function onFolderRowClick(node: KeyNode) {
  if (multiSelectMode.value) toggleFolderSelect(node)
  else onToggleFolder(node.id)
}

function onKeyRowClick(name: string, open: () => void) {
  if (multiSelectMode.value) toggleKeySelect(name)
  else open()
}

// DB-style rendering: flatten the nested keyTree to the rows now on screen
// (folders expanded, depth-first), each tagged with its tree depth. The
// template then v-for's over these rows directly — which is exactly how the
// DB tree renders — so the scoped row styles reach every row. Indentation is
// a per-depth left pad on the row itself.
interface VisibleRow {
  node: KeyNode
  depth: number
}
const visibleTreeRows = computed<VisibleRow[]>(() => {
  const rows: VisibleRow[] = []
  const walk = (nodes: KeyNode[], depth: number) => {
    for (const n of nodes) {
      rows.push({ node: n, depth })
      if (n.children.length > 0 && expandedFolders.value.has(n.id)) {
        walk(n.children, depth + 1)
      }
    }
  }
  walk(keyTree.value, 0)
  return rows
})

// Redis key type → icon, mirroring how the DB tree distinguishes tables/views
// by icon. Shares the .table-icon slot so tree and flat rows stay identical.
function typeIcon(type?: RedisKeyInfo['type']) {
  switch (type) {
    case 'hash': return TableProperties
    case 'list': return List
    case 'set': return ListMinus
    case 'zset': return ListOrdered
    case 'stream': return Waves
    case 'string':
    default: return Type
  }
}

// --- Resize ---
// Default width; the user's last drag is persisted in local state and wins
// over the default on the next open (0/absent = default).
const TREE_WIDTH_DEFAULT = 360
const TREE_WIDTH_MIN = 180
const TREE_WIDTH_MAX = 500
const localState = useLocalStateStore()
const leftWidth = ref(TREE_WIDTH_DEFAULT)
void localState.init().then(() => {
  const saved = localState.state.redisTreeWidth
  if (saved > 0) leftWidth.value = Math.max(TREE_WIDTH_MIN, Math.min(TREE_WIDTH_MAX, saved))
})

// Narrow screens turn the key tree into an overlay drawer (closed by
// default); wide screens keep it inline and the toggle collapses it.
const treeOpen = ref(!isNarrowScreen.value)
function closeTree() {
  if (isNarrowScreen.value) treeOpen.value = false
}
const resizing = ref(false)
let resizeStartX = 0
let resizeStartWidth = 0

function onResizeStart(e: MouseEvent) {
  // Block the mousedown default action so the drag cannot promote into a text
  // selection / native drag (see AISidebar.onResizeStart for the full story).
  e.preventDefault()
  resizeStartX = e.clientX
  resizeStartWidth = leftWidth.value
  resizing.value = true
  document.addEventListener('mousemove', onResizeMove)
  document.addEventListener('mouseup', onResizeEnd)
}
function onResizeMove(e: MouseEvent) {
  const dx = e.clientX - resizeStartX
  leftWidth.value = Math.max(TREE_WIDTH_MIN, Math.min(TREE_WIDTH_MAX, resizeStartWidth + dx))
}
function onResizeEnd() {
  resizing.value = false
  document.removeEventListener('mousemove', onResizeMove)
  document.removeEventListener('mouseup', onResizeEnd)
  // Remember the dragged width for the next open — one write per completed
  // drag, serialized by the store's save queue.
  localState.update({ redisTreeWidth: Math.round(leftWidth.value) })
}
onUnmounted(() => {
  if (resizing.value) {
    document.removeEventListener('mousemove', onResizeMove)
    document.removeEventListener('mouseup', onResizeEnd)
  }
})

// --- Key list state ---
const keys = ref<RedisKeyInfo[]>([])
// null = nothing selected; '' is a LEGAL selection (the empty-string key).
const selectedKey = ref<string | null>(null)
const selectedKeyInfo = ref<RedisKeyInfo | null>(null)
const loading = ref(false)
const scanPattern = ref('')
// Right panel view: the value editor for a selected key, the server info
// dashboard (toolbar toggle), or folder tools (delete list / memory scan).
const rightView = ref<'value' | 'info' | 'tools' | 'slowlog' | 'cli'>('value')
const toolsMode = ref<'delete' | 'memory'>('delete')
const toolsPattern = ref('')
const currentDb = ref(0)
const dbCount = ref(16)
const dbSizes = ref<number[]>([])

// Search loads the whole keyspace (Another-Redis-Desktop style) up to a cap;
// scanTruncated tells the user the result set was cut at SCAN_MAX.
const SCAN_MAX = 10000
const scanTruncated = ref(false)

// Value editing
const editTTL = ref(-1)
const stringValue = ref('')
// Display formats for string values (ARDM's viewer set, minus the decoders
// that need extra native libs — msgpack/php/java/pickle stay out).
const valueFormats = ['Text', 'Hex', 'Json', 'Base64'] as const
const valueFormat = ref('Text')

const valueIsJson = computed(() => isJsonText(stringValue.value))
const formattedValue = computed(() => {
  const raw = stringValue.value
  switch (valueFormat.value) {
    case 'Hex': return bufToHex(utf8Bytes(raw))
    case 'Json': return prettyJson(raw) ?? raw
    case 'Base64': return bytesToBase64(utf8Bytes(raw))
    default: return raw
  }
})
const valueSizeText = computed(() => formatByteSize(utf8Bytes(stringValue.value).length))
// Json view renders ARDM-colored syntax highlighting (styles in style.css).
const jsonPreviewHtml = computed(() => highlightJSON(stringValue.value))

// Dirty tracking: 撤销 (and its button) only exist once the value differs
// from what was loaded/saved.
const loadedValue = ref('')
// Strings: the text differs from what was loaded/saved. Collections: the
// loaded rows differ from their snapshot (collectionDiff).
const valueDirty = computed(() => selectedKeyInfo.value?.type === 'string'
  ? stringValue.value !== loadedValue.value
  : collectionDirty.value)

// Entering the Json view pretty-prints the value in place when valid, so the
// editable highlighted layer and the raw value stay the same text.
watch(valueFormat, (f) => {
  if (f === 'Json' && isJsonText(stringValue.value)) {
    stringValue.value = prettyJson(stringValue.value) ?? stringValue.value
  }
})

const highlightLayer = ref<HTMLElement | null>(null)
function syncEditorScroll(e: Event) {
  const src = e.target as HTMLTextAreaElement
  if (highlightLayer.value) {
    highlightLayer.value.scrollTop = src.scrollTop
    highlightLayer.value.scrollLeft = src.scrollLeft
  }
}

async function copyValue() {
  try {
    await navigator.clipboard.writeText(stringValue.value)
    msg.success(t('common.copied'))
  } catch { /* clipboard unavailable */ }
}
const hashEntries = ref<FieldEntry[]>([])
const listEntries = ref<ListRow[]>([])
const setEntries = ref<string[]>([])
const zsetEntries = ref<ScoredMember[]>([])

// ── Collections: paged loading, in-collection search, diff-based save ────
// A collection is never loaded whole: the editor shows pages of COL_PAGE
// rows (hash / set / zset through their SCAN, list through LRANGE windows)
// and col.pattern narrows them server-side. Only the loaded part is
// editable; saving sends just its differences against the loaded snapshot
// (utils/redisCollection), so a million-element hash costs like a small one.
const COL_PAGE = 200
const col = ref({ total: 0, cursor: 0, done: false, pattern: '*', loading: false })
const colSearch = ref('') // text in the search box (applied on Enter)
let colOrig = new Map<string, string>() // loaded rows as they were: identity → value
const colRev = ref(0) // bumped whenever colOrig changes, so the dirty check re-evaluates

async function loadCollectionPage(reset: boolean) {
  const kind = selectedKeyInfo.value?.type
  const key = selectedKey.value
  if (key === null || !isCollectionKind(kind)) return
  if (reset) {
    hashEntries.value = []
    listEntries.value = []
    setEntries.value = []
    zsetEntries.value = []
    colOrig = new Map()
    hashFieldTTL.value = new Map()
    col.value.cursor = 0
    col.value.done = false
    col.value.pattern = normalizeRedisPattern(colSearch.value)
  }
  col.value.loading = true
  try {
    const page = await RedisScanCollection(props.sessionId, kind, key, col.value.pattern, col.value.cursor, COL_PAGE)
    if (selectedKey.value !== key) return // the user moved to another key meanwhile
    col.value.total = Number(page.total || 0)
    col.value.cursor = Number(page.nextCursor || 0)
    col.value.done = !!page.done
    for (const r of page.rows || []) {
      switch (kind) {
        case 'hash': hashEntries.value.push({ field: r.member, value: r.value }); break
        case 'list': listEntries.value.push({ idx: Number(r.index), value: r.value }); break
        case 'set': setEntries.value.push(r.member); break
        case 'zset': zsetEntries.value.push({ member: r.member, score: Number(r.score) }); break
      }
      const [id, value] = snapshotOf(kind, r)
      colOrig.set(id, value)
    }
    if (kind === 'hash') await loadFieldTTLs(hashEntries.value.map(e => e.field).filter(Boolean))
    colRev.value++
  } catch (e: any) {
    msg.error(`Load failed: ${e?.message || e}`)
  } finally {
    col.value.loading = false
  }
}

// ── Hash field TTL (Redis 7.4+): remaining seconds per loaded field ─────
// -1 = no expiry, -2 = the field no longer exists. Servers without HTTL
// (pre 7.4) simply hide the column.
const hashFieldTTL = ref(new Map<string, number>())
const hashTTLSupported = ref(true)

async function loadFieldTTLs(fields: string[]) {
  if (!hashTTLSupported.value || fields.length === 0 || selectedKey.value === null) return
  try {
    const ttls = await RedisHashFieldTTL(props.sessionId, selectedKey.value, fields)
    const next = new Map(hashFieldTTL.value)
    ;(ttls || []).forEach((v: number, i: number) => {
      if (fields[i] !== undefined) next.set(fields[i], Number(v))
    })
    hashFieldTTL.value = next
  } catch (e: any) {
    if (/unknown command|wrong number of arguments|no such/i.test(String(e?.message))) hashTTLSupported.value = false
  }
}

function fieldTTLText(field: string): string {
  if (!field) return '—'
  const ttl = hashFieldTTL.value.get(field)
  if (ttl === undefined) return '…'
  if (ttl === -1) return t('redis.hashFieldTtlNone')
  if (ttl === -2) return t('redis.hashFieldTtlMissing')
  return `${ttl}s`
}

async function onEditFieldTTL(index: number) {
  const field = hashEntries.value[index]?.field
  const key = selectedKey.value
  if (!field || key === null) return
  const current = hashFieldTTL.value.get(field) ?? -1
  let seconds: number
  try {
    const { value } = await ElMessageBox.prompt(t('redis.hashFieldTtlPrompt', { field }), t('redis.hashFieldTtl'), {
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
      inputValue: current > 0 ? String(current) : '',
      inputPattern: /^-?\d+$/,
      inputErrorMessage: t('redis.hashFieldTtlInvalid'),
    })
    seconds = Number(value)
  } catch { return }
  if (!Number.isInteger(seconds) || seconds < -1) {
    msg.warning(t('redis.hashFieldTtlInvalid'))
    return
  }
  try {
    await RedisHashFieldExpire(props.sessionId, key, [field], seconds)
    await loadFieldTTLs([field])
    msg.success(t('redis.hashFieldTtlUpdated'))
  } catch (e: any) {
    msg.error(`${e?.message || e}`)
  }
}

function onColLoadMore() {
  if (!col.value.done && !col.value.loading) void loadCollectionPage(false)
}

function collectionDiff() {
  return diffCollection(selectedKeyInfo.value?.type, {
    hash: hashEntries.value,
    list: listEntries.value,
    set: setEntries.value,
    zset: zsetEntries.value,
  }, colOrig, col.value.pattern === '*')
}

const collectionDirty = computed(() => {
  void colRev.value
  return hasCollectionChanges(collectionDiff())
})

// A new search reloads from the first page, which drops unsaved edits.
async function onColSearch() {
  if (collectionDirty.value) {
    try {
      await ElMessageBox.confirm(t('redis.colDiscardChanges'), t('redis.revert'), {
        confirmButtonText: t('common.confirm'), cancelButtonText: t('common.cancel'), type: 'warning',
      })
    } catch { return }
  }
  void loadCollectionPage(true)
}
const keyLoading = ref(false)
const saving = ref(false)
const deleting = ref(false)

// New key dialog
const showNewKeyDialog = ref(false)
const newKeyName = ref('')
const newKeyType = ref('string')
const newKeyTTL = ref(-1)
const newStringValue = ref('')
const newHashEntries = ref<FieldEntry[]>([])
const newListEntries = ref<string[]>([])
const newSetEntries = ref<string[]>([])
const newZSetEntries = ref<ScoredMember[]>([])

function resetNewKeyForm() {
  newKeyName.value = ''
  newKeyType.value = 'string'
  newKeyTTL.value = -1
  newStringValue.value = ''
  newHashEntries.value = [{ field: '', value: '' }]
  newListEntries.value = ['']
  newSetEntries.value = ['']
  newZSetEntries.value = [{ member: '', score: 0 }]
}
function onNewKeyTypeChange() {
  newKeyTTL.value = -1
  newStringValue.value = ''
  newHashEntries.value = [{ field: '', value: '' }]
  newListEntries.value = ['']
  newSetEntries.value = ['']
  newZSetEntries.value = [{ member: '', score: 0 }]
}

// ── Keyboard navigation (ARDM-style hot keys) ──────────────────────────
// The key list is focusable (click or Tab); up/down move a cursor,
// Right/Enter expand a folder or open a key, Left collapses, Delete removes
// the key under the cursor, Ctrl/Cmd+F focuses the search box, F5 / Ctrl+R
// re-scans.
const keyListEl = ref<HTMLElement | null>(null)
const searchInputRef = ref<{ focus: () => void } | null>(null)
const navIndex = ref(-1)

interface NavRow { id: string; folder: boolean; node?: KeyNode; info?: RedisKeyInfo }
const navRows = computed<NavRow[]>(() => treeMode.value
  ? visibleTreeRows.value.map(r => ({ id: r.node.id, folder: r.node.children.length > 0, node: r.node }))
  : keys.value.map(k => ({ id: k.name, folder: false, info: k })))
const rowKeyName = (r: NavRow) => (r.folder ? undefined : r.node?.keyName ?? r.info?.name)

// Keep the cursor on the row the pointer opened, so keyboard and mouse do
// not diverge.
watch([selectedKey, treeMode], () => {
  if (selectedKey.value === null) return
  const i = navRows.value.findIndex(r => rowKeyName(r) === selectedKey.value)
  if (i >= 0) navIndex.value = i
})

function scrollToNavRow() {
  nextTick(() => {
    const i = Math.min(navIndex.value, navRows.value.length - 1)
    keyListEl.value?.querySelector(`[data-nav="${i}"]`)?.scrollIntoView({ block: 'nearest' })
  })
}

function onKeyListKeydown(e: KeyboardEvent) {
  const mod = e.ctrlKey || e.metaKey
  if (mod && (e.key === 'f' || e.key === 'F')) {
    e.preventDefault()
    searchInputRef.value?.focus()
    return
  }
  if (e.key === 'F5' || (mod && (e.key === 'r' || e.key === 'R'))) {
    e.preventDefault()
    void onScan()
    return
  }
  if (mod && (e.key === 'a' || e.key === 'A')) {
    e.preventDefault()
    enterMultiSelect()
    selectAllLoaded()
    return
  }
  const rows = navRows.value
  if (rows.length === 0) return
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    if (navIndex.value < 0 && e.key === 'ArrowDown') {
      // First press lands on the opened key when there is one.
      const sel = rows.findIndex(r => rowKeyName(r) === selectedKey.value)
      navIndex.value = sel >= 0 ? sel : 0
    } else {
      const step = e.key === 'ArrowDown' ? 1 : -1
      navIndex.value = Math.min(rows.length - 1, Math.max(0, navIndex.value + step))
    }
    scrollToNavRow()
    return
  }
  const cur = rows[navIndex.value]
  if (!cur) return
  if (e.key === 'Enter' || e.key === 'ArrowRight') {
    e.preventDefault()
    if (cur.folder) {
      if (expandedFolders.value.has(cur.id)) {
        // Already open: step onto its first child.
        navIndex.value = Math.min(rows.length - 1, navIndex.value + 1)
      } else {
        onToggleFolder(cur.id)
      }
    } else if (cur.node) {
      onSelectTreeKey(cur.node)
    } else if (cur.info) {
      onSelectKey(cur.info)
    }
    scrollToNavRow()
    return
  }
  if (e.key === 'ArrowLeft' && cur.folder && expandedFolders.value.has(cur.id)) {
    e.preventDefault()
    onToggleFolder(cur.id)
    return
  }
  if (e.key === ' ') {
    e.preventDefault()
    enterMultiSelect()
    const name = rowKeyName(cur)
    if (name !== undefined) toggleKeySelect(name)
    else if (cur.node) toggleFolderSelect(cur.node)
    return
  }
  if (e.key === 'Delete') {
    const name = rowKeyName(cur)
    if (name !== undefined) {
      e.preventDefault()
      void deleteKeyByName(name)
    }
  }
}


// ── Multi-select ──────────────────────────────────────────────────────────
// A mode entered from the context menu (多项选择) or by Space / Ctrl+A on the
// list — ARDM's logic: the checkboxes stay hidden until then, and in the mode
// the bar above the list carries the batch actions. 取消 leaves the mode.
const multiSelectMode = ref(false)
const selectedKeys = ref(new Set<string>())
const selectionCount = computed(() => selectedKeys.value.size)

function setSelection(next: Set<string>) {
  selectedKeys.value = next
}

function enterMultiSelect() {
  multiSelectMode.value = true
}

function exitMultiSelect() {
  multiSelectMode.value = false
  setSelection(new Set())
}

function toggleKeySelect(name: string) {
  const next = new Set(selectedKeys.value)
  if (next.has(name)) next.delete(name)
  else next.add(name)
  setSelection(next)
}

// folderKeyNames lists the loaded keys under a folder node.
function folderKeyNames(node: KeyNode): string[] {
  const out: string[] = []
  const walk = (n: KeyNode) => {
    if (n.children.length > 0) n.children.forEach(walk)
    else if (n.keyName != null) out.push(n.keyName)
  }
  walk(node)
  return out
}

// A folder's box shows 'some' while part of its keys are ticked.
function folderSelectionState(node: KeyNode): 'all' | 'some' | 'none' {
  const names = folderKeyNames(node)
  const hit = names.filter(n => selectedKeys.value.has(n)).length
  if (hit === 0 || names.length === 0) return 'none'
  return hit === names.length ? 'all' : 'some'
}

function toggleFolderSelect(node: KeyNode) {
  const names = folderKeyNames(node)
  const next = new Set(selectedKeys.value)
  if (names.length > 0 && names.every(n => next.has(n))) names.forEach(n => next.delete(n))
  else names.forEach(n => next.add(n))
  setSelection(next)
}

// The select-all box covers every loaded key, folders folded or not.
const allSelectedState = computed<'all' | 'some' | 'none'>(() => {
  if (selectedKeys.value.size === 0) return 'none'
  return keys.value.every(k => selectedKeys.value.has(k.name)) ? 'all' : 'some'
})

function selectAllLoaded() {
  setSelection(new Set(keys.value.map(k => k.name)))
}

function toggleSelectAll() {
  setSelection(allSelectedState.value === 'all' ? new Set() : new Set(keys.value.map(k => k.name)))
}

// --- Key scanning ---
// Streaming search: the backend walks the keyspace and pushes each page of
// matched names as "redis:scanBatch" events; rows render throttled (250ms)
// and are clickable right away, then the hydrated result (real types/TTLs)
// replaces them when "redis:scanDone" arrives.
let scanSeq = 0
let unsubScan: (() => void) | null = null
let pendingKeys: RedisKeyInfo[] = []
let flushTimer: ReturnType<typeof setTimeout> | null = null
const scanning = ref(false)

function flushPendingKeys() {
  if (flushTimer) {
    clearTimeout(flushTimer)
    flushTimer = null
  }
  if (pendingKeys.length === 0) return
  keys.value.push(...pendingKeys)
  pendingKeys = []
}

function expandMatchedFolders() {
  // Keyword searches expand every matched folder so hits are visible at
  // once (reference-GUI style); plain `*` browsing keeps folders collapsed.
  const pattern = normalizeRedisPattern(scanPattern.value)
  if (pattern === '*') {
    expandedFolders.value = new Set()
    return
  }
  const ids: string[] = []
  const walk = (nodes: KeyNode[]) => {
    for (const n of nodes) {
      if (n.children.length > 0) {
        ids.push(n.id)
        walk(n.children)
      }
    }
  }
  walk(keyTree.value)
  expandedFolders.value = new Set(ids)
}

async function doScanAll() {
  // Invalidate any previous run first (its events are ignored by requestId).
  unsubScan?.()
  unsubScan = null
  if (flushTimer) {
    clearTimeout(flushTimer)
    flushTimer = null
  }
  pendingKeys = []
  keys.value = []
  scanTruncated.value = false
  scanning.value = true
  loading.value = false
  navIndex.value = -1
  setSelection(new Set())
  const requestId = `${props.sessionId}#${++scanSeq}`
  const pattern = normalizeRedisPattern(scanPattern.value)

  const offBatch = Events.On('redis:scanBatch', (ev: any) => {
    const d = ev?.data
    if (!d || d.requestId !== requestId) return
    for (const n of d.names || []) {
      // Types hydrate at completion; rows stay clickable meanwhile.
      pendingKeys.push({ name: n, type: '', ttl: -1 } as unknown as RedisKeyInfo)
    }
    if (pendingKeys.length > 0 && !flushTimer) flushTimer = setTimeout(flushPendingKeys, 250)
  })
  const offDone = Events.On('redis:scanDone', (ev: any) => {
    const d = ev?.data
    if (!d || d.requestId !== requestId) return
    offBatch()
    offDone()
    unsubScan = null
    flushPendingKeys()
    keys.value = (d.keys || []).slice(0, SCAN_MAX).sort((a: RedisKeyInfo, b: RedisKeyInfo) => a.name.localeCompare(b.name))
    scanTruncated.value = !!d.truncated
    scanning.value = false
    if (d.err) msg.error(`Scan failed: ${d.err}`)
    expandMatchedFolders()
  })
  unsubScan = () => {
    offBatch()
    offDone()
  }

  try {
    // Resolves when the walk finishes; the done event (already handled above)
    // carries the result or error.
    await RedisScanAllKeysStream(props.sessionId, pattern, SCAN_MAX, requestId)
  } catch (e: any) {
    if (`${props.sessionId}#${scanSeq}` !== requestId) return
    msg.error(`Scan failed: ${e?.message || e}`)
    scanning.value = false
    unsubScan?.()
    unsubScan = null
  }
}
async function onScan() {
  await doScanAll()
}
onUnmounted(() => {
  unsubScan?.()
  unsubScan = null
  if (flushTimer) {
    clearTimeout(flushTimer)
    flushTimer = null
  }
  document.removeEventListener('click', closeCtxMenu)
})
async function fetchDBCount() {
  try {
    const count = await RedisDBCount(props.sessionId)
    if (count > 0) {
      dbCount.value = count
      dbSizes.value = new Array(count).fill(-1)
    }
  } catch (_) { /* keep default 16 */ }
}
async function fetchDBSize() {
  try {
    const info = await RedisKeyspaceInfo(props.sessionId)
    for (let i = 0; i < dbCount.value; i++) {
      dbSizes.value[i] = info[i] ?? 0
    }
  } catch (_) { /* ignore */ }
}

// --- DB switching ---
async function onSwitchDB(idx: number) {
  try {
    await RedisSwitchDB(props.sessionId, idx)
    currentDb.value = idx
    await fetchDBSize()
    await doScanAll()
  } catch (e: any) {
    msg.error(`Switch DB failed: ${e?.message || e}`)
  }
}

// --- Key selection ---
async function onSelectKey(info: RedisKeyInfo) {
  closeTree()
  rightView.value = 'value'
  selectedKey.value = info.name
  keyLoading.value = true
  try {
    const fresh = await RedisGetKeyInfo(props.sessionId, info.name)
    if (fresh) { selectedKeyInfo.value = fresh; editTTL.value = fresh.ttl }
    else { selectedKeyInfo.value = info; editTTL.value = info.ttl }
  } catch (_) { selectedKeyInfo.value = info; editTTL.value = info.ttl }
  try {
    switch (info.type) {
      case 'string': {
        const val = await RedisGetString(props.sessionId, info.name)
        stringValue.value = val || ''
        loadedValue.value = stringValue.value
        // Auto-suggest the Json view for JSON payloads (ARDM behaviour).
        valueFormat.value = isJsonText(stringValue.value) ? 'Json' : 'Text'
        break
      }
      default: {
        // hash / list / set / zset: the first page only (loadCollectionPage).
        colSearch.value = ''
        hashTTLSupported.value = true
        await loadCollectionPage(true)
        break
      }
    }
  } catch (e: any) { msg.error(`Load key failed: ${e?.message || e}`) }
  finally { keyLoading.value = false }
}

// --- Save ---
async function onSave() {
  saving.value = true
  try {
    const key = selectedKey.value
    const keyType = selectedKeyInfo.value?.type
    switch (keyType) {
      case 'string': await RedisSetString(props.sessionId, key, stringValue.value); break
      case 'hash': {
        const { hashUpsert, hashDel } = collectionDiff()
        if (hashDel.length > 0) await RedisHashDel(props.sessionId, key, hashDel)
        if (hashUpsert.length > 0) await RedisHashSetMany(props.sessionId, key, hashUpsert)
        break
      }
      case 'list': {
        const { listSets, listRemoved, listAppend } = collectionDiff()
        await RedisApplyListEdits(props.sessionId, key, listSets, listRemoved, listAppend)
        break
      }
      case 'set': {
        const { setAdd, setDel } = collectionDiff()
        if (setDel.length > 0) await RedisSetRemove(props.sessionId, key, setDel)
        if (setAdd.length > 0) await RedisSetAdd(props.sessionId, key, setAdd)
        break
      }
      case 'zset': {
        const { zsetUpsert, zsetDel } = collectionDiff()
        if (zsetDel.length > 0) await RedisZSetRemove(props.sessionId, key, zsetDel)
        if (zsetUpsert.length > 0) await RedisZSetAdd(props.sessionId, key, zsetUpsert)
        break
      }
    }
    msg.success(t('redis.saved'))
    if (keyType === 'string') loadedValue.value = stringValue.value
    else await loadCollectionPage(true) // a fresh snapshot of what was saved
    const info = await RedisGetKeyInfo(props.sessionId, key)
    if (info) { selectedKeyInfo.value = info; editTTL.value = info.ttl }
  } catch (e: any) { msg.error(`Save failed: ${e?.message || e}`) }
  finally { saving.value = false }
}

// --- TTL ---
async function onSetTTL() {
  if (selectedKey.value === null) return
  try {
    await RedisSetKeyTTL(props.sessionId, selectedKey.value, editTTL.value)
    msg.success(t('redis.ttlUpdated'))
    const info = await RedisGetKeyInfo(props.sessionId, selectedKey.value)
    if (info) selectedKeyInfo.value = info
  } catch (e: any) { msg.error(`Set TTL failed: ${e?.message || e}`) }
}

// --- Revert ---
async function onRevert() {
  if (!selectedKeyInfo.value) return
  await onSelectKey(selectedKeyInfo.value)
}

// --- Delete key ---
async function deleteKeyByName(key: string) {
  const display = key === '' ? t('redis.blankKey') : key
  try {
    await ElMessageBox.confirm(t('redis.confirmDelete', { key: display }), t('common.delete'), { confirmButtonText: t('common.delete'), cancelButtonText: t('common.cancel'), type: 'warning' })
  } catch (_) { return }
  deleting.value = true
  try {
    await RedisDeleteKey(props.sessionId, key)
    msg.success('Key deleted')
    if (selectedKey.value === key) {
      selectedKey.value = null
      selectedKeyInfo.value = null
    }
    await doScanAll()
  } catch (e: any) { msg.error(`Delete failed: ${e?.message || e}`) }
  finally { deleting.value = false }
}
async function onDeleteKey() {
  if (selectedKey.value === null) return
  await deleteKeyByName(selectedKey.value)
}

// --- Tree context menu ---
const ctxMenu = ref<{ visible: boolean; kind: 'key' | 'folder'; id: string; path: string; x: number; y: number }>({
  visible: false, kind: 'key', id: '', path: '', x: 0, y: 0,
})

function openCtxMenu(kind: 'key' | 'folder', node: KeyNode, ev: MouseEvent) {
  ctxMenu.value = { visible: true, kind, id: node.id, path: node.id, x: ev.clientX, y: ev.clientY }
  document.addEventListener('click', closeCtxMenu, { once: true })
}
function openKeyCtx(node: KeyNode, ev: MouseEvent) {
  openCtxMenu('key', node, ev)
  selectedKey.value = node.keyName ?? null
}
function openFolderCtx(node: KeyNode, ev: MouseEvent) {
  openCtxMenu('folder', node, ev)
}
function closeCtxMenu() {
  ctxMenu.value.visible = false
  document.removeEventListener('click', closeCtxMenu)
}

function ctxCopyKey() {
  const name = ctxMenu.value.kind === 'key' ? ctxMenu.value.id : ''
  navigator.clipboard.writeText(name).then(() => msg.success(t('common.copied'))).catch(() => {})
}

function ctxMultiSelect() {
  closeCtxMenu()
  enterMultiSelect()
}

// In multi-select mode 删除 / 导出Key act on the whole selection (ARDM);
// outside it they act on the one key that was right-clicked.
async function ctxDeleteKey() {
  const key = ctxMenu.value.id
  closeCtxMenu()
  if (multiSelectMode.value && selectionCount.value > 0) return deleteSelectedKeys()
  await deleteKeyByName(key)
}

async function ctxExportKey() {
  const key = ctxMenu.value.id
  closeCtxMenu()
  if (multiSelectMode.value && selectionCount.value > 0) return exportSelectedKeys()
  await exportKeyByName(key)
}

function ctxLoadFolder() {
  const folder = ctxMenu.value.path
  closeCtxMenu()
  rightView.value = 'value'
  scanPattern.value = folder.endsWith(separator.value) ? folder + '*' : folder + separator.value + '*'
  void onScan()
}

// Two-stage delete: open the right-panel list first; nothing is removed
// until the user presses 全部删除 there.
function ctxDeleteFolder() {
  const folder = ctxMenu.value.path
  closeCtxMenu()
  toolsMode.value = 'delete'
  toolsPattern.value = folder.endsWith(separator.value) ? folder + '*' : folder + separator.value + '*'
  rightView.value = 'tools'
}

// Memory analysis over the folder's keys, shown in the same panel spot.
function ctxMemoryScan() {
  const folder = ctxMenu.value.path
  closeCtxMenu()
  toolsMode.value = 'memory'
  toolsPattern.value = folder.endsWith(separator.value) ? folder + '*' : folder + separator.value + '*'
  rightView.value = 'tools'
}

// readKeySnapshot reads one key's whole value — exports take everything.
async function readKeySnapshot(key: string) {
  const info = await RedisGetKeyInfo(props.sessionId, key)
  let value: unknown = null
  switch (info?.type) {
    case 'hash': value = await RedisGetHashAll(props.sessionId, key); break
    case 'list': value = await RedisGetListRange(props.sessionId, key, 0, -1); break
    case 'set': value = await RedisGetSetAll(props.sessionId, key); break
    case 'zset': value = await RedisGetSortedSetRange(props.sessionId, key, '-inf', '+inf'); break
    case 'stream': value = (await RedisStreamRange(props.sessionId, key, '', 1000))?.entries ?? []; break
    default: value = await RedisGetString(props.sessionId, key); break
  }
  return { key, type: info?.type ?? 'string', ttl: info?.ttl ?? -1, value }
}

async function saveJsonFile(name: string, payload: string) {
  const path = await SaveFileDialog(name)
  if (!path) return
  await WriteFileBase64(path, bytesToBase64(utf8Bytes(payload)))
  msg.success(t('redis.ctxExportDone', { path }))
}

async function exportKeyByName(key: string) {
  try {
    const payload = JSON.stringify(await readKeySnapshot(key), null, 2)
    const safeName = (key.trim() || t('redis.blankKey')).replace(/[\\/:*?"<>|\s]+/g, '_').slice(0, 80)
    await saveJsonFile(`${safeName}.json`, payload)
  } catch (e: any) { msg.error(`Export failed: ${e?.message || e}`) }
}

async function copySelectedNames() {
  try {
    await navigator.clipboard.writeText([...selectedKeys.value].join('\n'))
    msg.success(t('common.copied'))
  } catch { /* clipboard unavailable */ }
}

async function exportSelectedKeys() {
  const names = [...selectedKeys.value]
  if (names.length === 0) return
  try {
    const items = []
    for (const name of names) items.push(await readKeySnapshot(name))
    await saveJsonFile(`${names.length}-keys.json`, JSON.stringify(items, null, 2))
    exitMultiSelect()
  } catch (e: any) { msg.error(`Export failed: ${e?.message || e}`) }
}

async function deleteSelectedKeys() {
  const names = [...selectedKeys.value]
  if (names.length === 0) return
  try {
    await ElMessageBox.confirm(t('redis.deleteSelectedConfirm', { n: names.length }), t('common.delete'), {
      confirmButtonText: t('common.delete'), cancelButtonText: t('common.cancel'), type: 'warning',
    })
  } catch (_) { return }
  deleting.value = true
  try {
    const deleted = await RedisDeleteKeys(props.sessionId, names)
    msg.success(t('redis.ctxDeleteFolderDone', { n: Number(deleted) }))
    exitMultiSelect()
    if (selectedKey.value !== null && names.includes(selectedKey.value)) {
      selectedKey.value = null
      selectedKeyInfo.value = null
    }
    await doScanAll()
  } catch (e: any) { msg.error(`Delete failed: ${e?.message || e}`) }
  finally { deleting.value = false }
}

// --- New key ---
function onShowNewKeyDialog() { resetNewKeyForm(); showNewKeyDialog.value = true }
async function onCreateKey() {
  if (!newKeyName.value.trim()) { msg.warning(t('redis.keyNameRequired')); return }
  try {
    switch (newKeyType.value) {
      case 'string': await RedisSetString(props.sessionId, newKeyName.value, newStringValue.value); break
      case 'hash': {
        for (const e of newHashEntries.value) { if (e.field) await RedisHashSet(props.sessionId, newKeyName.value, e.field, e.value) }
        if (!newHashEntries.value.some(e => e.field)) await RedisHashSet(props.sessionId, newKeyName.value, 'field', '')
        break
      }
      case 'list': {
        const items = newListEntries.value.filter(s => s.trim())
        if (items.length > 0) await RedisListPush(props.sessionId, newKeyName.value, 'right', items)
        else await RedisListPush(props.sessionId, newKeyName.value, 'right', [''])
        break
      }
      case 'set': {
        const members = newSetEntries.value.map(s => s.trim()).filter(s => s)
        if (members.length > 0) await RedisSetAdd(props.sessionId, newKeyName.value, members)
        else await RedisSetAdd(props.sessionId, newKeyName.value, ['member'])
        break
      }
      case 'zset': {
        const entries = newZSetEntries.value.filter(e => e.member)
        if (entries.length > 0) await RedisZSetAdd(props.sessionId, newKeyName.value, entries)
        else await RedisZSetAdd(props.sessionId, newKeyName.value, [{ member: 'member', score: 0 }])
        break
      }
    }
    if (newKeyTTL.value >= 0) { await RedisSetKeyTTL(props.sessionId, newKeyName.value, newKeyTTL.value) }
    showNewKeyDialog.value = false
    msg.success(t('redis.keyCreated'))
    await doScanAll()
  } catch (e: any) { msg.error(`Create key failed: ${e?.message || e}`) }
}

// --- List drag reorder ---
let dragIdx = -1
function onListDragStart(idx: number) { dragIdx = idx }
function onListDragOver(idx: number) {
  if (dragIdx === -1 || dragIdx === idx) return
  const item = listEntries.value.splice(dragIdx, 1)[0]
  listEntries.value.splice(idx, 0, item)
  dragIdx = idx
}
function onListDrop(_idx: number) { dragIdx = -1 }
function addListItem() { dragIdx = -1; listEntries.value.push({ idx: -1, value: '' }) }

let newDragIdx = -1
function onNewListDragStart(idx: number) { newDragIdx = idx }
function onNewListDragOver(idx: number) {
  if (newDragIdx === -1 || newDragIdx === idx) return
  const item = newListEntries.value.splice(newDragIdx, 1)[0]
  newListEntries.value.splice(idx, 0, item)
  newDragIdx = idx
}
function onNewListDrop(_idx: number) { newDragIdx = -1 }

// --- Init ---
// Re-scan whenever the session id changes: on first mount AND on reconnect
// (a fresh session bound to the panel). Clear the cached keyspace/navigation
// state before loading the new connection's keys.
let lastSessionId: string | null = null
watch(() => props.sessionId, async (newId) => {
  if (!newId || newId === lastSessionId) return
  lastSessionId = newId
  keys.value = []
  scanTruncated.value = false
  await fetchDBCount()
  await fetchDBSize()
  await doScanAll()
})
</script>

<style scoped>
.redis-tab-content {
  flex: 1;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.redis-main {
  /* Chrome tier behind the islands: shows through their rounded corners */
  background: var(--bg-titlebar);

  flex: 1;
  display: flex;
  overflow: hidden;
}
.redis-left {
  background: var(--bg-base);

  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  overflow: hidden;
}
.redis-resizer {
  /* Occupies the gutter between the two islands */
  width: 0.25rem;
  position: relative;
  z-index: 1;
  cursor: col-resize;
  /* The resizer IS the gutter — tint it with the chrome tier */
  background: var(--bg-titlebar);
  flex-shrink: 0;
  transition: background 0.15s ease;
}
.redis-resizer:hover::after,
.redis-resizer.hint::after {
  content: '';
  position: absolute;
  top: 0;
  bottom: 0;
  left: 0;
  right: 0;
  margin-inline: auto;
  width: 0.25rem;
  background: var(--accent);
  box-shadow: 0 0 0.375rem var(--accent-glow);
}
.redis-right {
  background: var(--bg-base);

  flex: 1;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
}
.redis-toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 0.25rem;
  align-items: center;
  padding: 0.5rem;
  border-bottom: 1px solid var(--border-subtle);
  flex-shrink: 0;
}
/* Forces the toolbar's second row (see the markup). */
.toolbar-break {
  flex-basis: 100%;
  height: 0;
}
.redis-key-list {
  flex: 1;
  overflow-y: auto;
}
/* Rows share the DB tree's .table-item/.table-name rule set so key leaves
   match database tables exactly; folders use the shared .db-header classes.
   Flat mode (no nesting) is the same leaf row as tree mode. Indentation: the
   1.875rem spacer (arrow 12 + gap + icon 14 + gap) lines leaf text up with the
   folder label above. */
.table-item {
  display: flex;
  align-items: center;
  gap: 0.25rem;
  padding: 0.375rem 0.5rem;
  user-select: none;
  transition: background 0.12s ease;
}
.table-item:hover { background: var(--bg-hover); }
.table-item.selected { background: var(--bg-hover); }
.table-icon-spacer {
  /* Equal to the folder row's .db-arrow width so a leaf key's icon sits in
     the same column as its folder's arrow/icon — indentation is then purely
     the per-depth pad, and a leaf under a folder is exactly one level deeper
     (DB's table-under-db relationship) instead of two. */
  width: 0.75rem;
  flex-shrink: 0;
}
.table-icon {
  flex-shrink: 0;
  color: var(--text-muted);
}
.table-name {
  font-family: var(--font-ui);
  font-size: 0.8125rem;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.db-header {
  display: flex;
  align-items: center;
  gap: 0.25rem;
  padding: 0.375rem 0.5rem;
  user-select: none;
  transition: background 0.12s ease;
  font-family: var(--font-ui);
  font-size: 0.8125rem;
  color: var(--text-primary);
}
.db-header:hover {
  background: var(--bg-hover);
}
.db-arrow {
  width: 0.75rem;
  flex-shrink: 0;
  color: var(--text-muted);
  display: flex;
  align-items: center;
}
.db-arrow:hover {
  color: var(--text-primary);
}
.db-icon {
  flex-shrink: 0;
  color: var(--text-muted);
}
.db-name {
  font-family: var(--font-ui);
  font-size: 0.8125rem;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
/* Matched-key count per folder, right-aligned like the reference GUI. */
.db-key-count {
  margin-left: auto;
  flex-shrink: 0;
  padding-left: 0.375rem;
  font-family: var(--font-ui);
  font-size: 0.72rem;
  color: var(--text-muted);
}
.redis-pagination {
  display: flex;
  flex-wrap: wrap;
  row-gap: 0.25rem;
  align-items: center;
  gap: 0.25rem;
  padding: 0.375rem 0.5rem;
  border-top: 1px solid var(--border-subtle);
  flex-shrink: 0;
  font-family: var(--font-ui);
  font-size: 0.75rem;
  color: var(--text-secondary);
}
.result-count {
  color: var(--text-muted);
  font-family: var(--font-ui);
  font-size: 0.75rem;
  white-space: nowrap;
}
.scan-truncated {
  color: var(--text-muted);
  font-family: var(--font-ui);
  font-size: 0.72rem;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
/* Keyboard cursor row (the list itself keeps no focus ring). */
.redis-key-list:focus { outline: none; }
.nav-cursor {
  outline: 1px solid var(--accent);
  outline-offset: -1px;
}
/* Hash field TTL cell: looks like text, acts as a button. */
.hash-ttl {
  border: none;
  background: transparent;
  padding: 0;
  font-family: var(--font-ui);
  font-size: 0.72rem;
  color: var(--text-secondary);
  cursor: pointer;
}
.hash-ttl:hover:not(:disabled) {
  color: var(--accent);
  text-decoration: underline;
}
.hash-ttl:disabled {
  cursor: default;
}
/* Multi-select mode (entered from the context menu): a checkbox in front of
   each row, the batch bar above the list. */
.row-check {
  margin: 0 0.3rem 0 0;
  flex-shrink: 0;
  cursor: pointer;
  accent-color: var(--accent);
}
.multi-bar {
  display: flex;
  align-items: center;
  gap: 0.3rem;
  padding: 0.35rem 0.5rem;
  border-bottom: 1px solid var(--border-subtle);
  flex-shrink: 0;
}
.multi-bar .row-check {
  margin: 0 0.1rem 0 0.15rem;
}
.multi-bar .el-button {
  flex: 1;
  margin: 0;
  padding: 0;
}
.multi-bar .el-button + .el-button {
  margin-left: 0;
}
.sel-count {
  color: var(--accent);
  font-family: var(--font-ui);
  font-size: 0.72rem;
  white-space: nowrap;
  margin-left: 0.15rem;
}
/* Tree context menu (ARDM-style). */
.redis-ctx-menu {
  position: fixed;
  z-index: 3000;
  min-width: 11rem;
  background: var(--bg-overlay);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  box-shadow: 0 0.35rem 1rem rgba(0, 0, 0, 0.35);
  padding: 0.25rem 0;
}
.redis-ctx-item {
  padding: 0.3rem 0.85rem;
  font-family: var(--font-ui);
  font-size: 0.78rem;
  color: var(--text-primary);
  cursor: pointer;
  white-space: nowrap;
}
.redis-ctx-item:hover { background: var(--bg-hover); }
.redis-ctx-item.danger { color: var(--error); }
.key-meta {
  padding: 0.5rem 0.75rem 0.75rem 2.5rem;
  border-bottom: 1px solid var(--border-subtle);
  flex-shrink: 0;
  font-family: var(--font-ui);
  font-size: 0.75rem;
  position: relative;
}
/* Tree toggle lives at the far left of the key-meta block. */
.key-meta .m-tree-toggle {
  position: absolute;
  top: 0.375rem;
  left: 0.375rem;
  margin-right: 0;
}
.meta-row {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding: 0.5rem 0;
}
.meta-label {
  color: var(--text-muted);
  min-width: 2rem;
}
.meta-value {
  color: var(--text-primary);
  font-family: var(--font-mono);
  user-select: text;
  word-break: break-all;
  overflow-wrap: break-word;
}
.ttl-row {
  display: flex;
  align-items: center;
  gap: 0.375rem;
}
.redis-right-content {
  flex: 1;
  overflow-y: auto;
  padding: 0.5rem;
}
/* String value format bar (ARDM-style viewer switcher). */
.value-format-bar {
  display: flex;
  align-items: center;
  gap: 0.6rem;
  margin-bottom: 0.4rem;
}
.value-size {
  font-family: var(--font-ui);
  font-size: 0.72rem;
  color: var(--text-muted);
}
.format-warn {
  font-family: var(--font-ui);
  font-size: 0.72rem;
  color: var(--text-muted);
}
/* Read-only formatted preview (Hex/Json/Base64): monospace, wrapping so the
   hex escapes flow like ARDM's viewer. */
.value-preview {
  margin: 0;
  padding: 0.5rem 0.6rem;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-base);
  font-family: var(--font-mono, monospace);
  font-size: 0.78rem;
  line-height: 1.5;
  color: var(--text-primary);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  min-height: 12rem;
  max-height: 60vh;
  overflow: auto;
  user-select: text;
  cursor: text;
}
/* Json editable code editor: transparent textarea stacked over a live
   highlighted mirror. Both layers share font/padding/whitespace EXACTLY so
   glyphs align; the textarea carries the caret, the pre carries the colors. */
.code-editor-stack {
  position: relative;
  height: 26rem;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-base);
  overflow: hidden;
}
.code-highlight-layer,
.code-input-layer {
  position: absolute;
  inset: 0;
  margin: 0;
  padding: 0.5rem 0.6rem;
  font-family: var(--font-mono, monospace);
  font-size: 0.78rem;
  line-height: 1.5;
  tab-size: 2;
  white-space: pre;
  overflow: auto;
  border: none;
}
.code-highlight-layer {
  color: var(--text-primary);
  pointer-events: none;
  user-select: none;
  z-index: 0;
}
.code-input-layer {
  z-index: 1;
  width: 100%;
  height: 100%;
  color: transparent;
  caret-color: var(--text-primary);
  background: transparent;
  resize: none;
  outline: none;
}
.value-actions {
  display: flex;
  gap: 0.5rem;
  margin-top: 0.5rem;
}
/* el-button adds its own 12px sibling margin — gap alone is enough. */
.value-actions .el-button + .el-button {
  margin-left: 0;
}
.redis-placeholder {
  color: var(--text-secondary);
  font-family: var(--font-ui);
  font-size: 0.875rem;
  padding: 1rem;
}
.redis-placeholder.full {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  position: relative;
}
/* Empty state keeps the toggle reachable at the same top-left spot the
   key-meta block occupies once a key is selected. */
.redis-placeholder .m-tree-toggle {
  position: absolute;
  top: 0.25rem;
  left: 0.25rem;
  margin-right: 0;
}
/* .btn.btn-ghost.btn-icon(.danger) now supplies the base look; keep only
   Redis-specific overrides here (font-size for icon glyphs, table-cell reset). */
.btn-icon.is-disabled,
.btn-icon:disabled { opacity: 0.3; }
.btn-icon:disabled:hover { color: var(--text-secondary); background: none; }
:deep(.el-table .btn-icon) { background: none; }
.drag-handle {
  cursor: grab;
  color: var(--text-muted);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 100%;
  height: 100%;
}
.drag-handle:active { cursor: grabbing; }
.drag-handle:hover { color: var(--text-primary); }
:deep(.drag-col) { overflow: visible !important; text-align: center !important; vertical-align: middle !important; }
:deep(.drag-col .cell) { overflow: visible !important; padding: 0 !important; }
</style>

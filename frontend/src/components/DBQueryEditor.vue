<template>
  <div ref="rootRef" class="db-query-editor">
    <div v-if="loading" class="loading-overlay">
      <div class="loading-box">
        <div class="spinner" />
        <span class="loading-text">{{ t('db.loading') }}</span>
        <button class="btn btn-default" @click="onCancelQuery">{{ t('common.cancel') }}</button>
      </div>
    </div>
    <div v-if="!isTableDoc" class="editor-top" :style="editorCollapsed ? {} : { height: topHeight + 'px' }">
      <div class="editor-toolbar">
        <div class="nl-input-wrap">
          <input
            v-model="nlInput"
            class="nl-input"
            :class="{ 'has-clear': !!nlInput }"
            :placeholder="t('mongodb.aiPlaceholder')"
            @keydown.enter="generateSQL"
          />
          <button v-if="nlInput" class="inline-clear-btn nl-clear-btn" :title="t('common.clear')" @click="nlInput = ''">
            <X :size="'0.75rem'" />
          </button>
        </div>
        <button class="btn btn-default btn-sm" @click="generateSQL" :disabled="aiGenerating || !nlInput.trim()">
          <Sparkles :size="'0.875rem'" :class="{ 'ai-pulse': aiGenerating }" />
          {{ aiGenerating ? '...' : 'AI' }}
        </button>
        <button class="btn btn-default btn-sm" @click="historyOpen = !historyOpen">
          <History :size="'0.875rem'" />
          {{ t('db.queryHistory') }}
        </button>
        <button class="btn btn-ghost btn-icon btn-sm" :title="t('db.runSqlFile')" @click="onOpenScriptFile">
          <FolderOpen :size="'0.875rem'" />
        </button>
        <button class="btn btn-primary btn-sm" title="Ctrl+Enter" @click="onExecute">{{ t('db.execute') }}</button>
        <span v-if="dbReadonly" class="readonly-badge">{{ t('db.readonlyTag') }}</span>
        <button
          class="btn btn-ghost btn-icon btn-sm editor-collapse-btn"
          :title="editorCollapsed ? t('common.expand') : t('common.collapse')"
          @click="editorCollapsed = !editorCollapsed"
        >
          <ChevronDown v-if="editorCollapsed" :size="'0.875rem'" />
          <ChevronUp v-else :size="'0.875rem'" />
        </button>
        <!-- Console database selector (DataGrip-style schema switcher):
             query consoles only — a table doc is bound to its own table's db. -->
        <el-select
          v-if="!props.tableName"
          v-model="activeDb"
          size="small"
          filterable
          :loading="databasesLoading"
          class="console-db-select"
          :title="t('db.consoleDb')"
          @visible-change="(v: boolean) => v && loadDatabases()"
          @change="onConsoleDbSwitch"
        >
          <el-option v-if="!databases.includes(activeDb)" :label="activeDb" :value="activeDb" />
          <el-option v-for="d in databases" :key="d" :label="d" :value="d" />
        </el-select>
      </div>
      <div v-if="historyOpen" class="history-panel">
        <div v-if="history.length === 0" class="history-empty">{{ t('db.noHistory') }}</div>
        <button
          v-for="item in history"
          :key="item.id"
          class="history-item"
          @click="applyHistory(item)"
        >
          <span class="history-sql">{{ item.sql }}</span>
          <span class="history-meta">
            <span v-if="item.error" class="history-err">err</span>
            <span v-else>{{ item.rowCount ?? 0 }} {{ t('db.rows') }}</span>
            ? {{ item.durationMs }}ms
          </span>
        </button>
      </div>
      <div v-show="!editorCollapsed" class="sql-editor-wrap">
        <SyntaxEditor
          ref="editorRef"
          v-model="sql"
          file-path="query.sql"
          compact
          :extra-extensions="sqlCompletionExtensions"
          @execute="onExecute"
        />
      </div>
    </div>
    <div v-show="!editorCollapsed && !isTableDoc" class="editor-resizer" @mousedown="onResizeStart" />
    <!-- Table data tab: DataGrip-style WHERE / ORDER BY inputs on one row,
         with the run button at the end of the same row. They live OUTSIDE
         .editor-top on purpose: that container clips its overflow and has a
         fixed height, which cut the column-suggestion popups down to two
         rows. -->
    <div v-if="isTableDoc" class="browse-clause-editor">
      <DbClauseInput
        v-model="browseWhere"
        label="WHERE"
        :columns="browseColumnMeta"
        :keywords="WHERE_KEYWORDS"
        :placeholder="t('db.wherePlaceholder')"
        @enter="applyBrowseClauses"
      />
      <DbClauseInput
        v-model="browseOrderBy"
        label="ORDER BY"
        :columns="browseColumnMeta"
        :keywords="ORDER_KEYWORDS"
        :placeholder="t('db.orderByPlaceholder')"
        @enter="applyBrowseClauses"
      />
      <button class="btn btn-primary btn-sm clause-run-btn" title="Ctrl+Enter" @click="onExecute">{{ t('db.execute') }}</button>
      <span v-if="dbReadonly" class="readonly-badge">{{ t('db.readonlyTag') }}</span>
    </div>
    <div class="editor-bottom">
      <div v-if="error" class="error-msg" @contextmenu="onErrorContextMenu">
        <span class="error-msg-text">{{ error }}</span>
        <button class="error-msg-close" :title="t('common.close')" :aria-label="t('common.close')" @click="error = ''">
          <X :size="14" />
        </button>
      </div>
      <div v-if="scriptResult" class="script-result" :class="{ 'has-error': scriptResult.failedLine }">
        <template v-if="scriptResult.failedLine">
          <div class="script-error-head">{{ t('db.scriptFailedLine', { line: scriptResult.failedLine }) }}</div>
          <div class="script-error-detail">{{ scriptResult.error }}</div>
          <pre class="script-error-sql">{{ scriptResult.failedSql }}</pre>
        </template>
        <template v-else>
          <span class="script-ok">{{ t('db.scriptExecuted', { n: scriptResult.executed }) }}</span>
          <span class="script-affected">{{ t('db.affectedRowsTotal') }}: {{ scriptResult.affectedTotal }}</span>
        </template>
      </div>
      <!-- Result tabs of a multi-statement run: one per query statement,
           titled by the comment above it or by its first FROM table. -->
      <div v-if="resultTabs.length > 0" class="result-tabs">
        <button
          v-for="(tab, i) in resultTabs"
          :key="i"
          class="result-tab"
          :class="{ active: i === activeTabIndex }"
          :title="tab.title"
          @click="switchResultTab(i)"
        >
          <span class="result-tab-label">{{ tab.title }}</span>
        </button>
      </div>
      <div v-if="execResult" class="result-info">
        {{ t('db.affectedRows') }}: {{ execResult.affected }}
        <span v-if="lastDurationMs != null" class="result-duration"> · {{ lastDurationMs }}ms</span>
      </div>

      <div v-if="queryResult" class="result-toolbar">
        <div class="result-filter-wrap">
          <input
            v-model="resultFilter"
            class="result-filter"
            :class="{ 'has-clear': !!resultFilter }"
            :placeholder="t('db.filterResults')"
          />
          <button v-if="resultFilter" class="inline-clear-btn result-filter-clear" :title="t('common.clear')" @click="resultFilter = ''">
            <X :size="'0.75rem'" />
          </button>
        </div>
        <div class="result-toolbar-right">
          <button
            v-if="tableName && !isView"
            class="btn btn-default btn-sm"
            @click="startInsertRow"
          ><Plus :size="'0.875rem'" /> {{ t('db.insertRow') }}</button>
          <button
            v-if="tableName && !isView"
            ref="importBtnRef"
            class="btn btn-default btn-sm"
            @click.stop="importMenuRef?.toggle($event.currentTarget)"
          >
            <Download :size="14" /> {{ t('db.import') }}
          </button>
          <Menu
            v-if="tableName && !isView"
            ref="importMenuRef"
            v-model:visible="importMenuVisible"
            align="end"
          >
            <MenuItem iconic :icon="Upload" @click="openCSVImport">CSV</MenuItem>
          </Menu>
          <button
            ref="exportBtnRef"
            class="btn btn-default btn-sm"
            :title="t('db.exportResults')"
            @click.stop="exportMenuRef?.toggle($event.currentTarget)"
          >
            <Upload :size="14" /> {{ t('db.export') }}
          </button>
          <Menu
            ref="exportMenuRef"
            v-model:visible="exportMenuVisible"
            align="end"
          >
            <MenuItem iconic :icon="Download" @click="onExportResults('csv')">CSV</MenuItem>
            <MenuItem iconic :icon="Download" @click="onExportResults('txt')">TXT</MenuItem>
            <MenuItem iconic :icon="Download" @click="onExportResults('json')">JSON</MenuItem>
            <!-- SQL INSERT/UPDATE need a source table (and its primary keys
                 when present) — table docs only, not query consoles. -->
            <template v-if="props.tableName">
              <MenuDivider />
              <MenuItem iconic :icon="FileText" @click="onExportResults('sql-insert')">SQL INSERT</MenuItem>
              <MenuItem iconic :icon="FileText" @click="onExportResults('sql-update')">SQL UPDATE</MenuItem>
            </template>
            <!-- Full-result export: streams all rows matching the applied
                 WHERE / ORDER BY directly to disk. -->
            <template v-if="canExportAll">
              <MenuDivider />
              <MenuItem
                iconic
                :icon="Download"
                :class="{ 'export-all-busy': exportAllRunning }"
                :title="t('db.exportAllHint')"
                @click="onExportAllResults"
              >{{ t('db.exportAllMatching') }}</MenuItem>
            </template>
          </Menu>
        </div>
      </div>

      <div v-if="exportAllStatus" class="db-export-status" :class="'is-' + exportAllStatus" :title="exportAllPath || undefined">
        <span class="db-export-status-text">
          <template v-if="exportAllStatus === 'running'">{{ t('db.exportAllRunning', { rows: exportAllRows, size: formatExportBytes(exportAllBytes) }) }}</template>
          <template v-else-if="exportAllStatus === 'done'">{{ t('db.exportAllDone', { rows: exportAllRows, size: formatExportBytes(exportAllBytes), name: exportAllFileName }) }}</template>
          <template v-else-if="exportAllStatus === 'cancelled'">{{ t('db.exportAllCancelled') }}</template>
          <template v-else>{{ t('db.exportAllFailed', { error: exportAllError }) }}</template>
        </span>
        <button v-if="exportAllRunning" class="btn btn-default btn-sm" @click="onCancelExportAll">{{ t('db.exportAllCancel') }}</button>
        <button v-else-if="exportAllStatus === 'done' && exportAllPath" class="btn btn-ghost btn-sm" @click="onOpenExportFolder">
          <FolderOpen :size="13" /> {{ t('db.exportAllOpenFolder') }}
        </button>
        <button v-if="!exportAllRunning" class="db-export-dismiss" :title="t('common.close')" @click="dismissExportStatus"><X :size="12" /></button>
      </div>

      <div v-if="queryResult" class="result-grid">
        <DBResultGrid
          ref="resultGridRef"
          :key="`grid-${canEditRows ? 1 : 0}-${queryResult.columns.map(c => c.name).join('|')}`"
          :rows="displayRows"
          :columns="visibleColumns"
          :can-edit="canEditRows"
          :primary-keys="resolvedPrimaryKeys"
          :table-columns="tableColumns"
          :empty-text="t('db.noData')"
          :actions-label="t('db.actions')"
          :edit-label="t('common.edit')"
          :duplicate-label="t('db.duplicateRow')"
          :delete-label="t('common.delete')"
          :sort-column="sortColumn"
          :sort-desc="sortDesc"
          :column-filters="columnFilters"
          :base-rows="textFilteredRows"
          :has-hidden-columns="hiddenColumns.length > 0"
          @pending-change="onPendingChange"
          @edit-row="startEditRowByRow"
          @duplicate-row="onDuplicateRowByRow"
          @delete-row="onDeleteRowByRow"
          @editing-change="onEditingChange"
          @insert-row="startInsertRow"
          @delete-rows="onDeleteRows"
          @sort-column="onSortColumn"
          @filter-column="onSetColumnFilter"
          @hide-column="hideColumn"
          @hide-other-columns="hideOtherColumns"
          @show-all-columns="showAllColumns"
          @show-column-list="columnListOpen = true"
        />
      </div>

      <div v-if="queryResult && canEditRows && pendingCount > 0" class="save-bar">
        <span class="save-hint">{{ pendingCount }} {{ t('db.unsavedChanges') }}</span>
        <button class="btn btn-default btn-sm" :disabled="savingRows" @click="onUndoEdits">{{ t('common.undo') }}</button>
        <button class="btn btn-primary btn-sm" :disabled="savingRows" @click="onSaveEdits">{{ t('common.save') }}</button>
      </div>

      <div v-if="queryResult" class="result-footer">
        <span class="result-count">
          {{ displayRows.length }}{{ resultFilter ? ` / ${queryResult.rows.length}` : '' }} {{ t('db.rows') }}
          <span v-if="lastDurationMs != null"> · {{ lastDurationMs }}ms</span>
          <!-- ad-hoc queries only: browse paging signals truncation via the pager -->
          <span v-if="queryResult.hasMore && !browseMode" class="result-truncated">{{ t('db.resultTruncated') }}</span>
        </span>
        <el-pagination
          v-if="browseMode"
          size="small"
          background
          layout="sizes, prev, pager, next"
          :total="browsePageTotal"
          :page-size="pageSize"
          :current-page="page + 1"
          :page-sizes="[100, 200, 500]"
          @current-change="onPageChange"
          @size-change="onPageSizeChange"
        />
      </div>

      <el-dialog
        v-model="insertingRow"
        :title="t('db.insertRow')"
        width="40rem"
        append-to-body
        destroy-on-close
      >
        <div class="row-form">
          <div v-for="col in insertColumns" :key="col" class="row-form-row">
            <span class="field-name" :title="col">{{ col }}</span>
            <span class="field-type" :title="getColumnType(col)">{{ getColumnType(col) }}</span>
            <input v-model="insertValues[col]" class="field-input" :disabled="insertNulls[col] || insertAutoIncrement[col]" :placeholder="getColumnPlaceholder(col)" />
            <label v-if="isColumnAuto(col)" class="field-toggle"><input type="checkbox" v-model="insertAutoIncrement[col]" /> {{ t('db.autoIncrement') }}</label>
            <label v-else-if="!isColumnPrimary(col) && getColumnNullable(col)" class="field-toggle"><input type="checkbox" v-model="insertNulls[col]" /> NULL</label>
            <span v-else class="field-toggle"></span>
          </div>
        </div>
        <template #footer>
          <el-button @click="onInsertCancel">{{ t('common.cancel') }}</el-button>
          <el-button type="primary" @click="onInsertConfirm">{{ t('common.confirm') }}</el-button>
        </template>
      </el-dialog>

      <el-dialog v-model="csvDialogOpen" :title="t('db.importCSV')" width="48rem" append-to-body destroy-on-close>
        <p class="csv-path">{{ csvPath }}</p>
        <p class="csv-hint">{{ t('db.csvMappingHint') }}</p>
        <p v-if="error" class="csv-error">{{ error }}</p>
        <div class="csv-mapping">
          <div v-for="(header, i) in csvPreview?.headers || []" :key="i" class="csv-mapping-row">
            <span :title="header">{{ header }}</span>
            <span>{{ csvPreview?.rows?.[0]?.[i] ?? '' }}</span>
            <select v-model="csvTargetColumns[i]" class="browse-select">
              <option value="">{{ t('db.skipColumn') }}</option>
              <option v-for="col in csvColumnOptions" :key="col" :value="col">{{ col }}</option>
            </select>
          </div>
        </div>
        <p class="csv-hint">{{ t('db.csvPreviewCount', { count: csvPreview?.rows?.length || 0 }) }}</p>
        <div class="csv-sample">
          <table>
            <thead><tr><th v-for="(header, i) in csvPreview?.headers || []" :key="i">{{ header }}</th></tr></thead>
            <tbody><tr v-for="(row, i) in csvPreview?.rows || []" :key="i"><td v-for="(cell, j) in row" :key="j">{{ cell }}</td></tr></tbody>
          </table>
        </div>
        <template #footer>
          <el-button @click="csvDialogOpen = false">{{ t('common.cancel') }}</el-button>
          <el-button type="primary" :loading="importingCsv" @click="onImportCSV">{{ t('db.importCSV') }}</el-button>
        </template>
      </el-dialog>

      <el-dialog
        v-model="editingRow"
        :title="t('common.edit')"
        width="40rem"
        append-to-body
        destroy-on-close
      >
        <div class="row-form">
          <div v-for="col in editRowColumns" :key="col" class="row-form-row">
            <span class="field-name" :title="col">{{ col }}</span>
            <span class="field-type" :title="getColumnType(col)">{{ getColumnType(col) }}</span>
            <input v-model="editRowValues[col]" class="field-input" :disabled="editNulls[col]" />
            <label v-if="!isColumnPrimary(col) && getColumnNullable(col)" class="field-toggle"><input type="checkbox" v-model="editNulls[col]" /> NULL</label>
            <span v-else class="field-toggle"></span>
          </div>
        </div>
        <template #footer>
          <el-button @click="onEditRowCancel">{{ t('common.cancel') }}</el-button>
          <el-button type="primary" @click="onEditRowConfirm">{{ t('common.save') }}</el-button>
        </template>
      </el-dialog>
    </div>
      <!-- 列列表（DataGrip 的 Show Columns）：全部结果列 + 类型 + 备注，
           已隐藏的划线；勾选即时切换显隐。 -->
      <el-dialog v-model="columnListOpen" :title="t('db.columnList')" width="30rem" append-to-body destroy-on-close>
        <div v-if="queryResult" class="db-column-list">
          <label
            v-for="c in queryResult.columns"
            :key="c.name"
            class="db-column-item"
            :class="{ hidden: hiddenColumns.includes(c.name) }"
          >
            <input
              type="checkbox"
              :checked="!hiddenColumns.includes(c.name)"
              @change="toggleColumnVisibility(c.name)"
            />
            <span class="db-column-item-name" :title="c.name">{{ c.name }}</span>
            <span class="db-column-item-type">{{ c.type }}</span>
            <span v-if="columnListComment(c.name)" class="db-column-item-note" :title="columnListComment(c.name)">{{ columnListComment(c.name) }}</span>
          </label>
        </div>
        <template #footer>
          <button class="btn btn-default btn-sm" @click="showAllColumns">{{ t('db.showAllColumns') }}</button>
          <button class="btn btn-primary btn-sm" @click="columnListOpen = false">{{ t('common.close') }}</button>
        </template>
      </el-dialog>
    <Menu ref="errorCopyMenuRef" v-model:visible="errorCopyMenuVisible">
      <MenuItem iconic :icon="Copy" @click="onErrorCopyMenu">{{ t('common.copy') }}</MenuItem>
    </Menu>
  </div>
</template>

<script setup lang="ts">
import { ref, shallowRef, reactive, computed, watch, nextTick, onMounted, onUnmounted } from 'vue'
import { Sparkles, History, FolderOpen, Download, Upload, Plus, ChevronUp, ChevronDown, ListFilter, X, Copy, FileText } from '@lucide/vue'
import { isNarrowScreen, detectPlatformSync } from '../utils/platform'
import { ElMessageBox } from 'element-plus'
import { useI18n } from '../i18n'
import SyntaxEditor from './SyntaxEditor.vue'
import { createSqlCompletion } from '../composables/useSqlCompletion'
import { MariaSQL, MSSQL, MySQL, PLSQL, PostgreSQL, SQLite, type SQLDialect } from '@codemirror/lang-sql'
import DBResultGrid from './DBResultGrid.vue'
import DbClauseInput from './DbClauseInput.vue'
import { fmtCellValue } from '../utils/dbCellValue'
import { firstSqlStatement, hasMultipleStatements, isQuerySql } from '../utils/sqlStatements'
import Menu from './Menu.vue'
import MenuItem from './MenuItem.vue'
import MenuDivider from './MenuDivider.vue'
import { ExecuteQuery, ExecuteQuerySorted, ExecuteStatement, GetDatabases, GetTables, GetTableSchema, DBDefaultTableQuery, DBBrowseTable, DBUpdateRowsAtomic, DBPreviewCSV, DBImportCSV, DBInsertRow, DBUpdateRow, DBDeleteRow, ExecuteSQLScript, OpenFileDialogFiltered, ReadFileBase64, SaveFileDialogFiltered, WriteFileBase64, LogMessage, DBStartTableExport, DBCancelTableExport, OpenPathInExplorer } from '../../bindings/github.com/ys-ll/uniterm/app'
import { chat } from '../services/llm'
import { msg } from '../services/message'
import { isWebServerMode, pickAndStageLocalFileInBrowser, pickBrowserFiles, readBrowserFileAsText, saveBase64InWebServerMode } from '../services/webSftpBridge'
import { Clipboard, Events } from '@wailsio/runtime'
import { loadSqlHistory, pushSqlHistory } from '../composables/useDbSqlHistory'
import { useLocalStateStore } from '../stores/localStateStore'
import type { QueryResult, ExecResult, ColumnInfo, HistoryEntry } from '../types/database'
import { ScriptResult, type ScriptQueryResult } from '../../bindings/github.com/ys-ll/uniterm/backend/database/models'
import { tryAndroidSave } from '../utils/androidSave'

const { t } = useI18n()

const props = withDefaults(defineProps<{
  sessionId: string
  tableName?: string
  dbName?: string
  dbType?: string
  primaryKeys?: string[]
  tableColumns?: ColumnInfo[]
  isView?: boolean
  autoRun?: boolean
  // Connection-level read-only (dbReadonly): the backend refuses every write
  // path; the badge only tells the user why.
  dbReadonly?: boolean
}>(), {
  autoRun: true,
  dbReadonly: false,
})

const emit = defineEmits<{
  cellUpdated: []
  'pending-change': [pending: boolean]
  'operation-busy': [busy: boolean]
  'db-changed': [db: string]
}>()

const sql = ref('')
const nlInput = ref('')
const errorCopyMenuRef = ref<InstanceType<typeof Menu> | null>(null)
const errorCopyMenuVisible = ref(false)

// Right-click on the inline error area offers a copy action for the selected
// text (the message itself is selectable but has no default context menu).
function onErrorContextMenu(e: MouseEvent) {
  if (!window.getSelection()?.toString()) return
  e.preventDefault()
  e.stopPropagation()
  errorCopyMenuRef.value?.openAt(e.clientX, e.clientY)
}

async function onErrorCopyMenu() {
  const sel = window.getSelection()?.toString() || ''
  if (sel) {
    try { await Clipboard.SetText(sel) } catch { try { await navigator.clipboard.writeText(sel) } catch { /* ignore */ } }
  }
  errorCopyMenuVisible.value = false
}
const aiGenerating = ref(false)
const queryResult = shallowRef<QueryResult | null>(null)
const execResult = ref<ExecResult | null>(null)
const error = ref('')
const loading = ref(false)
const lastDurationMs = ref<number | null>(null)
const editorRef = ref<InstanceType<typeof SyntaxEditor> | null>(null)
let cancelled = false

// ── Query console (DataGrip-style) ──
// activeDb is the console's currently selected database: execution and
// completion both target it. It starts at the doc's database (the one the
// console was opened from) and can be switched from the toolbar selector;
// the parent is notified so the tab label follows.
const activeDb = ref(props.dbName || '')

// ── SQL completion metadata ──
// sqlSchema is owned here and mutated live: tables load up front for the
// active database, columns load lazily when completion is requested after
// `table.` (see composables/useSqlCompletion).
const sqlSchema = reactive<Record<string, string[]>>({})
const columnsLoaded = new Set<string>()
let completionTablesDb = ''

async function loadCompletionTables(dbName: string) {
  if (!dbName || completionTablesDb === dbName) return
  completionTablesDb = dbName
  try {
    const tables = await GetTables(props.sessionId, dbName)
    for (const t of tables) {
      if (!(t.name in sqlSchema)) sqlSchema[t.name] = []
    }
  } catch { /* metadata best-effort */ }
}

async function loadCompletionColumns(table: string) {
  const key = table.toLowerCase()
  if (columnsLoaded.has(key)) return
  columnsLoaded.add(key)
  try {
    const schema = await GetTableSchema(props.sessionId, activeDb.value, table)
    const target = Object.keys(sqlSchema).find(k => k.toLowerCase() === key) || table
    sqlSchema[target] = (schema.columns || []).map((c: { name: string }) => c.name)
  } catch {
    columnsLoaded.delete(key)
  }
}

// Cross-database qualified completion (`db.table`, `db.table.column`):
// per-database table maps, loaded on demand when the user types `db.`.
const dbSchemas = reactive<Record<string, Record<string, string[]>>>({})
const dbTablesLoading = new Set<string>()
const dbColumnsLoading = new Set<string>()

async function loadDbTablesInto(db: string) {
  if (!db || dbSchemas[db] || dbTablesLoading.has(db)) return
  dbTablesLoading.add(db)
  try {
    const tables = await GetTables(props.sessionId, db)
    const map: Record<string, string[]> = {}
    for (const t of tables) map[t.name] = []
    dbSchemas[db] = map
  } catch {
    dbTablesLoading.delete(db)
  }
}

async function loadDbColumnsInto(db: string, table: string) {
  const map = dbSchemas[db]
  if (!map) return
  const key = table.toLowerCase()
  if (dbColumnsLoading.has(`${db}.${key}`)) return
  dbColumnsLoading.add(`${db}.${key}`)
  try {
    const schema = await GetTableSchema(props.sessionId, db, table)
    const target = Object.keys(map).find(k => k.toLowerCase() === key) || table
    map[target] = (schema.columns || []).map((c: { name: string }) => c.name)
  } catch {
    dbColumnsLoading.delete(`${db}.${key}`)
  }
}

function resetCompletionMetadata() {
  for (const k of Object.keys(sqlSchema)) delete sqlSchema[k]
  columnsLoaded.clear()
  completionTablesDb = ''
}

// uniTerm dbType → lang-sql dialect for keyword completion; unmapped
// dbTypes (dm, gbase, clickhouse, rqlite, …) fall back to standard SQL.
const DIALECTS: Record<string, SQLDialect> = {
  mysql: MySQL,
  mariadb: MariaSQL,
  postgres: PostgreSQL,
  sqlserver: MSSQL,
  sqlite: SQLite,
  oracle: PLSQL,
}

const sqlCompletionExtensions = createSqlCompletion({
  schema: sqlSchema,
  loadColumns: loadCompletionColumns,
  dialect: DIALECTS[(props.dbType || '').toLowerCase()],
  detail: () => activeDb.value,
  databases: () => databases.value,
  dbSchema: (db) => dbSchemas[db] ?? null,
  loadDbTables: (db) => loadDbTablesInto(db),
  loadDbColumns: (db, table) => loadDbColumnsInto(db, table),
})

watch(() => props.dbName, (db) => {
  // Parent switched the doc's database: the cached tables/columns no longer
  // apply. (User-initiated switches go through onConsoleDbSwitch below.)
  activeDb.value = db || ''
  resetCompletionMetadata()
  void loadCompletionTables(activeDb.value)
})

// ── Console database selector ──
// Options load lazily on first dropdown open (GetDatabases can be slow).
const databases = ref<string[]>([])
const databasesLoading = ref(false)

async function loadDatabases() {
  if (databases.value.length || databasesLoading.value) return
  databasesLoading.value = true
  try {
    databases.value = await GetDatabases(props.sessionId)
    // A console opened without a database (connection has no default db)
    // starts empty: pick the first one so execution and completion work.
    if (!activeDb.value && databases.value.length) {
      onConsoleDbSwitch(databases.value[0])
    }
  } catch { /* selector stays with the current db */ } finally {
    databasesLoading.value = false
  }
}

function onConsoleDbSwitch(db: string) {
  if (!db || db === activeDb.value) return
  activeDb.value = db
  resetCompletionMetadata()
  void loadCompletionTables(db)
  emit('db-changed', db)
}

const page = ref(0)
const pageSize = ref(100)
const browseMode = ref(false)
const browseHasMore = ref(false)
const browseSql = ref('')
// Free-text clause bodies for the table-data tab (DataGrip-style WHERE /
// ORDER BY rows). The table name, paging and LIMIT stay ours; only the clause
// bodies come from the user.
const browseWhere = ref('')
const browseOrderBy = ref('')
// Conditions of the last successful browse result. Full export replays these,
// not live drafts the user may have typed but not applied yet.
const appliedWhere = ref('')
const appliedOrderBy = ref('')
const isTableDoc = computed(() => !!props.tableName)
// Column pool for the WHERE / ORDER BY suggestions: the table's own columns
// when the doc has one, else the current result's columns.
const browseColumnMeta = computed(() => {
  if (props.tableColumns?.length) return props.tableColumns.map(c => ({ name: c.name, type: c.type }))
  return (queryResult.value?.columns || []).map(c => ({ name: c.name, type: c.type }))
})
const WHERE_KEYWORDS = ['AND', 'OR', 'NOT', 'NULL', 'IS', 'LIKE', 'IN', 'BETWEEN', 'EXISTS']
const ORDER_KEYWORDS = ['ASC', 'DESC', 'NULLS FIRST', 'NULLS LAST']
const resultFilter = ref('')

// ── Column-header sort (DataGrip style) ──
// Table-data tabs: the click writes the ORDER BY row (the engine sorts the
// whole table, paging follows). Query consoles: the statement is re-run with
// its ORDER BY replaced (backend database.InjectOrderBy). Either way the
// cycle is asc → desc → none.
const sortColumn = ref('')
const sortDesc = ref(false)
// The statement whose result is on screen — a header click must sort THAT,
// not whatever the user has typed since (possibly not executed yet).
const lastExecutedSql = ref('')

// Quote a result column for the ORDER BY row, following the connection's
// dialect family (the frontend only knows dbType, not the provider).
function browseIdent(name: string): string {
  if (/^[A-Za-z_][\w$]*$/.test(name)) return name
  const dt = (props.dbType || '').toLowerCase()
  const mysqlFamily = ['mysql', 'mariadb', 'tidb', 'oceanbase', 'doris', 'starrocks',
    'gbase8a', 'greatsql', 'goldendb', 'clickhouse', 'sqlite'].includes(dt)
  return mysqlFamily
    ? '`' + name.replace(/`/g, '``') + '`'
    : '"' + name.replace(/"/g, '""') + '"'
}

async function onSortColumn(column: string) {
  const next = sortColumn.value !== column ? 'asc' : (sortDesc.value ? null : 'desc')
  if (isTableDoc.value) {
    sortColumn.value = next ? column : ''
    sortDesc.value = next === 'desc'
    browseOrderBy.value = next
      ? `${browseIdent(column)} ${next === 'desc' ? 'DESC' : 'ASC'}`
      : ''
    page.value = 0
    await executeBrowse()
    return
  }
  if (!lastExecutedSql.value) return
  if (next === null) {
    sortColumn.value = ''
    sortDesc.value = false
  } else {
    sortColumn.value = column
    sortDesc.value = next === 'desc'
  }
  await runSortedQuery(lastExecutedSql.value, sortColumn.value, sortDesc.value)
}

async function runSortedQuery(sqlText: string, column: string, desc: boolean) {
  if (!sqlText) return
  error.value = ''
  loading.value = true
  cancelled = false
  resultFilter.value = ''
  const started = performance.now()
  try {
    const result = column
      ? await ExecuteQuerySorted(props.sessionId, activeDb.value, sqlText, column, desc)
      : await ExecuteQuery(props.sessionId, activeDb.value, sqlText)
    if (!cancelled) {
      queryResult.value = result
      lastDurationMs.value = Math.round(performance.now() - started)
    }
  } catch (e: any) {
    if (!cancelled) error.value = e?.message || String(e)
  } finally {
    loading.value = false
  }
}

const historyOpen = ref(false)
const history = ref<HistoryEntry[]>([])

async function executeBrowse() {
  if (!props.tableName) return
  error.value = ''
  loading.value = true
  const started = performance.now()
  const rawWhere = browseWhere.value.trim()
  const rawOrderBy = browseOrderBy.value.trim()
  try {
    const result = await DBBrowseTable(props.sessionId, props.dbName || '', props.tableName, {
      filters: [],
      sorts: [],
      rawWhere,
      rawOrderBy,
      limit: pageSize.value,
      offset: page.value * pageSize.value,
    })
    queryResult.value = result
    appliedWhere.value = rawWhere
    appliedOrderBy.value = rawOrderBy
    browseHasMore.value = result.hasMore === true
    lastDurationMs.value = Math.round(performance.now() - started)
  } catch (e: any) {
    error.value = e?.message || String(e)
  } finally {
    loading.value = false
  }
}

/** Re-run the table browse with the WHERE / ORDER BY rows as typed. */
async function applyBrowseClauses() {
  if (!props.tableName) return
  if (!(await confirmDiscardEdits())) return
  page.value = 0
  await executeBrowse()
}

const resolvedPrimaryKeys = computed(() => {
  if (!props.tableName || props.isView || !props.primaryKeys?.length || !queryResult.value) return [] as string[]
  const colMap = new Map(queryResult.value.columns.map(c => [c.name.toLowerCase(), c.name]))
  const resolved: string[] = []
  for (const pk of props.primaryKeys) {
    const actual = colMap.get(pk.toLowerCase())
    if (!actual) return []
    resolved.push(actual)
  }
  return resolved
})

// Editable whenever the result carries primary keys, browse mode or not
// (matches the pre-atomic-save behavior; changing LIMIT must not lock the grid).
const canEditRows = computed(() => resolvedPrimaryKeys.value.length > 0)

async function onDuplicateRowByRow(row: Record<string, any>) {
  if (!(await startInsertRow())) return
  for (const col of insertColumns.value) {
    if (insertAutoIncrement.value[col]) continue
    insertNulls.value[col] = row[col] == null
    insertValues.value[col] = row[col] == null ? '' : String(row[col])
  }
}

// Rows after the quick text filter but BEFORE the per-column local filters —
// the value list of a column's filter popup counts over this set, otherwise
// picking one value would make every other value disappear from the popup.
const textFilteredRows = computed(() => {
  let rows = queryResult.value?.rows || []
  // Quick filter always applies to the loaded page; in browse mode the
  // database-side filter/sort coexists with it instead of replacing it.
  const q = resultFilter.value.trim().toLowerCase()
  if (q) {
    rows = rows.filter(row =>
      Object.values(row).some(v => v != null && String(v).toLowerCase().includes(q))
    )
  }
  return rows
})

// ── Per-column local filters (DataGrip's column-header funnel) ──
// A map column → checked value list. An absent entry means "no filter"; an
// empty but PRESENT list means "keep nothing" (every value unchecked). The
// grid owns the popup UI; the filtering itself happens here so table docs and
// query consoles behave identically.
const columnFilters = ref<Record<string, string[]>>({})

const displayRows = computed(() => {
  let rows = textFilteredRows.value
  for (const [col, values] of Object.entries(columnFilters.value)) {
    if (!values) continue
    const set = new Set(values)
    rows = rows.filter(row => set.has(fmtCellValue(row[col])))
  }
  return rows
})

// ── Column visibility (header context menu / column-list dialog) ──
// The grid always receives the VISIBLE columns; the full list stays in
// queryResult.columns for the dialog and for exports. At least one column
// must remain visible.
const hiddenColumns = ref<string[]>([])
const visibleColumns = computed(() => (queryResult.value?.columns || []).filter(c => !hiddenColumns.value.includes(c.name)))
const columnListOpen = ref(false)

function clearColumnFilterFor(name: string) {
  if (!(name in columnFilters.value)) return
  const next = { ...columnFilters.value }
  delete next[name]
  columnFilters.value = next
}

function hideColumn(name: string) {
  if (visibleColumns.value.length <= 1) return
  // A hidden column must not keep filtering rows invisibly.
  clearColumnFilterFor(name)
  if (!hiddenColumns.value.includes(name)) hiddenColumns.value = [...hiddenColumns.value, name]
}
function hideOtherColumns(name: string) {
  const all = (queryResult.value?.columns || []).map(c => c.name)
  if (all.length <= 1) return
  // Keep the filter of the surviving column only.
  for (const n of Object.keys(columnFilters.value)) {
    if (n !== name) clearColumnFilterFor(n)
  }
  hiddenColumns.value = all.filter(n => n !== name)
}
function showAllColumns() {
  hiddenColumns.value = []
}
function toggleColumnVisibility(name: string) {
  if (hiddenColumns.value.includes(name)) {
    hiddenColumns.value = hiddenColumns.value.filter(n => n !== name)
  } else {
    hideColumn(name)
  }
}
// Comment for the column-list dialog: primary-key info + the column comment
// from the table schema, clipped so one long comment cannot stretch the row.
function columnListComment(name: string): string {
  const meta = props.tableColumns?.find(c => c.name === name)
  if (!meta) return ''
  const parts: string[] = []
  if (meta.isPrimary) parts.push('PK')
  const comment = (meta.comment || '').trim()
  if (comment) parts.push(comment.length > 48 ? comment.slice(0, 48) + '…' : comment)
  return parts.join(' · ')
}

// A new result set invalidates every column filter (columns/values change).
watch(queryResult, () => { columnFilters.value = {}; hiddenColumns.value = [] })

function onSetColumnFilter(column: string, values: string[] | null) {
  const next = { ...columnFilters.value }
  if (values === null) delete next[column]
  else next[column] = values
  columnFilters.value = next
}

const browsePageTotal = computed(() => {
  const rows = queryResult.value?.rows.length ?? 0
  if (browseHasMore.value) return (page.value + 1) * pageSize.value + 1
  return page.value * pageSize.value + rows
})

// ── Export result rows as CSV / TXT / JSON ──

const exportMenuRef = ref<InstanceType<typeof Menu> | null>(null)
const exportMenuVisible = ref(false)
const importMenuRef = ref<InstanceType<typeof Menu> | null>(null)
const importMenuVisible = ref(false)
const csvDialogOpen = ref(false)
const csvPath = ref('')
const csvPreview = shallowRef<{ headers: string[]; rows: string[][] } | null>(null)
const csvTargetColumns = ref<string[]>([])
const csvColumnOptions = ref<string[]>([])
const importingCsv = ref(false)

async function openCSVImport() {
  if (!props.tableName || !(await confirmDiscardEdits())) return
  try {
    // Web mode: stage the CSV into the worker; preview/import read the
    // container path on the Go side.
    let path = ''
    if (await isWebServerMode()) {
      const staged = await pickAndStageLocalFileInBrowser('.csv')
      if (!staged) return
      path = staged.stagedPath
    } else {
      path = await OpenFileDialogFiltered(t('db.importCSV'), 'CSV File', '*.csv')
    }
    if (!path) return
    const [preview, schema] = await Promise.all([
      DBPreviewCSV(path),
      GetTableSchema(props.sessionId, props.dbName || '', props.tableName),
    ])
    csvPath.value = path
    csvPreview.value = preview
    csvColumnOptions.value = schema.columns.map((c: ColumnInfo) => c.name)
    csvTargetColumns.value = preview.headers.map((header: string) => csvColumnOptions.value.find(col => col.toLowerCase() === header.toLowerCase()) || '')
    csvDialogOpen.value = true
    error.value = ''
  } catch (e: any) {
    if (!isDialogCancel(e)) error.value = e?.message || String(e)
  }
}

async function onImportCSV() {
  if (!props.tableName || !csvPreview.value || importingCsv.value) return
  const mapping = csvTargetColumns.value.flatMap((target, sourceIndex) => target ? [{ sourceIndex, target }] : [])
  if (!mapping.length || new Set(mapping.map(m => m.target)).size !== mapping.length) {
    error.value = t('db.invalidCSVMapping')
    return
  }
  importingCsv.value = true
  emit('operation-busy', true)
  try {
    const count = await DBImportCSV(props.sessionId, props.dbName || '', props.tableName, csvPath.value, mapping)
    csvDialogOpen.value = false
    error.value = ''
    msg.success(t('db.csvImported', { count }))
    emit('cellUpdated')
    page.value = 0
    await loadBrowseSql(0)
    await executeBrowse()
  } catch (e: any) {
    error.value = e?.message || String(e)
  } finally {
    importingCsv.value = false
    emit('operation-busy', false)
  }
}

function csvCell(v: unknown): string {
  if (v == null) return ''
  const s = String(v)
  return /[",\n\r]/.test(s) ? '"' + s.replace(/"/g, '""') + '"' : s
}

function fmtCell(v: unknown): string {
  if (v == null) return 'NULL'
  if (typeof v === 'object') return JSON.stringify(v)
  return String(v)
}

function buildExportText(format: 'csv' | 'txt' | 'json' | 'sql-insert' | 'sql-update'): string {
  const cols = queryResult.value?.columns.map(c => c.name) || []
  const rows = displayRows.value
  if (format === 'json') {
    return JSON.stringify(rows.map(r => Object.fromEntries(cols.map(c => [c, r[c] ?? null]))), null, 2)
  }
  if (format === 'txt') {
    // Tab-separated with a header line; matches what spreadsheet tools paste back.
    return [cols.join('\t'), ...rows.map(r => cols.map(c => fmtCell(r[c])).join('\t'))].join('\n')
  }
  if (format === 'sql-insert' || format === 'sql-update') {
    return buildSqlExport(format === 'sql-insert', cols, rows)
  }
  // BOM so Excel detects UTF-8; CRLF per RFC 4180.
  return '﻿' + [cols.map(csvCell).join(','), ...rows.map(r => cols.map(c => csvCell(r[c])).join(','))].join('\r\n')
}

// Identifier quoting per dialect (the export targets the connection's engine).
function quoteSqlIdent(name: string): string {
  const t = (props.dbType || '').toLowerCase()
  if (t === 'mysql' || t === 'mariadb' || t === 'clickhouse') return '`' + name + '`'
  if (t === 'sqlserver') return '[' + name + ']'
  return '"' + name + '"'
}

// NULL / number stay bare; everything else is a single-quoted literal with
// embedded quotes doubled (standard SQL escaping, engine-agnostic).
function sqlValue(v: unknown): string {
  if (v == null) return 'NULL'
  if (typeof v === 'number') return String(v)
  if (typeof v === 'boolean') return v ? '1' : '0'
  const s = typeof v === 'object' ? JSON.stringify(v) : String(v)
  return "'" + s.replace(/'/g, "''") + "'"
}

// DataGrip-style SQL export: one INSERT per row, or one UPDATE per row with
// the WHERE clause built from primary keys (all columns as the fallback when
// the table has no known keys).
function buildSqlExport(isInsert: boolean, cols: string[], rows: Record<string, unknown>[]): string {
  const table = props.tableName
  if (!table) return ''
  const pks = props.primaryKeys?.filter(pk => cols.includes(pk)) || []
  const whereCols = pks.length ? pks : cols
  const lines: string[] = []
  if (isInsert) {
    const colList = cols.map(c => quoteSqlIdent(c)).join(', ')
    for (const r of rows) {
      lines.push(`INSERT INTO ${quoteSqlIdent(table)} (${colList}) VALUES (${cols.map(c => sqlValue(r[c])).join(', ')});`)
    }
  } else {
    for (const r of rows) {
      const setCols = cols.filter(c => !whereCols.includes(c))
      if (setCols.length === 0) continue // every column is part of the key
      const set = setCols.map(c => `${quoteSqlIdent(c)} = ${sqlValue(r[c])}`).join(', ')
      const where = whereCols.map(c => `${quoteSqlIdent(c)} = ${sqlValue(r[c])}`).join(' AND ')
      lines.push(`UPDATE ${quoteSqlIdent(table)} SET ${set} WHERE ${where};`)
    }
  }
  return lines.join('\n')
}

async function onExportResults(format: 'csv' | 'txt' | 'json' | 'sql-insert' | 'sql-update') {
  exportMenuVisible.value = false
  if (!queryResult.value?.rows.length) return
  try {
    const ext = format.startsWith('sql-') ? 'sql' : format === 'json' ? 'json' : format === 'txt' ? 'txt' : 'csv'
    const label = format.startsWith('sql-') ? 'SQL File' : format === 'json' ? 'JSON File' : format === 'txt' ? 'Text File' : format === 'csv' ? 'CSV File' : 'Text File'
    const mime = format === 'json' ? 'application/json' : format === 'csv' ? 'text/csv' : 'text/plain'
    const defaultName = `${props.tableName || 'query_result'}_${new Date().toISOString().slice(0, 10)}.${ext}`
    const b64 = encodeBase64(buildExportText(format))
    // Android: save through the system "save to" picker instead of the
    // (unsupported) native save dialog.
    const androidOutcome = await tryAndroidSave(defaultName, mime, b64)
    if (androidOutcome !== 'fallback') {
      if (androidOutcome === 'saved') msg.success(t('db.exportDone', { name: defaultName }))
      return
    }
    // Web-server mode: no native save dialog — hand the payload to the
    // browser's download manager instead.
    if (await saveBase64InWebServerMode(defaultName, mime, b64)) return
    const path = await SaveFileDialogFiltered(t('db.exportResults'), defaultName, label, `*.${ext}`)
    if (!path) return
    await WriteFileBase64(path, b64)
    msg.success(t('db.exportDone', { name: path.split('/').pop() || defaultName }))
  } catch (e: any) {
    msg.error(e?.message || String(e))
  }
}

// ── Full-result export (table-data tabs, MySQL family) ──
// Streams every row matching the last applied WHERE / ORDER BY to a CSV file
// in the backend with one unpaged query — never by walking UI pages.
const MYSQL_FAMILY_DB_TYPES = ['mysql', 'mariadb', 'tidb', 'oceanbase', 'doris', 'starrocks', 'gbase8a', 'greatsql', 'goldendb']
const webServerMode = ref(false)
const canExportAll = computed(() => isTableDoc.value &&
  MYSQL_FAMILY_DB_TYPES.includes((props.dbType || '').toLowerCase()) &&
  !webServerMode.value &&
  !['android', 'ios'].includes(detectPlatformSync()))

type ExportAllStatus = 'running' | 'done' | 'cancelled' | 'error'
const exportAllTaskId = ref('')
const exportAllStatus = ref<ExportAllStatus | ''>('')
const exportAllRows = ref(0)
const exportAllBytes = ref(0)
const exportAllPath = ref('')
const exportAllError = ref('')
const exportAllRunning = computed(() => exportAllStatus.value === 'running')
const exportAllFileName = computed(() => {
  const p = exportAllPath.value
  return p.split(/[\\/]/).pop() || p
})
let offExportProgress: (() => void) | null = null
let offExportDone: (() => void) | null = null

function formatExportBytes(n: number): string {
  if (!n || n < 1024) return `${Math.max(0, Math.round(n || 0))} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  if (n < 1024 * 1024 * 1024) return `${(n / 1024 / 1024).toFixed(1)} MB`
  return `${(n / 1024 / 1024 / 1024).toFixed(2)} GB`
}

function bindExportEvents() {
  if (offExportProgress) return
  offExportProgress = Events.On('db:export:progress', (ev: any) => {
    const p = ev?.data
    if (!p || p.taskId !== exportAllTaskId.value) return
    exportAllRows.value = Number(p.rows ?? 0)
    exportAllBytes.value = Number(p.bytes ?? 0)
  })
  offExportDone = Events.On('db:export:done', (ev: any) => {
    const p = ev?.data
    if (!p || p.taskId !== exportAllTaskId.value) return
    exportAllRows.value = Number(p.rows ?? 0)
    exportAllBytes.value = Number(p.bytes ?? 0)
    if (p.path) exportAllPath.value = p.path
    if (p.status === 'done') {
      exportAllStatus.value = 'done'
      msg.success(t('db.exportDone', { name: exportAllFileName.value }))
    } else if (p.status === 'cancelled') {
      exportAllStatus.value = 'cancelled'
    } else {
      exportAllStatus.value = 'error'
      exportAllError.value = p.error || ''
      msg.error(t('db.exportAllFailed', { error: exportAllError.value }))
    }
  })
}

function unbindExportEvents() {
  if (offExportProgress) { offExportProgress(); offExportProgress = null }
  if (offExportDone) { offExportDone(); offExportDone = null }
}

async function onExportAllResults() {
  exportMenuVisible.value = false
  if (!props.tableName || !queryResult.value || exportAllRunning.value) return
  const draftDirty = browseWhere.value.trim() !== appliedWhere.value ||
    browseOrderBy.value.trim() !== appliedOrderBy.value
  const localFilterActive = !!resultFilter.value.trim() || Object.keys(columnFilters.value).length > 0
  if (draftDirty || localFilterActive || pendingCount.value > 0) {
    try {
      await ElMessageBox.confirm(t('db.exportAllScopeConfirm'), t('db.exportAllResults'), {
        confirmButtonText: t('common.confirm'),
        cancelButtonText: t('common.cancel'),
        type: 'info',
      })
    } catch {
      return
    }
  }
  try {
    const defaultName = `${props.tableName}_${new Date().toISOString().slice(0, 10)}.csv`
    const path = await SaveFileDialogFiltered(t('db.exportAllResults'), defaultName, 'CSV File', '*.csv')
    if (!path) return
    const taskId = `dbexport-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`
    exportAllTaskId.value = taskId
    exportAllStatus.value = 'running'
    exportAllRows.value = 0
    exportAllBytes.value = 0
    exportAllPath.value = path
    exportAllError.value = ''
    bindExportEvents()
    await DBStartTableExport(taskId, props.sessionId, props.dbName || '', props.tableName, path, {
      filters: [],
      sorts: [],
      rawWhere: appliedWhere.value,
      rawOrderBy: appliedOrderBy.value,
      limit: 0,
      offset: 0,
    })
  } catch (e: any) {
    const m = e?.message || String(e)
    if (exportAllStatus.value === 'running') {
      exportAllStatus.value = 'error'
      exportAllError.value = m
    }
    msg.error(t('db.exportAllFailed', { error: m }))
  }
}

async function onCancelExportAll() {
  if (!exportAllTaskId.value || !exportAllRunning.value) return
  try {
    await DBCancelTableExport(exportAllTaskId.value)
  } catch (e: any) {
    msg.error(e?.message || String(e))
  }
}

async function onOpenExportFolder() {
  if (!exportAllPath.value) return
  try {
    await OpenPathInExplorer(exportAllPath.value)
  } catch (e: any) {
    msg.error(e?.message || String(e))
  }
}

function dismissExportStatus() {
  exportAllStatus.value = ''
  exportAllTaskId.value = ''
  exportAllPath.value = ''
  exportAllError.value = ''
}

function encodeBase64(text: string): string {
  const bytes = new TextEncoder().encode(text)
  let bin = ''
  for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i])
  return btoa(bin)
}

function refreshHistory() {
  history.value = loadSqlHistory(props.sessionId)
}

function applyHistory(item: HistoryEntry) {
  sql.value = item.sql
  browseMode.value = false
  historyOpen.value = false
}

function normalizeSql(s: string): string {
  return s.replace(/\s+/g, ' ').trim()
}

async function loadBrowseSql(offset = 0) {
  void LogMessage(`Q1 loadBrowseSql table=${props.tableName} offset=${offset}`)
  if (!props.tableName) return
  browseSql.value = await DBDefaultTableQuery(
    props.sessionId,
    props.dbName || '',
    props.tableName,
    pageSize.value,
    offset,
  )
  void LogMessage(`Q2 browseSql set ${offset}`)
  sql.value = browseSql.value
  browseMode.value = true
}

watch(() => props.tableName, async (name) => {
  insertingRow.value = false
  editingRow.value = false
  if (!name) return
  page.value = 0
  await loadBrowseSql(0)
  if (props.autoRun) await onExecute()
})

onMounted(async () => {
  void LogMessage(`Q0 onMounted table=${props.tableName}`)
  refreshHistory()
  bindExportEvents()
  void isWebServerMode().then(v => { webServerMode.value = v })
  void loadCompletionTables(activeDb.value)
  // Cross-database completion (`db.table`) needs the connection's database
  // list — prefetch alongside the selector's lazy load (same guard).
  void loadDatabases()
  if (!props.tableName) return
  page.value = 0
  await loadBrowseSql(0)
  void LogMessage(`Q3 onMounted-lb-done table=${props.tableName}`)
  if (props.autoRun) await onExecute()
})

onUnmounted(() => {
  unbindExportEvents()
})

async function generateSQL() {
  const input = nlInput.value.trim()
  if (!input) return
  aiGenerating.value = true
  error.value = ''
  try {
    const dbType = props.dbType || 'MySQL'
    const dbName = activeDb.value || 'unknown'

    let tables: Array<{ name: string; type?: string }> = []
    try {
      tables = await GetTables(props.sessionId, dbName)
    } catch { /* ignore */ }

    // Pick relevant tables: current table, names mentioned in the prompt, else first 12.
    const lower = input.toLowerCase()
    const mentioned = tables.filter(t => lower.includes(t.name.toLowerCase())).map(t => t.name)
    const preferred: string[] = []
    if (props.tableName) preferred.push(props.tableName)
    for (const n of mentioned) {
      if (!preferred.includes(n)) preferred.push(n)
    }
    if (preferred.length === 0) {
      preferred.push(...tables.slice(0, 12).map(t => t.name))
    }

    const schemas: Record<string, unknown> = {}
    // Prefer already-loaded columns for the active table.
    if (props.tableName && props.tableColumns?.length) {
      schemas[props.tableName] = props.tableColumns.map(c => ({
        name: c.name,
        type: c.type,
        nullable: c.nullable,
        comment: c.comment || undefined,
      }))
    }
    for (const name of preferred.slice(0, 12)) {
      if (schemas[name]) continue
      try {
        const schema = await GetTableSchema(props.sessionId, dbName, name)
        schemas[name] = schema.columns?.map(c => ({
          name: c.name,
          type: c.type,
          nullable: c.nullable,
          comment: c.comment || undefined,
        })) || []
      } catch {
        schemas[name] = []
      }
    }

    const tableList = tables.map(t => t.name).join(', ')
    let result = ''
    await chat({
      system: `You are a SQL assistant for ${dbType}. Convert the user's natural language into ONE executable ${dbType} SQL statement.
Rules:
- Output ONLY raw SQL. No markdown fences, no explanation, no comments.
- Use ${dbType}-specific syntax and identifier quoting.
- For SELECT queries, always include LIMIT 100 (or dialect equivalent such as FETCH/TOP) unless the user asks otherwise.
- Prefer the provided schema. If unsure about a column, pick the closest match from schema.`,
      messages: [
        {
          role: 'user',
          content: `Database: ${dbName}
All tables: ${tableList || '(unknown)'}
Schema JSON: ${JSON.stringify(schemas)}
${props.tableName ? `Current table: ${props.tableName}\n` : ''}
Request: ${input}`,
        },
      ],
      onChunk: (chunk: string) => { result += chunk },
    })

    const cleaned = result.trim()
      .replace(/^```[\w]*\n?/i, '')
      .replace(/\n?```$/i, '')
      .trim()
    if (!cleaned) {
      throw new Error(t('db.aiEmptyResult'))
    }
    sql.value = cleaned
    browseMode.value = false
    await nextTick()
    editorRef.value?.focus?.()
  } catch (e: any) {
    const message = e?.message || String(e)
    error.value = message
  } finally {
    aiGenerating.value = false
  }
}

async function onExecute() {
  // Table data tab: the WHERE / ORDER BY rows ARE the query — run the browse.
  if (isTableDoc.value) {
    if (!(await confirmDiscardEdits())) return
    page.value = 0
    await executeBrowse()
    return
  }
  const selected = editorRef.value?.getSelectedOrAll?.() ?? sql.value
  const toRun = selected.trim()
  if (!toRun) return
  if (!(await confirmDiscardEdits())) return
  if (browseMode.value && normalizeSql(sql.value) === normalizeSql(browseSql.value) && normalizeSql(toRun) === normalizeSql(browseSql.value)) {
    await executeBrowse()
    return
  }
  browseMode.value = false
  error.value = ''
  queryResult.value = null
  execResult.value = null
  scriptResult.value = null
  resultTabs.value = []
  activeTabIndex.value = 0
  loading.value = true
  cancelled = false
  resultFilter.value = ''
  // A manual run supersedes any column sort: the result now reflects the
  // user's own text, ORDER BY included.
  sortColumn.value = ''
  sortDesc.value = false
  lastExecutedSql.value = ''
  const started = performance.now()

  try {
    // Multi-statement scripts must run as a script: ExecuteQuery/Statement
    // would only send the first statement (multiStatements is off in the DSN).
    // Every query statement's rows come back as its own result tab.
    if (hasMultipleStatements(toRun)) {
      const result = await ExecuteSQLScript(props.sessionId, activeDb.value, toRun)
      if (!cancelled) {
        scriptResult.value = result
        showScriptResults(result)
        if (result?.failedLine) emit('cellUpdated')
      }
    } else if (isQuerySql(toRun)) {
      const statement = firstSqlStatement(toRun)
      const result = await ExecuteQuery(props.sessionId, activeDb.value, statement)
      if (!cancelled) {
        queryResult.value = result
        lastExecutedSql.value = statement
        browseHasMore.value = browseMode.value && result.rows.length >= pageSize.value
        lastDurationMs.value = Math.round(performance.now() - started)
        history.value = pushSqlHistory(props.sessionId, {
          sql: toRun,
          executedAt: new Date().toISOString(),
          durationMs: lastDurationMs.value,
          rowCount: result.rows.length,
        })
      }
    } else {
      const result = await ExecuteStatement(props.sessionId, activeDb.value, toRun)
      if (!cancelled) {
        execResult.value = result
        lastDurationMs.value = Math.round(performance.now() - started)
        history.value = pushSqlHistory(props.sessionId, {
          sql: toRun,
          executedAt: new Date().toISOString(),
          durationMs: lastDurationMs.value,
          rowCount: result.affected,
        })
      }
    }
  } catch (e: any) {
    if (!cancelled) {
      error.value = e?.message || String(e)
      lastDurationMs.value = Math.round(performance.now() - started)
      history.value = pushSqlHistory(props.sessionId, {
        sql: toRun,
        executedAt: new Date().toISOString(),
        durationMs: lastDurationMs.value,
        error: error.value,
      })
    }
  } finally {
    loading.value = false
  }
}

function onCancelQuery() {
  cancelled = true
  loading.value = false
}

const scriptResult = shallowRef<ScriptResult | null>(null)

// ── Result tabs (multi-statement runs, DataGrip style) ──
// One tab per query statement of a script run, titled by the comment above
// it or by its first FROM table (backend database.statementTitle). The grid,
// toolbar and footer only ever see the active tab's rows — they all read
// queryResult — so switching tabs swaps that reference and the per-tab sort
// state. A single-statement run never creates tabs and looks as before.
interface ResultTab {
  title: string
  result: QueryResult
  // The statement as executed: a header click sorts exactly this text.
  sql: string
  sortColumn: string
  sortDesc: boolean
  durationMs: number | null
}
const resultTabs = shallowRef<ResultTab[]>([])
const activeTabIndex = ref(0)

function showScriptResults(result: ScriptResult | null) {
  resultTabs.value = (result?.results || []).map((r: ScriptQueryResult, i: number) => ({
    title: r.title || t('db.resultTab', { n: i + 1 }),
    result: { columns: r.columns || [], rows: r.rows || [], hasMore: r.hasMore },
    sql: r.sql,
    sortColumn: '',
    sortDesc: false,
    durationMs: r.durationMs,
  }))
  activeTabIndex.value = 0
  applyResultTab(resultTabs.value[0])
}

// Puts a tab on screen (undefined = nothing to show).
function applyResultTab(tab: ResultTab | undefined) {
  resultFilter.value = ''
  sortColumn.value = tab?.sortColumn ?? ''
  sortDesc.value = tab?.sortDesc ?? false
  lastExecutedSql.value = tab?.sql ?? ''
  lastDurationMs.value = tab?.durationMs ?? null
  queryResult.value = tab?.result ?? null
}

function switchResultTab(i: number) {
  const current = resultTabs.value[activeTabIndex.value]
  if (!current || i === activeTabIndex.value) return
  current.sortColumn = sortColumn.value
  current.sortDesc = sortDesc.value
  current.durationMs = lastDurationMs.value
  activeTabIndex.value = i
  applyResultTab(resultTabs.value[i])
}

// A result replaced in place (header-click sort re-run, row edits) belongs to
// the active tab: keep the tab in step so switching back shows it.
watch(queryResult, (qr) => {
  const tab = resultTabs.value[activeTabIndex.value]
  if (qr && tab && tab.result !== qr) tab.result = qr
})

// Wails v3 rejects the picker promise with "cancelled by user" when the
// dialog is dismissed, instead of resolving with an empty path.
function isDialogCancel(e: unknown): boolean {
  return String(e).toLowerCase().includes('cancel')
}

// Only load files up to 1MB into the editor; larger ones run without display.
const sqlFileEditorLimit = 1 << 20

async function onOpenScriptFile() {
  if (!(await confirmDiscardEdits())) return
  let text = ''
  try {
    // Web mode: read the script content in the browser, no Go-side file IO.
    if (await isWebServerMode()) {
      const [file] = await pickBrowserFiles({ accept: '.sql' })
      if (!file) return
      text = await readBrowserFileAsText(file)
    } else {
      const path = await OpenFileDialogFiltered(t('db.runSqlFile'), 'SQL File', '*.sql')
      if (!path) return
      const b64 = await ReadFileBase64(path)
      text = decodeBase64(b64)
    }
  } catch (e) {
    if (!isDialogCancel(e)) error.value = (e as any)?.message || String(e)
    return
  }
  try {
    error.value = ''
    queryResult.value = null
    execResult.value = null
    scriptResult.value = null
    resultTabs.value = []
    activeTabIndex.value = 0
    if (text.length <= sqlFileEditorLimit) sql.value = text
    loading.value = true
    cancelled = false
    const result = await ExecuteSQLScript(props.sessionId, activeDb.value, text)
    if (!cancelled) {
      scriptResult.value = result
      showScriptResults(result)
      if (result?.failedLine) emit('cellUpdated')
    }
  } catch (e: any) {
    if (!cancelled) error.value = e?.message || String(e)
  } finally {
    loading.value = false
  }
}

function decodeBase64(b64: string): string {
  try {
    const bin = atob(b64)
    const bytes = new Uint8Array(bin.length)
    for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i)
    return new TextDecoder('utf-8').decode(bytes)
  } catch {
    return ''
  }
}

async function onPageChange(p: number) {
  if (!(await confirmDiscardEdits())) return
  page.value = Math.max(0, p - 1)
  await loadBrowseSql(page.value * pageSize.value)
  await executeBrowse()
}

async function onPageSizeChange(size: number) {
  if (!(await confirmDiscardEdits())) return
  pageSize.value = size
  page.value = 0
  await loadBrowseSql(0)
  await executeBrowse()
}

const resultGridRef = ref<InstanceType<typeof DBResultGrid> | null>(null)

/** Number of unsaved inline cell edits staged in the result grid. */
const pendingCount = ref(0)
const savingRows = ref(false)
const editingCell = ref(false)

function onEditingChange(editing: boolean) {
  editingCell.value = editing
  emit('pending-change', editing || pendingCount.value > 0)
}

async function confirmDiscardEdits(): Promise<boolean> {
  if (savingRows.value || importingCsv.value) return false
  resultGridRef.value?.clearEdit()
  if (!pendingCount.value) return true
  try {
    await ElMessageBox.confirm(t('db.discardEditsConfirm'), t('db.unsavedChanges'), {
      confirmButtonText: t('db.discardEdits'),
      cancelButtonText: t('common.cancel'),
      type: 'warning',
    })
    resultGridRef.value?.revertAll()
    return true
  } catch {
    return false
  }
}

function onPendingChange(count: number) {
  pendingCount.value = count
  emit('pending-change', editingCell.value || count > 0)
}

/** Persist every staged cell edit via UPDATE ... WHERE original primary keys. */
async function onSaveEdits() {
  resultGridRef.value?.clearEdit()
  const edits = resultGridRef.value?.getPendingEdits() || []
  if (!edits.length || savingRows.value) return
  savingRows.value = true
  emit('operation-busy', true)
  try {
    await DBUpdateRowsAtomic(props.sessionId, props.dbName || '', props.tableName || '', edits.map(ed => ({ set: ed.set, where: ed.where })))
    for (const ed of edits) resultGridRef.value?.markCommittedRow(ed.row)
    error.value = ''
    emit('cellUpdated')
  } catch (e: any) {
    const m = e?.message || String(e)
    // Shown inline in the error area already — no extra toast on top.
    error.value = `${t('db.batchRolledBack')}: ${m}`
  } finally {
    savingRows.value = false
    emit('operation-busy', false)
  }
}

function onUndoEdits() {
  resultGridRef.value?.revertAll()
}

function rowIndexOf(row: Record<string, any>): number {
  const rows = queryResult.value?.rows
  if (!rows?.length) return -1
  const direct = rows.indexOf(row)
  if (direct >= 0) return direct
  const pks = resolvedPrimaryKeys.value
  if (pks.length > 0) {
    const byPk = rows.findIndex(r => pks.every(pk => r?.[pk] === row?.[pk]))
    if (byPk >= 0) return byPk
  }
  const cols = queryResult.value?.columns?.map(c => c.name) || Object.keys(row)
  return rows.findIndex(r => cols.every(c => r?.[c] === row?.[c]))
}

async function startEditRowByRow(row: Record<string, any>) {
  if (!(await confirmDiscardEdits())) return
  const idx = rowIndexOf(row)
  if (idx < 0) {
    error.value = t('db.noPrimaryKey')
    return
  }
  startEditRow(idx)
}

async function onDeleteRowByRow(row: Record<string, any>) {
  const idx = rowIndexOf(row)
  if (idx < 0) {
    error.value = t('db.noPrimaryKey')
    return
  }
  await onDeleteRow(idx)
}

/** 右键「删除选中行」：批量删除选区覆盖的行。二次确认提示行数，逐行
 *  按主键删除，全部成功后一次性从结果集中移除。 */
async function onDeleteRows(rows: Record<string, any>[]) {
  const pks = resolvedPrimaryKeys.value
  if (!rows.length) return
  if (!props.tableName || !pks.length) {
    error.value = t('db.noPrimaryKey')
    return
  }
  try {
    await ElMessageBox.confirm(t('db.deleteRowsConfirm', { count: rows.length }), t('common.confirm'), {
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
      type: 'warning',
    })
  } catch {
    return
  }
  if (!(await confirmDiscardEdits())) return

  const allRows = queryResult.value!.rows
  const targets: number[] = []
  for (const row of rows) {
    const idx = rowIndexOf(row)
    if (idx >= 0) targets.push(idx)
  }
  const failed = new Set<number>()
  for (const idx of targets) {
    const row = allRows[idx]
    const where: Record<string, any> = {}
    for (const pk of pks) {
      where[pk] = row[pk] ?? null
    }
    try {
      await DBDeleteRow(props.sessionId, props.dbName || '', props.tableName, where)
    } catch (e: any) {
      failed.add(idx)
      error.value = e?.toString?.() || 'Failed to delete row'
    }
  }
  if (targets.length) {
    const deleted = new Set(targets.filter(i => !failed.has(i)))
    queryResult.value = {
      ...queryResult.value!,
      rows: allRows.filter((_, i) => !deleted.has(i))
    }
    emit('cellUpdated')
  }
  if (!failed.size) error.value = ''
}

// ?? Resize splitter ??

const rootRef = ref<HTMLElement | null>(null)
// Collapsed shows only the toolbar so the result grid gets the height; on
// narrow screens (phone or small window) start collapsed. All platforms
// get the toggle button.
const editorCollapsed = ref(isNarrowScreen.value)
const topHeight = ref(isNarrowScreen.value ? 90 : 130)
const localState = useLocalStateStore()
void localState.init().then(() => {
  // Restore the height the user dragged it to (0 = old config, default).
  const saved = localState.state.dbConsoleEditorHeight
  if (saved > 0) topHeight.value = Math.max(60, saved)
})
let resizeStartY = 0
let resizeStartHeight = 0

function onResizeStart(e: MouseEvent) {
  // Block the mousedown default action so the drag cannot promote into a text
  // selection / native drag (see AISidebar.onResizeStart for the full story).
  e.preventDefault()
  resizeStartY = e.clientY
  resizeStartHeight = topHeight.value
  document.addEventListener('mousemove', onResizeMove)
  document.addEventListener('mouseup', onResizeEnd)
}

function onResizeMove(e: MouseEvent) {
  const dy = e.clientY - resizeStartY
  const el = rootRef.value
  const maxTop = el ? el.clientHeight - 100 : 600
  topHeight.value = Math.max(60, Math.min(maxTop, resizeStartHeight + dy))
}

function onResizeEnd() {
  document.removeEventListener('mousemove', onResizeMove)
  document.removeEventListener('mouseup', onResizeEnd)
  // Remember the dragged height for the next console — one write per
  // completed drag, serialized by the store's save queue.
  void localState.update({ dbConsoleEditorHeight: Math.round(topHeight.value) })
}

async function onDeleteRow(rowIndex: number) {
  const pks = resolvedPrimaryKeys.value
  if (rowIndex < 0 || !props.tableName || !pks.length) return

  try {
    await ElMessageBox.confirm(t('db.deleteRowConfirm'), t('common.confirm'), {
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
      type: 'warning',
    })
  } catch {
    return
  }

  if (!(await confirmDiscardEdits())) return

  const row = queryResult.value!.rows[rowIndex]
  const where: Record<string, any> = {}
  for (const pk of pks) {
    where[pk] = row[pk] ?? null
  }

  try {
    await DBDeleteRow(props.sessionId, props.dbName || '', props.tableName, where)
    queryResult.value = {
      ...queryResult.value!,
      rows: queryResult.value!.rows.filter((_, i) => i !== rowIndex)
    }
    error.value = ''
    emit('cellUpdated')
  } catch (e: any) {
    error.value = e?.message || String(e)
  }
}

const insertingRow = ref(false)
const insertValues = ref<Record<string, string>>({})
const insertNulls = ref<Record<string, boolean>>({})
const insertAutoIncrement = ref<Record<string, boolean>>({})
const insertExpression = ref<Record<string, boolean>>({})
const insertColumns = ref<string[]>([])

async function startInsertRow() {
  if (!(await confirmDiscardEdits())) return false
  let cols: ColumnInfo[]
  try {
    const schema = await GetTableSchema(props.sessionId, props.dbName || '', props.tableName || '')
    cols = schema.columns
  } catch {
    cols = queryResult.value!.columns.map(c => ({ name: c.name, type: c.type, nullable: true, defaultVal: '', defaultType: 'none', isPrimary: false, collation: '', comment: '', onUpdate: false }))
  }
  insertColumns.value = cols.map(c => c.name)
  insertNulls.value = {}
  insertAutoIncrement.value = {}
  insertExpression.value = {}
  insertValues.value = {}
  for (const col of cols) {
    if (col.defaultType === 'auto') {
      insertAutoIncrement.value[col.name] = true
      insertNulls.value[col.name] = false
      insertValues.value[col.name] = ''
    } else {
      const isNullDefault = col.defaultType === 'null' || (col.nullable && col.defaultType === 'none')
      insertNulls.value[col.name] = isNullDefault
      const rawDefault = col.defaultType === 'value' ? (col.defaultVal ?? '') : ''
      insertValues.value[col.name] = rawDefault === "''" ? '' : defaultInputValue(rawDefault)
      insertExpression.value[col.name] = rawDefault !== '' && isExpressionDefault(rawDefault)
    }
  }
  editingRow.value = false
  insertingRow.value = true
  return true
}

async function onInsertConfirm() {
  if (!props.tableName) return

  const includedCols = insertColumns.value.filter(c => {
    if (insertAutoIncrement.value[c]) return false
    // Server-side expression defaults (CURRENT_TIMESTAMP, SYSDATE, getdate()…)
    // cannot be sent as bound values — omit them untouched so the server
    // default applies; include only when the user typed a value or set NULL.
    if (insertExpression.value[c]) {
      return (insertValues.value[c] ?? '') !== '' || insertNulls.value[c]
    }
    return true
  })
  const values: Record<string, any> = {}
  for (const col of includedCols) {
    values[col] = insertNulls.value[col] ? null : (insertValues.value[col] ?? '')
  }

  try {
    await DBInsertRow(props.sessionId, props.dbName || '', props.tableName, values)
    error.value = ''
    insertingRow.value = false
    emit('cellUpdated')
    await onExecute()
  } catch (e: any) {
    error.value = e?.message || String(e)
  }
}

function onInsertCancel() {
  insertingRow.value = false
}

function getColumnType(colName: string): string {
  return props.tableColumns?.find(c => c.name === colName)?.type ?? ''
}

function isColumnPrimary(colName: string): boolean {
  return props.tableColumns?.find(c => c.name === colName)?.isPrimary ?? false
}

function isColumnAuto(colName: string): boolean {
  if (props.tableColumns) {
    const col = props.tableColumns.find(c => c.name === colName)
    if (col) return col.defaultType === 'auto'
  }
  return insertAutoIncrement.value[colName] === true
}

function getColumnNullable(colName: string): boolean {
  return props.tableColumns?.find(c => c.name === colName)?.nullable ?? true
}

function getColumnPlaceholder(colName: string): string {
  const val = props.tableColumns?.find(c => c.name === colName)?.defaultVal ?? ''
  return val === "''" ? '' : val
}

// Providers report defaults in raw dictionary form. A quoted literal (plus an
// optional PG ::cast suffix, e.g. 'pending'::character varying) unwraps to the
// plain value; expression defaults (CURRENT_TIMESTAMP, SYSDATE, getdate()…)
// cannot be bound as text and are handled via insertExpression instead.
function defaultInputValue(def: string): string {
  const m = /^'(.*)'\s*(::[A-Za-z0-9_ ()]+)?$/.exec(def.trim())
  if (m) return m[1]
  return def.trim()
}

function isExpressionDefault(def: string): boolean {
  const d = def.trim()
  if (!d) return false
  if (/^[A-Za-z_][A-Za-z0-9_]*\(.*\)$/.test(d)) return true // function call
  return /^(CURRENT_(DATE|TIME|TIMESTAMP)|SYSDATE|SYSTIMESTAMP|UTC_TIMESTAMP|SQLSRV_)/i.test(d)
}

const editingRow = ref(false)
const editingRowIndex = ref(-1)
const editRowValues = ref<Record<string, string>>({})
const editNulls = ref<Record<string, boolean>>({})
const editRowColumns = ref<string[]>([])

function startEditRow(rowIndex: number) {
  if (rowIndex < 0 || !queryResult.value) return
  editingRowIndex.value = rowIndex
  const row = queryResult.value.rows[rowIndex]
  if (!row) return
  editRowColumns.value = queryResult.value.columns.map(c => c.name)
  editRowValues.value = {}
  editNulls.value = {}
  for (const col of editRowColumns.value) {
    if (row[col] === null) {
      editRowValues.value[col] = ''
      editNulls.value[col] = true
    } else {
      editRowValues.value[col] = String(row[col] ?? '')
      editNulls.value[col] = false
    }
  }
  insertingRow.value = false
  editingRow.value = true
}

async function onEditRowConfirm() {
  if (!props.tableName) return
  const pks = resolvedPrimaryKeys.value
  if (!pks.length) {
    error.value = t('db.noPrimaryKey')
    return
  }
  if (editingRowIndex.value < 0) return

  const row = queryResult.value!.rows[editingRowIndex.value]
  const set: Record<string, any> = {}
  for (const col of editRowColumns.value) {
    if (editNulls.value[col]) {
      if (row[col] !== null) set[col] = null
    } else {
      const newVal = editRowValues.value[col] ?? ''
      const oldVal = String(row[col] ?? '')
      if (newVal !== oldVal) set[col] = newVal
    }
  }
  if (Object.keys(set).length === 0) {
    editingRow.value = false
    return
  }

  const where: Record<string, any> = {}
  for (const pk of pks) {
    where[pk] = row[pk] ?? null
  }

  try {
    await DBUpdateRow(props.sessionId, props.dbName || '', props.tableName, set, where)
    const idx = editingRowIndex.value
    const updatedRow = { ...queryResult.value!.rows[idx] }
    for (const col of editRowColumns.value) {
      updatedRow[col] = editNulls.value[col] ? null : editRowValues.value[col]
    }
    queryResult.value = {
      ...queryResult.value!,
      rows: queryResult.value!.rows.map((r, i) => i === idx ? updatedRow : r)
    }
    error.value = ''
    editingRow.value = false
    emit('cellUpdated')
  } catch (e: any) {
    error.value = e?.message || String(e)
  }
}

function onEditRowCancel() {
  editingRow.value = false
}
</script>

<style scoped>
.db-query-editor {
  height: 100%;
  width: 100%;
  min-width: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  position: relative;
}
.loading-overlay {
  position: absolute;
  inset: 0;
  background: var(--scrim);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 10;
}
.loading-box {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 0.75rem;
}
.spinner {
  width: 1.75rem;
  height: 1.75rem;
  border: 0.1875rem solid var(--border-subtle);
  border-top-color: var(--accent);
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}
@keyframes spin {
  to { transform: rotate(360deg); }
}
.loading-text {
  font-family: var(--font-ui);
  font-size: 0.8125rem;
  color: var(--text-primary);
}
.editor-top {
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  padding: 0.5rem 0.5rem 0;
  min-height: 0;
  min-width: 0;
  width: 100%;
  overflow: hidden;
}
.editor-toolbar {
  display: flex;
  gap: 0.375rem;
  margin-bottom: 0.375rem;
  align-items: center;
  flex-shrink: 0;
}
.readonly-badge {
  font-size: 0.75rem;
  color: var(--warning);
  border: 1px solid currentColor;
  border-radius: 3px;
  padding: 0.125rem 0.375rem;
  margin-left: 0.25rem;
  user-select: none;
}
.console-db-select {
  margin-left: auto;
  width: 11rem;
}
.sql-editor-wrap {
  position: relative;
  flex: 1 1 auto;
  min-height: 0;
  min-width: 0;
  width: 100%;
  align-self: stretch;
  overflow: hidden;
}
.nl-input-wrap {
  flex: 1;
  min-width: 0;
  position: relative;
  display: flex;
}
.nl-input {
  flex: 1;
  width: 100%;
  box-sizing: border-box;
  min-width: 0;
  padding: 0.25rem 0.5rem;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-base);
  color: var(--text-primary);
  font-family: var(--font-ui);
  font-size: 0.8125rem;
  outline: none;
}
.nl-input.has-clear { padding-right: 1.6rem; }
.nl-clear-btn,
.result-filter-clear {
  position: absolute;
  top: 50%;
  right: 0.3rem;
  transform: translateY(-50%);
}
.nl-input:focus { border-color: var(--accent); }
.nl-input::placeholder { color: var(--text-muted); }
.ai-pulse { animation: fade-pulse 1.2s ease-in-out infinite; }
@keyframes fade-pulse {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.3; }
}
.history-panel {
  max-height: 8.75rem;
  overflow: auto;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-base);
  margin-bottom: 0.375rem;
  flex-shrink: 0;
}
.history-empty {
  padding: 0.5rem 0.625rem;
  font-size: 0.75rem;
  color: var(--text-muted);
}
.history-item {
  display: flex;
  flex-direction: column;
  gap: 0.125rem;
  width: 100%;
  text-align: left;
  padding: 0.375rem 0.625rem;
  border: none;
  border-bottom: 1px solid var(--border-subtle);
  background: transparent;
  color: var(--text-primary);
  font-family: var(--font-mono);
  font-size: 0.75rem;
}
.history-item:hover { background: var(--bg-hover); }
.history-sql {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.history-meta {
  font-family: var(--font-ui);
  font-size: 0.6875rem;
  color: var(--text-muted);
}
.history-err { color: var(--error); }
.editor-resizer {
  /* Hover accent floats over the editor's bottom edge (negative margin)
     so it takes no layout height when idle - matches the tree resizers. */
  height: 0.25rem;
  margin-top: -0.25rem;
  position: relative;
  z-index: 1;
  cursor: row-resize;
  background: transparent;
  flex-shrink: 0;
}
.editor-bottom {
  flex: 1;
  padding: 0 0.5rem 0.5rem;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  min-height: 0;
}
.error-msg {
  color: var(--error);
  padding: 0.5rem;
  background: var(--error-subtle);
  border-radius: var(--radius-sm);
  margin-bottom: 0.5rem;
  user-select: text;
  font-family: var(--font-mono);
  font-size: 0.8125rem;
  flex-shrink: 0;
  /* Long provider errors must not push the result grid off screen. */
  max-height: 5.5rem;
  display: flex;
  align-items: flex-start;
  gap: 0.375rem;
}

.error-msg-text {
  flex: 1;
  min-width: 0;
  overflow-y: auto;
}

.error-msg-close {
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 1.25rem;
  height: 1.25rem;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--error);
  cursor: pointer;
  border-radius: var(--radius-sm);
}

.error-msg-close:hover {
  background: var(--error-subtle);
  filter: brightness(1.2);
}
.result-info {
  padding: 0.25rem 0;
  font-family: var(--font-ui);
  font-size: 0.8125rem;
  color: var(--text-secondary);
  flex-shrink: 0;
}
.script-result {
  padding: 0.375rem 0.5rem;
  margin-bottom: 0.5rem;
  border-radius: var(--radius-sm);
  background: var(--bg-elevated);
  font-family: var(--font-ui);
  font-size: 0.8125rem;
  color: var(--text-secondary);
  flex-shrink: 0;
}
.script-result.has-error {
  background: var(--error-subtle);
  color: var(--error);
}
.script-ok { color: var(--text-primary); }
.script-affected { margin-left: 0.75rem; }
.script-error-head { font-weight: 600; }
.script-error-detail { margin-top: 0.25rem; font-family: var(--font-mono); font-size: 0.75rem; word-break: break-word; }
.script-error-sql {
  margin: 0.25rem 0 0;
  padding: 0.375rem;
  background: var(--bg-base);
  border-radius: var(--radius-sm);
  font-family: var(--font-mono);
  font-size: 0.75rem;
  color: var(--text-primary);
  white-space: pre-wrap;
  word-break: break-word;
  max-height: 10rem;
  overflow: auto;
}
.result-duration { color: var(--text-muted); }
/* Result tabs of a multi-statement run: same underline-tab look as the table
   doc's data / structure / DDL sub-tabs (DBTabContent). */
.result-tabs {
  display: flex;
  align-items: center;
  gap: 0.25rem;
  min-height: 2rem;
  flex-shrink: 0;
  overflow-x: auto;
  scrollbar-width: none;
  border-bottom: 1px solid var(--border-subtle);
}
.result-tabs::-webkit-scrollbar { display: none; }
.result-tab {
  flex: 0 1 auto;
  min-width: 0;
  max-width: 22rem;
  padding: 0.375rem 0.75rem;
  border: none;
  background: none;
  color: var(--text-secondary);
  font-family: var(--font-ui);
  font-size: 0.8125rem;
  border-bottom: 0.125rem solid transparent;
  transition: all 0.15s ease;
}
.result-tab-label {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.result-tab:hover { color: var(--text-primary); background: var(--bg-hover); }
.result-tab.active { color: var(--text-primary); border-bottom-color: var(--accent); }
.result-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.5rem;
  padding: 0.25rem 0;
  flex-shrink: 0;
}
.result-filter-wrap {
  position: relative;
  width: 12.5rem;
  flex-shrink: 0;
}
.result-filter {
  width: 100%;
  box-sizing: border-box;
  padding: 0.1875rem 0.5rem;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-base);
  color: var(--text-primary);
  font-size: 0.75rem;
  outline: none;
}
.result-filter.has-clear { padding-right: 1.5rem; }
.result-filter:focus { border-color: var(--accent); }
.result-toolbar-right {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  align-items: center;
  gap: 0.375rem;
  margin-left: auto;
  min-width: 0;
}
.result-toolbar-right .danger { color: var(--error); }
.export-all-busy { opacity: 0.45; pointer-events: none; }
.db-export-status {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding: 0.25rem 0.5rem;
  margin-bottom: 0.25rem;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-elevated);
  font-size: 0.75rem;
  color: var(--text-secondary);
  flex-shrink: 0;
}
.db-export-status.is-done { color: var(--accent); }
.db-export-status.is-error { color: var(--error); }
.db-export-status-text {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.db-export-dismiss {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0.125rem;
  border: none;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
  flex-shrink: 0;
}
.db-export-dismiss:hover { color: var(--text-primary); background: var(--bg-hover); }
/* DataGrip-style WHERE / ORDER BY inputs for the table-data tab (replaces
   the free-form SQL editor there): both on one row, each with a column
   suggestion popup (see DbClauseInput). */
.browse-clause-editor {
  flex-shrink: 0;
  padding: 0.5rem 0.75rem;
  display: flex;
  flex-direction: row;
  align-items: center;
  gap: 1rem;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}
.clause-run-btn { flex: none; }
/* 列列表弹窗（Show Columns）：已隐藏的列名划线，类型/备注弱化显示。 */
.db-column-list {
  max-height: 26rem;
  overflow: auto;
  display: flex;
  flex-direction: column;
  gap: 1px;
}
.db-column-item {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding: 0.25rem 0.35rem;
  border-radius: var(--radius-sm);
  cursor: pointer;
  font-size: 0.78rem;
}
.db-column-item:hover { background: var(--hover-bg, rgba(127, 127, 127, 0.12)); }
.db-column-item.hidden .db-column-item-name {
  text-decoration: line-through;
  color: var(--text-muted);
}
.db-column-item-name {
  min-width: 8rem;
  font-family: var(--font-mono, monospace);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.db-column-item-type {
  flex: none;
  color: var(--text-muted);
  font-size: 0.72rem;
}
.db-column-item-note {
  flex: 1;
  min-width: 0;
  color: var(--text-secondary);
  font-size: 0.72rem;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.browse-controls {
  max-height: 15rem;
  overflow: auto;
  flex-shrink: 0;
  padding: 0.5rem;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-elevated);
}
.browse-rule-title { font-size: 0.75rem; font-weight: 600; margin: 0.375rem 0; }
.browse-rule { display: flex; gap: 0.375rem; align-items: center; margin-bottom: 0.375rem; }
.browse-select, .browse-value {
  min-width: 0;
  padding: 0.25rem 0.375rem;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-base);
  color: var(--text-primary);
  font-size: 0.75rem;
}
.browse-select { flex: 0 1 10rem; }
.browse-value { flex: 1; }
span.browse-value { border: 0; background: none; }
.browse-actions { display: flex; flex-wrap: wrap; gap: 0.375rem; }
/* Clear button sits right next to the apply button, pushed away from add-sort. */
.browse-actions .btn-default { margin-left: auto; }
.csv-path, .csv-hint { font-size: 0.75rem; color: var(--text-secondary); overflow-wrap: anywhere; }
.csv-error { color: var(--error); font-size: 0.75rem; overflow-wrap: anywhere; }
.csv-mapping { max-height: 18rem; overflow: auto; border: 1px solid var(--border-subtle); border-radius: var(--radius-sm); }
.csv-mapping-row {
  display: grid;
  grid-template-columns: minmax(5rem, 1fr) minmax(5rem, 1fr) minmax(8rem, 1fr);
  gap: 0.5rem;
  align-items: center;
  padding: 0.375rem;
  border-bottom: 1px solid var(--border-subtle);
  font-size: 0.75rem;
}
.csv-mapping-row > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.csv-mapping-row .browse-select { width: 100%; }
.csv-sample { max-height: 12rem; overflow: auto; border: 1px solid var(--border-subtle); border-radius: var(--radius-sm); }
.csv-sample table { border-collapse: collapse; font-size: 0.75rem; min-width: 100%; }
.csv-sample th, .csv-sample td { border: 1px solid var(--border-subtle); padding: 0.25rem 0.5rem; text-align: left; white-space: nowrap; }
.csv-sample th { background: var(--bg-elevated); }
.result-grid { flex: 1; overflow: hidden; display: flex; flex-direction: column; min-height: 0; }
.result-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem;
  padding: 0.25rem 0;
  flex-shrink: 0;
}
.result-count {
  font-family: var(--font-ui);
  font-size: 0.75rem;
  color: var(--text-secondary);
  white-space: nowrap;
}
.result-truncated {
  color: var(--warning);
  margin-left: 0.5rem;
}
.save-bar {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding: 0.375rem 0;
  flex-shrink: 0;
}
.save-hint {
  color: var(--text-secondary);
  font-size: 0.75rem;
  margin-right: auto;
}
.insert-row-form {
  border: 1px solid var(--accent);
  border-radius: var(--radius-sm);
  padding: 0.5rem;
  margin-top: 0.25rem;
  flex-shrink: 0;
  overflow: auto;
  max-height: 40%;
}
.row-form {
  /* One shared grid so every row's column tracks resolve together: the
     max-content toggle column (NULL / auto-increment / empty spacer) gets a
     single uniform width across all rows instead of per-row sizes. */
  display: grid;
  /* Name/type shrink toward their min when the dialog narrows (small screens
     force the dialog to 100vw - 1rem); the value input keeps a usable floor
     (minmax(10rem, 1fr)) and the NULL toggle takes only its content width
     instead of a fixed 6.75rem. */
  grid-template-columns: minmax(4rem, 10rem) minmax(2.5rem, 5.625rem) minmax(10rem, 1fr) max-content;
  gap: 0 0.625rem;
  max-height: 60vh;
  /* Both axes: below ~440px viewports the track mins stop shrinking, so let
     the form scroll horizontally instead of clipping. */
  overflow: auto;
}
.row-form-row {
  /* Each row spans the shared tracks via subgrid, so cells stay aligned and
     rows without a toggle still reserve the same column width. */
  grid-column: 1 / -1;
  display: grid;
  grid-template-columns: subgrid;
  align-items: center;
  padding: 0.3125rem 0;
  border-bottom: 1px solid var(--border-subtle);
}
.row-form-row:last-child { border-bottom: none; }
.field-name {
  font-family: var(--font-ui);
  font-size: 0.75rem;
  font-weight: 600;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.field-type {
  font-family: var(--font-ui);
  font-size: 0.625rem;
  color: var(--text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.field-toggle {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 0.25rem;
  font-size: 0.625rem;
  color: var(--text-muted);
  white-space: nowrap;
}
.field-toggle input { margin: 0; }
.field-input {
  width: 100%;
  box-sizing: border-box;
  padding: 0.25rem 0.5rem;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  font-family: var(--font-ui);
  font-size: 0.8125rem;
  background: var(--bg-base);
  color: var(--text-primary);
}
.field-input:disabled {
  background: var(--bg-elevated);
  color: var(--text-muted);
  cursor: not-allowed;
}
</style>

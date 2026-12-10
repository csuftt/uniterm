<script setup lang="ts">
// SQL generator (DataGrip style): renders CREATE statements for a table — or
// every table of a database/schema when tableName is empty — with options for
// schema qualification and IF NOT EXISTS / OR REPLACE.
import { ref, watch } from 'vue'
import { GenerateDDL } from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'
import { highlightSql } from '../utils/sqlHighlight'

const props = defineProps<{
  visible: boolean
  sessionId: string
  dbName: string
  tableName?: string
}>()

const emit = defineEmits<{ 'update:visible': [visible: boolean] }>()

const { t } = useI18n()
// Checkbox instead of DataGrip's tri-state select: ticked = qualify every
// object, unticked = bare names.
const useSchemaPrefix = ref(false)
const ifNotExists = ref(false)
const orReplace = ref(false)
const sqlText = ref('')
const loading = ref(false)
const error = ref('')

async function generate() {
  if (!props.sessionId) return
  loading.value = true
  error.value = ''
  try {
    sqlText.value = await GenerateDDL(props.sessionId, props.dbName, props.tableName || '', {
      schemaPrefix: useSchemaPrefix.value ? 'always' : 'never',
      ifNotExists: ifNotExists.value,
      orReplace: orReplace.value,
    })
  } catch (e: any) {
    error.value = e?.message || String(e)
    sqlText.value = ''
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.visible, props.sessionId, props.dbName, props.tableName],
  () => { if (props.visible) void generate() },
  { immediate: true },
)
watch([useSchemaPrefix, ifNotExists, orReplace], () => {
  if (props.visible) void generate()
})

async function onCopy() {
  if (!sqlText.value) return
  try {
    await navigator.clipboard.writeText(sqlText.value)
    msg.success(t('common.copied'))
  } catch { /* clipboard unavailable */ }
}
</script>

<template>
  <el-dialog
    :model-value="visible"
    :title="t('db.sqlGenerator')"
    width="64rem"
    append-to-body
    destroy-on-close
    class="sqlgen-dialog"
    @update:model-value="(v: boolean) => emit('update:visible', v)"
  >
    <div class="sqlgen-layout">
      <div class="sqlgen-options">
        <label class="sqlgen-check">
          <input v-model="useSchemaPrefix" type="checkbox" />
          <span>{{ t('db.schemaQualify') }}</span>
        </label>
        <label class="sqlgen-check">
          <input v-model="ifNotExists" type="checkbox" />
          <span>{{ t('db.useIfNotExists') }}</span>
        </label>
        <label class="sqlgen-check">
          <input v-model="orReplace" type="checkbox" />
          <span>{{ t('db.useOrReplace') }}</span>
        </label>
        <p class="sqlgen-hint">{{ t('db.orReplaceViewsOnly') }}</p>
        <p class="sqlgen-hint">{{ tableName ? t('db.sqlGenTableHint') : t('db.sqlGenDatabaseHint') }}</p>
      </div>
      <div class="sqlgen-preview">
        <div v-if="error" class="sqlgen-error">{{ error }}</div>
        <pre v-else-if="sqlText" class="sqlgen-sql" :class="{ 'sqlgen-wrap': !sqlText.includes('\n') }"><code v-html="highlightSql(sqlText)" /></pre>
        <div v-else class="sqlgen-empty">{{ loading ? t('db.loading') : t('db.noData') }}</div>
      </div>
    </div>
    <template #footer>
      <button class="btn btn-default btn-sm" :disabled="!sqlText" @click="onCopy">{{ t('db.copyScript') }}</button>
      <button class="btn btn-primary btn-sm" @click="emit('update:visible', false)">{{ t('common.close') }}</button>
    </template>
  </el-dialog>
</template>

<style scoped>
.sqlgen-layout {
  display: flex;
  gap: 1rem;
  height: 30rem;
}
.sqlgen-options {
  flex: 0 0 13.5rem;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 0.65rem;
}
.sqlgen-row-col {
  display: flex;
  flex-direction: column;
  gap: 0.3rem;
}
.sqlgen-label {
  font-size: 0.78rem;
  color: var(--text-secondary);
}
.sqlgen-check {
  display: flex;
  align-items: flex-start;
  gap: 0.4rem;
  font-size: 0.78rem;
  line-height: 1.35;
  color: var(--text-primary);
  cursor: pointer;
}
.sqlgen-check input {
  flex: none;
  margin-top: 0.1rem;
}
.sqlgen-hint {
  margin-top: auto;
  font-size: 0.72rem;
  color: var(--text-muted);
  line-height: 1.4;
}
.sqlgen-preview {
  flex: 1;
  min-width: 0;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-base);
  overflow: auto;
}
.sqlgen-sql {
  margin: 0;
  padding: 0.6rem 0.75rem;
  font-family: var(--font-mono, monospace);
  font-size: 0.78rem;
  line-height: 1.5;
  color: var(--text-primary);
  white-space: pre;
}
/* Token colors come from the global .sql-* rules in style.css (theme-aware). */
/* Free selection: text must be selectable and the caret visible. */
.sqlgen-sql {
  user-select: text;
  cursor: text;
}
/* Single-line statements (one-row views) soft-wrap; multi-line table DDL
   keeps its own formatting untouched. */
.sqlgen-sql.sqlgen-wrap {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.sqlgen-error {
  padding: 0.75rem;
  color: var(--error);
  font-size: 0.78rem;
  white-space: pre-wrap;
}
.sqlgen-empty {
  padding: 0.75rem;
  color: var(--text-muted);
  font-size: 0.78rem;
}
</style>
<script setup lang="ts">
// One database-connection icon: the vendor's own mark when we ship one,
// otherwise a coloured letter badge, otherwise the classic lucide icon of the
// connection type. Used by the sidebar tree, favorites/recent lists, the
// start page cards and the tab strip.
import { computed } from 'vue'
import { connectionTypeIcon } from '../../utils/connectionTypes'
import { dbVendorBadge, dbVendorSvg } from '../../utils/dbIcons'

const props = withDefaults(defineProps<{
  dbType?: string
  type?: string
  size?: string | number
}>(), {
  size: '1em',
})

const dim = computed(() => (typeof props.size === 'number' ? `${props.size}px` : props.size))
const svg = computed(() => dbVendorSvg(props.dbType, props.type))
const badge = computed(() => dbVendorBadge(props.dbType, props.type))
const fallback = computed(() => connectionTypeIcon({ type: props.type || '' } as any))
const badgeFontSize = computed(() => `calc(${dim.value} * 0.42)`)
</script>

<template>
  <span
    v-if="svg"
    class="db-type-icon db-type-svg"
    :style="{ width: dim, height: dim }"
    :title="dbType || type"
    v-html="svg"
  />
  <span
    v-else-if="badge"
    class="db-type-icon db-type-badge"
    :style="{ width: dim, height: dim, background: badge.color, fontSize: badgeFontSize }"
    :title="dbType || type"
  >{{ badge.text }}</span>
  <component :is="fallback" v-else :size="props.size" />
</template>

<style scoped>
.db-type-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: none;
}

.db-type-svg :deep(svg) {
  width: 100%;
  height: 100%;
  display: block;
}

.db-type-badge {
  border-radius: 3px;
  color: #fff;
  font-weight: 700;
  letter-spacing: -0.02em;
  line-height: 1;
  font-family: var(--font-mono, ui-monospace, monospace);
  user-select: none;
}
</style>
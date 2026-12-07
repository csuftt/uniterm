<template>
  <span class="hl-text"><template v-for="(part, i) in parts" :key="i"><mark v-if="part.match" class="hl-mark">{{ part.text }}</mark><template v-else>{{ part.text }}</template></template></span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { splitHighlight } from '../utils/highlightText'

const props = defineProps<{
  text: string
  query: string
}>()

const parts = computed(() => splitHighlight(props.text, props.query))
</script>

<style scoped>
.hl-mark {
  padding: 0 1px;
  border-radius: 2px;
  /* Yellow works on both the dark and light UI themes; black text keeps the
     matched run readable instead of dimming it against the highlight. */
  background: #ffd54f;
  color: #1a1a1a;
}
</style>
import { defineStore } from 'pinia'
import { ref } from 'vue'
import { Events } from '@wailsio/runtime'

// One completed write by the AI's management tools (backend/ai/mgmt). The
// summary is built in the Go process and never carries a credential.
export interface ManageChange {
  time: string
  tool: string
  summary: string
  target?: string
}

const MAX_CHANGES = 200

// What the AI changed in uniTerm's own configuration during this app run,
// shown in the management tab. Newest first; not persisted.
export const useManageStore = defineStore('manage', () => {
  const changes = ref<ManageChange[]>([])

  Events.On('mgmt:changed', (ev) => {
    const change = ev.data as ManageChange | null
    if (!change || typeof change.summary !== 'string') return
    changes.value.unshift(change)
    if (changes.value.length > MAX_CHANGES) changes.value.length = MAX_CHANGES
  })

  function clear() {
    changes.value = []
  }

  return { changes, clear }
})

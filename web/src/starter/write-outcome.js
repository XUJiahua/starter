import { computed, ref } from 'vue'

// Both kinds of uncertain writes pause mutations. Only a batch needs
// cross-page browsing to check the submitted records.
export function useWriteOutcome() {
  const pending = ref(null)
  return {
    outcomeUnknown: computed(() => pending.value !== null),
    singleUnknown: computed(() => pending.value === 'single'),
    pauseSingle: () => { pending.value = 'single' },
    pauseBatch: () => { pending.value = 'batch' },
    clearOutcome: () => { pending.value = null }
  }
}

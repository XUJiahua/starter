<template>
  <details v-if="value" :key="value" class="account-reference" @click.stop>
    <summary>{{ t('identity.common.accountRef', { code: shortReference(value, peers) }) }}</summary>
    <EntityId :value="value" :copy-label="t('identity.common.copyAccountId')" />
  </details>
</template>

<script setup>
import EntityId from '../EntityId.vue'
import { shortReference } from '@/starter/identifiers'
import { t } from '@/starter/locale'

defineProps({
  value: { type: String, required: true },
  peers: { type: Array, default: () => [] }
})
</script>

<style scoped>
.account-reference { min-inline-size: 0; overflow-wrap: anywhere; }
summary {
  cursor: pointer; width: fit-content; min-block-size: max(44px, var(--starter-control-height)); align-content: center;
  color: var(--starter-accent); font-size: var(--starter-font-support);
}
summary:hover { text-decoration: underline; }
</style>

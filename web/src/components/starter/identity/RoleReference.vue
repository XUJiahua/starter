<template>
  <component :is="summary ? 'details' : 'div'" :key="role.id" class="role-reference">
    <summary v-if="summary">{{ summary }}</summary>
    <EntityId :value="role.name" :copy-label="t('identity.account.copyRole')" />
    <EntityId :value="role.id" :copy-label="t('identity.common.copyRoleId')" />
  </component>
</template>

<script setup>
import EntityId from '../EntityId.vue'
import { t } from '@/starter/locale'

defineProps({
  role: { type: Object, required: true },
  summary: { type: String, default: '' }
})
</script>

<style scoped>
.role-reference { container-type: inline-size; min-inline-size: 0; overflow-wrap: anywhere; }
summary { width: fit-content; max-width: 100%; min-block-size: max(44px, var(--starter-control-height)); align-content: center; color: var(--starter-accent); cursor: pointer; }
</style>

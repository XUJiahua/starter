<template>
  <select class="starter-native-field" :aria-label="sortLabel('status')" :value="crud.filterValues.value.status" :disabled="crud.busy.value" @change="crud.workspace.filter('status', $event.target.value)">
    <option value="">{{ t('workspace.allStatuses') }}</option>
    <option v-for="status in crud.workspace.options.filterOptions.status" :key="status" :value="status" :title="statusLabel({ status })">{{ statusLabel({ status }, true) }}</option>
  </select>
  <div class="starter-urgency" role="group" :aria-label="sortLabel('urgent')">
    <button type="button" v-for="value in crud.workspace.options.filterOptions.urgent" :key="value"
      :aria-pressed="crud.filterValues.value.urgent === value" :disabled="crud.busy.value"
      @click="crud.workspace.filter('urgent', crud.filterValues.value.urgent === value ? '' : value)">
      {{ t(value === 'true' ? 'workspace.onlyUrgent' : 'workspace.notUrgent') }}
    </button>
  </div>
</template>
<script setup>
import { t } from '@/starter/locale'
defineProps({ crud: { type: Object, required: true }, sortLabel: { type: Function, required: true }, statusLabel: { type: Function, required: true } })
</script>

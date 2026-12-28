<template>
  <div class="identity-role-choice">
    <label>
      <input v-model="selected" type="checkbox" :value="role.id" :disabled="disabled" :aria-describedby="note ? descriptionId : undefined">
      <span :id="nameId">{{ roleLabel(role, roles) }}</span>
    </label>
    <small v-if="note" :id="descriptionId">{{ note }}</small>
    <!-- Inspecting the exact name must never toggle the grant. -->
    <template v-if="opaque">
      <button type="button" class="role-inspect" :aria-expanded="expanded" :aria-controls="detailsId" :aria-describedby="nameId" @click="expanded = !expanded">
        {{ t('identity.common.roleOriginal') }}<el-icon aria-hidden="true"><ArrowDown /></el-icon>
      </button>
      <div v-show="expanded" :id="detailsId" class="role-data">
        <EntityId :value="role.name" :copy-label="t('identity.account.copyRole')" />
        <EntityId :value="role.id" :copy-label="t('identity.common.copyRoleId')" />
      </div>
    </template>
  </div>
</template>

<script setup>
import { computed, ref, useId } from 'vue'
import { ArrowDown } from '@element-plus/icons-vue'
import EntityId from '../EntityId.vue'
import { hasRoleReference } from '@/starter/identifiers'
import { roleContext, roleLabel } from '@/starter/identity'
import { t } from '@/starter/locale'

const selected = defineModel({ type: Array, required: true })
const props = defineProps({
  role: { type: Object, required: true },
  roles: { type: Array, required: true },
  disabled: Boolean,
  locked: { type: String, default: '' },
  paused: { type: String, default: '' }
})
const nameId = useId(), descriptionId = useId(), detailsId = useId()
const expanded = ref(false)
const opaque = computed(() => hasRoleReference(props.role.name))
const note = computed(() => [opaque.value && roleContext(props.role), props.locked, props.paused].filter(Boolean).join(' · '))
</script>

<style scoped>
.identity-role-choice {
  display: grid; grid-template-columns: minmax(0, 1fr) fit-content(42%); column-gap: var(--starter-space-sm);
  align-items: center; padding-block: var(--starter-space-xs); overflow-wrap: anywhere;
}
.identity-role-choice + .identity-role-choice { border-block-start: 1px solid var(--starter-border); }
label { display: flex; align-items: center; gap: var(--starter-row-padding); }
input { flex-shrink: 0; inline-size: 1.125rem; block-size: 1.125rem; margin: 0; }
small { grid-column: 1 / -1; padding-inline-start: calc(1.125rem + var(--starter-row-padding)); color: var(--starter-muted); }
label, .role-inspect { min-block-size: max(44px, var(--starter-control-height)); cursor: pointer; }
.role-inspect {
  grid-area: 1 / 2; display: flex; align-items: center; gap: var(--starter-space-xs);
  font: inherit; font-size: var(--starter-font-support); color: var(--starter-accent);
  border: 0; padding: 0; background: none; overflow-wrap: anywhere;
}
.role-inspect[aria-expanded=true] .el-icon { transform: rotate(180deg); }
.role-data { grid-column: 1 / -1; container-type: inline-size; min-inline-size: 0; margin-block-start: var(--starter-space); }
</style>

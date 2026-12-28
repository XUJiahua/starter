<!-- Tenant-scoped owner display from the server: a name, a neutral placeholder, or "former member". -->
<template><span class="starter-owner" :data-former="owner?.former || undefined"><span v-if="avatar && owner?.name" aria-hidden="true" class="starter-owner-avatar">{{ [...owner.name][0] }}</span>{{ text }}</span></template>
<script setup>
import { computed } from 'vue'
import { t } from '@/starter/locale'
const props = defineProps({ owner: { type: Object, default: null }, avatar: Boolean })
const text = computed(() => !props.owner ? t('common.notProvided') : props.owner.former ? t('owner.former') : props.owner.name || t('owner.unnamed'))
</script>
<style scoped>
.starter-owner { display: block; }
.starter-owner[data-former] { color: var(--starter-muted); }
.starter-owner-avatar { display: inline-grid; place-items: center; inline-size: 2rem; aspect-ratio: 1; border-radius: 50%; background: color-mix(in srgb, var(--starter-accent) 17%, var(--starter-surface)); color: var(--starter-text); font-size: .85rem; font-weight: 600; text-transform: uppercase; margin-inline-end: .625rem; }
</style>

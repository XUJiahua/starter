<template>
  <div class="tunnel-field">
    <label :for="id">{{ t('tunnel.slug.label') }}</label>
    <el-input :id="id" v-model="slug" name="slug" maxlength="46" autocomplete="off" :placeholder="t('tunnel.slug.placeholder')" :aria-describedby="id + '-help'" />
    <small :id="id + '-help'">{{ t('tunnel.slug.help') }} <code>{{ (slug.trim() || t('tunnel.slug.prefix')) + '-' + t('tunnel.slug.unique') + '.' + suffix }}</code></small>
  </div>
</template>
<script setup>
import { useId } from 'vue'
import { t } from '@/starter/locale'
defineProps({ suffix: { type: String, required: true } })
const slug = defineModel({ type: String, required: true })
const id = useId()
</script>

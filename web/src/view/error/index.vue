<template>
  <StarterEntry class="application-not-found" :title="t('shell.notFound')" :description="t('shell.checkAddress')">
    <router-link class="el-button el-button--primary" to="/starter">{{ t('shell.return') }}</router-link>
  </StarterEntry>
</template>
<script setup>
import StarterEntry from '@/components/starter/StarterEntry.vue'
import { t } from '@/starter/locale'
</script>

<template>
  <div
    id="app"
    class="bg-gray-50 text-slate-700 !dark:text-slate-500 dark:bg-slate-800"
  >
    <el-config-provider :locale="elementLocale" :size="appStore.config.global_size">
      <router-view />
    </el-config-provider>
  </div>
</template>

<script setup>
  import { computed, watchEffect } from 'vue'
  import { useRoute } from 'vue-router'
  import { routeTitle } from '@/starter/page-title'
  import { applicationTitle } from '@/starter/branding'
  const route = useRoute()
  watchEffect(() => { document.title = applicationTitle(routeTitle(route)) })
  import { locale } from '@/starter/locale'
  import en from 'element-plus/dist/locale/en.mjs'
  const elementLocale = computed(() => locale.value === 'en-US' ? en : zhCn)
  import zhCn from 'element-plus/dist/locale/zh-cn.mjs'
  import { useAppStore } from '@/pinia'

  const appStore = useAppStore()
  defineOptions({
    name: 'App'
  })
</script>
<style lang="scss">
  @use '@/style/starter-application.scss';
  // 引入初始化样式
  #app {
    height: 100dvh;
    overflow: hidden;
    font-weight: 400 !important;
  }

  .el-button {
    font-weight: 400 !important;
  }
</style>

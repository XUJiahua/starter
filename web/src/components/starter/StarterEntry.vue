<template>
  <StarterViewport>
    <div class="starter-application starter-entry" v-bind="$attrs">
      <header class="starter-login-header">
        <div class="starter-login-brand"><ApplicationBrand /></div>
        <ToolsDisclosure :label="t('shell.tools')">
          <div class="starter-login-tools">
            <LanguagePicker />
            <IconAction :icon="appStore.isDark ? Sunny : Moon" :label="appStore.isDark ? t('shell.light') : t('shell.dark')" @click="appStore.toggleTheme(!appStore.isDark)" />
            <AboutLicense />
          </div>
        </ToolsDisclosure>
      </header>
      <main class="starter-entry-main">
        <div class="starter-entry-body">
          <div class="starter-entry-art" aria-hidden="true"><WorkspaceArtwork /></div>
          <div class="starter-entry-panel">
            <h1>{{ title }}</h1>
            <p v-if="description" class="starter-login-description">{{ description }}</p>
            <slot />
          </div>
        </div>
      </main>
    </div>
  </StarterViewport>
</template>
<script setup>
import { Sunny, Moon } from '@element-plus/icons-vue'
import { useAppStore } from '@/pinia'
import { t } from '@/starter/locale'
import ApplicationBrand from './ApplicationBrand.vue'
import StarterViewport from './StarterViewport.vue'
import WorkspaceArtwork from './WorkspaceArtwork.vue'
import ToolsDisclosure from './ToolsDisclosure.vue'
import LanguagePicker from './LanguagePicker.vue'
import AboutLicense from './AboutLicense.vue'
import IconAction from './IconAction.vue'

defineOptions({ inheritAttrs: false })
defineProps({ title: { type: String, required: true }, description: String })
const appStore = useAppStore()
</script>
<style scoped lang="scss">
.starter-entry {
  min-block-size: 100%;
  display: flex;
  flex-direction: column;
  background: radial-gradient(ellipse at 12% 88%, var(--starter-tint), transparent 64%), var(--starter-page);
}
.starter-login-header, .starter-login-brand, .starter-login-tools { display: flex; flex-wrap: wrap; align-items: center; gap: var(--starter-space); min-inline-size: 0; }
.starter-login-header { padding: var(--starter-space-lg) clamp(var(--starter-space-md), 4vw, 4rem); justify-content: space-between; }
.starter-login-header .starter-tools-disclosure { margin-inline-start: auto; }
.starter-login-brand { font-weight: 700; font-size: var(--starter-font-brand); max-inline-size: 100%; }
.starter-login-tools :deep(.starter-language) { display: flex; align-items: center; flex-wrap: wrap; gap: var(--starter-row-padding); }
.starter-login-tools :deep(.starter-language select) { inline-size: auto; }
.starter-entry-main { display: grid; place-items: center; grid-template-columns: minmax(0, 1fr); flex: 1; padding: var(--starter-space-md) var(--starter-gutter) clamp(var(--starter-space-2xl), 10vh, 7rem); }
.starter-entry-body {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  align-items: stretch;
  inline-size: min(100%, 63rem);
  background: var(--starter-surface);
  border: 1px solid var(--starter-border);
  border-radius: calc(var(--starter-radius) * 2);
  box-shadow: var(--starter-elevation);
}
.starter-entry-art {
  display: grid;
  place-items: center;
  margin: var(--starter-space-sm);
  border-radius: var(--starter-radius);
  background:
    radial-gradient(ellipse at 84% 25%, color-mix(in srgb, var(--starter-surface) 90%, transparent), transparent 58%),
    linear-gradient(140deg, var(--starter-tint), color-mix(in srgb, var(--starter-action) 24%, var(--starter-surface)));
}
.starter-entry-panel { min-inline-size: 0; padding: clamp(var(--starter-space-2xl), 5vw, 4.25rem); align-self: center; overflow-wrap: anywhere; }
h1 { font-size: var(--starter-font-entry); line-height: 1.35; font-weight: 700; margin: 0 0 var(--starter-space-xl); }
h1:has(+ p) { margin-block-end: var(--starter-space); }
.starter-login-description { color: var(--starter-muted); margin: 0 0 var(--starter-space-2xl); }
@media (max-width: 50rem), (forced-colors: active) {
  .starter-login-header { padding: var(--starter-card-gap) var(--starter-gutter); }
  .starter-login-brand { font-size: var(--starter-font-section); }
  .starter-entry-main { padding-block: var(--starter-space-md) 3rem; }
  .starter-entry-body { grid-template-columns: minmax(0, 1fr); max-inline-size: 30rem; }
  .starter-entry-art { display: none; }
  .starter-entry-panel { padding: clamp(var(--starter-card-inset), 6vw, var(--starter-space-2xl)); }
  .starter-login-description { margin-block-end: var(--starter-space-lg); }
}
@media (max-width: 50rem) and (min-height: 40rem) and (forced-colors: none) {
  .starter-entry-art { display: flex; justify-content: center; block-size: clamp(6.5rem, 16vh, 9rem); margin-block-end: 0; }
  .starter-entry-art .starter-artwork { height: 100%; }
}
</style>

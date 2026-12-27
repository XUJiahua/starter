<template>
  <section class="starter-page">
    <header class="starter-page-header">
      <div class="starter-page-intro"><h1>{{ title }}</h1><slot name="title-suffix" /><p v-if="description">{{ description }}</p></div>
      <div v-if="$slots.actions" class="starter-page-actions"><slot name="actions" /></div>
    </header>
    <Feedback v-if="notice" kind="success" :message="notice" />
    <div v-if="$slots.filters" class="starter-page-filters"><slot name="filters" /></div>
    <slot />
  </section>
</template>
<script setup>
import Feedback from './Feedback.vue'
defineProps({ title: { type: String, required: true }, description: { type: String, default: '' }, notice: { type: String, default: '' } })
</script>

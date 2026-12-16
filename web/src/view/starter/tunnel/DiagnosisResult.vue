<template>
  <div>
    <p role="status"><strong>{{ result.title }}</strong><br>{{ conclusion }}</p>
    <details>
      <summary>诊断详情与标识</summary>
      <p>诊断：{{ result.code }} / {{ result.stage }}</p>
      <dl><dt>应用标识</dt><dd><EntityId :value="result.applicationId" /></dd>
        <dt>关联标识</dt><dd><EntityId :value="result.requestId" /></dd></dl>
    </details>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import EntityId from '@/components/starter/EntityId.vue'

const props = defineProps({ result: { type: Object, required: true } })
const conclusion = computed(() => {
  if (props.result.reachable) return '本次诊断时目标可达。请另行检查业务健康。'
  if (props.result.online === false) return '设备离线。请先在主机恢复 Agent 连接。'
  return '本次未确认目标可达。请在 Agent 主机核对目标地址、访问规则和服务响应。'
})
</script>

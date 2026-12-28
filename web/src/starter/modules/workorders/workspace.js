import { defineAsyncComponent, h } from 'vue'
import { statusCommands } from '@/api/starter/workorder-batch'
import { t } from '@/starter/locale'
import { maxStatusItems, previewStatus, planStatus, applyStatus } from './status'

// Extend the installed module without changing the generated source or
// granting any of these actions to other generated modules.
export default {
  sharedLayout: true,
  searchField: 'title',
  transferFields: ['title', 'status', 'priority', 'urgent'],
  singular: 'workspace.workOrder',
  mark: 'ticket',
  hideListMark: true,
  filters: defineAsyncComponent(() => import('./Filters.vue')),
  directoryCells: {
    priority: ({ row }) => h('span', { class: 'starter-priority' }, t('workspace.priority') + ' ' + row.priority),
    urgent: ({ row }) => row.urgent
      ? h('span', { class: 'starter-urgent' }, t('workspace.urgent'))
      : h('span', { class: 'starter-visually-hidden' }, t('common.no'))
  },
  statusChange: {
    limit: maxStatusItems,
    preview: args => previewStatus({ ...args, ...statusCommands(args.request) }),
    plan: planStatus,
    apply: args => applyStatus({ ...args, ...statusCommands(args.request) }),
    // Native selects cannot wrap. Keep the full label in the confirmation list.
    label: (row, compact, columns) => compact && row.status === 'open'
      ? t('workspace.openStatus')
      : columns.find(column => column.key === 'status').value(row)
  }
}

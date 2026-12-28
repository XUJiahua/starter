<template>
  <PageContainer v-if="me" class="account-page" :title="t('identity.account.title')">
    <header class="account-overview">
      <span class="account-avatar" aria-hidden="true">{{ initial }}</span>
      <div>
        <h2>{{ me.account.displayName || t('identity.common.noDisplayName') }}</h2>
        <div class="account-info">
          <span v-if="me.account.email" translate="no">{{ me.account.email }}</span>
          <span v-else>{{ t('identity.common.email') }} · {{ t('identity.common.notProvided') }}</span>
          <StatusBadge v-if="me.account.email && me.account.emailUnverified" :label="t('identity.common.unverified')" tone="warning" />
          <span class="account-method">
            <el-icon aria-hidden="true"><Monitor /></el-icon>
            {{ t(me.authentication === 'oidc' ? 'identity.account.viaExternal' : 'identity.account.viaLocal') }}
          </span>
        </div>
      </div>
    </header>

    <section class="account-group" aria-labelledby="account-security">
      <h2 id="account-security"><el-icon aria-hidden="true"><Lock /></el-icon>{{ t('identity.account.logins') }}</h2>
      <AccountSecurity :me="me" />
    </section>

    <section class="account-group" aria-labelledby="account-spaces">
      <h2 id="account-spaces"><el-icon aria-hidden="true"><OfficeBuilding /></el-icon>{{ t('identity.account.spaces') }}</h2>
      <AccountRow v-for="space in spaces" :key="space.key" :label="space.label" :more="t('identity.account.roleDetail')" wide>
        <template #badges>
          <span v-if="space.current" class="account-current">{{ t('identity.account.currentSpace') }}</span>
          <StatusBadge v-if="space.member && !space.member.memberEnabled" :label="t('identity.accounts.memberDisabled')" tone="danger" />
          <StatusBadge v-if="space.member && !space.member.tenantEnabled" :label="t('identity.accounts.tenantDisabled')" tone="danger" />
          <StatusBadge v-if="space.member?.platformAppointed" :label="t('identity.accounts.appointed')" />
        </template>
        <span v-if="space.names.length">{{ t(space.member ? 'identity.account.roles' : 'identity.account.platformRoles', { names: roleSummary(space.names) }) }}</span>
        <span v-else>{{ t('identity.account.noRoles') }}</span>
        <template #detail>
          <template v-if="space.names.length">
            <p>{{ t('identity.account.roleNames') }}</p>
            <EntityId v-for="name in space.names" :key="name" :value="name" :copy-label="t('identity.account.copyRole')" />
          </template>
          <p>{{ t('identity.account.tenantsSummary') }}</p>
        </template>
      </AccountRow>
      <p v-if="!me.tenantRoles?.length" class="account-empty">{{ t('identity.account.notMember') }}</p>
    </section>

    <section class="account-group" aria-labelledby="account-profile">
      <h2 id="account-profile"><el-icon aria-hidden="true"><User /></el-icon>{{ t('identity.account.profile') }}</h2>
      <AccountRow :label="t('identity.common.username')">
        <span translate="no">{{ me.username || t('identity.common.noLocalLogin') }}</span>
      </AccountRow>
      <AccountRow :label="t('identity.account.profileSource')" :more="t('identity.account.profileNote')">
        {{ t(me.identities.length ? 'identity.account.sourceExternal' : 'identity.account.sourceLocal') }}
        <template #detail><p>{{ t('identity.account.basicSummary') }}</p></template>
      </AccountRow>
      <EntityId class="account-id" :value="me.account.id" :label="t('identity.common.accountId')" :copy-label="t('identity.account.copyId')" />
    </section>
  </PageContainer>
</template>

<script setup>
import { computed } from 'vue'
import { Lock, Monitor, OfficeBuilding, User } from '@element-plus/icons-vue'
import PageContainer from '@/components/starter/PageContainer.vue'
import StatusBadge from '@/components/starter/StatusBadge.vue'
import EntityId from '@/components/starter/EntityId.vue'
import AccountRow from '@/components/starter/identity/AccountRow.vue'
import AccountSecurity from '@/components/starter/identity/AccountSecurity.vue'
import { t } from '@/starter/locale'
import { platformRoleLabel } from '@/starter/identity'
import { application } from '@/starter/context'

const me = computed(() => application.context)
const initial = computed(() => Array.from(me.value.account.displayName?.trim() || me.value.username || '?')[0].toUpperCase())
const spaces = computed(() => {
  const items = (me.value.tenantRoles || []).map(member => ({
    key: 'tenant-' + member.tenantId,
    label: member.displayName || member.tenantId,
    current: member.tenantId === application.tenant,
    names: member.roleNames || [],
    member
  }))
  if (me.value.platformRoles?.length) items.push({
    key: 'platform', label: t('identity.common.platformSpace'),
    current: !application.tenant && me.value.capabilities.spaces.some(space => space.kind === 'platform'),
    names: me.value.platformRoles.map(platformRoleLabel)
  })
  return items.sort((a, b) => Number(b.current) - Number(a.current))
})

// A long name is still the role's real name. Only shorten its preview.
function roleSummary(names) {
  return names.map(name => {
    const chars = Array.from(name)
    return chars.length > 24 ? chars.slice(0, 12).join('') + '…' + chars.slice(-6).join('') : name
  }).join(t('identity.common.listSeparator'))
}
</script>

<style scoped lang="scss">
.account-page {
  --starter-field-label: 21.5%;
  container-type: inline-size;
  max-inline-size: 66rem;
  margin-inline: auto;
  padding-block: var(--starter-page-inset) var(--starter-space-xl);
  font-size: var(--starter-control-font);
  overflow-wrap: anywhere;
}
.account-page :deep(.starter-page-header h1) { font-size: var(--starter-font-page); }
.account-overview, .account-info, .account-method, .account-group h2 { display: flex; align-items: center; }
.account-overview { gap: var(--starter-space-md); }
.account-overview > div { min-inline-size: 0; }
.account-avatar {
  flex: none; display: grid; place-items: center;
  inline-size: 4.375rem; aspect-ratio: 1; border-radius: 50%;
  font-size: var(--starter-font-entry); font-weight: 650;
  background: var(--starter-tint); color: var(--starter-accent);
}
.account-overview h2 { font-size: var(--starter-font-name); font-weight: 650; margin: 0 0 var(--starter-space-xs); }
.account-info { flex-wrap: wrap; gap: var(--starter-space-xs) var(--starter-space-md); color: var(--starter-muted); }
.account-method { gap: var(--starter-space); font-size: var(--starter-font-support); }
.account-method .el-icon, .account-current, .account-group h2 .el-icon { color: var(--starter-accent); }
.account-group { margin-block-start: var(--starter-group-gap); }
.account-group h2 {
  gap: var(--starter-space-sm); font-size: var(--starter-font-group); font-weight: 650;
  margin: 0; padding-block-end: var(--starter-space-sm); border-block-end: 1px solid var(--starter-border);
}
.account-group h2 .el-icon { font-size: inherit; }
.account-current { font-weight: 500; font-size: var(--starter-font-caption); }
.account-empty { color: var(--starter-muted); }
.account-id { border-block-start: 1px solid var(--starter-border); padding-block: var(--starter-space); }
@container (max-width: 41rem) {
  .account-overview { gap: var(--starter-space-sm); }
  .account-avatar { inline-size: 3.5rem; font-size: var(--starter-font-name); }
  .account-info { flex-direction: column; align-items: start; }
  .account-group { margin-block-start: var(--starter-space-xl); }
  .account-group h2 { padding-block-end: var(--starter-row-padding); }
  .account-page :deep(.starter-page-header) { margin-block-end: var(--starter-space-md); }
}
@container (max-width: 16rem) {
  .account-avatar { display: none; }
}
</style>

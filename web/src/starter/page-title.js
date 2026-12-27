import { messages } from './locales/messages'
import { locale, t } from './locale'
import { pages } from './modules'
export function pageTitle(page) {
  if (!page) return ''
  if (page.name === 'StarterHome') return t('nav.home')
  if (page.name === 'StarterAccess') return t('nav.access')
  if (page.name === 'StarterCustomerDetail') return t('customers.detail')
  if (page.titles?.[locale.value]) return page.titles[locale.value]
  if (page.module && Object.hasOwn(messages[locale.value], `nav.${page.module}`)) return t(`nav.${page.module}`)
  return page.title || ''
}
export function routeTitle(route) {
  if (route.name === 'Login') return t('common.signIn')
  return pageTitle(pages.find(page => page.name === route.name) || { name: route.name, title: route.meta?.title })
}

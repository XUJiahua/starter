import { pages } from '@/starter/modules'
import { createRouter, createWebHashHistory } from 'vue-router'

const routes = [
  { path: '/change-password', name: 'ChangePassword', component: () => import('@/view/starter/identity/first-password.vue') },
  {
    path: '/starter', component: () => import('@/view/layout/application.vue'), meta: { starterBusiness: true },
    children: [
      { path: '', name: 'StarterHome', component: () => import('@/view/starter/home.vue'), meta: { title: '工作台' } },
      ...pages.map((page) => ({ path: page.path, name: page.name, component: page.component, meta: { title: page.title, view: page.view, module: page.module } })),
      { path: ':unknown(.*)', name: 'StarterNotFound', component: () => import('@/view/starter/home.vue'), meta: { title: '页面不存在' } }
    ]
  },
  {
    path: '/',
    redirect: '/starter'
  },
  {
    path: '/login',
    name: 'Login',
    component: () => import('@/view/login/index.vue')
  },
  {
    path: '/:catchAll(.*)',
    meta: {
      closeTab: true
    },
    component: () => import('@/view/error/index.vue')
  },
]

const router = createRouter({
  history: createWebHashHistory(),
  routes
})

export default router

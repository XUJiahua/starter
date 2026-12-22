import router from '@/router'
import { installApplicationNavigation } from '@/starter/navigation'
import getPageTitle from '@/utils/page'
import Nprogress from 'nprogress'
import 'nprogress/nprogress.css'
Nprogress.configure({ showSpinner: false })
installApplicationNavigation(router)
router.beforeEach((to) => {
  Nprogress.start()
  document.title = getPageTitle(to.meta.title, to)
  return true
})
router.afterEach(() => { Nprogress.done() })
router.onError(() => { Nprogress.remove() })
document.getElementById('starter-loading-box')?.remove()

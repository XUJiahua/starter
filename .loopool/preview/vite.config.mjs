// 仅演示环境使用：允许经演示域名访问 Vite 开发服务。
import base from '../../web/vite.config.js'
export default (args) => {
  const config = base(args)
  config.server = { ...config.server, allowedHosts: true }
  return config
}

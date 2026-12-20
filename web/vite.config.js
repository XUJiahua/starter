import * as path from 'path'
import { readdirSync } from 'node:fs'
import { loadEnv } from 'vite'
import vuePlugin from '@vitejs/plugin-vue'
import vueDevTools from 'vite-plugin-vue-devtools'
import { applicationHead } from './vitePlugin/application/index.mjs'
import { localSvgSprite } from './vitePlugin/staticSvg/index.mjs'
import UnoCSS from '@unocss/vite'
import { releaseCompilerObservation } from '../scripts/runtime-env/vite-diagnostics.mjs'

// Shared application helpers otherwise become many small parallel requests.
// Keep page entry modules lazy and leave vendor dependencies outside this group.
const sharedApplicationModule = (id) => {
  const normalized = id.replaceAll('\\', '/')
  if (normalized.includes('vite/preload-helper') || normalized.includes('plugin-vue:export-helper') || normalized.endsWith('/web/package.json') || normalized.endsWith('/web/application.json')) return true
  const marker = '/web/src/'
  const offset = normalized.lastIndexOf(marker)
  if (offset < 0) return false
  const relative = normalized.slice(offset + marker.length)
  return relative !== 'main.js' && (!relative.startsWith('view/') || relative.startsWith('view/layout/'))
}

const starterFeatures = readdirSync(path.resolve(import.meta.dirname, 'src/view/starter'), { withFileTypes: true })
  .filter(entry => entry.isDirectory()).map(entry => entry.name).sort()

// cssCodeSplit:false is global: keep styles in one group to preserve vendor
// defaults versus application overrides, checked by the differential build test.
const styleModule = id => /\.(?:css|s[ac]ss)(?:$|\?)/.test(id) || /[?&]type=style(?:&|$)/.test(id)

// @see https://cn.vitejs.dev/config/
export default ({ mode }) => {
  const env = loadEnv(mode, process.cwd())

  const alias = {
    '@': path.resolve(import.meta.dirname, './src'),
    vue$: 'vue/dist/vue.runtime.esm-bundler.js'
  }

  const base = '/'
  const root = './'
  const outDir = 'dist'

  const config = {
    base: base, // 编译后js导入的资源路径
    root: root, // index.html文件所在位置
    publicDir: 'public', // 静态资源文件夹
    resolve: {
      alias
    },
    css: {
      preprocessorOptions: {
        scss: {
          api: 'modern-compiler' // or "modern"
        }
      }
    },
    server: {
      // 如果使用docker-compose开发模式，设置为false
      open: false,
      port: Number(env.VITE_CLI_PORT),
      proxy: {
        // 把key的路径代理到target位置
        // detail: https://cli.vuejs.org/config/#devserver-proxy
        [env.VITE_BASE_API]: {
          // 需要代理的路径   例如 '/api'
          target: `${env.VITE_BASE_PATH}:${env.VITE_SERVER_PORT}/`, // 代理到 目标路径
          changeOrigin: true,
          rewrite: (path) =>
            path.replace(new RegExp('^' + env.VITE_BASE_API), '')
        },

      }
    },
    build: {
      manifest: false, // 是否产出manifest.json
      sourcemap: false, // 是否产出sourcemap.json
      outDir: outDir, // 产出目录
      target: 'es2015',
      cssCodeSplit: false,
      rolldownOptions: {
        output: {
          strictExecutionOrder: true,
          codeSplitting: {
            groups: [{
              name: 'vendor',
              // The pinned compiler exposes its shared helpers as virtual IDs.
              test: id => styleModule(id) || /[\\/]node_modules[\\/]/.test(id) || id.startsWith('\0@oxc-project+runtime@'),
              includeDependenciesRecursively: false,
              priority: 30
            }, ...starterFeatures.map(name => ({
              name: 'starter-' + name,
              test: id => id.replaceAll('\\', '/').includes('/web/src/view/starter/' + name + '/'),
              includeDependenciesRecursively: false,
              priority: 20
            })), {
              name: 'starter-shell',
              test: sharedApplicationModule,
              includeDependenciesRecursively: false,
              priority: 10
            }]
          },
          entryFileNames: 'assets/087AC4D233B64EB0[name].[hash].js',
          chunkFileNames: 'assets/087AC4D233B64EB0[name].[hash].js',
          assetFileNames: 'assets/087AC4D233B64EB0[name].[hash].[ext]'
        }
      }
    },
    plugins: [
      env.VITE_POSITION === 'open' &&
      vueDevTools({ launchEditor: env.VITE_EDITOR }),
      vuePlugin(),
      applicationHead(),
      localSvgSprite(),
      UnoCSS(),
      releaseCompilerObservation({ root: path.resolve(import.meta.dirname, '..') })
    ]
  }
  return config
}

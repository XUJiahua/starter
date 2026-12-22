// 统一导入el-icon图标
import * as ElIconModules from '@element-plus/icons-vue'

export const register = (app) => {
  for (const iconName in ElIconModules) {
    app.component(iconName, ElIconModules[iconName])
  }
}

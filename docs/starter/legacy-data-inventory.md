# 固定legacy表的数据归属清单

下表列出旧产品的 33 张表。当前安装以[迁移清单](schema-lineage.md)为准，旧表定义见[历史存档](legacy-schema.md)。共享平台数据不靠添加任意tenant字段变成业务数据；新业务只能走明确的tenant/owner模块。

| 表组 | 数量 | 归属/处理 |
| --- | ---: | --- |
| sys_users、sys_authorities及user/authority/menu/data关联 | 5 | 历史身份与角色，不继承授权。0012 仅在空数据前提下替换旧身份表 |
| sys_apis、sys_ignore_apis、casbin_rule | 3 | 平台策略metadata；不继承为租户权限 |
| sys_base_menus、sys_base_menu_parameters、sys_base_menu_btns、sys_authority_btns | 4 | 平台菜单/按钮；不作为业务授权边界 |
| sys_dictionaries、sys_dictionary_details、sys_params | 3 | 全局平台配置；保持显式管理域 |
| jwt_blacklists、sys_login_logs、sys_operation_records、sys_error | 4 | 平台认证/日志；非tenant业务记录；保留与访问由运维治理 |
| sys_auto_code_histories、sys_auto_code_packages、sys_ai_workflow_sessions | 3 | 开发工具metadata；生产工具关闭，不迁入业务域 |
| sys_export_templates及condition/join | 3 | 旧SQL/Excel模板；生产入口关闭，保留离线审阅 |
| sys_versions、sys_api_tokens | 2 | 旧版本/Token数据；生产HTTP工具关闭，不自动作废旧凭据 |
| exa_file_upload_and_downloads | 1 | 业务附件可显式归属、内容hash与本地快照导入；不按URL猜归属 |
| exa_files、exa_file_chunks、exa_attachment_category | 3 | 旧上传中间件/分类；生产写入口关闭，不把临时切片/全局分类伪装成租户附件 |
| exa_customers | 1 | 显式源hash+tenant/owner计划复制到starter_customers，源不改 |
| gva_announcements_info | 1 | 历史平台公告，旧路由已退役；不向tenant业务开放，不自动转换附件URL |

项目、工单、附件和客户使用独立的 Starter 表，逐次检查成员关系和角色。旧数据仅支持[客户](customers.md)和[附件](attachments.md)的显式映射导入。
平台公告不是多租户公告服务；若应用需要tenant公告，应新建独立契约、数据映射及验收，不能直接复用旧“public”读取。
未在此固定仓库注册的用户生成表/插件不在本次迁移承诺内，必须先做数据清单与显式权限/归属计划。
P3提供可审阅、可回放的迁移工具及fixture证据，不代表真实用户数据已迁移，也不替代实际归属审批。

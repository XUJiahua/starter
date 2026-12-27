# 账号创建与初始化

完整规则见 [身份设计](identity-design.md)。账号以 UUID 识别；用户名只属于本地密码凭据，显示名、邮箱用于展示和搜索，不用于绑定身份。

仅空库首位平台管理员通过离线命令初始化：

```bash
# STARTER_DATABASE_DSN 必须指向一次性开发库或已审批的专用新库。
starterctl install -driver sqlite
read -r -s -p 'Temporary password (12..72 UTF-8 bytes): ' STARTER_INIT_PASSWORD
export STARTER_INIT_PASSWORD
starterctl init -driver sqlite -username firstuser -display-name '平台管理员' -password-env STARTER_INIT_PASSWORD
unset STARTER_INIT_PASSWORD
```

生产使用 pgsql 和 schema owner 执行 install/init，HTTP 使用独立受限 app 账号。初始化不可重复，不能接管已有身份数据。临时密码有效 24 小时，登录后仅可修改密码或退出；修改成功撤销旧会话，须重新登录。初始账号仅有平台权限，没有租户成员或业务权限。

平台 → 账号在线开户、重置临时密码（系统随机生成，仅显示一次）、启停 Starter 访问、分配固定平台角色、解绑外部身份，并显式加入租户。平台 → 租户在线创建租户并选择首位所有者；租户 ID 由系统按显示名生成。预览不预留 ID，重名时提交会追加随机后缀。以创建结果为准，创建后不可改，详情可复制。详见[租户创建接口](../../aiDoc/frontend-backend/starter-contract.md#租户创建)。平台不会隐式进入租户。

local/mixed 下，持 accounts.create、members.read/manage 的租户管理员可内联新建全局本地账号，再按可授范围加入本租户；取消加入或加入失败保留裸账号。oidc 模式人员由 IdP 管理，不提供开户和重置密码；停用仅撤销 Starter 访问，不调用 Keycloak Admin API。

首次外部登录按精确 issuer/sub 默认建裸账号，不创建 Starter 用户名或本地密码。绝不按 email/username 关联已有账号。mixed 自助关联必须由已登录本地账号重新验证密码，并完成外部 state/nonce/PKCE 及原会话确认，没有手填 sub 预绑定入口。

旧 account-check/apply、access-check/apply、grant、seed、bind 与 Manager 命令已退役，旧计划不可用于新 schema。迁移、审计读取和显式业务导入命令保留；业务导入仍须指定 tenant/owner 和证明哈希。

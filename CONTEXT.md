# Starter 身份与授权语言

本地与外部登录共享应用身份；当前模型为账号、租户、成员、角色和分配。
运行规则以 [架构](docs/starter/architecture.md)、[成员](docs/starter/members.md)、
[角色](docs/starter/roles.md) 与 [OIDC](docs/starter/oidc.md) 为准。

## Language

**Principal**：已验证且启用中的本地账号身份，不包含从登录方式推导的应用权限。
_Avoid_: 外部角色、当前角色

**Permission key**：开发定义的稳定业务动作名称，与菜单、URL和角色显示名分开。
_Avoid_: 菜单权限、路径通配授权

**Data range**：某一个permission key允许触及的资源范围；业务键为own或tenant，平台治理键使用platform；没有允许项即none。
_Avoid_: 整个角色的数据范围

**Account**：全局 UUID 账号；用户名属于本地密码凭据，精确 issuer/sub 标识外部身份。显示名和邮箱不用于关联身份或授予权限。
_Avoid_: 用户名就是账号ID、邮箱自动绑定

**Tenant**：以不可变可读 ID 标识的业务空间；平台治理与租户业务授权独立。
_Avoid_: 平台管理员默认进入所有租户

**Membership**：账号与特定租户的关系，包含启停、版本和来源，不含数据范围上限。停用暂停分配，启用重新检查后恢复；移除删除分配。
_Avoid_: 租户管理员角色

**Role**：在同一platform或同一tenant作用域内的一组permission key与各自范围允许项。当前平台内置固定管理员，租户内置所有者并可创建自定义角色。
_Avoid_: 超级身份、活动角色

**Space**：`starter-capabilities/v4` 中的平台或精确租户空间，提供该空间最终 permissions/actions；角色与分配不得跨域混用。
_Avoid_: 当前角色上下文

**Assignment**：将角色分配给平台账号或租户成员的关联；成员分配受启停状态约束，不是登录时切换活动角色。
_Avoid_: 登录会话角色切换

**Governance permission**：执行账号、租户、成员、角色或分配管理所需的明确权限。管理动作通过 requiredKeys 检查；创建、编辑、分配与撤销涉及的完整角色还须在操作者自身逐键范围内，且不能修改自己的分配。
_Avoid_: 持有任意业务权限就能管理或授权

**OIDC identity**：按精确 issuer/sub 关联的外部登录证明；首次登录仅创建裸账号，业务角色另行显式分配。当前不从外部角色映射本地权限。
_Avoid_: OIDC自动管理员

旧行政 profile、Manager、成员 scope 上限、generation 与独立 Grant authority 已退役。
隧道中的设备 generation、认证/健康 profile 和 OIDC 的 profile scope 属于不同概念，不是旧授权模型。


# 应用接入语言

**Application onboarding**：把已有业务应用纳入获批准的访问入口，并完成上线、权限、诊断和日常维护的用户任务。
_Avoid_: 只有代理端口连通就算交付

**Standard public login**：用户浏览器能够直接访问组织公开身份提供方的正常登录场景；应用自身位于内网不改变这一含义。
_Avoid_: 内网应用必然等于浏览器不能访问公网身份提供方

**Restricted-network login**：用户浏览器无法直接访问组织身份提供方的额外网络受限场景，需独立定义可支持边界。
_Avoid_: 所有HTTP内网应用的默认登录前提

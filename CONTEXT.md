# Starter 身份与授权语言

本地与外部登录共享应用身份；操作授权与数据范围、授权委派分别表达。

## Language

**Principal**：已验证且启用中的本地账号身份，不包含从登录方式推导的应用权限。
_Avoid_: 外部角色、当前角色

**Permission key**：开发定义的稳定业务动作名称，与菜单、URL和角色显示名分开。
_Avoid_: 菜单权限、路径通配授权

**Data range**：某一个permission key允许触及的资源范围，为own或tenant；没有允许项即none。
_Avoid_: 整个角色的数据范围

**Membership**：账号与特定租户的关系及业务数据范围上限，不因持有角色自动产生。
_Avoid_: 租户管理员角色

**Role**：在同一platform或同一tenant作用域内的一组permission key与各自范围允许项。
_Avoid_: 超级身份、活动角色

**Administrative role**：显式承载Grant authority的角色；普通permission的持有者不因此成为可委派的管理员。
_Avoid_: 管理permission就是授权资格

**Namespace**：platform全局或一个精确tenant的授权作用域，角色与分配不得跨域混用。
_Avoid_: 当前角色上下文

**Role binding**：将角色分配给本地Principal的作用域内关联。
_Avoid_: 登录会话角色切换

**Grant authority**：可以向谁授予哪些permission key及范围的独立委派资格，不等于本人能执行这些动作。
_Avoid_: 有权限就能授权

**Manager grant**：对指定租户成员关系的显式管理委派，不由普通角色或外部角色推断。
_Avoid_: 业务数据管理员

**External-role mapping**：将指定外部客户端角色映射到本地角色的可选集成规则，区别于OIDC登录与本地角色分配。
_Avoid_: OIDC自动管理员


# 应用接入语言

**Application onboarding**：把已有业务应用纳入获批准的访问入口，并完成上线、权限、诊断和日常维护的用户任务。
_Avoid_: 只有代理端口连通就算交付

**Standard public login**：用户浏览器能够直接访问组织公开身份提供方的正常登录场景；应用自身位于内网不改变这一含义。
_Avoid_: 内网应用必然等于浏览器不能访问公网身份提供方

**Restricted-network login**：用户浏览器无法直接访问组织身份提供方的额外网络受限场景，需独立定义可支持边界。
_Avoid_: 所有HTTP内网应用的默认登录前提

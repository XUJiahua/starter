import { execFileSync } from 'node:child_process'
import { api, git, previous, version } from './policy.mjs'

const firstRelease = `## 首个正式版本

Starter 把 Vue 管理界面嵌入 Go 主服务，适合在自己的基础设施上部署或继续开发企业应用。

- **业务模块**　项目、工单、客户和私有附件，支持按租户、角色和资源所有者控制访问。
- **账号与登录**　支持本地密码、OIDC 及混合登录，平台管理员和租户权限独立管理。
- **边缘隧道**　可选的内网 Agent 主动连接中控，让已授权的用户从统一入口访问内网应用。
- **运维与扩展**　提供离线安装、数据库迁移、审计读取和模块生成工具。发布包内含运行所需的 CLI，生成工具随源码提供。

### 安装提示

首次部署请准备独立 PostgreSQL 数据库，使用同一版本的 \`starterctl\` 离线安装和初始化，再执行 \`runtime-grants.sql\` 授权。无默认管理员或密码。已有旧产品数据库需要单独规划数据导入。`

const groups = [
  ['不兼容变更',/^[\w-]+(?:\([^)]+\))?!:|^breaking\b/i],
  ['安全更新',/^security\b/i], ['新功能',/^(?:feat(?:ure)?|enhancement)\b/i], ['问题修复',/^(?:fix|bug)\b/i],
  ['性能优化',/^perf(?:ormance)?\b/i], ['文档',/^doc(?:s|umentation)?\b/i], ['内部改进',/^refactor\b/i],
  ['工程改进',/^(build|ci|chore|test)\b/i], ['其他改进',/.*/]
]

export function changes(commits, url) {
  const sections = new Map(groups.map(([title]) => [title,[]]))
  for (const {sha,subject,body,pull} of commits) {
    const merge = /^Merge pull request #(\d+)/.exec(subject)
    const number = pull?.number || merge?.[1] || /\(#(\d+)\)$/.exec(subject)?.[1]
    const title = pull?.title || (merge && body.trim().split('\n')[0]) || subject
    const labels = pull?.labels || []
    const group = groups.find(([,re]) => labels.some(label => re.test(label)) || re.test(title))[0]
    const summary = title.replace(/\s*\(#\d+\)$/,'').replace(/^[\w-]+(?:\([^)]+\))?!?:\s*/,'')
      .slice(0,200).replace(/[\x00-\x1f<>@]/g,' ').replace(/[\\`*[\]_]/g,'\\$&')
    const link = number ? `[#${number}](${url}/pull/${number})` : `[${sha.slice(0,8)}](${url}/commit/${sha})`
    sections.get(group).push(`- ${summary} ${link}`)
  }
  return [...sections].filter(([,rows]) => rows.length).map(([heading,rows]) =>
    '### ' + heading + '\n\n' + rows.join('\n')).join('\n\n')
}

// Use only PRs merged into this repository at first-parent commits in the chosen range.
// Inherited upstream history must not be credited to similarly numbered Starter PRs.
export function mergedPulls(manifest, versions) {
  const base = previous(version(manifest.tag),versions)
  const range = (base ? base.tag+'..' : '') + manifest.revision
  const commits = new Set(git('log','--first-parent','--format=%H',range).split('\n'))
  const pulls = []
  for (let page=1; ; page++) {
    const result = api('pulls?state=closed&base=main&per_page=100&page='+page,'--jq',
      '{count:length,merged:[.[] | select(.merged_at!=null) | {sha:.merge_commit_sha,number,title,labels:[.labels[].name],login:.user.login}]}')
    pulls.push(...result.merged.filter(p => commits.has(p.sha)))
    if (result.count < 100) return pulls
  }
}

function since(base, revision, url, pulls) {
  git('merge-base','--is-ancestor',base,revision)
  const range = base + '..' + revision
  const raw = execFileSync('git',['log','--first-parent','-z','--format=%H%x00%s%x00%b',range],{encoding:'utf8'})
  const fields = raw.split('\0'), commits = []
  const byCommit = new Map(pulls.map(p => [p.sha,p]))
  for (let i=0; i<fields.length-1; i+=3) commits.push({sha:fields[i],subject:fields[i+1],body:fields[i+2],pull:byCommit.get(fields[i])})
  const migrations = git('diff','--name-only',range,'--','server/internal/starter/migrate/sql')
  const grants = git('diff','--name-only',range,'--','deploy/starter/runtime-grants.sql')
  const upgrade = migrations || grants ? '\n\n### 升级提示\n\n数据库迁移或运行授权有变动。先备份并安排维护窗口，再按生产手册离线迁移、重新授权并部署。' : ''
  const log = changes(commits,url)
  return '## 版本变更\n\n' + (log.length > 30000 ? '本次变更较多，请查看下方完整对比。' : log || '沿用上一个版本的源码。')
    + upgrade + `\n\n[完整对比](${url}/compare/${base}...${revision})`
}

export function notes(manifest, versions, repo, pulls=[]) {
  const {tag,revision,images,ciRun,releaseRun} = manifest
  const url = 'https://github.com/'+repo
  const base = previous(version(tag),versions)
  const summary = base ? since(base.tag,revision,url,pulls) : firstRelease.replace('首个正式版本',tag.includes('-')?'首个预发布版本':'首个正式版本')
  const authors = [...new Set(pulls.map(p => p.login).filter(name => name && /^[a-zA-Z0-9-]+$/.test(name)))]
  const credits = authors.length ? '\n\n感谢贡献者 ' + authors.sort().map(name => '['+name+'](https://github.com/'+name+')').join('、') + '。' : ''
  return `${summary}${credits}

## 下载与校验

按 Linux 主机架构选择 \`amd64\` 或 \`arm64\`，下载对应的归档和 \`checksums.txt\`，在下载目录运行下列命令。

\`\`\`bash
sha256sum --check --ignore-missing checksums.txt
\`\`\`

- \`starter_${tag.slice(1)}_linux_<arch>.tar.gz\` 包含内嵌前端的主服务、管理工具、边缘 Agent、授权 SQL 和部署说明。
- \`starter_${tag.slice(1)}_linux_<arch>_images.tar.gz\` 包含同批主服务与 Agent 镜像，可用 \`docker load -i 文件名\` 离线导入。导入后使用 \`starter:${tag}-<arch>\` 和 \`starteredge:${tag}-<arch>\`。
- \`release-manifest.json\` 记录两个架构的构建 ID、归档校验值和镜像摘要。

## 多架构镜像

\`\`\`bash
${images.map(image => 'docker pull '+image.name+':'+tag).join('\n')}
\`\`\`

若未获得 GHCR 读取权限，可直接使用本页的离线镜像包。

[部署与升级](${url}/blob/${tag}/docs/starter/production-delivery.md) · [源码 ${revision.slice(0,8)}](${url}/tree/${revision}) · [完整 CI](${url}/actions/runs/${ciRun}) · [发布记录](${url}/actions/runs/${releaseRun})
`
}

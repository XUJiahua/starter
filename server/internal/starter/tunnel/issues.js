// Reviewed example adapter. All private links come from this document.
const panel = document.querySelector('[data-upload]')
if (panel) {
  const output = panel.querySelector('output')
  const file = panel.querySelector('input[type=file]')
  const link = name => {
    const url = new URL(panel.dataset[name], location.origin)
    if (url.origin !== location.origin || url.protocol !== 'https:') throw new Error('origin')
    return url
  }
  // Open both native streams only on request. A single reply on each
  // connection is enough to verify the selected deployment. Never reconnect
  // on error or keep a background connection after leaving the page.
  const check = document.querySelector('[data-check]')
  const status = document.querySelector('#connection')
  check.addEventListener('click', async () => {
    check.disabled = true
    status.textContent = '正在检查…'
    const controller = new AbortController()
    const stop = () => controller.abort()
    const timeout = setTimeout(stop, 5000)
    window.addEventListener('pagehide', stop, { once: true })
    let socket, events
    try {
      const ws = link('ws')
      ws.protocol = 'wss:'
      socket = new WebSocket(ws)
      events = new EventSource(link('events'))
      const first = (stream, expected) => new Promise((resolve, reject) => {
        const failed = () => reject(new Error('stream unavailable'))
        stream.onmessage = event => event.data === expected ? resolve() : failed()
        stream.onerror = failed
        stream.onclose = failed
        controller.signal.addEventListener('abort', failed, { once: true })
      })
      socket.onopen = () => socket.send('确认')
      const [rows] = await Promise.all([
        fetch(link('api'), { redirect: 'error', signal: controller.signal }).then(response => {
          if (!response.ok) throw new Error('list unavailable')
          return response.json()
        }),
        first(socket, check.dataset.check + ' · 确认'),
        first(events, check.dataset.check)
      ])
      if (!Array.isArray(rows)) throw new Error('list unavailable')
      status.textContent = check.dataset.check + '连接正常，共 ' + rows.length + ' 项。'
    } catch {
      status.textContent = '无法确认连接，请从控制台检查站点状态后重新打开。'
    } finally {
      clearTimeout(timeout)
      window.removeEventListener('pagehide', stop)
      controller.abort()
      socket?.close()
      events?.close()
      check.disabled = false
    }
  })
  panel.querySelector('button')?.addEventListener('click', async event => {
    if (!file.files.length) {
      output.textContent = '请先选择文件。'
      file.focus()
      return
    }
    const button = event.currentTarget
    button.disabled = true
    output.textContent = '正在上传…'
    try {
      const result = await fetch(link('upload'), {
        method: 'POST', body: file.files[0], redirect: 'error',
        headers: { 'X-Issues-CSRF': document.querySelector('[name=csrf]').value }
      })
      if (!result.ok) throw new Error('upload')
      const receipt = await result.json()
      output.textContent = '上传完成，共 ' + receipt.bytes + ' 字节。'
      file.value = ''
    } catch {
      output.textContent = '未能确认结果，请下载当前附件核对后再操作。'
    } finally {
      button.disabled = false
    }
  })
}

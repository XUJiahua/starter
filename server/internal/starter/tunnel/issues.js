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

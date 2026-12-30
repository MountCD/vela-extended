const form = document.querySelector('#bulk')
const toolbar = document.querySelector('main > .toolbar:has(+ #bulk)')
const picker = toolbar?.querySelector('[data-upload]')
const limit = Number(form?.dataset.maxBytes)
const queue = []
let running = 0
let paused = false
let reconnecting = false
let uploadForm = form
const signedOut = 'Your session has ended. Sign in again, then retry.'
let panel
let summary
let dirty = false
let refreshing = false
function confirmLeave(event) {
  event.preventDefault()
  event.returnValue = true
}

async function fetchPage() {
  const response = await fetch(location.pathname + location.search, { credentials: 'same-origin' })
  if (!response.ok) throw new Error()
  return { html: new DOMParser().parseFromString(await response.text(), 'text/html'), response }
}

const canRefresh = () => document.dispatchEvent(new CustomEvent('vela:before-list-refresh', { cancelable: true }))
async function refresh() {
  if (refreshing || !dirty || !canRefresh()) return
  refreshing = true
  dirty = false
  try {
    const { html, response } = await fetchPage()
    const selector = 'main > .entries, main > .empty'
    const list = html.querySelector(selector)
    const current = document.querySelector(selector)
    if (!list || !current) throw new Error()
    if (running || queue.length || dirty || !canRefresh()) {
      dirty = true
      return
    }
    if (response.redirected && !panel.querySelector('div:not([data-success]), p:not([role=status])')) return location.replace(response.url)
    const { scrollX, scrollY } = window
    const fresh = html.getElementById('bulk')
    if (fresh?.dataset.directory === form.dataset.directory && fresh.elements.csrf?.value === uploadForm.elements.csrf.value)
      form.elements.csrf.value = fresh.elements.csrf.value
    // An empty folder can have both a parent row and an empty notice.
    const notice = list.matches('.entries') && list.nextElementSibling?.matches('.empty') && list.nextElementSibling
    if (current.matches('.entries') && current.nextElementSibling?.matches('.empty')) current.nextElementSibling.remove()
    current.replaceWith(list)
    if (notice) list.after(notice)
    window.scrollTo(scrollX, scrollY)
    document.dispatchEvent(new CustomEvent('vela:list'))
    panel.querySelector('a')?.remove()
  } catch {
    const link = panel.querySelector('a') ?? panel.appendChild(document.createElement('a'))
    link.href = location.href
    link.textContent = 'Refresh list'
  } finally {
    refreshing = false
    if (!running && !queue.length && dirty) refresh()
  }
}
function formatSize(bytes) {
  if (bytes < 1024) return bytes + ' B'
  for (const unit of ['KiB', 'MiB', 'GiB', 'TiB', 'PiB', 'EiB']) {
    bytes /= 1024
    if (bytes < 1024 || unit === 'EiB') return bytes.toFixed(1) + ' ' + unit
  }
}
function showPanel() {
  panel = document.createElement('section')
  panel.className = 'upload'
  panel.appendChild(document.createElement('h2')).textContent = 'Uploads'
  summary = document.createElement('p')
  summary.setAttribute('role', 'status')
  panel.append(summary)
  toolbar.after(panel)
}
const active = state => state === 'uploading' || state === 'saving'
function transition(item, state, text) {
  const previous = item.state
  if (active(previous) && !active(state)) running--
  if (!active(previous) && active(state)) running++
  item.state = state
  item.row.toggleAttribute('data-success', state === 'done')
  if (!previous) {
    const name = document.createElement('span')
    name.textContent = item.path
    item.progress.max = 100
    item.progress.setAttribute('aria-label', item.path)
    item.row.append(name, item.progress, item.message)
    panel.append(item.row)
  }
  if (state === 'waiting') item.progress.value = 0
  if (state === 'uploading') item.progress.value = Number.parseInt(text, 10)
  if (state === 'saving' || state === 'done') item.progress.value = 100
  item.message.textContent = text
  const cancel = state === 'waiting' || state === 'uploading'
  const retry = state === 'canceled' || (state === 'failed' && !item.final)
  if (!cancel && !retry) item.button.remove()
  else if (!item.button.parentNode) item.row.append(item.button)
  item.button.textContent = cancel ? 'Cancel' : 'Retry'
  item.button.setAttribute('aria-label', item.button.textContent + ' ' + item.file.name)
  if (state === 'done' || state === 'failed' || state === 'canceled') {
    dirty = true
    summary.textContent = item.path + ': ' + text
    startNext()
  }
}
function startNext() {
  while (!paused && running < 3 && queue.length) start(queue.shift())
  if (running || queue.length) return
  window.removeEventListener('beforeunload', confirmLeave)
  refresh()
}

function finish(item, request, requestForm) {
  const result = request.response?.results?.[0]
  if (request.status === 401 && request.response?.error?.code === 'signed_out') {
    if (requestForm === uploadForm) paused = true
    transition(item, 'failed', signedOut)
  } else if (request.status === 200 && result?.success === true) {
    transition(item, 'done', 'Uploaded')
  } else if (request.status === 200 && result?.code === 'exists') {
    transition(item, 'failed', 'A file with this name already exists.')
  } else if ((request.status === 200 || request.status === 413 && result?.code === 'too_large') &&
      result?.code && typeof result.error === 'string') {
    item.final = result.code === 'invalid_name' || result.code === 'too_large'
    transition(item, 'failed', result.error)
  } else {
    transition(item, 'failed', 'The upload failed. Try again.')
  }
}

function start(item) {
  const request = new XMLHttpRequest()
  const requestForm = uploadForm
  item.request = request
  transition(item, 'uploading', '0%')
  request.open('POST', '/_vela/upload')
  request.responseType = 'json'
  request.setRequestHeader('Accept', 'application/json')
  request.setRequestHeader('X-Vela-CSRF', requestForm.elements.csrf.value)
  request.upload.onprogress = event => {
    if (item.state !== 'uploading' || !event.lengthComputable) return
    const percent = Math.floor(event.loaded * 100 / event.total)
    if (percent === 100) transition(item, 'saving', 'Saving')
    else transition(item, 'uploading', percent + '%')
  }
  request.upload.onload = () => {
    if (item.state === 'uploading') transition(item, 'saving', 'Saving')
  }
  request.onload = () => finish(item, request, requestForm)
  request.onerror = () => transition(item, 'failed', 'Connection lost. Check whether the file arrived before you retry.')
  request.onabort = () => transition(item, 'canceled', 'Canceled')
  const data = new FormData()
  data.set('directory', item.directory)
  data.set('visibility', form.dataset.visibility)
  data.set('file', item.file)
  request.send(data)
}
async function resume() {
  if (reconnecting) return false
  reconnecting = true
  try {
    const { html } = await fetchPage()
    const fresh = html.querySelector('#bulk')
    if (!fresh?.elements.csrf?.value || fresh.dataset.directory !== form.dataset.directory) return false
    uploadForm = fresh
    paused = false
    return true
  } catch {
    return false
  } finally {
    reconnecting = false
  }
}

async function action(item) {
  if (item.state === 'waiting') {
    queue.splice(queue.indexOf(item), 1)
    transition(item, 'canceled', 'Canceled')
  } else if (item.state === 'uploading') {
    item.request.abort()
  } else if (item.state === 'canceled' || item.state === 'failed' && !item.final) {
    if (paused && !(await resume())) return
    enqueue(item)
    startNext()
  }
}

function enqueue(item) {
  window.addEventListener('beforeunload', confirmLeave)
  transition(item, 'waiting', 'Waiting')
  queue.push(item)
}
function displayPath(directory, filename) {
  const current = form.dataset.directory.split('/').slice(0, -1)
  const destination = directory.split('/')
  const different = current.findIndex((segment, index) => segment !== destination[index])
  const shared = different === -1 ? current.length : different
  return '../'.repeat(current.length - shared) + destination.slice(shared).join('/') + filename
}

function addFiles({ files, notes }) {
  if (!files.length && !notes.length) return startNext()
  if (!panel) showPanel()
  for (const note of notes) panel.appendChild(document.createElement('p')).textContent = note
  if (files.length && !summary.textContent) summary.textContent = 'Uploading ' + files.length + (files.length === 1 ? ' file' : ' files')
  for (const { file, directory } of files) {
    const item = {
      file, directory,
      path: displayPath(directory, file.name),
      row: document.createElement('div'),
      progress: document.createElement('progress'),
      message: document.createElement('span'),
      button: document.createElement('button')
    }
    item.button.className = 'button'
    item.button.addEventListener('click', () => action(item))
    const unreadable = !(file instanceof File)
    if (unreadable || file.size > limit) {
      item.final = true
      transition(item, 'failed', unreadable ? 'This file could not be read.' :
        'The file is larger than the upload limit of ' + formatSize(limit) + '.')
    } else enqueue(item)
  }
  startNext()
}

if (form && toolbar) document.addEventListener('vela:upload', event => addFiles(event.detail))
if (form && toolbar) document.addEventListener('vela:drag-canceled', startNext)
if (form && picker) {
  const input = document.createElement('input')
  input.type = 'file'
  input.multiple = true
  input.hidden = true
  toolbar.append(input)
  picker.addEventListener('click', event => {
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
    event.preventDefault()
    input.click()
  })
  input.addEventListener('change', () => {
    const files = Array.from(input.files, file => ({ file, directory: form.dataset.directory }))
    input.value = ''
    document.dispatchEvent(new CustomEvent('vela:upload', { detail: { files, notes: [] } }))
  })
}

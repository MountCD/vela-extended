import { uploadQueue } from './upload.js'
import { selection } from './selection.js'

const form = document.querySelector('#bulk')
const upload = uploadQueue(form)
selection()
const {directory, prefix} = form.dataset
let sources = []
let highlight

for (const row of document.querySelectorAll('.managed')) {
  row.draggable = true
  row.addEventListener('dragstart', event => {
    const box = row.querySelector('input[name=selected]')
    sources = box?.checked
      ? Array.from(document.querySelectorAll('input[name=selected]:checked'), item => item.value)
      : [row.dataset.path]
    event.dataTransfer.setData('application/x-vela-move', 'move')
    event.dataTransfer.effectAllowed = 'move'
  })
}

function clear() {
  highlight?.classList.remove('drop-target')
  highlight = null
}

function target(event) {
  const node = event.target.closest('.dir, .parent, .crumbs a, .entries, .empty')
  if (!node) return
  const link = node.matches('a') ? node : node.querySelector('a')
  let path = directory
  if (node.matches('.dir, .parent, a')) {
    if (!link) return
    path = decodeURIComponent(link.pathname.slice(1))
  }
  if (!path.startsWith(prefix)) return
  if (sources.length) {
    if (path === directory || sources.some(source => path.startsWith(source))) return
  } else if (!event.dataTransfer.types.includes('Files')) return
  return {node, path}
}

document.addEventListener('dragover', event => {
  const destination = target(event)
  clear()
  if (!destination) return
  event.preventDefault()
  event.dataTransfer.dropEffect = sources.length ? 'move' : 'copy'
  highlight = destination.node
  highlight.classList.add('drop-target')
})
document.addEventListener('dragleave', clear)
document.addEventListener('dragend', () => {
  sources = []
  clear()
})
document.addEventListener('drop', event => {
  clear()
  const destination = target(event)
  if (!destination) return
  event.preventDefault()
  if (!sources.length) {
    upload(event.dataTransfer.files, destination.path)
    return
  }
  const moving = document.createElement('form')
  moving.action = form.action
  moving.method = 'post'
  function add(name, value) {
    const input = document.createElement('input')
    input.type = 'hidden'
    input.name = name
    input.value = value
    moving.append(input)
  }
  add('action', 'move')
  add('apply', '1')
  add('csrf', form.elements.csrf.value)
  add('directory', destination.path)
  for (const source of sources) add('selected', source)
  document.body.append(moving)
  moving.submit()
})

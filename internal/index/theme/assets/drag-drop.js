const form = document.querySelector('#bulk[data-directory]')
const main = form?.closest('main')
const ignoredNames = new Set(['.DS_Store', 'Thumbs.db', 'desktop.ini'])
const fileLimit = 1000
const depthLimit = 32
const limitNote = 'This folder is too large to upload here: at most 1000 files and 32 levels at once. Use the vela command line for larger trees.'
const moveType = 'application/x-vela-move'
const movable = '.entry[data-path]'
const selection = 'input[name=selected][form=bulk]:checked'
let highlighted
let pendingDrops = 0
let moveSources
let moveForm

function highlight(target) {
  if (highlighted === target) return
  highlighted?.classList.remove('drop-target')
  target?.classList.add('drop-target')
  highlighted = target
}

function external(event) {
  return !moveSources && event.dataTransfer?.types.includes('Files')
}

function internal(event) {
  return moveSources && event.dataTransfer?.types.includes(moveType)
}

function markMovable() {
  if (moveSources) endDrag()
  for (const row of main.querySelectorAll(movable)) row.draggable = true
}

function startDrag(event) {
  const row = event.target
  if (!(row instanceof Element) || !row.matches(movable) || !main.contains(row) || !event.dataTransfer) return
  moveSources = row.querySelector(selection) ?
    Array.from(main.querySelectorAll(selection), box => box.value) : [row.dataset.path]
  event.dataTransfer.setData(moveType, '1')
  event.dataTransfer.effectAllowed = 'move'
}

function endDrag() {
  moveSources = undefined
  highlight(null)
}

function cancelDrag() {
  const wasMoving = Boolean(moveSources)
  endDrag()
  if (wasMoving) document.dispatchEvent(new CustomEvent('vela:drag-canceled'))
}

function moveTargetAt(element) {
  const target = element instanceof Element ? element.closest('[data-drop]') : null
  if (!target || target.dataset.drop === form.dataset.directory) return null
  if (moveSources.some(path => path.endsWith('/') && target.dataset.drop.startsWith(path))) return null
  return target
}

function submitMove(paths, directory) {
  if (!moveForm) {
    moveForm = document.createElement('form')
    moveForm.hidden = true
    moveForm.method = 'POST'
    moveForm.action = '/_vela/move'
    main.append(moveForm)
  }
  const fields = [
    ['csrf', form.elements.csrf.value], ['at', directory], ['directory', directory], ['go', '1'],
    ...paths.map(path => ['selected', path])
  ]
  moveForm.replaceChildren(...fields.map(([name, value]) => {
    const input = document.createElement('input')
    input.type = 'hidden'
    input.name = name
    input.value = value
    return input
  }))
  moveForm.requestSubmit()
}

function targetAt(element) {
  if (!(element instanceof Element)) return null
  return element.closest('[data-drop]') ??
    (main.contains(element) ? main.querySelector(':scope > .entries, :scope > .empty') : null)
}

function dropEntries(dataTransfer) {
  const entries = Array.from(dataTransfer.items ?? [], item =>
    item.webkitGetAsEntry?.() ?? item.getAsFile?.()).filter(Boolean)
  return entries.length ? entries : Array.from(dataTransfer.files)
}

async function readDirectory(entry) {
  const reader = entry.createReader()
  const children = []
  while (true) {
    const batch = await new Promise((resolve, reject) => reader.readEntries(resolve, reject))
    if (!batch.length) return children
    for (const child of batch) children.push(child)
  }
}

async function walkDrop(entries, directory) {
  const files = []
  let empty = 0
  let tooLarge = false

  async function visit(entries, prefix, depth) {
    const children = entries.filter(entry => !ignoredNames.has(entry.name))
      .sort((left, right) => left.name.localeCompare(right.name))
    if (!children.length && depth) empty++
    for (const entry of children) {
      if (entry.isDirectory) {
        if (depth === depthLimit) {
          tooLarge = true
          return
        }
        let nested
        try {
          nested = await readDirectory(entry)
        } catch {
          // Keep the entry for a final failure row without submitting a file.
          files.push({ file: entry, directory: prefix })
        }
        if (nested) await visit(nested, prefix + entry.name + '/', depth + 1)
      } else {
        try {
          const file = entry instanceof File ? entry :
            await new Promise((resolve, reject) => entry.file(resolve, reject))
          files.push({ file, directory: prefix })
        } catch {
          files.push({ file: entry, directory: prefix })
        }
      }
      if (files.length > fileLimit) tooLarge = true
      if (tooLarge) return
    }
  }

  await visit(entries, directory, 0)
  const notes = tooLarge ? [limitNote] : []
  if (!tooLarge && empty) notes.push(empty + ' empty folders were skipped.')
  return { files: tooLarge ? [] : files, notes, tooLarge }
}

if (main) {
  markMovable()
  document.addEventListener('vela:list', markMovable)
  document.addEventListener('dragstart', startDrag)
  document.addEventListener('vela:before-list-refresh', event => {
    if (pendingDrops || moveSources) event.preventDefault()
  })
  document.addEventListener('dragover', event => {
    if (internal(event)) {
      const target = moveTargetAt(event.target)
      if (target) event.preventDefault()
      event.dataTransfer.dropEffect = target ? 'move' : 'none'
      highlight(target)
      return
    }
    if (!external(event)) return
    event.preventDefault()
    const target = targetAt(event.target)
    event.dataTransfer.dropEffect = target ? 'copy' : 'none'
    highlight(target)
  })
  document.addEventListener('drop', async event => {
    if (internal(event)) {
      const target = moveTargetAt(event.target)
      const paths = moveSources
      event.preventDefault()
      if (target) {
        endDrag()
        submitMove(paths, target.dataset.drop)
      } else cancelDrag()
      return
    }
    if (!external(event)) return
    event.preventDefault()
    highlight(null)
    const target = targetAt(event.target)
    if (!target) return
    const directory = target.dataset.drop ?? form.dataset.directory
    const entries = dropEntries(event.dataTransfer)
    let detail = { files: [], notes: [] }
    pendingDrops++
    try {
      const { files, notes } = await walkDrop(entries, directory)
      detail = { files, notes }
    } finally {
      pendingDrops--
      document.dispatchEvent(new CustomEvent('vela:upload', { detail }))
    }
  })
  window.addEventListener('dragleave', event => {
    if (!event.relatedTarget) highlight(null)
  })
  document.addEventListener('dragend', cancelDrag)
}

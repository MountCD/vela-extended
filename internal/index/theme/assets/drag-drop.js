const form = document.querySelector('#bulk[data-directory]')
const main = form?.closest('main')
let highlighted

function highlight(target) {
  if (highlighted === target) return
  highlighted?.classList.remove('drop-target')
  target?.classList.add('drop-target')
  highlighted = target
}

function external(event) {
  return event.dataTransfer?.types.includes('Files')
}

function targetAt(element) {
  if (!(element instanceof Element)) return null
  return element.closest('[data-drop]') ??
    (main.contains(element) ? main.querySelector(':scope > .entries, :scope > .empty') : null)
}

if (main) {
  document.addEventListener('dragover', event => {
    if (!external(event)) return
    event.preventDefault()
    const target = targetAt(event.target)
    event.dataTransfer.dropEffect = target ? 'copy' : 'none'
    highlight(target)
  })
  document.addEventListener('drop', event => {
    if (!external(event)) return
    event.preventDefault()
    highlight(null)
    const target = targetAt(event.target)
    if (!target) return
    const directory = target.dataset.drop ?? form.dataset.directory
    const files = Array.from(event.dataTransfer.files, file => ({ file, directory }))
    document.dispatchEvent(new CustomEvent('vela:upload', { detail: { files, notes: [] } }))
  })
  window.addEventListener('dragleave', event => {
    if (!event.relatedTarget) highlight(null)
  })
  document.addEventListener('dragend', () => highlight(null))
}

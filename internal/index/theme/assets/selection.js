export function selection() {
  const panel = document.querySelector('.selection')
  if (!panel) return
  const count = document.createElement('span')
  count.setAttribute('role', 'status')
  panel.prepend(count)
  const boxes = Array.from(document.querySelectorAll('input[name=selected]'))
  const update = () => {
    const selected = boxes.filter(box => box.checked).length
    count.textContent = selected + ' selected'
    for (const button of panel.querySelectorAll('button')) button.disabled = !selected
  }
  for (const box of boxes) box.addEventListener('change', update)
  document.querySelector('[data-select-all]')?.addEventListener('click', event => {
    event.preventDefault()
    for (const box of boxes) box.checked = true
    update()
  })
  update()
}

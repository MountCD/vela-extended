const panel = document.querySelector('.selection')

if (panel) {
  const count = document.createElement('span')
  count.setAttribute('role', 'status')
  panel.prepend(count)

  const boxes = () => document.querySelectorAll('input[name=selected][form=bulk]')
  const update = () => {
    const selected = Array.from(boxes()).filter(box => box.checked).length
    count.textContent = selected + ' selected'
    for (const button of panel.querySelectorAll('button')) button.disabled = !selected
  }

  document.addEventListener('change', event => {
    if (event.target.matches('input[name=selected][form=bulk]')) update()
  })
  document.addEventListener('vela:list', update)
  document.querySelector('[data-select-all]')?.addEventListener('click', event => {
    event.preventDefault()
    for (const box of boxes()) box.checked = true
    update()
  })
  update()
}

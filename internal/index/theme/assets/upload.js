// Keep unconfirmed uploads retryable, including requests interrupted in transit.
export function uploadQueue(form) {
  const panel = document.createElement('section')
  panel.className = 'upload'
  panel.hidden = true
  const status = document.createElement('p')
  status.setAttribute('role', 'status')
  panel.append(status)
  form.after(panel)
  const pending = []
  let active = 0
  let completed = 0
  let total = 0

  function update() {
    status.textContent = `${completed} of ${total} finished`
    if (completed === total && total > 0) {
      const refresh = document.createElement('a')
      refresh.className = 'button'
      refresh.href = location.href
      refresh.textContent = 'Refresh list'
      status.append(' ', refresh)
    }
    while (active < 3 && pending.length) {
      active++
      pending.shift().start()
    }
  }

  return (files, directory) => {
    panel.hidden = false
    for (const file of files) {
      const row = document.createElement('div')
      const progress = document.createElement('progress')
      progress.max = 100
      progress.value = 0
      progress.setAttribute('aria-label', file.name)
      const message = document.createElement('span')
      message.textContent = 'Waiting'
      const button = document.createElement('button')
      button.className = 'button'
      button.textContent = 'Cancel'
      row.append(file.name, progress, message, button)
      panel.append(row)
      let request
      const job = {
        start() {
          request = new XMLHttpRequest()
          request.open('POST', '/_vela/upload')
          request.responseType = 'json'
          request.setRequestHeader('Accept', 'application/json')
          request.setRequestHeader('X-Vela-CSRF', form.elements.csrf.value)
          request.upload.onprogress = event => {
            if (event.lengthComputable) {
              progress.value = Math.floor(100 * event.loaded / event.total)
              message.textContent = progress.value === 100 ? 'Saving' : progress.value + '%'
            }
          }
          request.onloadend = () => {
            active--
            const result = request.response?.results?.[0]
            finish(request.status === 0 ? 'Upload interrupted' : result?.error || 'Upload failed',
              request.status >= 200 && request.status < 300 && result?.success)
          }
          const data = new FormData()
          data.set('directory', directory)
          data.set('visibility', form.dataset.visibility)
          data.set('file', file)
          request.send(data)
        }
      }
      function finish(error, success) {
        completed++
        if (success) {
          progress.value = 100
          message.textContent = 'Uploaded'
          button.remove()
        } else {
          message.textContent = error
          button.textContent = 'Retry'
          button.onclick = () => {
            completed--
            progress.value = 0
            enqueue()
          }
        }
        update()
      }
      function enqueue() {
        request = null
        pending.push(job)
        message.textContent = 'Waiting'
        button.textContent = 'Cancel'
        button.onclick = () => {
          if (request) {
            request.abort()
          } else {
            pending.splice(pending.indexOf(job), 1)
            finish('Cancelled', false)
          }
        }
        update()
      }
      total++
      enqueue()
    }
  }
}

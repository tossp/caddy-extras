const matrix = document.querySelector('#matrixBg')
if (matrix && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
  const lines = [
    'GET / HTTP/2.0', 'TLS-Version: TLSv1.3', 'Content-Type: text/html',
    'Cache-Control: no-store', 'Connection: close', 'Accept: text/html',
    'TLS-Cipher: TLS_AES_256_GCM_SHA384', 'Accept-Encoding: gzip, br',
    'Status: ' + document.documentElement.dataset.code,
    'X-Powered-By: ' + document.querySelector('.footer-main strong').textContent + '安全防护'
  ]
  const count = Math.floor(innerWidth / 25)
  const columns = Math.max(Math.min(count, 15), Math.floor(count * .4))
  for (let i = 0; i < columns; i++) {
    const column = document.createElement('div')
    column.className = 'matrix-column'
    column.style.left = (100 * i / columns) + '%'
    column.style.setProperty('--duration', (6 + Math.random() * 8) + 's')
    column.style.setProperty('--delay', (i * .1 + Math.random() * 3) + 's')
    column.style.setProperty('--opacity', .1 + Math.random() * .3)
    column.textContent = Array.from({ length: 2 + Math.floor(Math.random() * 2) },
      () => lines[Math.floor(Math.random() * lines.length)]).join('\n')
    matrix.append(column)
  }
}

document.querySelector('#back')?.addEventListener('click', event => {
  if (history.length > 1) {
    event.preventDefault()
    history.back()
  }
})

document.querySelector('#reload')?.addEventListener('click', event => {
  event.preventDefault()
  location.reload()
})

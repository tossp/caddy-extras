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

// The scroll bar where they always show. The system's has a track there,
// which macOS 15 fills: its end is a square corner on the window's round
// one. The page draws that bar itself, with no track (editor.css, .bars);
// one that hides stays the system's.

// followBars has the page's root say whether scroll bars always show, as
// the system's setting changes too: they take room then.
export function followBars() {
  const box = document.createElement('div')
  box.ariaHidden = 'true'
  box.style.cssText = 'position: fixed; width: 50px; height: 50px; overflow-y: scroll; visibility: hidden; pointer-events: none'
  const inside = box.appendChild(document.createElement('div'))
  inside.style.height = '1px'
  document.body.append(box)
  new ResizeObserver(() => {
    document.documentElement.classList.toggle('bars', box.clientWidth < box.offsetWidth)
  }).observe(inside)
}

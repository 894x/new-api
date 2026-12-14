/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
const thickness = 6
const inset = 2
const excluded =
  '[data-slot="sidebar"], [data-slot="sidebar-content"], [data-slot="tooltip-content"]'

type Thumb = {
  element: HTMLElement
  viewport: HTMLElement
  offset: 'scrollTop' | 'scrollLeft'
  coordinate: 'clientX' | 'clientY'
  scale: number
}

function scrollableAxes(viewport: HTMLElement) {
  const wide = viewport.scrollWidth > viewport.clientWidth
  const tall = viewport.scrollHeight > viewport.clientHeight
  if (!wide && !tall) return
  const page = viewport === viewport.ownerDocument.scrollingElement
  const style = getComputedStyle(viewport)
  const scrollable = (overflow: string) =>
    overflow === 'auto' ||
    overflow === 'scroll' ||
    (page && overflow === 'visible')

  const horizontal = wide && scrollable(style.overflowX)
  const vertical = tall && scrollable(style.overflowY)
  if (!horizontal && !vertical) return
  return { horizontal, vertical, rtl: style.direction === 'rtl' }
}

export function installOverlayScrollbars(
  mode: 'auto' | 'hidden',
  target: Document = document
): () => void {
  target.documentElement.dataset.overlayScrollbars = mode
  const dispose = mode === 'auto' ? attachNativeScrollThumbs(target) : undefined
  return () => {
    dispose?.()
    delete target.documentElement.dataset.overlayScrollbars
  }
}

// The same two thumbs serve native scroll containers, including textareas and
// portalled content. Keep them outside React-owned lists and virtualized rows.
function attachNativeScrollThumbs(document: Document): () => void {
  const view = document.defaultView ?? window
  const vertical = document.createElement('div')
  const horizontal = document.createElement('div')
  for (const element of [vertical, horizontal]) {
    element.className = 'overlay-scroll-thumb'
    element.setAttribute('aria-hidden', 'true')
    document.body.append(element)
  }

  let thumbs: Thumb[] = []
  let drag:
    | { thumb: Thumb; start: number; initial: number; pointerId: number }
    | undefined
  let timeout: number
  let frame: number
  let lastTarget: EventTarget | null = null

  function hide() {
    window.clearTimeout(timeout)
    cancelAnimationFrame(frame)
    lastTarget = null
    thumbs = []
    vertical.removeAttribute('data-visible')
    horizontal.removeAttribute('data-visible')
  }

  function scheduleHide() {
    window.clearTimeout(timeout)
    if (!drag) timeout = window.setTimeout(hide, 1200)
  }

  function show(
    viewport: HTMLElement,
    axes: NonNullable<ReturnType<typeof scrollableAxes>>
  ) {
    const page = viewport === viewport.ownerDocument.scrollingElement
    const rect = viewport.getBoundingClientRect()
    const x = page ? 0 : rect.left + viewport.clientLeft
    const y = page ? 0 : rect.top + viewport.clientTop
    const width = viewport.clientWidth
    const height = viewport.clientHeight
    const { scrollWidth, scrollHeight, scrollTop, scrollLeft } = viewport
    const corner = axes.horizontal && axes.vertical ? thickness + inset : 0
    thumbs = []

    for (const element of [vertical, horizontal]) {
      const isY = element === vertical
      const enabled = isY ? axes.vertical : axes.horizontal
      const size = isY ? height : width
      const total = isY ? scrollHeight : scrollWidth
      const track = size - inset * 2 - corner
      if (!enabled || track < 2) {
        element.removeAttribute('data-visible')
        continue
      }

      const offset = isY ? scrollTop : scrollLeft
      const length = Math.max(Math.min(24, track / 2), (track * size) / total)
      const travel = track - length
      const scale = (total - size) / travel
      const position = Math.max(
        0,
        Math.min(travel, offset / scale + (!isY && axes.rtl ? travel : 0))
      )
      const left = axes.rtl ? inset : width - inset - thickness
      const start = inset + (axes.rtl ? corner : 0)
      Object.assign(element.style, {
        left: `${x + (isY ? left : start + position)}px`,
        top: `${y + (isY ? inset + position : height - inset - thickness)}px`,
        width: `${isY ? thickness : length}px`,
        height: `${isY ? length : thickness}px`,
      })
      element.dataset.visible = ''
      thumbs.push({
        element,
        viewport,
        offset: isY ? 'scrollTop' : 'scrollLeft',
        coordinate: isY ? 'clientY' : 'clientX',
        scale,
      })
    }
    scheduleHide()
  }

  function onScroll(event: Event) {
    const target =
      event.target === document ? document.scrollingElement : event.target
    if (
      !(target instanceof view.HTMLElement) ||
      (drag && drag.thumb.viewport !== target)
    ) {
      return
    }
    if (
      target.closest(excluded) ||
      target.matches('[data-slot="scroll-area-viewport"]')
    ) {
      hide()
      return
    }
    if (target instanceof view.HTMLInputElement) return
    const axes = scrollableAxes(target)
    if (!axes) return
    cancelAnimationFrame(frame)
    lastTarget = null
    show(target, axes)
  }

  function onPointerMove(event: PointerEvent) {
    if (drag) {
      if (event.pointerId !== drag.pointerId) return
      const { thumb, start, initial } = drag
      thumb.viewport[thumb.offset] =
        initial + (event[thumb.coordinate] - start) * thumb.scale
      return
    }
    if (event.pointerType === 'touch' || event.buttons) return
    const target = event.target
    if (!(target instanceof view.Element)) return
    if (target === lastTarget) {
      scheduleHide()
      return
    }
    lastTarget = target
    cancelAnimationFrame(frame)
    frame = requestAnimationFrame(() => {
      if (target.closest(excluded)) return hide()
      for (let el: Element | null = target; el; el = el.parentElement) {
        if (
          !(el instanceof view.HTMLElement) ||
          el instanceof view.HTMLInputElement
        ) {
          continue
        }
        if (
          el.matches(
            '[data-slot="scroll-area"], [data-slot="scroll-area-viewport"]'
          )
        ) {
          break
        }
        const axes = scrollableAxes(el)
        if (axes) {
          show(el, axes)
          return
        }
      }
      hide()
      lastTarget = target
      scheduleHide()
    })
  }

  // Hit-test only the visible thumb. Wheel, touch and pointer events elsewhere
  // still reach the underlying control, including inside modal focus traps.
  function onPointerDown(event: PointerEvent) {
    if (event.button !== 0 || event.pointerType === 'touch' || drag) return
    for (const thumb of thumbs) {
      if (
        !(event.target instanceof view.Node) ||
        !thumb.viewport.contains(event.target)
      ) {
        continue
      }
      const rect = thumb.element.getBoundingClientRect()
      if (
        event.clientX < rect.left - inset ||
        event.clientX > rect.right + inset ||
        event.clientY < rect.top - inset ||
        event.clientY > rect.bottom + inset
      ) {
        continue
      }

      event.preventDefault()
      event.stopPropagation()
      thumb.element.setPointerCapture(event.pointerId)
      thumb.element.dataset.dragging = ''
      drag = {
        thumb,
        pointerId: event.pointerId,
        start: event[thumb.coordinate],
        initial: thumb.viewport[thumb.offset],
      }
      window.clearTimeout(timeout)
      cancelAnimationFrame(frame)
      return
    }
    hide()
  }

  function endDrag() {
    if (!drag) return
    drag.thumb.element.removeAttribute('data-dragging')
    drag = undefined
    scheduleHide()
  }

  const controller = new view.AbortController()
  const options = { capture: true, signal: controller.signal }
  document.addEventListener('scroll', onScroll, options)
  document.addEventListener('pointermove', onPointerMove, options)
  document.addEventListener('pointerdown', onPointerDown, options)
  vertical.addEventListener('lostpointercapture', endDrag, options)
  horizontal.addEventListener('lostpointercapture', endDrag, options)
  view.addEventListener('resize', hide, options)

  return () => {
    controller.abort()
    hide()
    vertical.remove()
    horizontal.remove()
  }
}

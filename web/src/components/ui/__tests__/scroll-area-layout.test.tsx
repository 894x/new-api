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
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { installOverlayScrollbars } from '@/lib/overlay-scrollbars'

import { ScrollArea } from '../scroll-area'
import { SidebarContent } from '../sidebar'

describe('ScrollArea layout', () => {
  test('bounds and clips the viewport when constrained only by max-height', () => {
    const { container } = render(
      <ScrollArea className='max-h-[248px]'>
        <div>Item 1</div>
        <div>Item 2</div>
      </ScrollArea>
    )

    const root = container.querySelector('[data-slot="scroll-area"]')
    const viewport = container.querySelector(
      '[data-slot="scroll-area-viewport"]'
    )

    expect(root).toHaveClass(
      'flex',
      'flex-col',
      'overflow-hidden',
      'max-h-[248px]'
    )
    expect(viewport).toHaveClass('min-h-0', 'flex-auto')
  })

  test('preserves fixed-height sizing and custom classes on the root', () => {
    const { container } = render(
      <ScrollArea className='h-72 pr-4'>
        <div>Fixed height content</div>
      </ScrollArea>
    )

    const root = container.querySelector('[data-slot="scroll-area"]')
    const viewport = container.querySelector(
      '[data-slot="scroll-area-viewport"]'
    )

    expect(root).toHaveClass(
      'flex',
      'flex-col',
      'overflow-hidden',
      'h-72',
      'pr-4'
    )
    expect(viewport).toHaveClass('size-full', 'min-h-0', 'flex-auto')
  })
})

describe('overlay scrollbars', () => {
  let dispose: () => void
  afterEach(() => dispose())

  function renderOverflow() {
    const style = { overflowX: 'auto', overflowY: 'auto' } as const
    render(
      <>
        <SidebarContent role='navigation' style={style} />
        <main style={style} />
      </>
    )
    const sidebar = screen.getByRole('navigation')
    const main = screen.getByRole('main')
    for (const region of [sidebar, main]) {
      Object.defineProperties(region, {
        clientWidth: { value: 300 },
        clientHeight: { value: 200 },
        scrollWidth: { value: 600 },
        scrollHeight: { value: 800 },
      })
    }
    return { sidebar, main }
  }

  test('keeps the sidebar and home page scrollable without visible thumbs', () => {
    dispose = installOverlayScrollbars('auto')
    const { sidebar, main } = renderOverflow()
    const visible = '.overlay-scroll-thumb[data-visible]'
    fireEvent.scroll(main)
    expect(document.querySelectorAll(visible)).toHaveLength(2)
    fireEvent.scroll(sidebar)
    expect(document.querySelector(visible)).toBeNull()
    expect(sidebar).toHaveStyle({ overflowY: 'auto' })

    dispose()
    dispose = installOverlayScrollbars('hidden')
    fireEvent.scroll(main)
    expect(document.querySelector(visible)).toBeNull()
    expect(main).toHaveStyle({ overflowY: 'auto' })
    expect(document.documentElement).toHaveAttribute(
      'data-overlay-scrollbars',
      'hidden'
    )
  })

  test('dragging the horizontal thumb scrolls just the original viewport on that axis', () => {
    dispose = installOverlayScrollbars('auto')
    const { main, sidebar } = renderOverflow()
    main.scrollTop = 50
    fireEvent.scroll(main)
    const thumbs = document.querySelectorAll<HTMLElement>(
      '.overlay-scroll-thumb[data-visible]'
    )
    const thumb = [...thumbs].find(
      (el) =>
        Number.parseFloat(el.style.width) > Number.parseFloat(el.style.height)
    )
    if (!thumb) throw new Error('Horizontal scrollbar missing')
    thumb.setPointerCapture = vi.fn()
    thumb.getBoundingClientRect = () => new DOMRect(2, 192, 144, 6)
    fireEvent.pointerDown(main, {
      button: 0,
      pointerId: 1,
      clientX: 10,
      clientY: 195,
    })
    fireEvent.pointerMove(thumb, { pointerId: 1, clientX: 82, clientY: 210 })
    const position = main.scrollLeft
    expect(position).toBeGreaterThan(0)
    fireEvent.lostPointerCapture(thumb, { pointerId: 1 })
    fireEvent.pointerMove(main, { pointerId: 1, clientX: 110, clientY: 230 })
    expect(main.scrollLeft).toBe(position)
    expect(main.scrollTop).toBe(50)
    expect(sidebar.scrollLeft).toBe(0)
  })
})

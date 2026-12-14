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
import { expect, test } from 'vitest'

import { installOverlayScrollbars } from '@/lib/overlay-scrollbars'

test('scrolling code in an embedded model document shows a local horizontal thumb and releases it on exit', () => {
  render(<iframe title='model' sandbox='allow-same-origin' />)
  const frame = screen.getByTitle<HTMLIFrameElement>('model').contentDocument
  if (!frame) throw new Error('Missing frame document')
  const code = frame.createElement('pre')
  frame.body.append(code)
  code.style.overflowX = 'auto'
  Object.defineProperties(code, {
    clientWidth: { value: 240 },
    scrollWidth: { value: 600 },
    clientHeight: { value: 100 },
  })
  const dispose = installOverlayScrollbars('auto', frame)
  try {
    fireEvent.scroll(code)
    expect(frame.documentElement).toHaveAttribute(
      'data-overlay-scrollbars',
      'auto'
    )
    expect(
      frame.querySelectorAll('.overlay-scroll-thumb[data-visible]')
    ).toHaveLength(1)
    expect(document.querySelector('.overlay-scroll-thumb')).toBeNull()
  } finally {
    dispose()
  }
  expect(frame.querySelector('.overlay-scroll-thumb')).toBeNull()
  expect(frame.documentElement).not.toHaveAttribute('data-overlay-scrollbars')
})

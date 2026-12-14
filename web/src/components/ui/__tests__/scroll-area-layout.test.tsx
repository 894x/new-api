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
import { render } from '@testing-library/react'
import { describe, expect, test } from 'vitest'

import { ScrollArea } from '../scroll-area'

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

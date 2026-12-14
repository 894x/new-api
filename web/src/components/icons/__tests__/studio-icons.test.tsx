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
import { describe, expect, it } from 'vitest'

import * as StudioIcons from '../index'
import type { StudioIcon } from '../types'

const NON_ICON_EXPORTS = new Set([
  'StudioSvg',
  'STUDIO_TINT',
  'PUDDLE_ROUND',
  'PUDDLE_SM',
])

const ICON_ENTRIES = Object.entries(
  StudioIcons as Record<string, unknown>
).filter(
  (entry): entry is [string, StudioIcon] =>
    !NON_ICON_EXPORTS.has(entry[0]) && typeof entry[1] === 'function'
)

describe('Studio hand-drawn SVG icon library', () => {
  it('renders every exported icon in unified homepage hand-drawn SVG style with pastel tint', () => {
    expect(ICON_ENTRIES.length).toBeGreaterThanOrEqual(200)

    for (const [name, Icon] of ICON_ENTRIES) {
      const { container, unmount } = render(<Icon />)
      const svg = container.querySelector('svg')

      expect(svg, `${name} should render an <svg>`).not.toBeNull()
      expect(svg?.getAttribute('viewBox'), `${name} viewBox`).toBe('0 0 24 24')
      expect(svg?.getAttribute('stroke-linecap'), `${name} linecap`).toBe(
        'round'
      )
      expect(svg?.getAttribute('stroke-linejoin'), `${name} linejoin`).toBe(
        'round'
      )
      expect(svg?.getAttribute('stroke-width'), `${name} stroke-width`).toBe(
        '1.75'
      )
      expect(svg?.getAttribute('aria-hidden'), `${name} aria-hidden`).toBe(
        'true'
      )

      const tintedElement = svg?.querySelector('[class*="fill-"][class*="/"]')
      expect(
        tintedElement,
        `${name} should include a homepage-style pastel tint fill`
      ).not.toBeNull()

      unmount()
    }
  })

  it('forwards size, className, strokeWidth, data-icon, and removes aria-hidden when labeled', () => {
    const { container } = render(
      <StudioIcons.Search
        size={18}
        strokeWidth={2}
        className='text-primary'
        data-icon='inline-start'
        aria-label='Search models'
      />
    )
    const svg = container.querySelector('svg')

    expect(svg).not.toBeNull()
    expect(svg?.getAttribute('width')).toBe('18')
    expect(svg?.getAttribute('height')).toBe('18')
    expect(svg?.getAttribute('stroke-width')).toBe('2')
    expect(svg?.getAttribute('data-icon')).toBe('inline-start')
    expect(svg?.getAttribute('aria-label')).toBe('Search models')
    expect(svg?.getAttribute('aria-hidden')).toBeNull()
    expect(svg?.getAttribute('class')).toContain('text-primary')
    expect(svg?.getAttribute('class')).toContain('overflow-visible')
  })
})

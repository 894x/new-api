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
import { readFileSync } from 'node:fs'

import { render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'

import { StaticDataTable } from '@/components/data-table/static/static-data-table'
import { Header } from '@/components/layout/components/header'
import { PageFooterPortal } from '@/components/layout/components/page-footer'
import { SectionPageLayout } from '@/components/layout/components/section-page-layout'
import { Card } from '@/components/ui/card'
import { SidebarProvider } from '@/components/ui/sidebar'

const styles = ['theme', 'studio-home', 'console-borderless']
  .map((name) => readFileSync(`src/styles/${name}.css`, 'utf8'))
  .join('\n')

describe('Frosted surfaces', () => {
  const sheet = document.createElement('style')
  sheet.textContent = styles

  beforeEach(() => {
    document.head.append(sheet)
  })

  afterEach(() => {
    sheet.remove()
    document.documentElement.classList.remove('dark')
  })

  it.each(['light', 'dark'])(
    'shows the %s console canvas through the header and pagination footer without blur',
    (mode) => {
      document.documentElement.classList.toggle('dark', mode === 'dark')
      render(
        <SidebarProvider data-console-shell='borderless'>
          <Header aria-label='Console' />
          <SectionPageLayout>
            <SectionPageLayout.Content>
              <PageFooterPortal>Pagination</PageFooterPortal>
            </SectionPageLayout.Content>
          </SectionPageLayout>
        </SidebarProvider>
      )

      const content = getComputedStyle(screen.getByRole('main'))
      const bars = [
        screen.getByRole('banner', { name: 'Console' }),
        screen.getByText('Pagination'),
      ]
      for (const bar of bars) {
        const style = getComputedStyle(bar)
        expect(style.backgroundColor).toBe(content.backgroundColor)
        expect(['', 'none']).toContain(style.backdropFilter)
      }
    }
  )

  it.each(['light', 'dark'])(
    'keeps cards and tables borderless over the %s canvas',
    (mode) => {
      document.documentElement.classList.toggle('dark', mode === 'dark')
      const { container } = render(
        <>
          <Card>Public card</Card>
          <div data-console-shell='borderless'>
            <Card>Console card</Card>
            <StaticDataTable
              columns={[
                { id: 'name', header: 'Name', cell: (row: string) => row },
              ]}
              data={['Sample']}
            />
          </div>
        </>
      )

      const theme = getComputedStyle(document.documentElement)
      expect(theme.getPropertyValue('--studio-glass-filter')).toContain('blur(')
      const fill = theme.getPropertyValue('--studio-glass-bg')
      expect(fill).toMatch(/rgba\(.+,\s*0\.\d+\)/)
      expect(
        getComputedStyle(screen.getByText('Public card')).backgroundColor
      ).toBe('var(--studio-glass-bg)')
      expect(
        getComputedStyle(screen.getByText('Console card')).backgroundColor
      ).toBe('var(--studio-glass-bg)')

      const panels = container.querySelectorAll(
        '[data-slot="card"], [data-slot="static-data-table"]'
      )
      expect(panels).toHaveLength(3)
      for (const panel of panels) {
        const style = getComputedStyle(panel)
        expect(style.borderTopWidth).toBe('0px')
        expect(style.backdropFilter).toBe('var(--studio-glass-filter)')
      }
      const row = screen.getByRole('row', { name: 'Sample' })
      expect(['', 'none']).toContain(getComputedStyle(row).backdropFilter)
    }
  )
})

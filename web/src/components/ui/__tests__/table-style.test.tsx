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

import { render } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import { getResolvedColumnClassName } from '@/components/data-table/core/column-pinning'
import { StaticDataTable } from '@/components/data-table/static/static-data-table'

import {
  Table,
  TableBody,
  TableCell,
  TableFooter,
  TableHead,
  TableHeader,
  TableRow,
} from '../table'

describe('llm-test-web borderless rounded table style', () => {
  it('renders border-separate layout with floating rounded pill header and borderless rows', () => {
    const { container } = render(
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Case</TableHead>
            <TableHead>Status</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow data-state='selected'>
            <TableCell>chat.basic</TableCell>
            <TableCell>PASS</TableCell>
          </TableRow>
          <TableRow data-table-empty='true'>
            <TableCell colSpan={2}>Empty</TableCell>
          </TableRow>
        </TableBody>
        <TableFooter>
          <TableRow>
            <TableCell colSpan={2}>Total: 1</TableCell>
          </TableRow>
        </TableFooter>
      </Table>
    )

    const table = container.querySelector('[data-slot="table"]')
    const header = container.querySelector('[data-slot="table-header"]')
    const body = container.querySelector('[data-slot="table-body"]')
    const footer = container.querySelector('[data-slot="table-footer"]')
    const rows = container.querySelectorAll('[data-slot="table-row"]')

    expect(table).not.toBeNull()
    expect(table?.className).toContain('border-separate')
    expect(table?.className).toContain('border-spacing-y-1')

    expect(header?.className).toContain('table-header-surface')
    expect(header?.className).toContain('[&>tr>*]:bg-[var(--table-header)]')
    expect(header?.className).toContain('[&>tr>:first-child]:rounded-l-lg')
    expect(header?.className).toContain('[&>tr>:last-child]:rounded-r-lg')
    expect(header?.className).not.toContain('border-b')

    expect(body?.className).toContain('[&>tr>:first-child]:rounded-l-lg')
    expect(body?.className).toContain('[&>tr>:last-child]:rounded-r-lg')
    expect(body?.className).toContain(
      '[&>tr:not([data-table-empty=true]):hover>*]:bg-[var(--table-row-hover)]'
    )
    expect(body?.className).toContain(
      '[&>tr[data-state=selected]>*]:bg-[var(--table-row-selected)]'
    )

    expect(footer?.className).toContain('[&>tr>*]:bg-[var(--table-header)]')
    expect(footer?.className).not.toContain('border-t')

    for (const row of rows) {
      expect(row.className).toContain('border-0')
      expect(row.className).not.toContain('border-b')
    }
  })

  it('keeps square backgrounds out of rounded headers and pinned cells', () => {
    const columnClass = getResolvedColumnClassName(undefined, [
      { columnId: 'time', side: 'left' },
      { columnId: 'status', side: 'right' },
    ])
    const { getByRole } = render(
      <Table>
        <TableHeader className='sticky top-0'>
          <TableRow>
            <TableHead className={columnClass('time', 'header')}>
              Time
            </TableHead>
            <TableHead className={columnClass('status', 'header')}>
              Status
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow data-state='selected'>
            <TableCell className={columnClass('time', 'cell')}>12:00</TableCell>
            <TableCell className={columnClass('status', 'cell')}>OK</TableCell>
          </TableRow>
        </TableBody>
      </Table>
    )
    const table = getByRole('table')
    const sheet = new CSSStyleSheet()
    sheet.replaceSync(readFileSync('src/styles/index.css', 'utf8'))

    for (const rule of sheet.cssRules) {
      if (!(rule instanceof CSSStyleRule) || !rule.style.background) continue
      for (const selector of rule.selectorText.split(',')) {
        if (!/::(before|after)$/.test(selector)) continue
        expect(table.querySelector(selector.split('::')[0])).toBeNull()
      }
    }
  })

  it('gives StaticDataTable inset padding for floating header and row pills', () => {
    const { container } = render(
      <StaticDataTable
        columns={[
          {
            id: 'name',
            header: 'Name',
            cell: (row: { name: string }) => row.name,
          },
        ]}
        data={[{ name: 'alpha' }]}
      />
    )

    const wrapper = container.querySelector('[data-slot="static-data-table"]')
    const table = container.querySelector('[data-slot="table"]')

    expect(wrapper).not.toBeNull()
    expect(wrapper?.className).toContain('studio-surface-card')
    expect(wrapper?.className).toContain('p-2.5')
    expect(table?.className).toContain('-my-1')
  })

  it('applies opaque sticky-cell backing on pinned body cells', () => {
    const resolveClassName = getResolvedColumnClassName(undefined, [
      { columnId: 'name', side: 'left' },
    ])

    const headerClasses = resolveClassName('name', 'header') ?? ''
    const cellClasses = resolveClassName('name', 'cell') ?? ''

    expect(headerClasses).toContain('sticky')
    expect(headerClasses).toContain('left-0')
    expect(headerClasses).toContain('z-30')

    expect(cellClasses).toContain('sticky')
    expect(cellClasses).toContain('left-0')
    expect(cellClasses).toContain('table-sticky-cell')
  })
})

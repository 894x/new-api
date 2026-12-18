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
import { cn } from '@/lib/utils'

import type { DataTableColumnClassName, DataTablePinnedColumn } from './types'

export function getResolvedColumnClassName(
  getColumnClassName?: DataTableColumnClassName,
  pinnedColumns?: DataTablePinnedColumn[]
): DataTableColumnClassName {
  return getResolvedColumnClassNameFromMap(
    getColumnClassName,
    getPinnedColumnMap(pinnedColumns)
  )
}

export function getResolvedColumnClassNameFromMap(
  getColumnClassName?: DataTableColumnClassName,
  pinnedColumnById?: Map<string, DataTablePinnedColumn>
): DataTableColumnClassName {
  return (columnId, kind) => {
    const customClassName = getColumnClassName?.(columnId, kind)
    const pinnedColumn = pinnedColumnById?.get(columnId)

    if (!pinnedColumn) {
      return customClassName
    }

    return cn(customClassName, getPinnedColumnClassName(pinnedColumn, kind))
  }
}

export function getPinnedColumnMap(pinnedColumns?: DataTablePinnedColumn[]) {
  if (!pinnedColumns?.length) {
    return undefined
  }

  return new Map(pinnedColumns.map((column) => [column.columnId, column]))
}

function getPinnedColumnClassName(
  pinnedColumn: DataTablePinnedColumn,
  kind: 'header' | 'cell'
) {
  return cn(
    'sticky whitespace-nowrap',
    pinnedColumn.side === 'left'
      ? 'table-pin-left left-0'
      : 'table-pin-right right-0',
    kind === 'header' ? 'z-30' : 'table-sticky-cell z-10',
    pinnedColumn.className,
    kind === 'header'
      ? pinnedColumn.headerClassName
      : pinnedColumn.cellClassName
  )
}

export function observePinnedColumns(header: HTMLTableSectionElement | null) {
  if (!header) return

  const table = header.closest('table')
  const viewport = table?.parentElement
  const left = header.querySelector('.table-pin-left')
  const right = header.querySelector('.table-pin-right')
  if (!table || !viewport || (!left && !right)) return

  // A selection column can scroll away before the pinned column starts sticking.
  // Compare adjacent edges instead of assuming any scroll means an overlap.
  const update = () => {
    const afterLeft = left?.nextElementSibling
    const beforeRight = right?.previousElementSibling
    const overlapsLeft =
      !!left &&
      !!afterLeft &&
      left.getBoundingClientRect().right >
        afterLeft.getBoundingClientRect().left + 0.5
    const overlapsRight =
      !!right &&
      !!beforeRight &&
      right.getBoundingClientRect().left <
        beforeRight.getBoundingClientRect().right - 0.5
    table.toggleAttribute('data-overlap-left', overlapsLeft)
    table.toggleAttribute('data-overlap-right', overlapsRight)
  }

  update()
  viewport.addEventListener('scroll', update, { passive: true })
  const observer = new ResizeObserver(update)
  observer.observe(viewport)
  observer.observe(table)
  for (const cell of header.querySelectorAll('th')) observer.observe(cell)
  return () => {
    viewport.removeEventListener('scroll', update)
    observer.disconnect()
    table.removeAttribute('data-overlap-left')
    table.removeAttribute('data-overlap-right')
  }
}

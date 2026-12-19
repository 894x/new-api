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
import type { CSSProperties, ReactNode } from 'react'

import {
  DataTableView,
  TruncatedCell,
  useDataTable,
} from '@/components/data-table'
import { TableHead, TableRow } from '@/components/ui/table'
import { getModelIcon } from '@/lib/lobe-icon'
import { cn } from '@/lib/utils'

export function MatrixModelLabel(props: { model: string; centered?: boolean }) {
  const icon = getModelIcon({ model_name: props.model }, 16)
  return (
    <TruncatedCell
      tabIndex={0}
      tooltipContent={props.model}
      contentClassName={cn(
        'flex items-center gap-1.5',
        props.centered && 'justify-center'
      )}
    >
      {icon && (
        <span aria-hidden='true' className='flex shrink-0'>
          {icon}
        </span>
      )}
      <span className='truncate'>{props.model}</span>
    </TruncatedCell>
  )
}

export function MatrixGrid(props: {
  label: string
  caption: string
  busy?: boolean
  className: string
  corner: ReactNode
  columns: { key: string | number; header: ReactNode }[]
  rows: string[]
  renderRow: (name: string) => { label: ReactNode; cells: ReactNode }
}) {
  const { table } = useDataTable({
    data: props.rows,
    columns: [
      { id: 'row-label', header: () => props.corner, meta: { pinned: 'left' } },
      ...props.columns.map((column) => ({
        id: `column-${column.key}`,
        header: () => column.header,
      })),
    ],
    getRowId: (name) => name,
    manualFiltering: true,
    manualPagination: true,
    enableSorting: false,
    enableColumnResizing: false,
  })

  return (
    <DataTableView
      table={table}
      compact
      splitHeader
      containerClassName='min-h-0 min-w-0 flex-1'
      splitHeaderScrollClassName={cn(
        'focus-visible:outline-ring scroll-pl-(--row-width) focus-visible:outline-2',
        props.className
      )}
      splitHeaderScrollProps={{
        role: 'region',
        'aria-label': props.label,
        'aria-busy': props.busy,
        tabIndex: 0,
        style: { '--column-count': props.columns.length } as CSSProperties,
      }}
      tableClassName='w-[calc(var(--row-width)+var(--column-count)*var(--column-width))] table-fixed'
      colgroup={
        <>
          <caption>
            <span className='sr-only'>{props.caption}</span>
          </caption>
          <colgroup>
            <col className='w-(--row-width)' />
            {props.columns.map((column) => (
              <col key={column.key} className='w-(--column-width)' />
            ))}
          </colgroup>
        </>
      }
      renderRow={(row, { getCellClassName }) => {
        const { label, cells } = props.renderRow(row.original)
        return (
          <TableRow key={row.id}>
            <TableHead
              scope='row'
              className={getCellClassName(
                'row-label',
                'text-foreground [--table-surface-bg:var(--background)]'
              )}
            >
              {label}
            </TableHead>
            {cells}
          </TableRow>
        )
      }}
    />
  )
}

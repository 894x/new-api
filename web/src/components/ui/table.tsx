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
'use client'

import * as React from 'react'

import { cn } from '@/lib/utils'

type TableProps = React.ComponentProps<'table'> & {
  compact?: boolean
}

const tableDensityClassNames = {
  compact: '[&_tbody>tr]:h-10 [&_td]:py-1 [&_th]:h-8',
} as const

function Table({
  className,
  withContainer = true,
  compact,
  ...props
}: TableProps & { withContainer?: boolean }) {
  const table = (
    <table
      data-slot='table'
      className={cn(
        'w-full border-separate border-spacing-x-0 border-spacing-y-1 caption-bottom text-sm tabular-nums [font-family:var(--font-body)] [&_td]:text-sm [&_td]:font-medium [&_th]:text-xs [&_th]:font-medium [&_:is(th,td)_*]:[font-family:inherit] [&_:is(th,td)_*]:[font-size:inherit] [&_:is(th,td)_*]:[font-weight:inherit]',
        '[&_[data-table-text=secondary]]:text-xs [&_[data-table-text=secondary]]:font-normal',
        compact && tableDensityClassNames.compact,
        className
      )}
      {...props}
    />
  )

  if (!withContainer) return table
  return (
    <div
      data-slot='table-container'
      className='relative w-full overflow-x-auto overflow-y-hidden'
    >
      {table}
    </div>
  )
}

function TableHeader({ className, ...props }: React.ComponentProps<'thead'>) {
  return (
    <thead
      data-slot='table-header'
      className={cn(
        'table-header-surface [&>tr>*]:bg-[var(--table-header)] [&>tr>:first-child]:rounded-l-lg [&>tr>:last-child]:rounded-r-lg',
        className
      )}
      {...props}
    />
  )
}

function TableBody({ className, ...props }: React.ComponentProps<'tbody'>) {
  return (
    <tbody
      data-slot='table-body'
      className={cn(
        '[&>tr]:h-12 [&>tr>:first-child]:rounded-l-lg [&>tr>:last-child]:rounded-r-lg [&>tr:not([data-table-empty=true]):hover>*]:bg-[var(--table-row-hover)] [&>tr:not([data-table-empty=true]):has([aria-expanded=true])>*]:bg-[var(--table-row-hover)] [&>tr[data-state=selected]>*]:bg-[var(--table-row-selected)] [&>tr[data-state=selected]:hover>*]:bg-[var(--table-row-selected)] [&>tr[aria-selected=true]>*]:bg-[var(--table-row-selected)] [&>tr[aria-selected=true]:hover>*]:bg-[var(--table-row-selected)]',
        className
      )}
      {...props}
    />
  )
}

function TableFooter({ className, ...props }: React.ComponentProps<'tfoot'>) {
  return (
    <tfoot
      data-slot='table-footer'
      className={cn(
        'font-medium [&>tr>*]:bg-[var(--table-header)] [&>tr>:first-child]:rounded-l-lg [&>tr>:last-child]:rounded-r-lg',
        className
      )}
      {...props}
    />
  )
}

function TableRow({ className, ...props }: React.ComponentProps<'tr'>) {
  return (
    <tr
      data-slot='table-row'
      className={cn('group border-0 [&>*]:transition-colors', className)}
      {...props}
    />
  )
}

function TableHead({ className, ...props }: React.ComponentProps<'th'>) {
  return (
    <th
      data-slot='table-head'
      className={cn(
        'text-muted-foreground h-9 px-3 text-left align-middle text-xs font-medium whitespace-nowrap [&:has([role=checkbox])]:pr-0',
        className
      )}
      {...props}
    />
  )
}

function TableCell({ className, ...props }: React.ComponentProps<'td'>) {
  return (
    <td
      data-slot='table-cell'
      className={cn(
        'px-3 py-2 align-middle whitespace-nowrap [&:has([role=checkbox])]:pr-0',
        className
      )}
      {...props}
    />
  )
}

function TableCaption({
  className,
  ...props
}: React.ComponentProps<'caption'>) {
  return (
    <caption
      data-slot='table-caption'
      className={cn('text-muted-foreground mt-4 text-sm', className)}
      {...props}
    />
  )
}

export {
  Table,
  TableHeader,
  TableBody,
  TableFooter,
  TableHead,
  TableRow,
  TableCell,
  TableCaption,
  tableDensityClassNames,
}

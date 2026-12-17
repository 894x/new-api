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
import type { Table } from '@tanstack/react-table'
import * as React from 'react'
import { useTranslation } from 'react-i18next'

import { Settings2 } from '@/components/icons'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
} from '@/components/ui/select'

type DataTableViewOptionsProps<TData> = {
  table: Table<TData>
  iconOnly?: boolean
}

export function DataTableViewOptions<TData>({
  table,
  iconOnly,
}: DataTableViewOptionsProps<TData>) {
  const { t } = useTranslation()

  const hideableColumns = React.useMemo(
    () =>
      table
        .getAllColumns()
        .filter(
          (column) =>
            typeof column.accessorFn !== 'undefined' && column.getCanHide()
        ),
    [table]
  )

  return (
    <Select
      multiple
      value={hideableColumns
        .filter((column) => column.getIsVisible())
        .map((column) => column.id)}
      onValueChange={(values) => {
        const visible = new Set(values)
        for (const column of hideableColumns) {
          const next = visible.has(column.id)
          if (column.getIsVisible() !== next) column.toggleVisibility(next)
        }
      }}
    >
      <SelectTrigger
        plain
        render={
          <Button
            variant='outline'
            size={iconOnly ? 'icon' : 'default'}
            className='shrink-0'
            aria-label={t('View')}
          />
        }
      >
        {iconOnly ? <Settings2 aria-hidden='true' /> : t('View')}
      </SelectTrigger>
      <SelectContent align='end' aria-label={t('Toggle columns')}>
        {hideableColumns.map((column) => (
          <SelectItem key={column.id} value={column.id} className='capitalize'>
            {typeof column.columnDef.header === 'string'
              ? column.columnDef.header
              : (column.columnDef.meta?.label ?? column.id)}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

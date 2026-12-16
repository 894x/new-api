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
import type { CellContext } from '@tanstack/react-table'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

import type { UsageLog } from '../../data/schema'
import { getLogOther, renderLogContent } from '../../lib/format'
import { DetailsDialog } from '../dialogs/details-dialog'

export interface DetailSegment {
  text: string
  muted?: boolean
  danger?: boolean
}

export interface DetailsMeta {
  label: string
  isAdmin: boolean
  isRoot: boolean
  getSegments: (log: UsageLog) => DetailSegment[]
}

// TanStack renders the cell function as a React component. Keep its identity
// stable when pricing or column visibility changes while the dialog is open.
export function DetailsCell({ row, column }: CellContext<UsageLog, unknown>) {
  const log = row.original
  const meta = column.columnDef.meta as DetailsMeta
  return (
    <LogDetailsButton
      key={`${log.id}:${log.request_id}`}
      log={log}
      meta={meta}
    />
  )
}

function LogDetailsButton(props: { log: UsageLog; meta: DetailsMeta }) {
  const { t } = useTranslation()
  const [dialogOpen, setDialogOpen] = useState(false)
  const log = props.log
  const segments = props.meta.getSegments(log)
  const primary = segments[0]
  const hasMore = segments.length > 1
  let primaryTextClass = 'text-foreground'
  if (primary?.muted) {
    primaryTextClass = 'text-muted-foreground/60'
  } else if (primary?.danger) {
    primaryTextClass = 'text-red-600 dark:text-red-400'
  }
  let detailPreview = <span className='text-muted-foreground/40'>—</span>
  if (primary) {
    detailPreview = (
      <span
        className={cn(
          'truncate leading-snug group-hover:underline',
          primaryTextClass
        )}
      >
        {primary.text}
        {hasMore && (
          <span className='text-muted-foreground/40 ml-0.5'>
            +{segments.length - 1}
          </span>
        )}
      </span>
    )
  } else if (log.content) {
    detailPreview = (
      <span className='text-muted-foreground truncate group-hover:underline'>
        {renderLogContent(getLogOther(log), t) ?? log.content}
      </span>
    )
  }

  return (
    <>
      <Button
        type='button'
        variant='ghost'
        aria-haspopup='dialog'
        className='group flex h-auto max-w-[200px] justify-start gap-1 border-0 p-0 text-left text-xs font-normal'
        onClick={() => setDialogOpen(true)}
        title={t('Click to view full details')}
      >
        {detailPreview}
      </Button>
      {dialogOpen && (
        <DetailsDialog
          log={log}
          isAdmin={props.meta.isAdmin}
          isRoot={props.meta.isRoot}
          open={dialogOpen}
          onOpenChange={setDialogOpen}
        />
      )}
    </>
  )
}

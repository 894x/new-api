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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { TruncatedCell } from '@/components/data-table'
import { Badge } from '@/components/ui/badge'
import { TableCell } from '@/components/ui/table'
import { getModelRoutingOverrideKey } from '@/features/channels/lib/model-routing-overrides'

import type { MatrixCell, MatrixData } from '../types'
import { MatrixCellButton } from './matrix-cell-button'
import { MatrixGrid, MatrixModelLabel } from './matrix-grid'

export function MatrixTable(props: {
  data: MatrixData
  busy: boolean
  onSelect: (cell: MatrixCell, trigger: HTMLElement) => void
}) {
  const { t } = useTranslation()
  const cells = useMemo(
    () =>
      new Map(
        props.data.cells.map((cell) => [
          getModelRoutingOverrideKey(cell.channel_id, cell.model),
          cell,
        ])
      ),
    [props.data.cells]
  )

  return (
    <MatrixGrid
      label={t('Model-channel matrix')}
      caption={t('Models as rows, channels as columns.')}
      busy={props.busy}
      className='scroll-pt-16 [--column-width:12rem] [--row-width:8rem] sm:[--row-width:16rem]'
      corner={
        <div className='flex items-center justify-between gap-2'>
          {t('Model')}
          <span aria-hidden='true' className='truncate'>
            <span className='text-primary'>*</span> {t('Override')}
          </span>
        </div>
      }
      columns={props.data.channels.map((channel) => ({
        key: channel.id,
        header: (
          <div className='py-1.5'>
            <div className='flex items-center justify-between gap-2'>
              <TruncatedCell className='text-foreground' tabIndex={0}>
                {channel.name}
              </TruncatedCell>
              <span className='shrink-0'>#{channel.id}</span>
            </div>
            <div className='mt-1 flex min-w-0 items-center gap-1'>
              <Badge variant={channel.status === 1 ? 'secondary' : 'outline'}>
                {channel.status === 1 ? t('Enabled') : t('Disabled')}
              </Badge>
              <TruncatedCell>{channel.groups.join(', ')}</TruncatedCell>
            </div>
          </div>
        ),
      }))}
      rows={props.data.models}
      renderRow={(model) => ({
        label: <MatrixModelLabel model={model} />,
        cells: props.data.channels.map((channel) => {
          const cell = cells.get(getModelRoutingOverrideKey(channel.id, model))
          return (
            <TableCell key={channel.id} className='px-1'>
              {cell ? (
                <MatrixCellButton
                  cell={cell}
                  label={t('Configure {{model}} on {{channel}} (#{{id}})', {
                    model,
                    channel: channel.name,
                    id: channel.id,
                  })}
                  busy={props.busy}
                  onSelect={props.onSelect}
                />
              ) : (
                <div
                  className='text-muted-foreground flex h-12 items-center justify-center'
                  title={t('Not configured')}
                >
                  <span aria-hidden='true'>—</span>
                  <span className='sr-only'>{t('Not configured')}</span>
                </div>
              )}
            </TableCell>
          )
        }),
      })}
    />
  )
}

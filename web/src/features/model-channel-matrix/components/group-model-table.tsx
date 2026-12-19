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
import { useTranslation } from 'react-i18next'

import { StaticDataTable } from '@/components/data-table'
import { Link2Off } from '@/components/icons'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Switch } from '@/components/ui/switch'
import {
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'

import type { GroupModelAccess, GroupModelMatrixData } from '../group-model-api'

export function GroupModelTable(props: {
  data: GroupModelMatrixData
  noChannelId: string
  groups: string[]
  models: string[]
  config: GroupModelAccess
  disabled: boolean
  onChange: (group: string, models: string[] | null) => void
}) {
  const { t } = useTranslation()
  return (
    <StaticDataTable
      className='min-h-0 min-w-0 flex-1 overflow-auto'
      containerProps={{
        role: 'region',
        'aria-label': t('Group-model matrix'),
        tabIndex: 0,
      }}
      tableClassName='table-fixed border-separate border-spacing-0 [--group-width:11rem] [--model-width:8rem] sm:[--group-width:16rem] sm:[--model-width:11rem]'
      tableProps={{
        compact: true,
        withContainer: false,
        style: {
          width: `calc(var(--group-width) + ${props.models.length} * var(--model-width))`,
        },
      }}
    >
      <caption className='sr-only'>
        {t('Groups as rows, models as columns.')}
      </caption>
      <colgroup>
        <col className='w-(--group-width)' />
        {props.models.map((model) => (
          <col key={model} className='w-(--model-width)' />
        ))}
      </colgroup>
      <TableHeader>
        <TableRow>
          <TableHead
            scope='col'
            className='sticky top-0 left-0 z-30 border-r border-b'
          >
            <div className='flex items-center justify-between gap-2'>
              {t('Group')}
              <span className='truncate' title={t('Selected models only')}>
                {t('Selected models only')}
              </span>
            </div>
          </TableHead>
          {props.models.map((model) => (
            <TableHead
              key={model}
              scope='col'
              className='sticky top-0 z-20 border-r border-b text-center'
            >
              <span className='block truncate' title={model}>
                {model}
              </span>
            </TableHead>
          ))}
        </TableRow>
      </TableHeader>
      <TableBody>
        {props.groups.map((group) => {
          const restricted = Object.hasOwn(props.config, group)
          const selected = new Set(
            restricted ? props.config[group] : props.data.models
          )
          const available = new Set(
            Object.hasOwn(props.data.available, group)
              ? props.data.available[group]
              : []
          )
          return (
            <TableRow key={group}>
              <TableHead
                scope='row'
                className='table-sticky-cell sticky left-0 z-10 border-r border-b [--table-surface-bg:var(--background)]'
              >
                <div className='flex items-center gap-x-2 max-sm:flex-wrap max-sm:py-1'>
                  <span
                    className='text-foreground flex-1 truncate'
                    title={group}
                  >
                    {group}
                  </span>
                  {restricted && (
                    <div className='flex max-sm:order-last max-sm:basis-full sm:mr-1'>
                      <Button
                        size='xs'
                        className='px-1'
                        variant='ghost'
                        disabled={props.disabled}
                        onClick={() =>
                          props.onChange(group, [...props.data.models])
                        }
                      >
                        {t('Select all')}
                      </Button>
                      <Button
                        size='xs'
                        className='px-1'
                        variant='ghost'
                        disabled={props.disabled}
                        onClick={() => props.onChange(group, [])}
                      >
                        {t('Clear')}
                      </Button>
                    </div>
                  )}
                  <Switch
                    size='sm'
                    checked={restricted}
                    disabled={props.disabled}
                    aria-label={t('Restrict models for {{group}}', { group })}
                    onCheckedChange={(checked) =>
                      props.onChange(
                        group,
                        checked ? [...props.data.models] : null
                      )
                    }
                  />
                </div>
              </TableHead>
              {props.models.map((model) => (
                <TableCell
                  key={model}
                  className='border-r border-b px-0 text-center'
                  title={available.has(model) ? undefined : t('No channel')}
                >
                  <div className='relative mx-auto w-fit'>
                    <Checkbox
                      aria-describedby={
                        available.has(model) ? undefined : props.noChannelId
                      }
                      checked={selected.has(model)}
                      disabled={props.disabled}
                      aria-label={t('Allow {{group}} to use {{model}}', {
                        group,
                        model,
                      })}
                      onCheckedChange={(checked) => {
                        const next = new Set(selected)
                        if (checked) next.add(model)
                        else next.delete(model)
                        props.onChange(group, [...next].sort())
                      }}
                    />
                    {!available.has(model) && (
                      <Link2Off
                        aria-hidden='true'
                        className='text-muted-foreground pointer-events-none absolute top-1/2 left-full ml-2 size-3.5 -translate-y-1/2'
                      />
                    )}
                  </div>
                </TableCell>
              ))}
            </TableRow>
          )
        })}
      </TableBody>
    </StaticDataTable>
  )
}

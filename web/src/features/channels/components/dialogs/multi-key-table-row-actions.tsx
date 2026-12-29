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

import { MoreHorizontal, RefreshCw } from '@/components/icons'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
} from '@/components/ui/dropdown-menu'
import {
  Select,
  SelectTrigger,
  SelectValue,
  SelectContent,
  SelectGroup,
  SelectItem,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'

import { MULTI_KEY_FILTER_OPTIONS } from '../../constants'
import {
  getMultiKeyConfirmMessage,
  isDestructiveAction,
} from '../../lib/multi-key-utils'
import type {
  KeyStatus,
  MultiKeyChange,
  MultiKeyConfirmAction,
  MultiKeyStatusResponse,
} from '../../types'

type Actions = { confirm: (change: MultiKeyChange) => void; canWrite: boolean }

export function MultiKeyTableRowActions(props: Actions & { item: KeyStatus }) {
  const { t } = useTranslation()
  const item = props.item
  const target = { key_id: item.key_id, key_index: item.index }
  const enabled = item.status === 1
  return (
    <div className='flex items-center gap-2'>
      <label className='text-muted-foreground flex items-center gap-2 text-xs'>
        {t('Enabled')}
        <Switch
          checked={enabled}
          onCheckedChange={(checked) =>
            props.confirm({
              request: {
                action: checked ? 'enable_key' : 'disable_key',
                ...target,
              },
              description: t(
                getMultiKeyConfirmMessage({
                  type: checked ? 'enable' : 'disable',
                })
              ),
            })
          }
        />
      </label>
      {props.canWrite && (
        <Button
          type='button'
          size='xs'
          variant='destructive'
          onClick={() =>
            props.confirm({
              request: { action: 'delete_key', ...target },
              description: t(getMultiKeyConfirmMessage({ type: 'delete' })),
              destructive: true,
            })
          }
        >
          {t('Delete')}
        </Button>
      )}
    </div>
  )
}

export function MultiKeyToolbar(
  props: Actions & {
    data: MultiKeyStatusResponse['data']
    filter: string
    onFilter: (value: string) => void
    batch: boolean
    toggleBatch: () => void
    refresh: () => void
    refreshing: boolean
  }
) {
  const { t } = useTranslation()
  const options = MULTI_KEY_FILTER_OPTIONS.map((o) => ({
    value: o.value,
    label: t(o.label),
  }))
  function all(
    type: Extract<
      MultiKeyConfirmAction['type'],
      'enable-all' | 'disable-all' | 'delete-disabled'
    >
  ) {
    const actions = {
      'enable-all': 'enable_all_keys',
      'disable-all': 'disable_all_keys',
      'delete-disabled': 'delete_disabled_keys',
    } as const
    props.confirm({
      request: { action: actions[type] },
      description: t(getMultiKeyConfirmMessage({ type })),
      destructive: isDestructiveAction({ type }),
    })
  }
  return (
    <div className='flex flex-wrap items-center gap-1.5'>
      <Select
        items={options}
        value={props.filter}
        onValueChange={(v) => v !== null && props.onFilter(v)}
      >
        <SelectTrigger aria-label={t('Status')} className='max-w-44 text-xs'>
          <SelectValue />
        </SelectTrigger>
        <SelectContent alignItemWithTrigger={false}>
          <SelectGroup>
            {options.map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectGroup>
        </SelectContent>
      </Select>
      <Button
        variant='ghost'
        size='icon-sm'
        aria-label={t('Refresh')}
        onClick={props.refresh}
        disabled={props.refreshing}
      >
        <RefreshCw />
      </Button>
      {props.canWrite && (
        <Button
          size='sm'
          variant='outline'
          aria-pressed={props.batch}
          onClick={props.toggleBatch}
        >
          {props.batch ? t('Cancel') : t('Batch settings')}
        </Button>
      )}
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              variant='ghost'
              size='icon-sm'
              aria-label={t('Open menu')}
            />
          }
        >
          <MoreHorizontal />
        </DropdownMenuTrigger>
        <DropdownMenuContent align='end'>
          <DropdownMenuItem
            disabled={
              !props.data.manual_disabled_count &&
              !props.data.auto_disabled_count
            }
            onClick={() => all('enable-all')}
          >
            {t('Enable All')}
          </DropdownMenuItem>
          <DropdownMenuItem
            disabled={!props.data.enabled_count}
            onClick={() => all('disable-all')}
          >
            {t('Disable All')}
          </DropdownMenuItem>
          <DropdownMenuItem
            disabled={!props.canWrite || !props.data.auto_disabled_count}
            variant='destructive'
            onClick={() => all('delete-disabled')}
          >
            {t('Delete Auto-Disabled')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  )
}

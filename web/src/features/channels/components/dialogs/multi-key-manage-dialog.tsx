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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { StaticDataTable } from '@/components/data-table'
import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { ChevronRight, KeyRound, Layers, Settings2 } from '@/components/icons'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Progress } from '@/components/ui/progress'
import { Switch } from '@/components/ui/switch'
import { TableCell, TableRow } from '@/components/ui/table'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import {
  ADMIN_PERMISSION_ACTIONS,
  ADMIN_PERMISSION_RESOURCES,
  hasPermission,
} from '@/lib/admin-permissions'
import { handleServerError } from '@/lib/handle-server-error'
import { getServerErrorMessage } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import { getMultiKeyStatus, manageMultiKeys } from '../../api'
import { useKeyCurrency } from '../../hooks/use-key-currency'
import { channelsQueryKeys } from '../../lib/channel-actions'
import type {
  Channel,
  KeyStatus,
  MultiKeyChange,
  MultiKeyRouting,
} from '../../types'
import { useChannels } from '../channels-provider'
import { MultiKeyEditor } from './multi-key-editor'
import {
  KeyStatusBadge,
  MultiKeyPager,
  MultiKeyStatistics,
} from './multi-key-statistics-card'
import { MultiKeyToolbar } from './multi-key-table-row-actions'

type MultiKeyManageDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function MultiKeyManageDialog(props: MultiKeyManageDialogProps) {
  const { currentRow } = useChannels()
  if (!currentRow || !props.open) return null
  return (
    <KeyPool
      key={currentRow.id}
      channel={currentRow}
      onOpenChange={props.onOpenChange}
    />
  )
}

function KeyPool(props: {
  channel: Channel
  onOpenChange: MultiKeyManageDialogProps['onOpenChange']
}) {
  const { t } = useTranslation()
  const { money, number, discount, currency } = useKeyCurrency()
  const channelId = props.channel.id
  const client = useQueryClient()
  const user = useAuthStore((s) => s.auth.user)
  const canWrite = hasPermission(
    user,
    ADMIN_PERMISSION_RESOURCES.CHANNEL,
    ADMIN_PERMISSION_ACTIONS.SENSITIVE_WRITE
  )
  const [page, setPage] = useState(1)
  const [filter, setFilter] = useState('all')
  const [selected, select] = useState<KeyStatus>()
  const [batch, setBatch] = useState<string[] | null>(null)
  const [change, confirm] = useState<MultiKeyChange | null>(null)
  const editor = useRef<HTMLDivElement>(null)
  const prefix = [...channelsQueryKeys.detail(channelId), 'multi-key']
  const query = useQuery({
    queryKey: [...prefix, page, filter],
    queryFn: () =>
      getMultiKeyStatus(
        channelId,
        page,
        filter === 'all' ? undefined : Number(filter)
      ),
    refetchInterval: 5000,
    gcTime: 0,
    retry: false,
    meta: { errorToast: false },
  })
  const mutation = useMutation({
    mutationFn: (pending: MultiKeyChange) =>
      manageMultiKeys(channelId, pending.request),
    retry: false,
    onError: (error) => handleServerError(error, t('Operation failed')),
    onSuccess: async (_, pending) => {
      void client.invalidateQueries({ queryKey: channelsQueryKeys.lists() })
      await client.invalidateQueries({ queryKey: prefix })
      pending.onSuccess?.()
      if (
        pending.request.action === 'delete_disabled_keys' ||
        pending.request.action === 'delete_key'
      ) {
        setPage(1)
      }
      confirm(null)
      toast.success(t('Operation successful'))
    },
  })
  const data = query.data
  const rows = data?.keys ?? []
  const current =
    rows.find(
      (k) => k.key_id === selected?.key_id && k.index === selected.index
    ) ?? rows[0]
  const visibleIds = [...new Set(rows.map((k) => k.key_id))]
  const targets = batch
    ? [
        ...new Map(
          rows.filter((k) => batch.includes(k.key_id)).map((k) => [k.key_id, k])
        ).values(),
      ]
    : undefined
  function choose(item: KeyStatus) {
    if (batch) {
      setBatch(
        batch.includes(item.key_id)
          ? batch.filter((id) => id !== item.key_id)
          : [...batch, item.key_id]
      )
      return
    }
    select(item)
    if (window.innerWidth < 1024) {
      editor.current?.scrollIntoView?.({ block: 'start' })
    }
  }
  function configure(patch: Partial<MultiKeyRouting>) {
    if (!data || !canWrite) return
    confirm({
      request: {
        action: 'configure_routing',
        mode: data.mode,
        prefix_enabled: data.prefix_enabled,
        release_on_submit: data.release_on_submit,
        ...patch,
      },
      description: t('Apply routing settings to this channel?'),
    })
  }
  return (
    <>
      <Dialog
        open
        onOpenChange={props.onOpenChange}
        initialFocus={false}
        title={
          <>
            <KeyRound className='size-6' />
            {t('Multi-Key Management')}
            <span className='text-muted-foreground min-w-0 truncate border-l pl-3 text-sm font-normal'>
              {props.channel.name}
            </span>
            <span className='text-muted-foreground ml-auto text-xs font-normal'>
              {currency.label}
            </span>
          </>
        }
        titleClassName='flex items-center gap-3 text-lg'
        contentClassName='gap-0 p-0 sm:max-w-[min(calc(100vw-2rem),76rem)] sm:p-0'
        headerClassName='border-b py-4 pr-12 pl-4 sm:pl-6'
        bodyClassName='py-0'
      >
        {query.isPending && <LoadingState />}
        {query.isError && (
          <ErrorState
            className='min-h-24'
            title={t('Failed to load key status')}
            description={getServerErrorMessage(query.error)}
            onRetry={() => void query.refetch()}
          />
        )}
        {data && (
          <>
            <MultiKeyStatistics data={data} />
            <div className='grid min-w-0 lg:grid-cols-[minmax(0,1fr)_21rem] xl:grid-cols-[minmax(0,1fr)_23rem]'>
              <section className='min-w-0 space-y-4 p-3 sm:p-5 xl:px-6'>
                <div className='flex flex-wrap items-center justify-between gap-2'>
                  <h3 className='font-semibold'>{t('Key list')}</h3>
                  <MultiKeyToolbar
                    data={data}
                    canWrite={canWrite}
                    confirm={confirm}
                    filter={filter}
                    onFilter={(v) => {
                      setFilter(v)
                      setPage(1)
                      setBatch(null)
                      select(undefined)
                    }}
                    batch={batch !== null}
                    toggleBatch={() => setBatch(batch ? null : [])}
                    refresh={() => void query.refetch()}
                    refreshing={query.isFetching}
                  />
                  <ToggleGroup
                    size='sm'
                    spacing={1}
                    className='bg-muted rounded-lg p-1'
                    aria-label={t('Distribution mode')}
                    value={[data.mode]}
                    disabled={!canWrite}
                    onValueChange={([mode]) => {
                      if (mode === 'random' || mode === 'polling') {
                        configure({ mode })
                      }
                    }}
                  >
                    <ToggleGroupItem
                      value='random'
                      className='aria-pressed:bg-card aria-pressed:text-primary aria-pressed:shadow-xs'
                    >
                      {t('Random')}
                    </ToggleGroupItem>
                    <ToggleGroupItem
                      value='polling'
                      className='aria-pressed:bg-card aria-pressed:text-primary aria-pressed:shadow-xs'
                    >
                      {t('Polling')}
                    </ToggleGroupItem>
                  </ToggleGroup>
                </div>
                <StaticDataTable<KeyStatus>
                  data={rows}
                  getRowKey={(item) => item.index}
                  className='overflow-hidden rounded-xl border p-0 sm:p-0'
                  tableClassName='my-0 table-fixed sm:table-auto max-sm:[&_th]:whitespace-normal max-sm:[&_td]:text-xs! max-sm:[&_td]:whitespace-normal max-sm:[&_td]:wrap-anywhere border-spacing-y-0 [&_tr>*]:rounded-none! [&_td]:border-t [&_td]:px-1.5 [&_th]:px-1.5 sm:[&_td]:px-3 sm:[&_th]:px-3 [&_td]:py-2'
                  emptyContent={<EmptyState title={t('No keys found')} />}
                  columns={[
                    {
                      id: 'key',
                      className: 'w-[28%] sm:w-auto',
                      header: (
                        <div className='flex items-center gap-2'>
                          {batch && (
                            <Checkbox
                              checked={
                                visibleIds.length > 0 &&
                                visibleIds.every((id) => batch.includes(id))
                              }
                              aria-label={t('Select all')}
                              onCheckedChange={(v) =>
                                setBatch(v ? visibleIds : [])
                              }
                            />
                          )}
                          {t('Remark / Key')}
                        </div>
                      ),
                    },
                    {
                      id: 'balance',
                      className: 'w-[27%] sm:w-auto',
                      header: t('Remaining balance'),
                    },
                    {
                      id: 'discount',
                      header: t('Cost multiplier'),
                      className: 'hidden sm:table-cell',
                    },
                    {
                      id: 'capacity',
                      className: 'w-[19%] sm:w-auto',
                      header: t('Concurrency'),
                    },
                    { id: 'status', header: t('Status') },
                    {
                      id: 'arrow',
                      header: '',
                      className: 'hidden xl:table-cell',
                    },
                  ]}
                  renderRow={(item) => {
                    const chosen = batch
                      ? batch.includes(item.key_id)
                      : current === item
                    const name = item.remark || `Key #${item.index + 1}`
                    const full =
                      item.max_concurrency > 0 &&
                      item.concurrency >= item.max_concurrency
                    return (
                      <TableRow
                        aria-selected={chosen}
                        onClick={() => choose(item)}
                        className='cursor-pointer'
                      >
                        <TableCell
                          className={cn(
                            chosen && 'shadow-[inset_3px_0_0_var(--primary)]'
                          )}
                        >
                          <div className='flex items-center gap-2'>
                            {batch && (
                              <Checkbox
                                checked={chosen}
                                aria-label={name}
                                onClick={(e) => e.stopPropagation()}
                                onCheckedChange={() => choose(item)}
                              />
                            )}
                            <Button
                              size='sm'
                              variant='ghost'
                              className={cn(
                                'h-auto max-w-full min-w-0 shrink sm:max-w-24 flex-col items-start gap-0.5 p-0.5 xl:max-w-36',
                                chosen && 'text-primary'
                              )}
                              aria-pressed={chosen}
                              onClick={(e) => {
                                e.stopPropagation()
                                choose(item)
                              }}
                            >
                              <span className='max-w-full truncate font-semibold'>
                                {name}
                              </span>
                              <span
                                className='text-muted-foreground max-w-full truncate font-mono text-xs!'
                                data-table-text='secondary'
                              >
                                {item.key_preview || `#${item.index + 1}`}
                              </span>
                            </Button>
                          </div>
                        </TableCell>
                        <TableCell
                          className={cn(
                            'font-semibold!',
                            item.balance_enabled &&
                              Number(item.balance_usd) <= 0 &&
                              'text-destructive'
                          )}
                        >
                          {item.balance_enabled
                            ? money(item.balance_usd)
                            : t('Unlimited')}
                        </TableCell>
                        <TableCell className='hidden sm:table-cell'>
                          {discount(item.discount)}
                        </TableCell>
                        <TableCell>
                          {number(item.concurrency)} /{' '}
                          {item.max_concurrency
                            ? number(item.max_concurrency)
                            : t('Unlimited')}
                          {item.max_concurrency > 0 && (
                            <Progress
                              aria-label={t('Current concurrency')}
                              className={cn(
                                'mt-1 w-14 max-w-full',
                                full &&
                                  '[&_[data-slot=progress-indicator]]:bg-warning'
                              )}
                              value={Math.min(
                                100,
                                (item.concurrency / item.max_concurrency) * 100
                              )}
                            />
                          )}
                        </TableCell>
                        <TableCell>
                          <KeyStatusBadge item={item} />
                        </TableCell>
                        <TableCell className='hidden xl:table-cell'>
                          <ChevronRight
                            className={cn(
                              'text-muted-foreground size-4',
                              chosen && 'text-primary'
                            )}
                          />
                        </TableCell>
                      </TableRow>
                    )
                  }}
                />
                <MultiKeyPager
                  page={data.page}
                  pages={data.total_pages}
                  change={(next) => {
                    setPage(next)
                    setBatch(null)
                    select(undefined)
                  }}
                />
                <div className='flex items-center gap-3'>
                  <Layers className='size-5' />
                  <div className='flex-1'>
                    <h4 className='font-medium'>
                      {t('Prioritize prefix cache')}
                    </h4>
                    <p className='text-muted-foreground mt-1 text-xs'>
                      {t(
                        'Prefer the longest matching prefix on available keys. Resolve ties using the distribution mode.'
                      )}
                    </p>
                  </div>
                  <Switch
                    aria-label={t('Prioritize prefix cache')}
                    checked={data.prefix_enabled}
                    disabled={!canWrite}
                    onCheckedChange={(v) => configure({ prefix_enabled: v })}
                  />
                </div>
                <div className='flex flex-wrap items-center gap-3 border-t pt-4'>
                  <Settings2 className='size-5' />
                  <h4 className='font-medium'>{t('Async task concurrency')}</h4>
                  <ToggleGroup
                    className='bg-muted ml-auto max-w-full flex-wrap rounded-lg p-1'
                    size='sm'
                    spacing={1}
                    aria-label={t('Async task concurrency')}
                    value={[data.release_on_submit ? 'submit' : 'complete']}
                    disabled={!canWrite}
                    onValueChange={([v]) => {
                      if (v) configure({ release_on_submit: v === 'submit' })
                    }}
                  >
                    <ToggleGroupItem
                      value='submit'
                      className='aria-pressed:bg-card aria-pressed:text-primary aria-pressed:shadow-xs'
                    >
                      {t('Release on submission')}
                    </ToggleGroupItem>
                    <ToggleGroupItem
                      value='complete'
                      className='aria-pressed:bg-card aria-pressed:text-primary aria-pressed:shadow-xs'
                    >
                      {t('Release on completion')}
                    </ToggleGroupItem>
                  </ToggleGroup>
                </div>
              </section>
              <div
                ref={editor}
                className='bg-primary/[.035] min-w-0 border-t p-4 sm:p-5 lg:border-t-0 lg:border-l'
              >
                {current && (
                  <MultiKeyEditor
                    key={batch ? 'batch' : `${current.key_id}:${current.index}`}
                    item={current}
                    batch={targets}
                    canWrite={canWrite}
                    channelId={channelId}
                    confirm={confirm}
                  />
                )}
              </div>
            </div>
          </>
        )}
      </Dialog>
      <ConfirmDialog
        open={!!change}
        title={t('Confirm Action')}
        desc={change?.description ?? ''}
        disabled={!change}
        isLoading={mutation.isPending}
        destructive={change?.destructive}
        onOpenChange={(v) => {
          if (!v && !mutation.isPending) confirm(null)
        }}
        handleConfirm={() => {
          if (change && !mutation.isPending) mutation.mutate(change)
        }}
      />
    </>
  )
}

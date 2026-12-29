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
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { CreditCard, History, SlidersHorizontal } from '@/components/icons'
import { LoadingState } from '@/components/loading-state'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { getServerErrorMessage } from '@/lib/server-error-message'

import { getMultiKeyHistory } from '../../api'
import { useKeyCurrency } from '../../hooks/use-key-currency'
import { channelsQueryKeys } from '../../lib/channel-actions'
import { formatTimestamp } from '../../lib/channel-utils'
import type { KeyStatus, MultiKeyChange } from '../../types'
import { KeyConfigForm, KeyTopUpForm } from './multi-key-forms'
import { KeyStatusBadge, MultiKeyPager } from './multi-key-statistics-card'
import { MultiKeyTableRowActions } from './multi-key-table-row-actions'

interface EditorProps {
  channelId: number
  item: KeyStatus
  batch?: KeyStatus[]
  canWrite: boolean
  confirm: (change: MultiKeyChange) => void
}

export function MultiKeyEditor(props: EditorProps) {
  const { t } = useTranslation()
  const { money, number } = useKeyCurrency()
  const { item, batch } = props
  const targets = batch ?? [item]
  if (!targets.length) return <EmptyState title={t('Select keys to edit')} />
  return (
    <aside className='space-y-4'>
      <div className='flex min-h-8 items-center gap-2'>
        {batch ? (
          <h3 className='font-semibold'>
            {t('Selected keys: {{count}}', { count: number(batch.length) })}
          </h3>
        ) : (
          <>
            <h3
              className='truncate text-base font-semibold'
              title={item.remark}
            >
              {item.remark || `Key #${item.index + 1}`}
            </h3>
            <span className='text-muted-foreground mr-auto font-mono text-xs'>
              {item.key_preview}
            </span>
            <KeyStatusBadge item={item} />
          </>
        )}
      </div>
      {!batch && item.status !== 1 && (
        <div className='text-muted-foreground text-xs wrap-anywhere'>
          {item.reason && (
            <p>
              {t('Disabled Reason')} · {item.reason}
            </p>
          )}
          {!!item.disabled_time && (
            <p>
              {t('Disabled Time')} · {formatTimestamp(item.disabled_time)}
            </p>
          )}
        </div>
      )}
      {!batch && Number(item.reserved_usd) > 0 && (
        <p className='text-muted-foreground text-xs'>
          {t('Reserved balance')} · {money(item.reserved_usd)}
        </p>
      )}
      <Tabs defaultValue='config' className='gap-4'>
        <TabsList className='[&_[role=tab][data-active]]:text-primary w-full [&_[role=tab]]:px-1 [&_[role=tab]]:text-xs'>
          <TabsTrigger value='config'>
            <SlidersHorizontal />
            {t('Configuration')}
          </TabsTrigger>
          {props.canWrite && (
            <TabsTrigger value='topup'>
              <CreditCard />
              {batch ? t('Batch top-up') : t('Top up')}
            </TabsTrigger>
          )}
          {!batch && (
            <TabsTrigger value='history'>
              <History />
              {t('Details')}
            </TabsTrigger>
          )}
        </TabsList>
        <TabsContent value='config'>
          {!batch && (
            <div className='mb-2 flex flex-wrap items-center justify-between gap-1'>
              <label htmlFor='multi-key-remark' className='text-sm font-medium'>
                {t('Key remark')}
              </label>
              <MultiKeyTableRowActions
                item={item}
                confirm={props.confirm}
                canWrite={props.canWrite}
              />
            </div>
          )}
          <KeyConfigForm
            keys={targets}
            batch={!!batch}
            canWrite={props.canWrite}
            confirm={props.confirm}
          />
        </TabsContent>
        {props.canWrite && (
          <TabsContent value='topup'>
            {targets.every((k) => k.balance_enabled) ? (
              <KeyTopUpForm
                keys={targets}
                batch={!!batch}
                confirm={props.confirm}
              />
            ) : (
              <p className='text-muted-foreground'>
                {t(
                  'Enable balance tracking on all selected keys before topping up.'
                )}
              </p>
            )}
          </TabsContent>
        )}
        {!batch && (
          <TabsContent value='history'>
            <KeyLedger item={item} channelId={props.channelId} />
          </TabsContent>
        )}
      </Tabs>
    </aside>
  )
}

function KeyLedger(props: Pick<EditorProps, 'item' | 'channelId'>) {
  const { t } = useTranslation()
  const { money, discount, number } = useKeyCurrency()
  const [page, setPage] = useState(1)
  const pageSize = 8
  const query = useQuery({
    queryKey: [
      ...channelsQueryKeys.detail(props.channelId),
      'multi-key',
      'ledger',
      props.item.key_id,
      page,
    ],
    queryFn: () =>
      getMultiKeyHistory(props.channelId, props.item.key_id, page, pageSize),
    gcTime: 0,
    retry: false,
    meta: { errorToast: false },
    refetchInterval: page === 1 ? 10000 : false,
  })
  const labels = {
    consume: t('Usage charge'),
    adjust: t('Balance adjustment'),
    recharge: t('Manual top-up'),
  }
  return (
    <>
      <div className='grid grid-cols-2 gap-2 border-b pb-4'>
        <div>
          <p className='text-muted-foreground text-xs'>
            {t('Total topped up')}
          </p>
          <strong className='text-base wrap-anywhere'>
            {money(props.item.recharged_usd)}
          </strong>
        </div>
        <div>
          <p className='text-muted-foreground text-xs'>{t('Total spent')}</p>
          <strong className='text-base wrap-anywhere'>
            {money(props.item.consumed_usd)}
          </strong>
        </div>
      </div>
      {query.isPending && <LoadingState />}
      {query.isError && (
        <ErrorState
          description={getServerErrorMessage(query.error)}
          onRetry={() => void query.refetch()}
        />
      )}
      {query.data && (
        <>
          {!query.data.items.length && <EmptyState title={t('No records')} />}
          <div className='max-h-80 divide-y overflow-auto text-xs'>
            {query.data.items.map((entry) => (
              <div key={entry.id} className='space-y-1 py-3 wrap-anywhere'>
                <div className='flex flex-wrap justify-between gap-x-1 text-sm'>
                  <span>{labels[entry.type] || entry.type}</span>
                  <strong
                    className={
                      Number(entry.amount_usd) > 0 ? 'text-success' : ''
                    }
                  >
                    {Number(entry.amount_usd) > 0 && '+'}
                    {money(entry.amount_usd)}
                  </strong>
                </div>
                <div className='text-muted-foreground flex flex-wrap justify-between'>
                  <span>{formatTimestamp(entry.created_at)}</span>
                  <span>
                    {t('Balance')} {money(entry.balance_usd)}
                  </span>
                </div>
                {entry.type === 'consume' && entry.cost_usd && (
                  <p>
                    {t('Usage charge')} {money(entry.cost_usd)} ·{' '}
                    {discount(entry.discount)} · {t('Concurrency')}{' '}
                    {number(entry.concurrency)}
                  </p>
                )}
                {entry.operator_id > 0 && (
                  <p>
                    {t('Operator')} #{entry.operator_id}
                  </p>
                )}
                {entry.note && <p>{entry.note}</p>}
              </div>
            ))}
          </div>
          <MultiKeyPager
            page={page}
            pages={Math.ceil(query.data.total / pageSize)}
            change={setPage}
          />
        </>
      )}
    </>
  )
}

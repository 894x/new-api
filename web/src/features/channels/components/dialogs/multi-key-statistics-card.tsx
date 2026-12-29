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

import { Activity, Coins, KeyRound, Wallet } from '@/components/icons'
import { StatusBadge, type StatusVariant } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

import { useKeyCurrency } from '../../hooks/use-key-currency'
import { getMultiKeyStatusConfig } from '../../lib/multi-key-utils'
import type { KeyStatus, MultiKeyStatusResponse } from '../../types'

export function KeyStatusBadge(props: { item: KeyStatus }) {
  const { t } = useTranslation()
  const item = props.item
  const status = getMultiKeyStatusConfig(item.status)
  let variant: StatusVariant = status.variant
  let label = t(status.label)
  if (item.status === 1) {
    label = t('Available')
    if (
      item.balance_enabled &&
      Number(item.balance_usd) <= Number(item.reserved_usd)
    ) {
      label = t('Balance exhausted')
      variant = 'danger'
    } else if (
      item.max_concurrency > 0 &&
      item.concurrency >= item.max_concurrency
    ) {
      label = t('Concurrency full')
      variant = 'warning'
    }
  }
  return (
    <StatusBadge
      label={label}
      variant={variant}
      copyable={false}
      className={cn(
        'h-auto rounded-lg py-1 text-xs! [&>span]:whitespace-normal [&>span]:wrap-anywhere',
        variant === 'success' && 'bg-success/10',
        variant === 'danger' && 'bg-destructive/10',
        variant === 'warning' && 'bg-warning/10',
        variant === 'neutral' && 'bg-muted'
      )}
    />
  )
}

export function MultiKeyStatistics(props: {
  data: MultiKeyStatusResponse['data']
}) {
  const { t } = useTranslation()
  const { money, number } = useKeyCurrency()
  const { data } = props
  const stats = [
    {
      label: t('Available keys'),
      icon: KeyRound,
      color: 'bg-blue-500/10',
      value: number(data.available_count),
      limit: number(data.total_count),
    },
    {
      label: t('Total remaining balance'),
      icon: Wallet,
      color: 'bg-emerald-500/10',
      value:
        data.balance_tracked === false
          ? t('Unlimited')
          : money(data.balance_usd),
    },
    {
      label: t('Total spent'),
      icon: Coins,
      color: 'bg-amber-500/10',
      value: money(data.consumed_usd),
    },
    {
      label: t('Current concurrency'),
      icon: Activity,
      color: 'bg-violet-500/10',
      value: number(data.concurrency),
      limit: data.max_concurrency
        ? number(data.max_concurrency)
        : t('Unlimited'),
    },
  ]
  return (
    <div className='grid grid-cols-2 gap-y-4 border-b px-4 py-5 tabular-nums sm:px-6 md:grid-cols-4'>
      {stats.map((stat) => (
        <div
          key={stat.label}
          className='flex min-w-0 items-center gap-2 even:border-l even:pl-3 sm:gap-3 md:not-first:border-l md:not-first:pl-5'
        >
          <span
            className={cn(
              'hidden size-10 shrink-0 place-content-center rounded-xl sm:grid',
              stat.color
            )}
          >
            <stat.icon className='size-6' />
          </span>
          <div className='min-w-0 pr-1'>
            <span className='text-muted-foreground text-xs'>{stat.label}</span>
            <div className='flex flex-wrap items-baseline gap-x-1'>
              <strong className='text-lg font-semibold wrap-anywhere lg:text-xl xl:text-2xl'>
                {stat.value}
              </strong>
              {stat.limit && (
                <span className='text-muted-foreground text-sm'>
                  / {stat.limit}
                </span>
              )}
            </div>
          </div>
        </div>
      ))}
    </div>
  )
}

export function MultiKeyPager(props: {
  page: number
  pages: number
  change: (page: number) => void
}) {
  const { t } = useTranslation()
  const { number } = useKeyCurrency()
  if (props.pages <= 1 && props.page <= 1) return null
  return (
    <div className='mt-3 flex flex-wrap items-center justify-between gap-2 text-xs'>
      <span className='text-muted-foreground'>
        {t('Page {{current}} of {{total}}', {
          current: number(props.page),
          total: number(props.pages),
        })}
      </span>
      <div className='flex gap-1'>
        <Button
          variant='outline'
          size='sm'
          onClick={() => props.change(props.page - 1)}
          disabled={props.page <= 1}
        >
          {t('Previous')}
        </Button>
        <Button
          variant='outline'
          size='sm'
          onClick={() => props.change(props.page + 1)}
          disabled={props.page >= props.pages}
        >
          {t('Next')}
        </Button>
      </div>
    </div>
  )
}

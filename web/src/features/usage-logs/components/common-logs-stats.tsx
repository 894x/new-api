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
import { getRouteApi } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { Skeleton } from '@/components/ui/skeleton'
import { toIntlLocale } from '@/i18n/languages'
import { formatLogQuota, formatNumber, formatCompactNumber } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import { getLogStats, getUserLogStats } from '../api'
import { buildApiParams } from '../lib/utils'
import { useLogsViewScope, useUsageLogsContext } from './usage-logs-provider'

const route = getRouteApi('/_authenticated/usage-logs/$section')

export function StatBadge(props: {
  label: string
  value: string | number
  accent: string
  details?: [string, string][]
  note?: string
}) {
  const content = (
    <span className='inline-flex h-7 shrink-0 items-center gap-1.5 rounded-full bg-[var(--console-control)] px-2.5 text-xs whitespace-nowrap'>
      <span className={cn('size-1.5 rounded-full', props.accent)} />
      <span className='text-[var(--studio-text-secondary)]'>{props.label}</span>
      <span className='font-mono font-semibold text-[var(--studio-foreground)] tabular-nums'>
        {props.value}
      </span>
    </span>
  )
  if (!props.details && !props.note) return content
  return (
    <Popover>
      <PopoverTrigger
        openOnHover
        delay={200}
        render={
          <Button
            variant='ghost'
            className='h-7 rounded-full p-0 font-normal'
          />
        }
      >
        {content}
      </PopoverTrigger>
      <PopoverContent
        side='bottom'
        className='w-60 max-w-[calc(100vw-2rem)] gap-2 p-3 text-xs'
      >
        <PopoverTitle>{props.label}</PopoverTitle>
        {props.details?.map(([label, value]) => (
          <div key={label} className='flex items-center justify-between gap-4'>
            <span className='text-muted-foreground'>{label}</span>
            <span className='font-mono tabular-nums'>{value}</span>
          </div>
        ))}
        {props.note && <p className='text-muted-foreground'>{props.note}</p>}
      </PopoverContent>
    </Popover>
  )
}

export function CommonLogsStats() {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const { isAdminView: isAdmin } = useLogsViewScope()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const {
    page: _page,
    pageSize: _pageSize,
    ...searchParams
  } = route.useSearch()
  const { sensitiveVisible } = useUsageLogsContext()

  const { data: stats, isLoading } = useQuery({
    queryKey: ['usage-logs-stats', isAdmin, userId, searchParams],
    queryFn: async () => {
      const params = {
        ...buildApiParams({
          page: 1,
          pageSize: 1,
          searchParams,
          columnFilters: [],
          isAdmin,
        }),
        metrics: true,
      }

      const result = isAdmin
        ? requireServerSuccess(await getLogStats(params))
        : requireServerSuccess(await getUserLogStats(params))

      return result.data ?? null
    },
    refetchOnWindowFocus: false,
  })

  if (isLoading) {
    return (
      <div className='flex min-w-0 items-center gap-2 overflow-hidden'>
        <Skeleton className='h-7 w-[150px] rounded-full' />
        <Skeleton className='h-7 w-[100px] rounded-full' />
        <Skeleton className='h-7 w-[120px] rounded-full' />
      </div>
    )
  }

  const metrics = stats?.metrics
  const requests = metrics?.request_count ?? 0
  const success = requests - (metrics?.failure_count ?? 0)
  const missing = '—'
  const number = (value: number) => formatNumber(value, locale)
  const duration = (ms: number | null | undefined) => {
    if (ms == null) return missing
    return ms < 1000
      ? `${number(ms)} ${t('ms')}`
      : `${number(ms / 1000)} ${t('s')}`
  }
  const money = (quota?: number) => {
    if (!sensitiveVisible) return '••••'
    return quota == null ? missing : formatLogQuota(quota)
  }
  const attemptsNote = t('Each retry counts as a separate attempt.')
  return (
    <div
      className='max-sm:no-scrollbar flex max-w-full min-w-0 flex-nowrap items-center gap-1.5 overflow-x-auto overscroll-x-contain py-0.5'
      role='group'
      aria-label={t('Usage statistics')}
    >
      <StatBadge
        label={t('Usage')}
        value={money(stats?.quota)}
        accent='bg-sky-500/70'
      />
      <StatBadge
        label={t('RPM')}
        value={stats ? number(stats.rpm) : missing}
        accent='bg-rose-500/65'
      />
      <StatBadge
        label={t('TPM')}
        value={stats ? number(stats.tpm) : missing}
        accent='bg-slate-400/70'
      />
      <StatBadge
        label={t('Success rate')}
        value={requests ? `${number((success / requests) * 100)}%` : missing}
        accent='bg-emerald-500/80'
        details={
          metrics
            ? [
                [t('Success'), number(success)],
                [t('Failed'), number(metrics.failure_count)],
                ['HTTP 429', number(metrics.http_429)],
                ['HTTP 5xx', number(metrics.http_5xx)],
              ]
            : undefined
        }
        note={attemptsNote}
      />
      <StatBadge
        label={t('Cache hit rate')}
        value={
          metrics?.input_tokens
            ? `${number((metrics.cache_read_tokens / metrics.input_tokens) * 100)}%`
            : missing
        }
        accent='bg-violet-500/80'
        details={
          metrics?.input_tokens
            ? [
                [t('Cache read'), number(metrics.cache_read_tokens)],
                [t('Cache write'), number(metrics.cache_write_tokens)],
                [
                  t('Uncached input'),
                  number(
                    metrics.input_tokens -
                      metrics.cache_read_tokens -
                      metrics.cache_write_tokens
                  ),
                ],
                [t('Input Tokens'), number(metrics.input_tokens)],
              ]
            : undefined
        }
        note={t(
          'Cache reads divided by total input tokens for requests with recorded cache usage.'
        )}
      />
      <StatBadge
        label={t('Avg. TTFT')}
        value={duration(metrics?.avg_ttft_ms)}
        accent='bg-blue-500/80'
        details={
          metrics?.ttft_samples
            ? [
                ['P50', duration(metrics.p50_ms)],
                ['P90', duration(metrics.p90_ms)],
                ['P95', duration(metrics.p95_ms)],
                ['P99', duration(metrics.p99_ms)],
                [t('Samples'), number(metrics.ttft_samples)],
              ]
            : undefined
        }
        note={t('Time to first token for streaming requests.')}
      />
      <StatBadge
        label={t('Avg. output speed')}
        value={
          metrics?.avg_output_tps == null
            ? missing
            : `${number(metrics.avg_output_tps)} t/s`
        }
        accent='bg-orange-500/80'
        details={
          metrics?.speed_samples
            ? [[t('Samples'), number(metrics.speed_samples)]]
            : undefined
        }
        note={t(
          'Average tokens per second after the first token, for streaming requests only.'
        )}
      />
      <StatBadge
        label={t('Requests')}
        value={metrics ? formatCompactNumber(requests, locale) : missing}
        accent='bg-cyan-500/80'
        details={metrics ? [[t('Requests'), number(requests)]] : undefined}
        note={attemptsNote}
      />
      <StatBadge
        label={t('Avg. cost per request')}
        value={money(stats && requests ? stats.quota / requests : undefined)}
        accent='bg-amber-500/80'
        note={t('Total usage divided by all attempts, including failures.')}
      />
    </div>
  )
}

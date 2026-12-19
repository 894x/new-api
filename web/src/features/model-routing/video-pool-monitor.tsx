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

import {
  StaticDataTable,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useIsMobile } from '@/hooks/use-mobile'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

import type { VideoMetric, VideoPoolData } from './video-pool-api'

export function VideoPoolMonitor(props: {
  data: VideoPoolData
  refresh: () => void
  refreshing: boolean
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const view = props.data.preview
  const mobile = useIsMobile()
  let owner = t('Default resource pool')
  if (view.scope.user_id) {
    owner = `${t('User override')} #${view.scope.user_id}`
  } else if (view.scope.service_type_id) {
    owner = `${t('Service type pool')} #${view.scope.service_type_id}`
  }
  const labels = {
    unavailable: t('Unavailable'),
    measured: t('Based on history'),
    learning: t('Insufficient history'),
    slow: t('Above target'),
    priority: t('Priority routing'),
    cooldown: t('Cooling down'),
  }
  const names = new Map(
    props.data.candidates.map((row) => [row.channel_id, row.channel_name])
  )
  const total = view.candidates.reduce(
    (sum, row) => sum + row.successes + row.failures,
    0
  )
  const count = (row: VideoMetric) => row.successes + row.failures
  const columns: StaticDataTableColumn<VideoMetric>[] = [
    {
      id: 'rank',
      header: t('Rank'),
      cell: (row) => (row.rank ? formatNumber(row.rank, locale) : '—'),
    },
    {
      id: 'channel',
      header: t('Channel'),
      cell: (row) => (
        <span
          className='block max-w-48 truncate'
          title={names.get(row.channel_id)}
        >
          {names.get(row.channel_id)} #{row.channel_id}
        </span>
      ),
    },
    {
      id: 'state',
      header: t('Status'),
      cell: (row) => (
        <Badge variant={row.state === 'cooldown' ? 'destructive' : 'outline'}>
          {labels[row.state]}
        </Badge>
      ),
    },
    {
      id: 'speed',
      header: t('Seconds per output second'),
      cell: (row) =>
        row.samples ? formatNumber(row.seconds_per_second, locale) : '—',
    },
    {
      id: 'score',
      header: t('Adjusted seconds per output second'),
      cell: (row) =>
        row.score == null ? '—' : formatNumber(row.score, locale),
    },
    {
      id: 'samples',
      header: t('Valid historical samples'),
      cell: (row) => formatNumber(row.samples, locale),
    },
    {
      id: 'estimated',
      header: t('Estimated samples'),
      cell: (row) => formatNumber(row.estimated_samples, locale),
    },
    {
      id: 'duration',
      header: t('Average generation time (s)'),
      cell: (row) =>
        row.timed_successes ? formatNumber(row.average_seconds, locale) : '—',
    },
    {
      id: 'queue',
      header: t('Average queue time (s)'),
      cell: (row) =>
        row.queue_samples
          ? formatNumber(row.average_queue_seconds, locale)
          : '—',
    },
    {
      id: 'active',
      header: t('In progress'),
      cell: (row) => formatNumber(row.active, locale),
    },
    {
      id: 'completed',
      header: t('Completed attempts'),
      cell: (row) => formatNumber(count(row), locale),
    },
    {
      id: 'success',
      header: t('Success rate'),
      cell: (row) =>
        count(row)
          ? `${formatNumber((row.successes * 100) / count(row), locale)}%`
          : '—',
    },
    {
      id: 'share',
      header: t('Traffic share'),
      cell: (row) =>
        total ? `${formatNumber((count(row) * 100) / total, locale)}%` : '—',
    },
  ]
  const tabs = [
    {
      key: 'performance',
      label: t('Performance'),
      fields: ['state', 'speed', 'score', 'samples', 'success'],
    },
    {
      key: 'details',
      label: t('Details'),
      fields: [
        'duration',
        'queue',
        'estimated',
        'active',
        'completed',
        'share',
      ],
    },
  ]
  function displayColumns(
    fields: string[]
  ): StaticDataTableColumn<VideoMetric>[] {
    const metrics = columns.filter((c) => fields.includes(c.id))
    if (!mobile) {
      return columns
        .filter(
          (c) => c.id === 'rank' || c.id === 'channel' || fields.includes(c.id)
        )
        .map((c) => ({
          ...c,
          className: 'whitespace-normal break-words leading-snug',
        }))
    }
    return [
      {
        id: 'mobile',
        header: t('Channel'),
        cellClassName: 'whitespace-normal',
        cell: (row, index) => (
          <div className='space-y-2'>
            <div className='flex flex-wrap items-center gap-2'>
              <span className='text-muted-foreground text-xs'>
                {row.rank ? formatNumber(row.rank, locale) : '—'}
              </span>
              <span className='min-w-0 flex-1 truncate font-medium'>
                {names.get(row.channel_id)} #{row.channel_id}
              </span>
              <Badge variant='outline'>{labels[row.state]}</Badge>
            </div>
            <dl className='grid min-w-0 grid-cols-2 gap-x-3 gap-y-2'>
              {metrics
                .filter((c) => c.id !== 'state')
                .map((metric) => (
                  <div key={metric.id} className='min-w-0'>
                    <dt className='text-muted-foreground text-xs whitespace-normal'>
                      {metric.header}
                    </dt>
                    <dd className='text-sm font-medium'>
                      {metric.cell?.(row, index)}
                    </dd>
                  </div>
                ))}
            </dl>
          </div>
        ),
      },
    ]
  }
  return (
    <section className='space-y-3' aria-label={t('Video routing preview')}>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex flex-wrap items-center gap-2'>
          <h3 className='text-sm font-medium'>{t('Video routing preview')}</h3>
          <Badge variant='outline'>
            {owner} ·{' '}
            {view.inherited ? t('Default pool') : t('Independent pool')}
          </Badge>
          {view.full && (
            <Badge variant='destructive'>
              {t('Concurrency limit reached')}
            </Badge>
          )}
          <Badge variant='secondary'>
            {t('{{count}} active tasks', { count: view.active })}
          </Badge>
        </div>
        <Button
          type='button'
          variant='outline'
          size='sm'
          onClick={props.refresh}
          disabled={props.refreshing}
        >
          {t('Refresh')}
        </Button>
      </div>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Based on saved settings and up to {{limit}} completed requests from the last {{minutes}} minutes. Only real traffic contributes to these statistics. Routing also checks parameters and asset availability.',
          {
            minutes: formatNumber(view.window_minutes, locale),
            limit: formatNumber(view.sample_limit, locale),
          }
        )}
      </p>
      {view.candidates.some((row) => row.score != null) && (
        <p className='text-muted-foreground text-xs'>
          {t(
            'Adjusted time is the average seconds per output second divided by the success rate. Equal ranks use channel weights.'
          )}
        </p>
      )}
      <Tabs defaultValue='performance'>
        <TabsList aria-label={t('Video routing metrics')}>
          {tabs.map((tab) => (
            <TabsTrigger key={tab.key} value={tab.key}>
              {tab.label}
            </TabsTrigger>
          ))}
        </TabsList>
        {tabs.map((tab) => (
          <TabsContent key={tab.key} value={tab.key}>
            <StaticDataTable
              data={view.candidates}
              columns={displayColumns(tab.fields)}
              headerRowClassName={mobile ? 'sr-only' : undefined}
              getRowKey={(row) => row.channel_id}
              className='max-h-[40dvh] overflow-auto'
              tableClassName='w-full tabular-nums max-md:table-fixed'
              tableProps={{ withContainer: false }}
              containerProps={{
                role: 'region',
                'aria-label': t('Video routing metrics'),
                tabIndex: 0,
              }}
              emptyContent={t('No eligible channels for this resolution')}
            />
          </TabsContent>
        ))}
      </Tabs>
    </section>
  )
}

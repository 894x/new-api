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

import { CopyButton } from '@/components/copy-button'
import { StaticDataTable } from '@/components/data-table'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toIntlLocale } from '@/i18n/languages'
import { formatTimestamp, formatNumber } from '@/lib/format'

import { listDeliveries, type Delivery, type Endpoint } from './api'

export function DeliveryStatus({ job }: { job: Delivery }) {
  const { t } = useTranslation()
  const labels: Record<string, string> = {
    pending: t('Pending'),
    sending: t('Sending'),
    delivered: t('Delivered'),
    failed: t('Failed'),
    cancelled: t('Cancelled'),
  }
  return (
    <Badge variant={job.status === 'failed' ? 'destructive' : 'secondary'}>
      {labels[job.status]}
    </Badge>
  )
}

type Props = { hooks: Endpoint[]; busy: boolean; replay: (id: number) => void }
export function HookHistory(props: Props) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [filters, setFilters] = useState<Record<string, string>>({})
  const [pages, setPages] = useState<number[]>([])
  const before = pages.at(-1) ?? 0
  const params = { ...filters, before }
  const history = useQuery({
    queryKey: ['event-hooks', 'deliveries', params],
    queryFn: () => listDeliveries(params),
    refetchInterval: 15000,
  })
  const jobs = history.data?.items ?? []
  const states: Record<string, string> = {
    pending: t('Pending'),
    sending: t('Sending'),
    delivered: t('Delivered'),
    failed: t('Failed'),
    cancelled: t('Cancelled'),
  }
  const controls = [
    {
      key: 'endpoint_id',
      label: t('Webhook'),
      values: Object.fromEntries(
        props.hooks.filter((ep) => ep.topups).map((ep) => [ep.id, ep.name])
      ),
    },
    { key: 'status', label: t('Status'), values: states },
  ]
  const failures: Record<string, string> = {
    network: t('Network error'),
    destination: t('Invalid URL'),
    key: t('Signing key unavailable'),
  }
  return (
    <div className='space-y-3 border-t pt-4'>
      <h4 className='font-medium'>{t('Top-up delivery history')}</h4>
      <div className='flex flex-wrap items-center gap-2'>
        {controls.map((control) => (
          <Select
            key={control.key}
            value={filters[control.key] || 'all'}
            onValueChange={(value) => {
              setFilters({
                ...filters,
                [control.key]: value === 'all' ? '' : (value ?? ''),
              })
              setPages([])
            }}
          >
            <SelectTrigger aria-label={control.label} className='max-w-full'>
              <SelectValue>
                {control.values[filters[control.key]] ?? control.label}
              </SelectValue>
            </SelectTrigger>
            <SelectContent>
              <SelectItem value='all'>{t('All')}</SelectItem>
              {Object.entries(control.values).map(([id, text]) => (
                <SelectItem key={id} value={id}>
                  {text}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ))}
        <Button
          variant='outline'
          size='sm'
          disabled={history.isFetching}
          onClick={() => void history.refetch()}
        >
          {t('Refresh')}
        </Button>
      </div>
      {history.isLoading && <LoadingState inline />}
      {history.isError && <ErrorState onRetry={() => void history.refetch()} />}
      {history.data && (
        <StaticDataTable
          data={jobs}
          getRowKey={(row) => row.id}
          emptyContent={t('No deliveries yet')}
          columns={[
            {
              id: 'time',
              header: t('Time'),
              cell: (j) => formatTimestamp(j.updated_at),
            },
            {
              id: 'endpoint',
              header: t('Webhook'),
              cellClassName: 'max-w-48 truncate',
              cell: (j) =>
                props.hooks.find((e) => e.id === j.endpoint_id)?.name ??
                j.endpoint_id,
            },
            {
              id: 'event',
              header: t('Event ID'),
              cell: (j) => (
                <div className='flex items-center gap-1'>
                  <span className='max-w-36 truncate' title={j.event_id}>
                    {j.event_id}
                  </span>
                  <CopyButton value={j.event_id} tooltip={t('Copy event ID')} />
                </div>
              ),
            },
            {
              id: 'state',
              header: t('Status'),
              cell: (j) => (
                <div className='flex items-center gap-1'>
                  <DeliveryStatus job={j} />
                  {j.http_status || failures[j.failure]}
                </div>
              ),
            },
            {
              id: 'duration',
              header: t('Duration'),
              cell: (j) =>
                j.attempts ? `${formatNumber(j.duration_ms, locale)} ms` : '—',
            },
            {
              id: 'attempts',
              header: t('Attempts'),
              cell: (j) => formatNumber(j.attempts, locale),
            },
            {
              id: 'next',
              header: t('Next retry'),
              cell: (j) =>
                j.attempts && j.status === 'pending'
                  ? formatTimestamp(j.next_attempt_at)
                  : '—',
            },
            {
              id: 'action',
              header: t('Actions'),
              cell: (j) =>
                j.status === 'failed' && (
                  <Button
                    size='sm'
                    variant='outline'
                    disabled={
                      props.busy ||
                      !props.hooks.some(
                        (ep) => ep.id === j.endpoint_id && ep.enabled
                      )
                    }
                    onClick={() => props.replay(j.id)}
                  >
                    {t('Retry')}
                  </Button>
                ),
            },
          ]}
        />
      )}
      {(pages.length > 0 || history.data?.more) && (
        <div className='flex justify-end gap-2'>
          <Button
            variant='outline'
            size='sm'
            disabled={!before}
            onClick={() => setPages(pages.slice(0, -1))}
          >
            {t('Previous')}
          </Button>
          <Button
            variant='outline'
            size='sm'
            disabled={!history.data?.more}
            onClick={() => {
              const last = jobs.at(-1)
              if (last) setPages([...pages, last.id])
            }}
          >
            {t('Next')}
          </Button>
        </div>
      )}
    </div>
  )
}

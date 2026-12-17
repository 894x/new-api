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
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Download, Loader2 } from '@/components/icons'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldLabel, FieldSet, FieldTitle } from '@/components/ui/field'
import { ScrollArea } from '@/components/ui/scroll-area'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { toIntlLocale } from '@/i18n/languages'
import { getCurrencyLabel } from '@/lib/currency'
import { formatNumber } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'

import { supportsLogExportType } from '../lib/export'
import {
  buildLogExportRequest,
  getDefaultLogExportFields,
  getLogExportFields,
  type LogExportView,
} from '../lib/log-export'
import { createLogExport, getLogExportConfig } from '../log-export-api'
import type { GetLogsParams, LogExportRequest } from '../types'
import { CompactDateTimeRangePicker } from './compact-date-time-range-picker'
import { LogExportHistory } from './log-export-history'

interface LogExportDialogProps {
  iconOnly?: boolean
  scope: 'all' | 'self'
  params: GetLogsParams
  maxDays?: number
  exporter?: typeof createLogExport
}

export function LogExportDialog(props: LogExportDialogProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [panel, setPanel] = useState('new')
  const [range, setRange] = useState<{ start?: Date; end?: Date }>({})
  const handleOpenChange = (next: boolean) => {
    if (next) {
      setPanel('new')
      setRange({
        start: props.params.start_timestamp
          ? new Date(props.params.start_timestamp * 1000)
          : undefined,
        end: props.params.end_timestamp
          ? new Date(props.params.end_timestamp * 1000)
          : undefined,
      })
    }
    setOpen(next)
  }
  const maxDays = props.maxDays || 365
  const startMs = range.start?.getTime()
  const endMs = range.end?.getTime()
  let rangeError = ''
  if (startMs !== undefined && endMs !== undefined) {
    if (endMs < startMs) rangeError = t('End time must be after start time')
    else if (Math.min(endMs, Date.now()) - startMs > maxDays * 86400000) {
      rangeError = t('The time range cannot exceed {{days}} days', {
        days: maxDays,
      })
    }
  }
  const params = {
    ...props.params,
    start_timestamp:
      startMs === undefined ? undefined : Math.floor(startMs / 1000),
    end_timestamp: endMs === undefined ? undefined : Math.floor(endMs / 1000),
  }
  const config = useQuery({
    queryKey: ['log-export-config'],
    queryFn: getLogExportConfig,
    enabled: open,
    meta: { errorToast: false },
  })
  const [adminView, setAdminView] = useState<'upstream' | 'downstream'>(
    'upstream'
  )
  const view: LogExportView = props.scope === 'self' ? 'self' : adminView
  const typeAllowed = supportsLogExportType(view, params.type)
  const [selectedByView, setSelectedByView] = useState<
    Record<LogExportView, string[]>
  >(() => ({
    upstream: getDefaultLogExportFields('upstream'),
    downstream: getDefaultLogExportFields('downstream'),
    self: getDefaultLogExportFields('self'),
  }))
  const exportMutation = useMutation({
    mutationFn: (request: LogExportRequest) =>
      (props.exporter ?? createLogExport)(request),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['log-exports'] })
      setPanel('history')
      toast.success(
        t('Export queued. You can download it from export history when ready.')
      )
    },
    onError: (error) => handleServerError(error, t('Failed to export logs')),
  })
  const exporting = exportMutation.isPending
  const unit = config.data?.currency
  let currency = getCurrencyLabel()
  if (unit) currency = unit.type === 'CUSTOM' ? unit.symbol : unit.type

  const availableFields = useMemo(() => getLogExportFields(view), [view])
  const selectedFields = selectedByView[view]
  const selectedFieldSet = useMemo(
    () => new Set(selectedFields),
    [selectedFields]
  )
  const scopeItems = useMemo(
    () => [
      { value: 'upstream', label: t('Upstream channel attempts') },
      { value: 'downstream', label: t('Downstream final requests') },
    ],
    [t]
  )
  const scopeLabel =
    scopeItems.find((item) => item.value === view)?.label ??
    t('Upstream channel attempts')

  const toggleField = (key: string, checked: boolean) => {
    setSelectedByView((current) => {
      const selected = current[view]
      return {
        ...current,
        [view]: checked
          ? [...selected, key]
          : selected.filter((field) => field !== key),
      }
    })
  }

  const handleExport = () => {
    if (selectedFields.length === 0) return
    exportMutation.mutate(buildLogExportRequest(view, selectedFields, params))
  }

  return (
    <Dialog
      open={open}
      onOpenChange={handleOpenChange}
      contentClassName='sm:max-w-4xl'
      title={
        props.scope === 'self'
          ? t('Export my consumption data')
          : t('Export usage logs')
      }
      description={t('Export currency: {{currency}}', { currency })}
      trigger={
        <Button
          variant='outline'
          size={props.iconOnly ? 'icon' : 'sm'}
          aria-label={t('Export')}
          data-icon={props.iconOnly ? undefined : 'inline-start'}
        >
          <Download aria-hidden='true' />
          {!props.iconOnly && t('Export')}
        </Button>
      }
      footer={
        <>
          <Button
            type='button'
            variant='outline'
            onClick={() => handleOpenChange(false)}
            disabled={exporting}
          >
            {t('Cancel')}
          </Button>
          {panel === 'new' && (
            <Button
              type='button'
              onClick={handleExport}
              disabled={
                exporting ||
                !typeAllowed ||
                !!rangeError ||
                selectedFields.length === 0 ||
                !config.data
              }
              data-icon='inline-start'
            >
              {exporting ? <Loader2 className='animate-spin' /> : <Download />}
              {exporting ? t('Exporting...') : t('Export')}
            </Button>
          )}
        </>
      }
    >
      <Tabs
        value={panel}
        onValueChange={(value) => {
          if (!exporting) setPanel(String(value))
        }}
      >
        <TabsList aria-label={t('Export panel')}>
          <TabsTrigger value='new'>{t('Background ZIP')}</TabsTrigger>
          <TabsTrigger value='history'>{t('Export history')}</TabsTrigger>
        </TabsList>
        <TabsContent value='new' className='space-y-4'>
          <div className='space-y-2'>
            <CompactDateTimeRangePicker
              start={range.start}
              end={range.end}
              onChange={setRange}
            />
            {rangeError && (
              <p role='alert' className='text-destructive text-sm'>
                {rangeError}
              </p>
            )}
          </div>
          {!typeAllowed && (
            <p role='status' className='text-muted-foreground text-sm'>
              {t(
                'This log type cannot be exported. Change the log type filter and try again.'
              )}
            </p>
          )}
          <div className='bg-muted/40 space-y-1 rounded-lg border p-3 text-sm'>
            <p>
              {view === 'self'
                ? t(
                    'Charges are positive and refunds negative. Amounts without a historical conversion rate are left blank.'
                  )
                : t(
                    'Exports matching usage and error logs as detail and summary CSV files. Failed requests keep pricing empty.'
                  )}
            </p>
            {config.data && (
              <p className='text-muted-foreground'>
                {t(
                  'Maximum {{count}} records per export. Files are kept for {{days}} days.',
                  {
                    count: formatNumber(config.data.max_rows, locale),
                    days: config.data.retention_days,
                  }
                )}
              </p>
            )}
            {config.data && (
              <p className='text-muted-foreground'>
                {t('Maximum file size: {{size}} MiB.', {
                  size: formatNumber(
                    config.data.max_file_bytes / 1024 / 1024,
                    locale
                  ),
                })}
              </p>
            )}
            {config.isPending && (
              <p role='status'>{t('Loading export limit...')}</p>
            )}
            {config.isError && (
              <div role='alert' className='flex items-center gap-2'>
                <span>{t('Unable to load export limit')}</span>
                <Button
                  variant='outline'
                  size='sm'
                  onClick={() => void config.refetch()}
                >
                  {t('Retry')}
                </Button>
              </div>
            )}
          </div>
          <FieldSet>
            {props.scope === 'all' && (
              <Field>
                <FieldLabel id='log-export-view-label'>
                  {t('Reconciliation view')}
                </FieldLabel>
                <Select
                  items={scopeItems}
                  value={view}
                  onValueChange={(value) => {
                    if (value === 'upstream' || value === 'downstream') {
                      setAdminView(value)
                    }
                  }}
                >
                  <SelectTrigger aria-labelledby='log-export-view-label'>
                    <SelectValue>{scopeLabel}</SelectValue>
                  </SelectTrigger>
                  <SelectContent alignItemWithTrigger={false}>
                    <SelectGroup>
                      {scopeItems.map((item) => (
                        <SelectItem key={item.value} value={item.value}>
                          {item.label}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
                <p className='text-muted-foreground text-xs'>
                  {view === 'upstream'
                    ? t('One row per recorded channel attempt.')
                    : t(
                        'One final row per request. Channel and upstream fields are excluded.'
                      )}
                </p>
              </Field>
            )}

            <FieldSet>
              <div className='flex items-center justify-between gap-2'>
                <FieldTitle>{t('Detail columns')}</FieldTitle>
                <div className='flex gap-1'>
                  <Button
                    type='button'
                    variant='ghost'
                    size='xs'
                    onClick={() =>
                      setSelectedByView((current) => ({
                        ...current,
                        [view]: availableFields.map((field) => field.key),
                      }))
                    }
                  >
                    {t('Select all')}
                  </Button>
                  <Button
                    type='button'
                    variant='ghost'
                    size='xs'
                    onClick={() =>
                      setSelectedByView((current) => ({
                        ...current,
                        [view]: getDefaultLogExportFields(view),
                      }))
                    }
                  >
                    {t('Reset')}
                  </Button>
                </div>
              </div>
              <ScrollArea className='h-64 rounded-lg border'>
                <div className='grid gap-1 p-3 sm:grid-cols-2'>
                  {availableFields.map((field) => {
                    let label = t(field.label)
                    if (field.key === 'original_amount_usd') {
                      label = t('Original Amount ({{currency}})', { currency })
                    }
                    if (field.key === 'actual_amount_usd') {
                      label = t('Actual Charge ({{currency}})', { currency })
                    }
                    if (field.key === 'model_price') {
                      label = t('Model Price ({{currency}})', { currency })
                    }
                    const id = `log-export-${view}-${field.key}`
                    return (
                      <Field key={field.key} orientation='horizontal'>
                        <Checkbox
                          id={id}
                          checked={selectedFieldSet.has(field.key)}
                          onCheckedChange={(checked) =>
                            toggleField(field.key, Boolean(checked))
                          }
                        />
                        <FieldLabel htmlFor={id}>{label}</FieldLabel>
                      </Field>
                    )
                  })}
                </div>
              </ScrollArea>
            </FieldSet>
          </FieldSet>
        </TabsContent>
        <TabsContent value='history'>
          <LogExportHistory key={props.scope} scope={props.scope} />
        </TabsContent>
      </Tabs>
    </Dialog>
  )
}

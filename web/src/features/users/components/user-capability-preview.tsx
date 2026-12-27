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

import { StaticDataTable } from '@/components/data-table'
import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Combobox } from '@/components/ui/combobox'
import { Field, FieldLabel } from '@/components/ui/field'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { CapabilityValidationPanel } from '@/features/channels/components/dialogs/parameter-capability-editor-dialog'
import {
  capabilityLabel,
  isMediaCapabilityPath,
} from '@/features/channels/lib/parameter-capabilities'
import type { ParameterCapabilityConfig } from '@/features/channels/types'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

import { previewUserCapabilities, type UserCapabilityPreview } from '../api'

type Layer = 'model' | 'channel' | 'user' | 'effective'
type CapabilityRow = { parameter: string; field: string } & Partial<
  Record<Layer, unknown>
>

// Keep dotted parameter paths separate from nested media fields. The server
// resolves each layer and the effective result using the relay's own policy.
function capabilityRows(
  data: UserCapabilityPreview,
  channel: UserCapabilityPreview['channels'][number]
): CapabilityRow[] {
  const rows = new Map<string, CapabilityRow>()
  function add(layer: Layer, parameter: string, field: string, value: unknown) {
    if (value && typeof value === 'object' && !Array.isArray(value)) {
      for (const [key, entry] of Object.entries(value)) {
        add(layer, parameter, field ? `${field}.${key}` : key, entry)
      }
      return
    }
    const key = `${parameter}\0${field}`
    const row: CapabilityRow = rows.get(key) ?? { parameter, field }
    row[layer] = value
    rows.set(key, row)
  }
  const layers = {
    model: data.model,
    channel: channel.channel,
    user: data.user,
    effective:
      data.policy_version === 2
        ? data.public_parameter_capabilities
        : channel.effective,
  }
  for (const layer of ['model', 'channel', 'user', 'effective'] as const) {
    for (const [parameter, config] of Object.entries(layers[layer] ?? {})) {
      add(layer, parameter, '', config)
    }
  }
  // An empty object deliberately removes every inherited constraint.
  const visible = new Set([...rows.values()].map((row) => row.parameter))
  for (const parameter of Object.keys(layers.effective ?? {})) {
    if (!visible.has(parameter)) add('effective', parameter, '', undefined)
  }
  return [...rows.values()].sort(
    (a, b) =>
      a.parameter.localeCompare(b.parameter) || a.field.localeCompare(b.field)
  )
}

export function UserCapabilityPreviewDialog(props: {
  userId: number
  group: string
  model: string
  capabilities: ParameterCapabilityConfig
  onClose: () => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [selected, setSelected] = useState<string | null>(null)
  const query = useQuery({
    queryKey: [
      'user-capability-preview',
      props.userId,
      props.group,
      props.model,
      props.capabilities,
    ],
    queryFn: () =>
      previewUserCapabilities(
        props.userId,
        props.group,
        props.model,
        props.capabilities
      ),
    gcTime: 0,
    refetchOnWindowFocus: false,
    meta: { errorToast: false },
  })
  const data = query.data
  const version2 = data?.policy_version === 2
  const channels = data?.channels ?? []
  const channel =
    channels.find((item) => String(item.channel_id) === selected) ?? channels[0]
  const labels: Record<string, string> = {
    min: t('Minimum'),
    max: t('Maximum'),
    allowed_values: t('Allowed values'),
    supported: t('Supported'),
    required: t('Required'),
    non_empty: t('Non-empty value'),
    on_violation: t('On violation'),
    participate_in_selection: t('Use for channel selection'),
    selection_path: t('Selection path'),
    transform: t('Input conversion'),
    accepted_formats: t('Accepted image formats'),
    'media.kind': t('Video delivery'),
    'media.formats.url.supported': t('Accept video URL'),
    'media.formats.base64.supported': t('Accept video Base64'),
    'media.formats.url.max_media_bytes': t('URL maximum bytes'),
    'media.formats.base64.max_media_bytes': t('Base64 maximum bytes'),
    'media.conversions.url_to_base64': t('Video URL to Base64'),
    'media.conversions.base64_to_url': t('Video Base64 to URL'),
  }
  function formatValue(value: unknown, row: CapabilityRow): string {
    if (value === undefined) return '—'
    if (
      row.field === 'supported' &&
      isMediaCapabilityPath(row.parameter) &&
      typeof value === 'boolean'
    ) {
      return value ? t('Supported') : t('Unsupported')
    }
    if (typeof value === 'boolean') return value ? t('Enabled') : t('Disabled')
    if (typeof value === 'number') {
      if (Number.isInteger(value)) return formatNumber(value, locale)
      return new Intl.NumberFormat(locale, {
        maximumSignificantDigits: 17,
      }).format(value)
    }
    if (Array.isArray(value)) return value.join(', ')
    if (value === 'drop') return t('Drop parameter')
    if (value === 'reject') return t('Reject request')
    if (value === 'clamp') return t('Clamp to range')
    return String(value)
  }

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) props.onClose()
      }}
      title={t('Preview effective capabilities')}
      description={
        version2
          ? t('V2 keeps public admission separate from channel constraints.')
          : t(
              'Preview the current draft for {{model}} in API group {{group}} without saving.',
              { model: props.model, group: props.group }
            )
      }
      contentClassName='sm:max-w-5xl'
      bodyClassName='space-y-4'
    >
      {query.isPending && <LoadingState />}
      {version2 && (
        <Alert>
          <AlertDescription>
            {t(
              'This preview shows the published V2 policy. Unsaved V1 edits are excluded.'
            )}
          </AlertDescription>
        </Alert>
      )}
      {query.isError && (
        <ErrorState
          description={query.error.message}
          onRetry={() => void query.refetch()}
        />
      )}
      {query.isSuccess && !channel && (
        <EmptyState title={t('No available channels')} />
      )}
      {query.isSuccess && data && channel && (
        <>
          <Field>
            <FieldLabel htmlFor='capability-preview-channel'>
              {t('Channel')}
            </FieldLabel>
            <Combobox
              id='capability-preview-channel'
              aria-label={t('Channel')}
              value={String(channel.channel_id)}
              options={channels.map((item) => ({
                value: String(item.channel_id),
                label: `#${item.channel_id} · ${item.channel_name}`,
              }))}
              onValueChange={setSelected}
            />
          </Field>
          {channel.invalid ? (
            <Alert variant='destructive'>
              <AlertDescription>{t('Configuration error')}</AlertDescription>
            </Alert>
          ) : (
            <Tabs defaultValue='limits'>
              <TabsList>
                <TabsTrigger value='limits'>
                  {t('Parameter capabilities')}
                </TabsTrigger>
                {!version2 && (
                  <TabsTrigger value='test'>
                    {t('Request validation')}
                  </TabsTrigger>
                )}
              </TabsList>
              <TabsContent value='limits'>
                <StaticDataTable
                  tableProps={{
                    'aria-label': t('Preview effective capabilities'),
                  }}
                  data={capabilityRows(data, channel)}
                  getRowKey={(row) =>
                    JSON.stringify([row.parameter, row.field])
                  }
                  emptyContent={t('Not configured')}
                  columns={[
                    {
                      id: 'parameter',
                      header: t('Parameter'),
                      cell: (row) => (
                        <code
                          className='break-all whitespace-normal'
                          title={row.parameter}
                        >
                          {capabilityLabel(row.parameter, t)}
                        </code>
                      ),
                    },
                    {
                      id: 'field',
                      header: t('Field'),
                      cell: (row) =>
                        row.field === 'supported' &&
                        isMediaCapabilityPath(row.parameter)
                          ? t('Support status')
                          : (labels[row.field] ?? (row.field || '—')),
                    },
                    {
                      id: 'model',
                      header: t('Model'),
                      cell: (row) => formatValue(row.model, row),
                    },
                    {
                      id: 'channel',
                      header: version2
                        ? t('Channel constraints')
                        : t('Channel'),
                      cell: (row) => formatValue(row.channel, row),
                    },
                    {
                      id: 'user',
                      header: t('User'),
                      cell: (row) => formatValue(row.user, row),
                    },
                    {
                      id: 'effective',
                      header: version2 ? t('Public admission') : t('Effective'),
                      cell: (row) => (
                        <strong>
                          {row.effective === undefined
                            ? t('Not set')
                            : formatValue(row.effective, row)}
                        </strong>
                      ),
                    },
                    {
                      id: 'source',
                      header: t('Source'),
                      cell: (row) => {
                        if (Object.hasOwn(data.user ?? {}, row.parameter)) {
                          return t('User')
                        }
                        if (
                          !version2 &&
                          Object.hasOwn(channel.channel ?? {}, row.parameter)
                        ) {
                          return t('Channel')
                        }
                        if (
                          version2 &&
                          !Object.hasOwn(data.model ?? {}, row.parameter)
                        ) {
                          return '—'
                        }
                        return t('Model')
                      },
                    },
                  ]}
                />
              </TabsContent>
              <TabsContent
                value='test'
                className='h-[55vh] min-h-0 overflow-auto'
              >
                <CapabilityValidationPanel
                  preview={{ passThrough: !!channel.pass_through }}
                  config={{ defaults: channel.effective ?? {} }}
                  models={[props.model]}
                />
              </TabsContent>
            </Tabs>
          )}
        </>
      )}
    </Dialog>
  )
}

import { useId } from 'react'
import { useTranslation } from 'react-i18next'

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
import { Plus, Trash2 } from '@/components/icons'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { Field, FieldLabel } from '@/components/ui/field'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import {
  CHANNEL_TYPE_SEEDANCE_SLS,
  CHANNEL_TYPES,
} from '@/features/channels/constants'
import { parseModelsString } from '@/features/channels/lib/model-mapping-validation'
import { isVideoGenerationModel } from '@/lib/video-model'

type MonitorTarget = { model: string; endpoint_type: string }
type MonitorConfig = {
  enabled?: boolean
  active_probe_enabled?: boolean | null
  targets?: MonitorTarget[]
}
const protocols = [
  { value: 'auto', label: 'Automatic' },
  { value: 'openai', label: 'OpenAI Chat' },
  { value: 'openai-response', label: 'OpenAI Responses' },
  { value: 'anthropic', label: 'Anthropic Messages' },
  { value: 'gemini', label: 'Gemini' },
  { value: 'embeddings', label: 'Embeddings' },
  { value: 'jina-rerank', label: 'Rerank' },
]

function parseMonitorConfig(value: string): MonitorConfig {
  if (!value) return {}
  try {
    const config: unknown = JSON.parse(value)
    if (config && typeof config === 'object' && !Array.isArray(config)) {
      const parsed = config as MonitorConfig
      if (
        (parsed.enabled === undefined || typeof parsed.enabled === 'boolean') &&
        (parsed.active_probe_enabled == null ||
          typeof parsed.active_probe_enabled === 'boolean') &&
        (parsed.targets === undefined ||
          (Array.isArray(parsed.targets) &&
            parsed.targets.every(
              (target) =>
                target &&
                typeof target.model === 'string' &&
                typeof target.endpoint_type === 'string'
            )))
      ) {
        return parsed
      }
    }
  } catch {
    /* Invalid persisted data is surfaced by server validation. */
  }
  return {}
}

export function ChannelMonitorConfigEditor(props: {
  value: string
  models: string
  channelType?: number
  modelMapping?: string | null
  onChange: (value: string) => void
  disabled?: boolean
}) {
  const { t } = useTranslation()
  const config = parseMonitorConfig(props.value)
  const activeProbeId = useId()
  const enabled = config.enabled !== false
  const allModels = parseModelsString(props.models)
  const videoOnlyChannel =
    props.channelType === CHANNEL_TYPE_SEEDANCE_SLS ||
    CHANNEL_TYPES[props.channelType as keyof typeof CHANNEL_TYPES] === 'Sora'
  let mapping: Record<string, unknown> = {}
  if (props.modelMapping) {
    try {
      const parsed: unknown = JSON.parse(props.modelMapping)
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        mapping = parsed as Record<string, unknown>
      }
    } catch {
      // The channel form validates unfinished mappings before saving.
    }
  }
  const models = allModels.filter((name) => {
    if (videoOnlyChannel) return false
    const visited = new Set<string>()
    let current = name
    while (!visited.has(current)) {
      if (isVideoGenerationModel(current)) return false
      visited.add(current)
      const next = mapping[current]
      if (typeof next !== 'string' || !next || next === current) return true
      current = next
    }
    return false
  })
  const videoOnly =
    videoOnlyChannel || (allModels.length > 0 && models.length === 0)
  const configured = config.targets ?? []
  const targets = configured.filter((item) => models.includes(item.model))
  const activeProbeEnabled =
    !videoOnly &&
    config.active_probe_enabled === true &&
    (!configured.length || targets.length > 0)
  const availableTarget = protocols
    .flatMap((protocol) =>
      models.map((model) => ({
        model,
        endpoint_type: protocol.value === 'auto' ? '' : protocol.value,
      }))
    )
    .find(
      (candidate) =>
        !targets.some(
          (target) =>
            target.model === candidate.model &&
            target.endpoint_type === candidate.endpoint_type
        )
    )
  function update(patch: Partial<MonitorConfig>) {
    const next = { ...config, ...patch }
    if (videoOnly) next.active_probe_enabled = false
    if (patch.active_probe_enabled && targets.length !== configured.length) {
      next.targets = targets
    }
    props.onChange(JSON.stringify(next))
  }
  return (
    <div
      className='@container/monitor-config space-y-3 rounded-2xl bg-[var(--console-surface-subtle)] p-4'
      role='group'
      aria-label={t('Channel monitoring')}
    >
      <div className='flex items-center justify-between gap-3'>
        <div className='space-y-1'>
          <p className='text-sm font-medium'>{t('Channel monitoring')}</p>
          <p className='text-muted-foreground text-xs'>
            {videoOnly
              ? t(
                  'Video models use real request history only. Active probes are disabled.'
                )
              : t(
                  'Combine active probes and live traffic to show channel health in model routing.'
                )}
          </p>
        </div>
        <Switch
          checked={enabled}
          onCheckedChange={(checked) => update({ enabled: checked })}
          disabled={props.disabled}
          aria-label={t('Enable channel monitoring')}
        />
      </div>
      <Field
        orientation='horizontal'
        className='justify-between'
        data-disabled={props.disabled || undefined}
      >
        <FieldLabel htmlFor={activeProbeId}>{t('Active probes')}</FieldLabel>
        <Switch
          id={activeProbeId}
          checked={activeProbeEnabled}
          onCheckedChange={(checked) =>
            update({ active_probe_enabled: checked })
          }
          disabled={props.disabled || videoOnly}
        />
      </Field>
      {!videoOnly && models.length < allModels.length && (
        <p className='text-muted-foreground text-xs'>
          {t(
            'Video models use real request history only. Active probes are disabled.'
          )}
        </p>
      )}
      {enabled && activeProbeEnabled && (
        <>
          <p className='text-muted-foreground text-xs'>
            {t(
              'Choose model and protocol targets. An empty list uses the test model or the first channel model.'
            )}
          </p>
          {targets.map((target, index) => (
            <div
              className='grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-2 @min-[26rem]/monitor-config:grid-cols-[minmax(0,1fr)_10rem_auto]'
              key={`${target.model}:${target.endpoint_type}`}
            >
              <Combobox
                className='col-span-2 min-w-0 @min-[26rem]/monitor-config:col-span-1'
                options={models
                  .filter(
                    (model) =>
                      !targets.some(
                        (item, i) =>
                          i !== index &&
                          item.model === model &&
                          item.endpoint_type === target.endpoint_type
                      )
                  )
                  .map((model) => ({ value: model, label: model }))}
                value={target.model}
                onValueChange={(model) => {
                  if (model) {
                    update({
                      targets: targets.map((item, i) =>
                        i === index ? { ...item, model } : item
                      ),
                    })
                  }
                }}
                disabled={props.disabled}
                aria-label={t('Monitoring model {{index}}', {
                  index: index + 1,
                })}
                placeholder={t('Select model')}
              />
              <Select
                value={target.endpoint_type || 'auto'}
                onValueChange={(value) => {
                  if (value) {
                    update({
                      targets: targets.map((item, i) =>
                        i === index
                          ? {
                              ...item,
                              endpoint_type: value === 'auto' ? '' : value,
                            }
                          : item
                      ),
                    })
                  }
                }}
                disabled={props.disabled}
              >
                <SelectTrigger
                  className='w-full @min-[26rem]/monitor-config:w-40'
                  aria-label={t('Monitoring protocol {{index}}', {
                    index: index + 1,
                  })}
                >
                  <SelectValue>
                    {(value: string) =>
                      t(
                        protocols.find((item) => item.value === value)?.label ??
                          'Automatic'
                      )
                    }
                  </SelectValue>
                </SelectTrigger>
                <SelectContent>
                  {protocols.map((item) => (
                    <SelectItem
                      key={item.value}
                      value={item.value}
                      disabled={targets.some(
                        (other, i) =>
                          i !== index &&
                          other.model === target.model &&
                          other.endpoint_type ===
                            (item.value === 'auto' ? '' : item.value)
                      )}
                    >
                      {t(item.label)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Button
                type='button'
                variant='ghost'
                size='icon-sm'
                disabled={props.disabled}
                aria-label={t('Remove monitoring target {{index}}', {
                  index: index + 1,
                })}
                onClick={() =>
                  update({ targets: targets.filter((_, i) => i !== index) })
                }
              >
                <Trash2 className='size-4' />
              </Button>
            </div>
          ))}
          <Button
            type='button'
            variant='outline'
            size='sm'
            disabled={
              props.disabled || !availableTarget || targets.length >= 16
            }
            onClick={() => {
              if (availableTarget) {
                update({ targets: [...targets, availableTarget] })
              }
            }}
          >
            <Plus className='size-4' />
            {t('Add monitoring target')}
          </Button>
          <p className='text-muted-foreground text-xs'>
            {t(
              'Probe request settings are managed in System Settings → Request Policies → Channel monitoring.'
            )}
          </p>
        </>
      )}
    </div>
  )
}

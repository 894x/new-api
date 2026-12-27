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
import { useId, useState } from 'react'
import type { UseFormReturn } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { MultiSelect } from '@/components/multi-select'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import {
  Field,
  FieldGroup,
  FieldLabel,
  FieldDescription,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'

import { MediaRetryFields } from './media-retry-fields'
import { PoolChannelList } from './pool-channel-list'
import { PoolModeSelect } from './pool-mode-select'
import {
  videoSettings,
  videoPoolSchema,
  type VideoPoolData,
  type VideoValues,
} from './video-pool-api'

type SettingKey = keyof typeof videoSettings

export function VideoPoolFields(props: {
  form: UseFormReturn<VideoValues>
  data: VideoPoolData
  resolution: string
  disabled: boolean
  copies: string[]
  setCopies: (copies: string[]) => void
}) {
  const { t } = useTranslation()
  const id = useId()
  const form = props.form
  const values = form.watch()
  const disabled = props.disabled
  const [add, setAdd] = useState<string | null>(null)
  const [source, setSource] = useState<string | null>(null)
  const available = props.data.candidates.filter(
    (c) => !values.channels.some((row) => row.channel_id === c.channel_id)
  )
  const incompatible = props.data.incompatible
  const fields: Record<SettingKey, string> = {
    max_concurrent: t('Maximum concurrent tasks'),
    window_minutes: t('Sample window (minutes)'),
    failure_threshold: t('Consecutive failures before cooldown'),
    cooldown_seconds: t('Cooldown (seconds)'),
    min_samples: t('Minimum samples'),
    target_seconds_per_second: t('Target seconds per output second'),
  }
  const visible: SettingKey[] = [
    'window_minutes',
    'max_concurrent',
    'failure_threshold',
    'cooldown_seconds',
  ]
  if (values.mode === 'smart') {
    visible.unshift('target_seconds_per_second', 'min_samples')
  }
  const label = (v: string) =>
    v === 'unspecified' ? t('Unspecified resolution') : v.toUpperCase()
  const copyOptions = [
    { value: 'default', label: t('Default pool') },
    ...props.data.pools
      .filter((row) => row.resolution !== props.resolution)
      .map((row) => ({ value: row.resolution, label: label(row.resolution) })),
  ]
  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap items-center gap-2'>
        <PoolModeSelect
          value={values.mode}
          disabled={disabled}
          onChange={(mode) =>
            form.setValue('mode', mode, { shouldDirty: true })
          }
        />
        <Combobox
          aria-label={t('Copy settings from')}
          placeholder={t('Copy settings from')}
          options={copyOptions}
          value={source}
          onValueChange={setSource}
          disabled={disabled}
          className='min-w-36 flex-1'
        />
        <Button
          type='button'
          size='sm'
          variant='outline'
          disabled={disabled || !source}
          onClick={() => {
            form.reset(
              videoPoolSchema.parse(
                props.data.pools.find((row) => row.resolution === source) ??
                  props.data.default_pool
              ),
              { keepDefaultValues: true }
            )
            setSource(null)
          }}
        >
          {t('Copy settings')}
        </Button>
      </div>
      <MediaRetryFields
        value={values.media_retry}
        disabled={disabled}
        onChange={(value) =>
          form.setValue('media_retry', value, { shouldDirty: true })
        }
      />
      {values.mode === 'smart' && (
        <Alert>
          <AlertDescription>
            {t(
              'Generation time ÷ output video length. Lower is faster. Channels above target remain backups. Reliability also affects ranking.'
            )}
          </AlertDescription>
        </Alert>
      )}
      <FieldGroup
        className={
          values.mode === 'smart'
            ? 'grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3'
            : 'grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4'
        }
      >
        {visible.map((key) => {
          const bounds = videoSettings[key]
          const invalid = !!form.formState.errors[key]
          return (
            <Field
              key={key}
              className='justify-end gap-1.5'
              data-invalid={invalid}
            >
              <FieldLabel htmlFor={id + key}>{fields[key]}</FieldLabel>
              <Input
                id={id + key}
                type='number'
                min={bounds[0]}
                max={bounds[1]}
                step={key === 'target_seconds_per_second' ? 'any' : 1}
                disabled={disabled}
                aria-invalid={invalid}
                {...form.register(key, { valueAsNumber: true })}
              />
            </Field>
          )
        })}
      </FieldGroup>
      {values.mode === 'smart' && (
        <FieldGroup className='gap-2'>
          <Field orientation='horizontal'>
            <Switch
              id={`${id}-estimates`}
              disabled={disabled}
              checked={values.allow_estimates}
              onCheckedChange={(checked) =>
                form.setValue('allow_estimates', checked, { shouldDirty: true })
              }
            />
            <FieldLabel htmlFor={`${id}-estimates`}>
              {t('Use requested length when output length is missing')}
            </FieldLabel>
          </Field>
          <Field orientation='horizontal'>
            <Switch
              id={`${id}-queue`}
              disabled={disabled}
              checked={values.exclude_queue}
              onCheckedChange={(checked) =>
                form.setValue('exclude_queue', checked, { shouldDirty: true })
              }
            />
            <FieldLabel htmlFor={`${id}-queue`}>
              {t('Exclude queue time')}
            </FieldLabel>
          </Field>
          <FieldDescription>
            {t(
              'Timing starts at acceptance. Excluding queue time limits the calculation to tasks with a recorded generation start.'
            )}
          </FieldDescription>
        </FieldGroup>
      )}
      <p className='text-muted-foreground text-xs'>
        {t(
          'Zero disables the concurrency cap, speed target or failure threshold. Cooldown must fit within the sample window.'
        )}
      </p>
      <div className='flex flex-wrap items-center gap-2'>
        <h3 className='text-sm font-medium'>{t('Channels')}</h3>
        <Combobox
          options={available.map((c) => ({
            value: String(c.channel_id),
            label: `${c.channel_name} #${c.channel_id}`,
          }))}
          value={add}
          onValueChange={setAdd}
          disabled={disabled || available.length === 0}
          aria-label={t('Select channel')}
          placeholder={t('Select channel')}
          className='min-w-36 flex-1'
        />
        <Button
          type='button'
          variant='outline'
          size='sm'
          disabled={disabled || !add}
          onClick={() => {
            const candidate = available.find(
              (c) => String(c.channel_id) === add
            )
            if (!candidate) return
            form.setValue(
              'channels',
              [
                ...values.channels,
                {
                  channel_id: candidate.channel_id,
                  priority: candidate.priority,
                  weight: candidate.weight,
                  enabled: candidate.available,
                },
              ],
              { shouldDirty: true, shouldValidate: true }
            )
            setAdd(null)
          }}
        >
          {t('Add')}
        </Button>
      </div>
      {incompatible.length > 0 && (
        <Alert>
          <AlertDescription>
            {t('Parameter rules exclude these channels in the preview')}
            {' · '}
            {props.data.candidates
              .filter((row) => incompatible.includes(row.channel_id))
              .map((c) => c.channel_name)
              .join(', ')}
          </AlertDescription>
        </Alert>
      )}
      {!values.channels.some((row) => row.enabled) && (
        <Alert variant='destructive'>
          <AlertDescription>
            {t(
              'This resolution will reject requests until a channel is enabled.'
            )}
          </AlertDescription>
        </Alert>
      )}
      <PoolChannelList
        videoScope={props.data.preview.scope}
        resolution={props.resolution}
        channels={values.channels}
        candidates={props.data.candidates}
        disabled={disabled}
        removable
        validationAttempt={form.formState.submitCount}
        onChange={(channels) =>
          form.setValue(
            'channels',
            channels.map((channel) => ({
              ...channel,
              priority: channel.priority ?? 0,
              weight: channel.weight ?? 0,
            })),
            { shouldDirty: true, shouldValidate: true }
          )
        }
      />
      <Field className='gap-1.5'>
        <FieldLabel htmlFor={`${id}-copies`}>
          {t('Also save to resolutions')}
        </FieldLabel>
        <MultiSelect
          id={`${id}-copies`}
          disabled={disabled}
          options={props.data.resolutions
            .filter((v) => v !== props.resolution)
            .map((v) => ({ value: v, label: label(v) }))}
          selected={props.copies}
          onChange={props.setCopies}
          placeholder={t('Select resolutions')}
        />
        <FieldDescription>
          {t(
            'Selected pools will receive the same channels and scheduling settings.'
          )}
        </FieldDescription>
      </Field>
      {Object.keys(form.formState.errors).length > 0 && (
        <p role='alert' className='text-destructive text-sm'>
          {t('Check the scheduling limits and channel settings.')}
        </p>
      )}
    </div>
  )
}

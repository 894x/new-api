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
import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import { MultiSelect } from '@/components/multi-select'
import { Combobox } from '@/components/ui/combobox'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'

import { IMAGE_FORMAT_OPTIONS } from '../../lib/parameter-capabilities'
import type { PolicyActionOptions } from '../../lib/policy-overrides'

export function PolicyActionFields(props: {
  mode: string
  channel: boolean
  value: PolicyActionOptions
  onChange: (value: PolicyActionOptions) => void
}) {
  const { t } = useTranslation()
  const id = useId()
  const options = props.value
  if (props.mode === 'convert_media') {
    return (
      <div className='grid gap-3 sm:grid-cols-2'>
        <Field>
          <FieldLabel htmlFor={`${id}-kind`}>{t('Media type')}</FieldLabel>
          <Combobox
            className='h-8'
            id={`${id}-kind`}
            aria-label={t('Media type')}
            value={options.kind ?? 'auto'}
            options={[
              { value: 'auto', label: t('Auto') },
              ...(props.channel
                ? [
                    { value: 'image', label: t('Image') },
                    { value: 'video', label: t('Video') },
                  ]
                : []),
              { value: 'audio', label: t('Audio') },
            ]}
            onValueChange={(value) => {
              if (value) {
                props.onChange({ kind: value === 'auto' ? undefined : value })
              }
            }}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor={`${id}-target`}>{t('Target format')}</FieldLabel>
          <Combobox
            className='h-8'
            id={`${id}-target`}
            aria-label={t('Target format')}
            value={options.target ?? ''}
            options={[
              { value: 'base64', label: 'Base64' },
              ...(props.channel && (!options.kind || options.kind === 'video')
                ? [{ value: 'url', label: 'URL' }]
                : []),
              ...(props.channel && (!options.kind || options.kind === 'image')
                ? IMAGE_FORMAT_OPTIONS
                : []),
            ]}
            onValueChange={(target) => {
              if (target) {
                props.onChange({
                  ...options,
                  target,
                  accepted_formats: target.startsWith('image/')
                    ? options.accepted_formats
                    : undefined,
                })
              }
            }}
          />
        </Field>
        {props.channel && options.target?.startsWith('image/') && (
          <Field className='sm:col-span-2'>
            <FieldLabel htmlFor={`${id}-formats`}>
              {t('Accepted image formats')}
            </FieldLabel>
            <MultiSelect
              id={`${id}-formats`}
              options={IMAGE_FORMAT_OPTIONS}
              selected={options.accepted_formats ?? []}
              placeholder={t('Accepted image formats')}
              onChange={(formats) =>
                props.onChange({
                  ...options,
                  accepted_formats: formats.length ? formats : undefined,
                })
              }
            />
            <FieldDescription>
              {t(
                'Keep selected formats unchanged, including animations. Convert other images to {{format}}. Leave empty to convert all images.',
                {
                  format:
                    IMAGE_FORMAT_OPTIONS.find(
                      ({ value }) => value === options.target
                    )?.label ?? options.target,
                }
              )}{' '}
              {t(
                'Converts image URLs and Base64 images on the server. Only the first animation frame is used. Disable request body pass-through.'
              )}
            </FieldDescription>
          </Field>
        )}
      </div>
    )
  }
  return (
    <div className='grid gap-3 sm:grid-cols-2'>
      {(['min', 'max'] as const).map((key) => (
        <Field key={key}>
          <FieldLabel htmlFor={id + key}>
            {key === 'min' ? t('Minimum') : t('Maximum')}
          </FieldLabel>
          <Input
            id={id + key}
            type='number'
            step='any'
            value={options[key] ?? ''}
            onChange={(event) =>
              props.onChange({
                ...options,
                [key]:
                  event.target.value === ''
                    ? undefined
                    : event.target.valueAsNumber,
              })
            }
          />
        </Field>
      ))}
      {props.mode === 'drop_invalid' && (
        <>
          <Field className='sm:col-span-2'>
            <FieldLabel htmlFor={`${id}-allowed`}>
              {t('Allowed values')}
            </FieldLabel>
            <Input
              id={`${id}-allowed`}
              placeholder={t('Comma separated')}
              value={options.allowed_values?.join(',') ?? ''}
              onChange={(event) =>
                props.onChange({
                  ...options,
                  allowed_values: event.target.value
                    ? event.target.value.split(',')
                    : undefined,
                })
              }
            />
          </Field>
          <Field orientation='horizontal'>
            <Switch
              id={`${id}-unsupported`}
              checked={options.supported === false}
              onCheckedChange={(checked) =>
                props.onChange({
                  ...options,
                  supported: checked ? false : undefined,
                })
              }
            />
            <FieldLabel htmlFor={`${id}-unsupported`}>
              {t('Unsupported')}
            </FieldLabel>
          </Field>
          <Field orientation='horizontal'>
            <Switch
              id={`${id}-non-empty`}
              checked={options.non_empty === true}
              onCheckedChange={(checked) =>
                props.onChange({ ...options, non_empty: checked || undefined })
              }
            />
            <FieldLabel htmlFor={`${id}-non-empty`}>
              {t('Non-empty value')}
            </FieldLabel>
          </Field>
        </>
      )}
    </div>
  )
}

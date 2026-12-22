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

import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { parseHttpStatusCodeRules } from '@/lib/http-status-code-rules'

import type { MediaRetry } from './media-retry'

export function MediaRetryFields(props: {
  value?: MediaRetry
  disabled: boolean
  onChange: (value?: MediaRetry) => void
}) {
  const { t } = useTranslation()
  const id = useId()
  const value = props.value ?? {}
  const update = (patch: MediaRetry) => {
    const next = { ...value, ...patch }
    props.onChange(
      Object.values(next).some((v) => v !== undefined) ? next : undefined
    )
  }
  const valid = parseHttpStatusCodeRules(value.status_codes).ok
  return (
    <div className='space-y-3 border-t pt-3'>
      <div className='text-sm font-medium'>{t('Image and video retries')}</div>
      <Field>
        <FieldLabel htmlFor={`${id}-limit`}>{t('Maximum retries')}</FieldLabel>
        <Input
          type='number'
          disabled={props.disabled}
          id={`${id}-limit`}
          min={0}
          max={99}
          step={1}
          placeholder={t('Inherit global')}
          value={value.max_retries ?? ''}
          onChange={(e) =>
            update({
              max_retries:
                e.target.value === '' ? undefined : e.target.valueAsNumber,
            })
          }
        />
        {value.max_retries !== undefined &&
          (!Number.isInteger(value.max_retries) ||
            value.max_retries < 0 ||
            value.max_retries > 99) && (
            <FieldDescription role='alert' className='text-destructive'>
              {t('Retry count must be an integer from 0 to 99.')}
            </FieldDescription>
          )}
      </Field>
      <Field>
        <FieldLabel htmlFor={`${id}-codes`}>
          {t('Auto-retry status codes')}
        </FieldLabel>
        <Input
          id={`${id}-codes`}
          aria-invalid={!valid}
          disabled={props.disabled}
          placeholder={t('Inherit global')}
          value={value.status_codes ?? ''}
          onChange={(e) =>
            update({ status_codes: e.target.value || undefined })
          }
        />
        {!valid && (
          <FieldDescription role='alert' className='text-destructive'>
            {t('Invalid status code rules')}
          </FieldDescription>
        )}
      </Field>
      <Field>
        <FieldLabel htmlFor={`${id}-fail`}>
          {t('Retry failed generation')}
        </FieldLabel>
        <NativeSelect
          className='w-full'
          disabled={props.disabled}
          id={`${id}-fail`}
          value={String(value.on_failure ?? '')}
          onChange={(e) =>
            update({
              on_failure:
                e.target.value === '' ? undefined : e.target.value === 'true',
            })
          }
        >
          <NativeSelectOption value=''>
            {t('Inherit global')}
          </NativeSelectOption>
          <NativeSelectOption value='true'>{t('Enabled')}</NativeSelectOption>
          <NativeSelectOption value='false'>{t('Disabled')}</NativeSelectOption>
        </NativeSelect>
        <FieldDescription>
          {t(
            'Each channel is tried once. Timeout retries may incur additional provider charges.'
          )}
        </FieldDescription>
      </Field>
    </div>
  )
}

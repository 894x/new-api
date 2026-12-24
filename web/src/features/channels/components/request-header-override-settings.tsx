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
import { useState } from 'react'
import { useFormContext } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { JsonCodeEditor } from '@/components/json-code-editor'
import { Button } from '@/components/ui/button'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'

import type { ChannelFormValues } from '../lib/channel-form'
import { PassthroughWarningDialog } from './dialogs/passthrough-warning-dialog'

const templates = {
  passthrough: { '*': true },
  example: {
    '*': true,
    're:^X-Trace-.*$': true,
    'X-Foo': '{client_header:X-Foo}',
    Authorization: 'Bearer {api_key}',
  },
}

export function RequestHeaderOverrideSettings(props: { disabled?: boolean }) {
  const { t } = useTranslation()
  const form = useFormContext<Pick<ChannelFormValues, 'header_override'>>()
  const [template, setTemplate] = useState<keyof typeof templates | null>(null)

  return (
    <>
      <FormField
        control={form.control}
        name='header_override'
        render={({ field }) => (
          <FormItem className='space-y-3 border-t pt-4'>
            <div className='flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between'>
              <div className='space-y-1'>
                <FormLabel>{t('Request Header Override')}</FormLabel>
                <FormDescription>
                  {t('Override request headers')}
                </FormDescription>
              </div>
              <div className='flex flex-wrap gap-2'>
                <Button
                  type='button'
                  disabled={props.disabled}
                  variant='outline'
                  size='sm'
                  onClick={() => setTemplate('example')}
                >
                  {t('Fill Template')}
                </Button>
                <Button
                  type='button'
                  disabled={props.disabled}
                  variant='outline'
                  size='sm'
                  onClick={() => setTemplate('passthrough')}
                >
                  {t('Passthrough Template')}
                </Button>
                <Button
                  type='button'
                  disabled={props.disabled}
                  variant='ghost'
                  size='sm'
                  onClick={() => field.onChange('')}
                >
                  {t('Clear')}
                </Button>
              </div>
            </div>
            <FormControl>
              <JsonCodeEditor
                value={field.value || ''}
                onChange={field.onChange}
                ariaLabel={t('Request Header Override')}
                name={field.name}
                onBlur={field.onBlur}
                textareaRef={field.ref}
                disabled={props.disabled}
                placeholder={t('Enter JSON to override request headers')}
                heightClassName='h-40 min-h-40 max-h-40'
              />
            </FormControl>
            <FormDescription className='text-xs'>
              {t('Supported variables')}:{' '}
              <code className='bg-muted rounded px-1 py-0.5'>
                {'{api_key}'}
              </code>{' '}
              — {t('Channel key')},{' '}
              <code className='bg-muted rounded px-1 py-0.5'>
                {'{client_header:NAME}'}
              </code>{' '}
              — {t('Client header value')}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />
      <PassthroughWarningDialog
        kind='headers'
        open={!!template && !props.disabled}
        onOpenChange={(open) => {
          if (!open) setTemplate(null)
        }}
        handleConfirm={() => {
          if (template && !props.disabled) {
            form.setValue(
              'header_override',
              JSON.stringify(templates[template], null, 2),
              {
                shouldDirty: true,
                shouldValidate: true,
              }
            )
          }
          setTemplate(null)
        }}
      />
    </>
  )
}

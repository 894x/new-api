import { useId, useState } from 'react'
import { useFormContext } from 'react-hook-form'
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
import { Code, Wand2 } from '@/components/icons'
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
import { SettingsSwitchField } from '@/features/system-settings/components/settings-form-layout'

import type { ChannelFormValues } from '../lib/channel-form'
import { ParamOverrideEditorDialog } from './dialogs/param-override-editor-dialog'

export function ResponseOverrideSettings(props: { disabled?: boolean }) {
  const { t } = useTranslation()
  const form = useFormContext<ChannelFormValues>()
  const cacheDetailsId = useId()
  const [editing, setEditing] = useState(false)
  const fields = [
    {
      name: 'response_header_override',
      label: t('Response Header Override'),
      description: t(
        'Set headers on successful responses with string values, or use null to remove them. Global blocks take priority.'
      ),
      template: { 'X-Source': 'gateway', 'X-Debug': null },
    },
    {
      name: 'response_body_override',
      label: t('Response Body Override'),
      description: t(
        'Apply rules to successful JSON responses and each JSON event in an SSE stream. Billing is unchanged.'
      ),
      template: {
        operations: [{ mode: 'delete', path: 'system_fingerprint' }],
      },
    },
  ] as const

  return (
    <>
      <FormField
        control={form.control}
        name='fill_cache_creation_details'
        render={({ field }) => (
          <SettingsSwitchField
            controlId={cacheDetailsId}
            label={t('Automatically fill cache creation details')}
            description={t(
              'For Messages, fill missing 5-minute and 1-hour cache writes only when upstream headers match the total. Billing is unchanged.'
            )}
            checked={field.value === true}
            onCheckedChange={field.onChange}
            disabled={props.disabled}
          />
        )}
      />
      {fields.map((setting) => (
        <FormField
          key={setting.name}
          control={form.control}
          name={setting.name}
          render={({ field }) => (
            <FormItem className='space-y-3 border-t pt-4'>
              <div className='flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between'>
                <div className='space-y-1'>
                  <FormLabel>{setting.label}</FormLabel>
                  <FormDescription>{setting.description}</FormDescription>
                </div>
                <div className='flex shrink-0 flex-wrap gap-2'>
                  {setting.name === 'response_body_override' && (
                    <Button
                      type='button'
                      variant='outline'
                      size='sm'
                      disabled={props.disabled}
                      onClick={() => setEditing(true)}
                    >
                      <Wand2 className='mr-2 h-4 w-4' />
                      {t('Visual edit')}
                    </Button>
                  )}
                  <Button
                    type='button'
                    variant='outline'
                    size='sm'
                    disabled={props.disabled}
                    onClick={() =>
                      field.onChange(JSON.stringify(setting.template, null, 2))
                    }
                  >
                    <Code className='mr-2 h-4 w-4' />
                    {t('Fill Template')}
                  </Button>
                  <Button
                    type='button'
                    variant='ghost'
                    size='sm'
                    disabled={props.disabled}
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
                  name={field.name}
                  onBlur={field.onBlur}
                  textareaRef={field.ref}
                  disabled={props.disabled}
                  ariaLabel={setting.label}
                  placeholder={JSON.stringify(setting.template, null, 2)}
                  heightClassName='h-40 min-h-40 max-h-40'
                />
              </FormControl>
              <FormMessage />
              {setting.name === 'response_body_override' &&
                editing &&
                !props.disabled && (
                  <ParamOverrideEditorDialog
                    responseBody
                    open={editing}
                    value={field.value || ''}
                    onOpenChange={setEditing}
                    onSave={field.onChange}
                  />
                )}
            </FormItem>
          )}
        />
      ))}
    </>
  )
}

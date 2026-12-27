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

import { Button } from '@/components/ui/button'

import type { ChannelFormValues } from '../lib/channel-form'
import { PassthroughWarningDialog } from './dialogs/passthrough-warning-dialog'
import { ParameterJsonField } from './parameter-json-field'

const templates = {
  passthrough: { '*': true },
  example: {
    '*': true,
    're:^X-Trace-.*$': true,
    'X-Foo': '{client_header:X-Foo}',
    Authorization: 'Bearer {api_key}',
  },
}

export function RequestHeaderOverrideSettings(props: {
  disabled?: boolean
  onEdit?: () => void
}) {
  const { t } = useTranslation()
  const form = useFormContext<Pick<ChannelFormValues, 'header_override'>>()
  const [template, setTemplate] = useState<keyof typeof templates | null>(null)

  return (
    <>
      <ParameterJsonField
        name='header_override'
        label={t('Request Header Override')}
        description={t('Override request headers')}
        template={templates.example}
        disabled={props.disabled}
        onEdit={props.onEdit}
        onFillTemplate={() => setTemplate('example')}
        extraActions={
          <Button
            type='button'
            size='sm'
            variant='outline'
            disabled={props.disabled}
            onClick={() => setTemplate('passthrough')}
          >
            {t('Passthrough Template')}
          </Button>
        }
      >
        <p className='text-muted-foreground text-xs'>
          {t('Supported variables')}:{' '}
          <code className='bg-muted rounded px-1 py-0.5'>{'{api_key}'}</code> —{' '}
          {t('Channel key')},{' '}
          <code className='bg-muted rounded px-1 py-0.5'>
            {'{client_header:NAME}'}
          </code>{' '}
          — {t('Client header value')}
        </p>
      </ParameterJsonField>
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

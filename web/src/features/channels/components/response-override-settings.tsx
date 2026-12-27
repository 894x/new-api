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

import type { ChannelFormValues } from '../lib/channel-form'
import { ParamOverrideEditorDialog } from './dialogs/param-override-editor-dialog'
import { ParameterJsonField } from './parameter-json-field'

export function ResponseOverrideSettings(props: {
  disabled?: boolean
  onEdit?: (
    field: 'response_body_override' | 'response_header_override'
  ) => void
}) {
  const { t } = useTranslation()
  const form =
    useFormContext<
      Pick<
        ChannelFormValues,
        'response_header_override' | 'response_body_override'
      >
    >()
  const [editing, setEditing] = useState(false)
  const fields = [
    {
      name: 'response_header_override',
      label: t('Response Header Override'),
      description: t(
        'Use a string to set a header, null to remove it, or from_body to read a field from a non-streaming JSON response. Global blocks take priority.'
      ),
      template: {
        'X-Source': 'gateway',
        'X-Debug': null,
        'X-Response-Id': { from_body: 'id' },
      },
    },
    {
      name: 'response_body_override',
      label: t('Response Body Override'),
      description: t(
        'Apply rules to successful JSON responses and each JSON event in an SSE stream. Billing is unchanged.'
      ),
      template: {
        operations: [
          { mode: 'delete', path: 'system_fingerprint' },
          { mode: 'copy_from_header', from: 'X-Region', path: 'region' },
        ],
      },
    },
  ] as const

  return (
    <>
      {fields.map((setting) => {
        let onEdit: (() => void) | undefined
        if (props.onEdit) onEdit = () => props.onEdit?.(setting.name)
        else if (setting.name === 'response_body_override') {
          onEdit = () => setEditing(true)
        }
        return (
          <ParameterJsonField
            key={setting.name}
            {...setting}
            onEdit={onEdit}
            disabled={props.disabled}
          />
        )
      })}
      {editing && !props.disabled && (
        <ParamOverrideEditorDialog
          responseBody
          open
          value={form.getValues('response_body_override') ?? ''}
          onOpenChange={setEditing}
          onSave={(value) =>
            form.setValue('response_body_override', value, {
              shouldDirty: true,
              shouldValidate: true,
            })
          }
        />
      )}
    </>
  )
}

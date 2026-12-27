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
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { channelFormSchema } from '../../lib/channel-form'
import { HeaderOverrideEditor } from './header-override-editor'
import { ParamOverrideEditorDialog } from './param-override-editor-dialog'
import {
  ParameterCapabilityEditorDialog,
  type ParameterCapabilityEditorDialogProps,
} from './parameter-capability-editor-dialog'
import type { ParameterField, ParameterSelection } from './parameter-editor'

type Values = Partial<Record<ParameterField, string>>
type Props = Pick<
  ParameterCapabilityEditorDialogProps,
  | 'models'
  | 'channelType'
  | 'pluginKeys'
  | 'modelScope'
  | 'userScope'
  | 'policyScope'
> & {
  initial: ParameterField
  initialSelection?: ParameterSelection
  values: Values
  lockedFields?: ParameterField[]
  onClose: () => void
  onApply: (field: ParameterField, value: string) => void
}

export function ParameterConfigurationDialog(props: Props) {
  const { t } = useTranslation()
  const [full, setFull] = useState(false)
  const [active, setActive] = useState(props.initial)
  const [initialSelection, setInitialSelection] = useState(
    props.initialSelection
  )
  const [changes, setChanges] = useState<Values>({})
  const value = changes[active] ?? props.values[active] ?? ''
  const overrides = changes.param_override ?? props.values.param_override
  // Keep tab changes local until the entire editor is accepted.
  function submit(nextValue: string, next?: ParameterField) {
    const result = channelFormSchema.shape[active].safeParse(nextValue)
    if (!result.success) {
      toast.error(t(result.error.issues[0].message))
      return
    }
    const draft = { ...changes }
    if (nextValue !== value) {
      // Switching tabs must not dirty the form merely by pretty-printing JSON.
      let changed = true
      try {
        changed =
          JSON.stringify(JSON.parse(value.trim() || '{}')) !==
          JSON.stringify(JSON.parse(nextValue.trim() || '{}'))
      } catch {
        // The original editor value may be a malformed draft.
      }
      if (changed) draft[active] = nextValue
    }
    if (next) {
      if (
        props.policyScope &&
        Object.keys(draft).some(
          (field) =>
            (field === 'parameter_capabilities' ||
              field === 'param_override') !==
            (next === 'parameter_capabilities' || next === 'param_override')
        )
      ) {
        toast.error(
          t('Save or discard the current changes before switching sections.')
        )
        return
      }
      setChanges(draft)
      setInitialSelection(undefined)
      setActive(next)
      return
    }
    for (const field of Object.keys(draft) as ParameterField[]) {
      const updated = draft[field]
      if (updated !== undefined && updated !== (props.values[field] ?? '')) {
        props.onApply(field, updated)
      }
    }
    props.onClose()
  }
  const editor = {
    value,
    open: true,
    navigation: {
      active,
      initialSelection,
      lockedFields: props.lockedFields,
      policyScope: props.policyScope,
      full,
      setFull,
      capabilityLabel:
        props.modelScope || props.userScope
          ? t('Model capabilities')
          : t('Channel capabilities'),
      onSwitch: (field: ParameterField, text: string) => submit(text, field),
    },
    onOpenChange: (open: boolean) => {
      if (!open) props.onClose()
    },
    onSave: (text: string) => submit(text),
  }
  if (active === 'parameter_capabilities') {
    return (
      <ParameterCapabilityEditorDialog
        {...editor}
        policyScope={props.policyScope}
        modelScope={props.modelScope}
        userScope={props.userScope}
        models={props.models}
        channelType={props.channelType}
        pluginKeys={props.pluginKeys}
        paramOverrideConfigured={
          !!overrides?.trim() && overrides.trim() !== '{}'
        }
      />
    )
  }
  if (active === 'header_override' || active === 'response_header_override') {
    return <HeaderOverrideEditor key={active} {...editor} field={active} />
  }
  return (
    <ParamOverrideEditorDialog
      key={active}
      {...editor}
      policyScope={active === 'param_override' ? props.policyScope : undefined}
      responseBody={active === 'response_body_override'}
    />
  )
}

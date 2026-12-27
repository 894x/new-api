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
import { createContext } from 'react'
import { useTranslation } from 'react-i18next'

import type { ParameterCapabilityAction } from '../types'
import type {
  ParameterField,
  ParameterSelection,
} from './dialogs/parameter-editor'

export type InspectParameter = (
  field: ParameterField,
  selection: ParameterSelection
) => void
export const ParameterOverviewContext = createContext<{
  active: ParameterField
  inspect?: InspectParameter
} | null>(null)

export function useHeaderModes() {
  const { t } = useTranslation()
  const modes: Record<string, string> = {
    set: t('Set Field'),
    remove: t('Remove'),
    from_body: t('From response body'),
    pass: t('Pass Through Request Headers'),
    json: 'JSON',
  }
  return modes
}

export function headerMode(value: unknown) {
  if (value === null) return 'remove'
  if (typeof value === 'string') return 'set'
  if (value === true) return 'pass'
  if (
    typeof value === 'object' &&
    'from_body' in value &&
    typeof value.from_body === 'string'
  ) {
    return 'from_body'
  }
  return 'json'
}

export const ACTION_OPTIONS: Array<{
  value: ParameterCapabilityAction
  label: string
}> = [
  { value: 'reject', label: 'Reject request' },
  { value: 'drop', label: 'Drop parameter' },
  { value: 'clamp', label: 'Clamp to range' },
]

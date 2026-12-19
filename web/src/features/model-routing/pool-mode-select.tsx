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
import { useTranslation } from 'react-i18next'

import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'

import { ROUTING_MODE_LABELS, type RoutingMode } from './api'

export function PoolModeSelect(props: {
  value: RoutingMode
  onChange: (mode: RoutingMode) => void
  disabled?: boolean
  video?: boolean
  inherited?: boolean
  onInherit?: () => void
}) {
  const { t } = useTranslation()
  return (
    <Select
      value={props.inherited ? 'inherit' : props.value}
      onValueChange={(value) => {
        if (value === 'inherit') props.onInherit?.()
        if (value === 'priority' || value === 'smart' || value === 'discount') {
          props.onChange(value)
        }
      }}
      disabled={props.disabled}
    >
      <SelectTrigger
        aria-label={t('Scheduling strategy')}
        className='w-full sm:w-44'
      >
        <SelectValue>
          {props.inherited
            ? t('Inherit strategy')
            : t(ROUTING_MODE_LABELS[props.value])}
        </SelectValue>
      </SelectTrigger>
      <SelectContent>
        {props.onInherit && (
          <SelectItem value='inherit'>{t('Inherit strategy')}</SelectItem>
        )}
        <SelectItem value='priority'>{t('Priority routing')}</SelectItem>
        <SelectItem value='smart'>{t('Smart routing')}</SelectItem>
        {!props.video && (
          <SelectItem value='discount'>
            {t('Discount-first routing')}
          </SelectItem>
        )}
      </SelectContent>
    </Select>
  )
}

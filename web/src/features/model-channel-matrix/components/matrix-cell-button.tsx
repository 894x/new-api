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

import { Button } from '@/components/ui/button'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import {
  costUnitLabel,
  formatUpstreamCostPrice,
} from '@/features/channels/lib/model-routing-overrides'
import { toIntlLocale } from '@/i18n/languages'
import { cn } from '@/lib/utils'
import { useSystemConfigStore } from '@/stores/system-config-store'

import type { MatrixCell } from '../types'

export function MatrixCellButton(props: {
  cell: MatrixCell
  label: string
  busy: boolean
  onSelect: (cell: MatrixCell, trigger: HTMLElement) => void
}) {
  const { t, i18n } = useTranslation()
  const currency = useSystemConfigStore((state) => state.config.currency)
  const descriptionId = useId()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const fields = [
    {
      label: t('RPM'),
      value: props.cell.effective_rpm ?? 0,
      override: props.cell.rpm_override,
      capacity: true,
    },
    {
      label: t('TPM'),
      value: props.cell.effective_tpm ?? 0,
      override: props.cell.tpm_override,
      capacity: true,
    },
    {
      label: t('Priority'),
      value: props.cell.effective_priority,
      override: props.cell.priority_override,
      capacity: false,
    },
    {
      label: t('Weight'),
      value: props.cell.effective_weight,
      override: props.cell.weight_override,
      capacity: false,
    },
    {
      label: props.cell.cost_unit_override
        ? costUnitLabel(props.cell.cost_unit_override, t)
        : t('Upstream cost discount'),
      value:
        props.cell.cost_price_override ?? props.cell.effective_cost_discount,
      override:
        props.cell.cost_expression_override ??
        props.cell.cost_price_override ??
        props.cell.cost_discount_override,
      capacity: false,
      fullWidth: true,
    },
  ].map((field) => {
    const unlimited = field.capacity && field.value === 0
    let value = t('Unknown')
    if (unlimited) {
      value = t('Unlimited')
    } else if (field.fullWidth && props.cell.cost_expression_override) {
      value = t('Custom')
    } else if (field.fullWidth && props.cell.cost_price_override != null) {
      value = formatUpstreamCostPrice(
        props.cell.cost_price_override,
        locale,
        currency
      )
    } else if (field.value != null) {
      value = field.value.toLocaleString(locale, { maximumFractionDigits: 20 })
    }
    return {
      ...field,
      unlimited,
      display: value,
      source: field.override == null ? t('Inherit') : t('Override'),
    }
  })

  return (
    <Tooltip>
      <TooltipTrigger
        delay={350}
        disabled={props.busy}
        render={
          <Button
            type='button'
            variant='ghost'
            size='xs'
            className='h-auto w-full min-w-0 px-2 py-1 text-left'
            aria-label={props.label}
            aria-haspopup='dialog'
            aria-describedby={descriptionId}
            disabled={props.busy}
            onClick={(event) => props.onSelect(props.cell, event.currentTarget)}
          />
        }
      >
        <span
          id={descriptionId}
          data-table-text='secondary'
          className='grid min-w-0 flex-1 grid-cols-2 gap-x-3 gap-y-0.5 leading-4 tabular-nums'
        >
          {fields.map((field) => (
            <span
              key={field.label}
              className={cn(
                'flex min-w-0 items-center justify-between gap-1',
                field.fullWidth && 'col-span-2'
              )}
            >
              <span
                className={cn(
                  'text-muted-foreground min-w-0 truncate',
                  field.capacity && 'shrink-0'
                )}
              >
                {field.label}
              </span>
              <span
                className={cn(
                  'flex min-w-0 items-center gap-0.5',
                  !field.capacity && 'max-w-3/5 shrink-0',
                  field.override != null && 'text-primary'
                )}
              >
                {field.unlimited ? (
                  <>
                    <span aria-hidden='true' className='text-base! leading-4!'>
                      ∞
                    </span>
                    <span className='sr-only'>{field.display}</span>
                  </>
                ) : (
                  <span
                    className={cn(
                      'truncate',
                      field.value == null && field.override == null
                        ? 'text-muted-foreground'
                        : 'font-medium!'
                    )}
                  >
                    {field.display}
                  </span>
                )}
                {field.override != null && (
                  <span aria-hidden='true' className='shrink-0'>
                    *
                  </span>
                )}
              </span>
              <span className='sr-only'> {field.source}</span>
            </span>
          ))}
        </span>
      </TooltipTrigger>
      <TooltipContent className='grid max-w-[min(24rem,90vw)] grid-cols-[minmax(0,1fr)_auto_auto] gap-x-3 gap-y-1 p-3 tabular-nums'>
        {fields.map((field) => (
          <div
            key={field.label}
            className='col-span-full grid grid-cols-subgrid items-baseline'
          >
            <span className='break-words'>{field.label}</span>
            <span className='text-right font-medium'>{field.display}</span>
            <span className='text-right opacity-80'>{field.source}</span>
          </div>
        ))}
      </TooltipContent>
    </Tooltip>
  )
}

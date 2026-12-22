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
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { Route, Settings } from '@/components/icons'
import { TruncatedText } from '@/components/truncated-text'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { CardHeader, CardTitle } from '@/components/ui/card'
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { getModelIcon } from '@/lib/lobe-icon'

import { ROUTING_MODE_LABELS, type RoutingMode } from './api'

function PoolCardTitle(props: { model: string; targetLabel?: string }) {
  const icon = getModelIcon({ model_name: props.model }, 20)
  return (
    <CardTitle className='flex min-w-0 items-start gap-1.5 text-base'>
      {icon && (
        <span
          aria-hidden='true'
          className='flex h-[1.375em] shrink-0 items-center'
        >
          {icon}
        </span>
      )}
      <div className='min-w-0'>
        <TruncatedText text={props.model} maxWidth='max-w-full' />
        {props.targetLabel && (
          <span className='text-muted-foreground block text-xs font-normal wrap-anywhere'>
            {props.targetLabel}
          </span>
        )}
      </div>
    </CardTitle>
  )
}

export function PoolCardHeader(props: {
  model: string
  targetLabel?: string
  group: string
  groupLabel?: string
  mode?: RoutingMode
  monitorOpen: boolean
  onMonitorOpen?: () => void
  settingsOpen?: boolean
  onSettingsOpenChange?: (open: boolean) => void
  children?: ReactNode
}) {
  const { t } = useTranslation()
  const settingsLabel = `${t('Settings')}: ${props.model}`
  return (
    <CardHeader className='shrink-0 gap-3 px-3'>
      <div className='flex min-w-0 flex-nowrap items-center justify-between gap-2'>
        <PoolCardTitle model={props.model} targetLabel={props.targetLabel} />
        <div className='flex shrink-0 items-center gap-2'>
          {props.onMonitorOpen && (
            <Button
              type='button'
              size='sm'
              variant='outline'
              aria-pressed={props.monitorOpen}
              onClick={props.onMonitorOpen}
            >
              {t('Monitoring view')}
            </Button>
          )}
          {props.children && (
            <Popover
              open={props.settingsOpen}
              onOpenChange={props.onSettingsOpenChange}
            >
              <PopoverTrigger
                render={
                  <Button
                    type='button'
                    size='icon-sm'
                    variant='ghost'
                    aria-label={settingsLabel}
                    title={t('Settings')}
                  />
                }
              >
                <Settings aria-hidden='true' />
              </PopoverTrigger>
              <PopoverContent
                keepMounted
                align='end'
                sideOffset={8}
                role='dialog'
                className='max-h-[min(40rem,calc(100dvh-2rem))] w-[min(26rem,calc(100vw-1.5rem))] gap-4 overflow-y-auto overscroll-contain p-4'
              >
                <PopoverTitle className='wrap-anywhere'>
                  {settingsLabel}
                </PopoverTitle>
                {props.children}
              </PopoverContent>
            </Popover>
          )}
        </div>
      </div>
      <div className='flex min-w-0 items-center justify-between gap-2'>
        <Badge
          variant='secondary'
          title={props.group}
          className='max-w-full min-w-0 shrink'
        >
          <span className='truncate'>
            {props.groupLabel && props.groupLabel !== props.group
              ? `${props.groupLabel} · ${props.group}`
              : props.group}
          </span>
        </Badge>
        {props.mode && (
          <span className='text-muted-foreground ml-auto inline-flex shrink-0 items-center gap-1.5 text-xs'>
            <Route className='size-3.5 shrink-0' aria-hidden='true' />
            {t(ROUTING_MODE_LABELS[props.mode])}
          </span>
        )}
      </div>
    </CardHeader>
  )
}

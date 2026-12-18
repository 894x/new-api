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
import * as React from 'react'
import { useTranslation } from 'react-i18next'

import { StatusBadgeList } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'

interface BadgeListCellProps {
  items: React.ReactNode[]
  max?: number | 'auto'
  tooltipClassName?: string
  expandable?: boolean
  expandLabel?: string
}

/**
 * Table cell renderer for a list of badges with overflow tooltip.
 * Use `max="auto"` to fit a single row and expand the overflow in a popover.
 * Applies -ml-1.5 to compensate for badge px-1.5 and align with column header.
 */
export function BadgeListCell({
  items,
  max = 2,
  tooltipClassName,
  expandable = false,
  expandLabel,
}: BadgeListCellProps) {
  const { t } = useTranslation()
  const container = React.useRef<HTMLDivElement>(null)
  const [fitted, setFitted] = React.useState(items.length)
  const limit = max === 'auto' ? fitted : max
  const remaining = items.length - limit

  React.useLayoutEffect(() => {
    const row = container.current
    const list = row?.firstElementChild
    if (max !== 'auto' || !row || !list) return
    const badges = [...list.children]
    const button = row.querySelector(':scope > button')
    const measure = () => {
      const width = row.getBoundingClientRect().width
      if (!width) return
      const gap = Number.parseFloat(getComputedStyle(row).columnGap) || 0
      const reserved = button ? button.getBoundingClientRect().width + gap : 0
      let used = 0
      let count = 0
      for (const badge of badges) {
        used += badge.getBoundingClientRect().width + (used ? gap : 0)
        if (used <= width - reserved) count++
      }
      // All badges can use the full row when we don't need the +N button.
      setFitted(used <= width ? badges.length : count)
    }
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(row)
    for (const badge of badges) observer.observe(badge)
    if (button) observer.observe(button)
    return () => observer.disconnect()
  }, [items, max, remaining])

  if (items.length === 0) {
    return <span className='text-muted-foreground text-xs'>-</span>
  }

  const hasOverflow = remaining > 0

  if (max === 'auto' || (expandable && hasOverflow)) {
    return (
      <div
        ref={container}
        className={cn(
          'flex min-w-0 items-center gap-1',
          max === 'auto' && '-ml-1.5 [contain:inline-size]'
        )}
      >
        <StatusBadgeList
          className={max === 'auto' ? 'relative' : undefined}
          items={max === 'auto' ? items : items.slice(0, max)}
          max={items.length}
          renderItem={(item, index) =>
            max === 'auto' ? (
              <span
                className={cn(
                  'inline-flex w-max shrink-0',
                  index >= limit && 'invisible absolute left-0'
                )}
                inert={index >= limit}
              >
                {item}
              </span>
            ) : (
              item
            )
          }
        />
        {hasOverflow && (
          <Popover>
            <PopoverTrigger
              render={
                <Button
                  variant='ghost'
                  size='sm'
                  className='h-6 shrink-0 px-1'
                  aria-label={expandLabel ?? t('Show all tags')}
                />
              }
            >
              +{remaining}
            </PopoverTrigger>
            <PopoverContent className='max-h-64 overflow-auto'>
              <div className='flex flex-wrap gap-2'>{items}</div>
            </PopoverContent>
          </Popover>
        )}
      </div>
    )
  }

  return (
    <TooltipProvider>
      <Tooltip>
        <TooltipTrigger render={<div className='-ml-1.5 max-w-full' />}>
          <StatusBadgeList
            items={items}
            max={max}
            renderItem={(item) => item}
          />
        </TooltipTrigger>
        {hasOverflow && (
          <TooltipContent
            side='top'
            className={
              tooltipClassName ??
              'border-border bg-popover max-h-48 max-w-[320px] overflow-y-auto p-2'
            }
          >
            <div className='flex flex-wrap gap-1'>{items}</div>
          </TooltipContent>
        )}
      </Tooltip>
    </TooltipProvider>
  )
}

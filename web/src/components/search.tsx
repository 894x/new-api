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
import { SearchIcon } from '@/components/icons'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { useSearch } from '@/context/search-provider'
import { cn } from '@/lib/utils'

import { CommandMenu } from './command-menu'
import { Button } from './ui/button'
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover'

type SearchProps = {
  className?: string
  type?: React.HTMLInputTypeAttribute
  placeholder?: string
  syncWithGlobalShortcut?: boolean
}

export function Search(props: SearchProps) {
  const { t } = useTranslation()
  const globalSearch = useSearch()
  const [localOpen, setLocalOpen] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)
  const useGlobal = props.syncWithGlobalShortcut !== false
  const open = useGlobal ? globalSearch.open : localOpen
  const setOpen = useGlobal ? globalSearch.setOpen : setLocalOpen
  const resolvedPlaceholder = props.placeholder ?? t('Search')

  useEffect(() => {
    if (!open) return
    const frameId = window.requestAnimationFrame(() => {
      inputRef.current?.focus()
    })
    return () => window.cancelAnimationFrame(frameId)
  }, [open])

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button
            variant='ghost'
            aria-label={resolvedPlaceholder}
            className={cn(
              'group text-muted-foreground relative h-8 w-full flex-1 justify-start rounded-full border-0 bg-[var(--studio-surface-control)] text-sm font-normal shadow-none hover:bg-[var(--studio-surface-hover)] hover:text-[var(--studio-foreground)] aria-expanded:bg-[var(--console-surface,var(--studio-surface-hover))] aria-expanded:text-[var(--studio-foreground)] sm:w-44 sm:pe-12 md:flex-none lg:w-56 xl:w-64',
              props.className
            )}
          />
        }
      >
        <SearchIcon
          aria-hidden='true'
          className='absolute start-2.5 top-1/2 -translate-y-1/2 text-[var(--studio-muted-foreground)]'
          size={15}
        />
        <span className='ms-5'>{resolvedPlaceholder}</span>
        <kbd className='pointer-events-none absolute end-1.5 top-1/2 hidden h-5 -translate-y-1/2 items-center gap-0.5 rounded-full bg-[var(--studio-surface-pill-active)] px-2 font-mono text-[10px] font-medium text-[var(--studio-muted-foreground)] shadow-[var(--studio-pill-active-shadow)] select-none sm:flex'>
          <span className='text-xs'>⌘</span>
          {t('K')}
        </kbd>
      </PopoverTrigger>
      <PopoverContent
        side='bottom'
        align='start'
        sideOffset={8}
        collisionPadding={12}
        className='w-[min(22rem,calc(100vw-1.5rem))] overflow-hidden p-0'
      >
        <CommandMenu inputRef={inputRef} onClose={() => setOpen(false)} />
      </PopoverContent>
    </Popover>
  )
}

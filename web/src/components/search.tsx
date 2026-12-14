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
import { useTranslation } from 'react-i18next'

import { useSearch } from '@/context/search-provider'
import { cn } from '@/lib/utils'

import { Button } from './ui/button'

type SearchProps = {
  className?: string
  type?: React.HTMLInputTypeAttribute
  placeholder?: string
}

export function Search({ className = '', placeholder }: SearchProps) {
  const { t } = useTranslation()
  const { setOpen } = useSearch()
  const resolvedPlaceholder = placeholder ?? t('Search')
  return (
    <Button
      variant='ghost'
      className={cn(
        'group text-muted-foreground relative h-8 w-full flex-1 justify-start rounded-full border-0 bg-[var(--studio-surface-control)] text-sm font-normal shadow-none hover:bg-[var(--studio-surface-hover)] hover:text-[var(--studio-foreground)] sm:w-44 sm:pe-12 md:flex-none lg:w-56 xl:w-64',
        className
      )}
      onClick={() => setOpen(true)}
      aria-label={resolvedPlaceholder}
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
    </Button>
  )
}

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
import { SidebarTrigger, useSidebar } from '@/components/ui/sidebar'
import { cn } from '@/lib/utils'

type HeaderProps = React.HTMLAttributes<HTMLElement> & {
  alwaysShowTrigger?: boolean
}

export function Header(props: HeaderProps) {
  const { className, children, alwaysShowTrigger = false, ...rest } = props
  const { isMobile, state } = useSidebar()
  const showTrigger = alwaysShowTrigger || isMobile || state === 'collapsed'

  return (
    <header
      className={cn(
        'sticky top-0 z-30 h-13 w-full shrink-0 bg-[var(--console-canvas,var(--background))]/86 backdrop-blur-xl',
        className
      )}
      {...rest}
    >
      <div className='flex h-full items-center gap-2 px-4 sm:px-6 lg:px-8'>
        {showTrigger && (
          <SidebarTrigger
            variant='ghost'
            className='size-8 shrink-0 rounded-xl text-[var(--studio-muted-foreground)] hover:bg-[var(--console-control)] hover:text-[var(--studio-foreground)]'
          />
        )}
        {children}
      </div>
    </header>
  )
}

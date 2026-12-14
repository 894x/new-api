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
import { Link, useLocation } from '@tanstack/react-router'
import { Menu } from '@/components/icons'
import { useMemo } from 'react'

import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'

import type { TopNavLink } from '../types'
import { DoodleNavIcon } from './hand-drawn-nav-icons'

type TopNavProps = React.HTMLAttributes<HTMLElement> & {
  links: TopNavLink[]
}

/**
 * 顶部导航栏组件
 * 桌面端以图标为主的紧凑无边框胶囊形式展示（配 Tooltip 文案），小屏幕折叠为下拉菜单
 */
export function TopNav(props: TopNavProps) {
  const { className, links, ...rest } = props
  const pathname = useLocation({ select: (location) => location.pathname })

  // 规范化链接，确保所有可选属性都有默认值
  const normalizedLinks = useMemo(
    () =>
      links.map((link) => {
        const matched =
          !link.external &&
          (pathname === link.href ||
            (link.href !== '/' && pathname.startsWith(`${link.href}/`)))
        return {
          isActive: matched,
          disabled: false,
          external: false,
          ...link,
        }
      }),
    [links, pathname]
  )

  return (
    <>
      {/* 移动端 / 窄屏下拉菜单 */}
      <div className='lg:hidden'>
        <DropdownMenu modal={false}>
          <DropdownMenuTrigger
            render={
              <Button
                size='icon'
                variant='ghost'
                className='size-8 rounded-full hover:bg-[var(--console-control)]'
              />
            }
          >
            <Menu className='size-4' />
          </DropdownMenuTrigger>
          <DropdownMenuContent side='bottom' align='end'>
            {normalizedLinks.map(
              ({ title, href, isActive, disabled, external }) => (
                <DropdownMenuItem
                  key={`${title}-${href}`}
                  render={
                    external ? (
                      <a
                        href={href}
                        target='_blank'
                        rel='noopener noreferrer'
                        className={!isActive ? 'text-muted-foreground' : ''}
                      >
                        <DoodleNavIcon href={href} external className='size-4' />
                        <span>{title}</span>
                      </a>
                    ) : (
                      <Link
                        to={href}
                        className={!isActive ? 'text-muted-foreground' : ''}
                        disabled={disabled}
                      >
                        <DoodleNavIcon href={href} className='size-4' />
                        <span>{title}</span>
                      </Link>
                    )
                  }
                />
              )
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>

      {/* 桌面端紧凑图标导航（带 Tooltip，融入胶囊工具坞） */}
      <nav
        className={cn('hidden items-center gap-0.5 lg:flex', className)}
        {...rest}
      >
        <TooltipProvider delay={150}>
          {normalizedLinks.map(
            ({ title, href, isActive, disabled, external }) => {
              const showCompactLabel = href === '/'
              const iconClassName =
                'size-[17px] shrink-0 transition-transform duration-300 ease-[cubic-bezier(0.3,1.45,0.5,1)] group-hover/topnav:scale-110 group-hover/topnav:-rotate-6'
              const itemClassName = cn(
                'group/topnav inline-flex h-8 items-center justify-center gap-1.5 rounded-full text-[13px] font-medium whitespace-nowrap transition-colors duration-150 outline-none focus-visible:ring-2 focus-visible:ring-[var(--studio-ring)]/40',
                showCompactLabel ? 'px-2.5' : 'w-8',
                isActive
                  ? 'bg-[var(--console-control-hover)] text-[var(--studio-foreground)]'
                  : 'text-[var(--studio-text-secondary)] hover:bg-[var(--console-control)] hover:text-[var(--studio-foreground)]',
                disabled && 'pointer-events-none opacity-50'
              )

              const anchor = external ? (
                <a
                  href={href}
                  aria-label={title}
                  target='_blank'
                  rel='noopener noreferrer'
                  className={itemClassName}
                >
                  <DoodleNavIcon href={href} external className={iconClassName} />
                  {showCompactLabel && (
                    <span className='hidden xl:inline'>{title}</span>
                  )}
                </a>
              ) : (
                <Link
                  to={href}
                  aria-label={title}
                  disabled={disabled}
                  className={itemClassName}
                >
                  <DoodleNavIcon href={href} className={iconClassName} />
                  {showCompactLabel && (
                    <span className='hidden xl:inline'>{title}</span>
                  )}
                </Link>
              )

              return (
                <Tooltip key={`${title}-${href}`}>
                  <TooltipTrigger render={anchor} />
                  <TooltipContent side='bottom'>{title}</TooltipContent>
                </Tooltip>
              )
            }
          )}
        </TooltipProvider>
      </nav>
    </>
  )
}

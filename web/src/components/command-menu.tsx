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
import { useNavigate } from '@tanstack/react-router'
import React from 'react'
import { useTranslation } from 'react-i18next'

import { ArrowRight, ChevronRight, Laptop, Moon, Sun } from '@/components/icons'
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandSeparator,
} from '@/components/ui/command'
import { useTheme } from '@/context/theme-provider'
import { useSidebarView } from '@/hooks/use-sidebar-view'

import { ScrollArea } from './ui/scroll-area'

const commandItemClassName = 'data-selected:bg-primary/20 rounded-lg py-2'

type CommandMenuProps = {
  inputRef?: React.RefObject<HTMLInputElement | null>
  placeholder?: string
  onClose?: () => void
}

export function CommandMenu(props: CommandMenuProps = {}) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { setTheme } = useTheme()
  const { navGroups } = useSidebarView()
  const onClose = props.onClose
  const runCommand = React.useCallback(
    (command: () => unknown) => {
      onClose?.()
      command()
    },
    [onClose]
  )

  return (
    <Command className='bg-transparent p-1.5'>
      <CommandInput
        ref={props.inputRef}
        placeholder={props.placeholder ?? t('Type a command or search...')}
      />
      <CommandList className='mt-1'>
        <ScrollArea className='h-72 pe-1'>
          <CommandEmpty>{t('No results found.')}</CommandEmpty>
          {navGroups.map((group) => (
            <CommandGroup key={group.id || group.title} heading={group.title}>
              {group.items.map((navItem) => {
                if (navItem.url) {
                  const Icon = navItem.icon
                  return (
                    <CommandItem
                      key={`${navItem.title}-${navItem.url}`}
                      value={navItem.title}
                      className={commandItemClassName}
                      onSelect={() => {
                        runCommand(() => navigate({ to: navItem.url }))
                      }}
                    >
                      <div className='flex size-4 shrink-0 items-center justify-center'>
                        {Icon ? (
                          <Icon
                            className='text-muted-foreground size-3.5'
                            aria-hidden='true'
                          />
                        ) : (
                          <ArrowRight
                            className='text-muted-foreground/80 size-2.5'
                            aria-hidden='true'
                          />
                        )}
                      </div>
                      <span className='truncate'>{navItem.title}</span>
                    </CommandItem>
                  )
                }

                return navItem.items?.map((subItem) => {
                  const SubIcon = subItem.icon ?? navItem.icon
                  return (
                    <CommandItem
                      key={`${navItem.title}-${subItem.title}-${subItem.url}`}
                      value={`${navItem.title} ${subItem.title}`}
                      keywords={[group.title]}
                      className={commandItemClassName}
                      onSelect={() => {
                        runCommand(() => navigate({ to: subItem.url }))
                      }}
                    >
                      <div className='flex size-4 shrink-0 items-center justify-center'>
                        {SubIcon ? (
                          <SubIcon
                            className='text-muted-foreground size-3.5'
                            aria-hidden='true'
                          />
                        ) : (
                          <ArrowRight
                            className='text-muted-foreground/80 size-2.5'
                            aria-hidden='true'
                          />
                        )}
                      </div>
                      <span className='truncate'>{navItem.title}</span>
                      <ChevronRight
                        className='text-muted-foreground/70 size-3 shrink-0'
                        aria-hidden='true'
                      />
                      <span className='truncate'>{subItem.title}</span>
                    </CommandItem>
                  )
                })
              })}
            </CommandGroup>
          ))}
          <CommandSeparator className='mx-0 bg-[var(--console-row-hairline,var(--border))]' />
          <CommandGroup heading={t('Theme')}>
            <CommandItem
              value={`${t('Theme')} ${t('Light')}`}
              className={commandItemClassName}
              onSelect={() => runCommand(() => setTheme('light'))}
            >
              <Sun aria-hidden='true' />
              <span>{t('Light')}</span>
            </CommandItem>
            <CommandItem
              value={`${t('Theme')} ${t('Dark')}`}
              className={commandItemClassName}
              onSelect={() => runCommand(() => setTheme('dark'))}
            >
              <Moon className='scale-90' aria-hidden='true' />
              <span>{t('Dark')}</span>
            </CommandItem>
            <CommandItem
              value={`${t('Theme')} ${t('System')}`}
              className={commandItemClassName}
              onSelect={() => runCommand(() => setTheme('system'))}
            >
              <Laptop aria-hidden='true' />
              <span>{t('System')}</span>
            </CommandItem>
          </CommandGroup>
        </ScrollArea>
      </CommandList>
    </Command>
  )
}

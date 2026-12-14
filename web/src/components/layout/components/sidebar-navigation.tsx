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
import { useLocation } from '@tanstack/react-router'
import { useEffect, useRef } from 'react'

import { SidebarContent, useSidebar } from '@/components/ui/sidebar'
import { useSidebarView } from '@/hooks/use-sidebar-view'

import { NavGroup } from './nav-group'

export function SidebarNavigation() {
  const { navGroups } = useSidebarView()
  const { state } = useSidebar()
  const pathname = useLocation({ select: (location) => location.pathname })
  const content = useRef<HTMLDivElement>(null)

  useEffect(() => {
    // Wait for the matching group to open after command-menu navigation.
    const frame = requestAnimationFrame(() => {
      const active = content.current?.querySelector('[data-active]')
      active?.scrollIntoView?.({ block: 'nearest' })
    })
    return () => cancelAnimationFrame(frame)
  }, [pathname, state])

  return (
    <SidebarContent
      ref={content}
      className='px-0.5 py-1 group-data-[collapsible=icon]:overflow-y-auto'
    >
      {navGroups.map((group) => (
        <NavGroup key={group.id || group.title} {...group} />
      ))}
    </SidebarContent>
  )
}

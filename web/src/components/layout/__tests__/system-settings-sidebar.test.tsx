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
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { expect, it } from 'vitest'

import { SidebarProvider } from '@/components/ui/sidebar'

import { NavGroup } from '../components/nav-group'
import { SYSTEM_SETTINGS_VIEW } from '../config/system-settings.config'

function renderSettingsSidebar(open = true) {
  const [group] = SYSTEM_SETTINGS_VIEW.getNavGroups(i18next.t)
  const router = createRouter({
    history: createMemoryHistory({ initialEntries: ['/'] }),
    routeTree: createRootRoute({
      component: () => (
        <SidebarProvider defaultOpen={open}>
          <NavGroup {...group} />
        </SidebarProvider>
      ),
    }),
  })

  render(<RouterProvider router={router} />)
  return group
}

it('shows a decorative icon beside every settings link when its group opens', async () => {
  const group = renderSettingsSidebar()
  for (const item of group.items) {
    const trigger = await screen.findByRole('button', { name: item.title })
    fireEvent.click(trigger)
    expect(trigger).toHaveAttribute('aria-expanded', 'true')
    expect(item.items?.length).toBeGreaterThan(0)
    for (const section of item.items ?? []) {
      const link = screen.getByRole('link', { name: section.title })
      expect(
        link.querySelector('svg[aria-hidden="true"]'),
        section.title
      ).toBeVisible()
    }
  }
})

it('keeps a single small indent for expanded settings links', async () => {
  renderSettingsSidebar()
  fireEvent.click(await screen.findByRole('button', { name: 'Models' }))
  const link = screen.getByRole('link', { name: 'Global Model Configuration' })
  expect(link.closest('[data-sidebar="menu-sub"]')).toHaveClass(
    'mx-0',
    'ms-3',
    'px-0'
  )
})

it('keeps the settings icons in the collapsed sidebar menu', async () => {
  renderSettingsSidebar(false)
  fireEvent.click(await screen.findByRole('button', { name: 'Models' }))
  const item = await screen.findByRole('menuitem', { name: 'Dynamic Routing' })
  expect(item.querySelector('svg[aria-hidden="true"]')).toBeVisible()
})

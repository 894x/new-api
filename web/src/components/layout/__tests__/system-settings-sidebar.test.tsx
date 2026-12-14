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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRoute,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { afterEach, expect, it, vi } from 'vitest'

import { SidebarProvider } from '@/components/ui/sidebar'
import { ROLE, type RoleValue } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { SidebarNavigation } from '../components/sidebar-navigation'
import { getSystemSettingsNavGroup } from '../config/system-settings.config'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  useAuthStore.getState().auth.setUser(null)
})

function renderSettingsSidebar({
  open = true,
  path = '/',
  role = ROLE.SUPER_ADMIN,
  admin = {},
}: {
  open?: boolean
  path?: string
  role?: RoleValue
  admin?: Record<string, boolean>
} = {}) {
  const client = new QueryClient()
  client.setQueryData(['status'], {
    SidebarModulesAdmin: JSON.stringify({ admin }),
  })
  useAuthStore.getState().auth.setUser({ id: 1, username: 'alex', role })
  const root = createRootRoute({
    component: () => (
      <SidebarProvider defaultOpen={open}>
        <SidebarNavigation />
      </SidebarProvider>
    ),
  })
  const router = createRouter({
    history: createMemoryHistory({ initialEntries: [path] }),
    routeTree: root.addChildren([
      createRoute({ getParentRoute: () => root, path: '$' }),
    ]),
  })

  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return router
}

it('keeps the main navigation when opening a settings page and returning to channels', async () => {
  const user = userEvent.setup()
  renderSettingsSidebar()
  const channels = await screen.findByRole('button', {
    name: 'Channels & Models',
  })
  channels.focus()
  await user.keyboard('{Enter}')
  expect(channels).toHaveAttribute('aria-expanded', 'true')
  await user.click(screen.getByRole('button', { name: 'Site & Branding' }))
  const notice = screen.getByRole('link', { name: 'System Notice' })
  expect(notice).toHaveAttribute('href', '/system-settings/site/notice')
  await user.click(notice)
  expect(
    await screen.findByRole('link', { name: 'System Notice', current: 'page' })
  ).toBeVisible()
  expect(screen.getByRole('link', { name: 'Overview' })).toBeVisible()
  expect(screen.queryByText('Back to Dashboard')).not.toBeInTheDocument()
  await user.click(screen.getByRole('link', { name: 'Channels' }))
  expect(
    await screen.findByRole('link', { name: 'Channels', current: 'page' })
  ).toBeVisible()
  expect(screen.getByText('System Settings')).toBeVisible()
})

it('opens the matching settings category on a direct link without hiding admin groups', async () => {
  renderSettingsSidebar({ path: '/system-settings/models/dynamic-routing' })
  expect(
    await screen.findByRole('button', { name: 'Models & Routing' })
  ).toHaveAttribute('aria-expanded', 'true')
  expect(screen.getByRole('link', { name: 'Dynamic Routing' })).toHaveAttribute(
    'data-active'
  )
  expect(
    screen.getByRole('button', { name: 'Users & Subscriptions' })
  ).toHaveAttribute('aria-expanded', 'false')
  expect(
    screen.getByRole('button', { name: 'System Administration' })
  ).toBeVisible()
})

it('reopens a collapsed group and scrolls to a newly selected setting', async () => {
  const router = renderSettingsSidebar({ path: '/system-settings/site/notice' })
  const site = await screen.findByRole('button', { name: 'Site & Branding' })
  fireEvent.click(site)
  expect(site).toHaveAttribute('aria-expanded', 'false')
  expect(site).toHaveAttribute('data-active')
  const scroll = vi.spyOn(HTMLElement.prototype, 'scrollIntoView')
  await act(async () => {
    await router.navigate({
      to: '/system-settings/site/$section',
      params: { section: 'sidebar-modules' },
    })
  })
  const link = await screen.findByRole('link', { name: 'Sidebar modules' })
  expect(site).toHaveAttribute('aria-expanded', 'true')
  await waitFor(() => expect(scroll.mock.contexts).toContain(link))
})

it('keeps administration hidden for a regular account', async () => {
  renderSettingsSidebar({ role: ROLE.USER })
  expect(await screen.findByRole('link', { name: 'Overview' })).toBeVisible()
  expect(screen.queryByText('Admin')).not.toBeInTheDocument()
  expect(screen.queryByText('System Settings')).not.toBeInTheDocument()
})

it('omits super-admin menus for an administrator', async () => {
  renderSettingsSidebar({ role: ROLE.ADMIN })
  expect(
    await screen.findByRole('button', { name: 'Channels & Models' })
  ).toBeVisible()
  expect(screen.queryByText('System Administration')).not.toBeInTheDocument()
  expect(screen.queryByText('System Settings')).not.toBeInTheDocument()
})

it('hides every settings category and empty admin groups when disabled', async () => {
  renderSettingsSidebar({
    admin: {
      setting: false,
      user: false,
      user_monitoring: false,
      redemption: false,
      subscription: false,
    },
  })
  expect(
    await screen.findByRole('button', { name: 'Channels & Models' })
  ).toBeVisible()
  expect(screen.queryByText('Users & Subscriptions')).not.toBeInTheDocument()
  expect(screen.queryByText('System Settings')).not.toBeInTheDocument()
  expect(screen.queryByText('Site & Branding')).not.toBeInTheDocument()
})

it('shows a decorative icon beside every settings link when its group opens', async () => {
  renderSettingsSidebar()
  const group = getSystemSettingsNavGroup(i18next.t)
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
  fireEvent.click(
    await screen.findByRole('button', { name: 'Models & Routing' })
  )
  const link = screen.getByRole('link', { name: 'Global Model Configuration' })
  expect(link.closest('[data-sidebar="menu-sub"]')).toHaveClass(
    'mx-0',
    'ms-3',
    'px-0'
  )
})

it('keeps the settings icons in the collapsed sidebar menu', async () => {
  renderSettingsSidebar({ open: false })
  fireEvent.click(
    await screen.findByRole('button', { name: 'Models & Routing' })
  )
  const item = await screen.findByRole('menuitem', { name: 'Dynamic Routing' })
  expect(
    screen.getByText('System Settings').closest('[data-sidebar="content"]')
  ).toHaveClass('group-data-[collapsible=icon]:overflow-y-auto')
  expect(item).toHaveAttribute(
    'href',
    '/system-settings/models/dynamic-routing'
  )
  expect(item.querySelector('svg[aria-hidden="true"]')).toBeVisible()
})

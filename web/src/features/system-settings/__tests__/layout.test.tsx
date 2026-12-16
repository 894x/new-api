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
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { AuthSettings } from '../auth'
import { OperationsSettings } from '../operations'
import { SecuritySettings } from '../security'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

async function showSettings(section: string) {
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  const root = createRootRoute()
  const layout = createRoute({
    getParentRoute: () => root,
    id: '_authenticated',
  })
  const auth = createRoute({
    getParentRoute: () => layout,
    path: 'system-settings/auth/$section',
    component: AuthSettings,
  })
  const operations = createRoute({
    getParentRoute: () => layout,
    path: 'system-settings/operations/$section',
    component: OperationsSettings,
  })
  const security = createRoute({
    getParentRoute: () => layout,
    path: 'system-settings/security/$section',
    component: SecuritySettings,
  })
  const router = createRouter({
    routeTree: root.addChildren([
      layout.addChildren([auth, operations, security]),
    ]),
    history: createMemoryHistory({
      initialEntries: [`/system-settings/${section}`],
    }),
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  client.setQueryData(['system-options'], { success: true, data: [] })
  vi.spyOn(api, 'get').mockResolvedValue({ data: { success: true, data: [] } })
  await router.load()
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}

it.each([
  ['auth/basic-auth', 'Basic Authentication'],
  ['auth/custom-oauth', 'Custom OAuth'],
  ['security/rate-limit', 'Rate Limiting'],
])(
  'centers the %s heading and panel within the same width limit',
  async (section, title) => {
    await showSettings(section)
    const heading = await screen.findByRole('heading', { name: title })
    const panel = screen.getByRole('main').querySelector('section')
    expect(heading.closest('.mx-auto')).toHaveClass('max-w-[1600px]')
    expect(panel?.closest('.mx-auto')).toHaveClass('max-w-[1600px]')
    expect(panel?.closest('.overflow-auto')).not.toContainElement(heading)
  }
)

it('keeps account switches separate from email policies and their editable whitelist', async () => {
  await showSettings('auth/basic-auth')
  const accounts = within(
    await screen.findByRole('group', { name: 'Login and registration' })
  )
  const email = within(screen.getByRole('group', { name: 'Email rules' }))
  expect(
    screen.getByRole('group', { name: 'Login and registration' })
  ).toHaveClass('sm:py-3')
  expect(accounts.getAllByRole('switch')).toHaveLength(3)
  expect(accounts.getByRole('switch', { name: 'Password Login' })).toBeChecked()
  expect(email.getAllByRole('switch')).toHaveLength(3)
  const domains = email.getByRole('textbox', { name: 'Email Domain Whitelist' })
  expect(domains).toBeEnabled()
  expect(domains).toHaveAttribute('placeholder', 'example.com\ncompany.com')
  const toggle = email.getByRole('switch', { name: 'Email Domain Restriction' })
  toggle.focus()
  await userEvent.setup().keyboard(' ')
  expect(toggle).toBeChecked()
  expect(screen.getByText('Unsaved changes')).toBeVisible()
  expect(screen.getByRole('button', { name: 'Save Changes' })).toBeEnabled()
})

it('wraps the six OAuth providers into two, three or six columns as space permits', async () => {
  await showSettings('auth/oauth')
  const tabs = await screen.findByRole('tablist')
  expect(tabs).toHaveClass(
    'grid-cols-2',
    '@sm/settings:grid-cols-3',
    '@2xl/settings:grid-cols-6'
  )
  expect(within(tabs).getAllByRole('tab')).toHaveLength(6)
  await userEvent
    .setup()
    .click(within(tabs).getByRole('tab', { name: 'WeChat' }))
  expect(within(tabs).getByRole('tab', { name: 'WeChat' })).toHaveAttribute(
    'aria-selected',
    'true'
  )
})

it('keeps the group limit table on its own row with locally constrained tracks', async () => {
  await showSettings('security/rate-limit')
  const group = screen
    .getByRole('button', { name: 'JSON Mode' })
    .closest('[data-slot=form-item]')
  expect(group).toHaveAttribute('data-settings-form-span', 'full')
  expect(group).toHaveClass('grid-cols-1', 'wrap-anywhere')
  expect(group).toContainElement(screen.getByRole('table'))
})

it('keeps SMTP transport options together below host and port on the responsive form', async () => {
  await showSettings('operations/email')
  const encryption = screen.getByRole('radiogroup', { name: 'SMTP encryption' })
  expect(encryption).toHaveClass('flex-wrap')
  expect(encryption.closest('[data-slot=form-item]')).toHaveAttribute(
    'data-settings-form-span',
    'full'
  )
  expect(encryption.closest('form')).toHaveClass(
    'grid-cols-1',
    '@2xl/settings:grid-cols-2',
    'gap-y-3',
    'gap-x-4'
  )
  expect(screen.getByRole('textbox', { name: 'From Address' })).toHaveAttribute(
    'placeholder',
    'New API <noreply@example.com>'
  )
})

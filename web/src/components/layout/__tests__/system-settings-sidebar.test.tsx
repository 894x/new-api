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
  renderHook,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { afterEach, expect, it, vi } from 'vitest'

import { SidebarProvider } from '@/components/ui/sidebar'
import {
  ApiKeysProvider,
  useApiKeys,
} from '@/features/keys/components/api-keys-provider'
import { invalidateModelPricing } from '@/features/model-pricing/api'
import {
  RedemptionsProvider,
  useRedemptions,
} from '@/features/redemption-codes/components/redemptions-provider'
import { MODEL_PRICING_ISSUES_QUERY_KEY } from '@/features/system-settings/models/pricing-issues'
import { api } from '@/lib/api'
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
  client = new QueryClient(),
  open = true,
  path = '/',
  role = ROLE.SUPER_ADMIN,
  admin = {},
  consoleModules = {
    token: false,
    log: false,
    audit: false,
    task: false,
    midjourney: false,
  },
}: {
  client?: QueryClient
  open?: boolean
  path?: string
  role?: RoleValue
  admin?: Record<string, boolean>
  consoleModules?: Record<string, boolean>
} = {}) {
  client.setQueryData(['status'], {
    SidebarModulesAdmin: JSON.stringify({ admin, console: consoleModules }),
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

it('keeps group pricing in billing settings and offers channel costs only from models', async () => {
  vi.spyOn(api, 'get').mockRejectedValue(new Error('Offline'))
  renderSettingsSidebar({ path: '/system-settings/billing/group-pricing' })
  expect(
    await screen.findByRole('link', { name: 'Group Pricing' })
  ).toBeVisible()
  expect(
    screen.queryByRole('link', { name: 'Channel costs' })
  ).not.toBeInTheDocument()
})

it('keeps the main navigation when opening a settings page and returning to channels', async () => {
  vi.spyOn(api, 'get').mockRejectedValue(new Error('Offline'))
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

it('shows personal key and daily log totals on the right and refreshes the key count with the list', async () => {
  const totals: Record<string, number> = {
    '/api/token/': 2,
    '/api/log/self': 12345,
    '/api/audit/self': 0,
    '/api/task/self': 7,
  }
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: { success: true, data: { total: totals[url] } },
  }))
  const client = new QueryClient()
  renderSettingsSidebar({ client, role: ROLE.USER, consoleModules: {} })
  const { result } = renderHook(useApiKeys, {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>
        <ApiKeysProvider>{children}</ApiKeysProvider>
      </QueryClientProvider>
    ),
  })
  const keys = await screen.findByRole('link', {
    name: /^API Keys.*All API keys 2/,
  })
  expect(within(keys).getByTitle('All API keys')).toHaveClass(
    'ms-auto',
    'shrink-0'
  )
  expect(within(keys).getByText('API Keys')).toHaveClass('flex-1', 'truncate')
  expect(
    screen.getByRole('link', { name: /^Usage Logs.*Today · Only Mine 12,345/ })
  ).toBeVisible()
  expect(
    screen.getByRole('link', { name: /^Audit Logs.*Today · Only Mine 0/ })
  ).toBeVisible()
  expect(
    screen.getByRole('link', { name: /^Task Logs.*Today · Only Mine 7/ })
  ).toBeVisible()
  expect(get).toHaveBeenCalledTimes(4)
  for (const [url, config] of get.mock.calls) {
    const params = config?.params as {
      count_only: boolean
      start_timestamp: number
      end_timestamp: number
    }
    expect(params.count_only).toBe(true)
    if (url !== '/api/token/') {
      expect(params.start_timestamp).toBe(
        new Date().setHours(0, 0, 0, 0) / 1000
      )
      expect(params.end_timestamp).toBeGreaterThanOrEqual(
        params.start_timestamp
      )
    }
  }
  totals['/api/token/'] = 1
  act(() => result.current.triggerRefresh())
  expect(
    await screen.findByRole('link', { name: /^API Keys.*All API keys 1/ })
  ).toBeVisible()
  expect(get).toHaveBeenCalledTimes(5)
})

it('uses permitted log scopes, skips hidden lists and leaves a failed count navigable', async () => {
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: { success: url === '/api/log/', data: { total: 42 } },
  }))
  renderSettingsSidebar({
    role: ROLE.ADMIN,
    consoleModules: { token: false, task: false, midjourney: true },
  })
  expect(
    await screen.findByRole('link', { name: /^Usage Logs.*Today · All 42/ })
  ).toBeVisible()
  expect(screen.getByRole('link', { name: 'Audit Logs' })).toHaveAttribute(
    'href',
    '/usage-logs/audit'
  )
  expect(screen.getByRole('link', { name: 'Task Logs' })).toBeVisible()
  expect(get.mock.calls.map(([url]) => url).sort()).toEqual([
    '/api/audit/self',
    '/api/log/',
  ])
})

it('does not request top-level totals in icon-only mode', async () => {
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValue({ data: { success: true, data: { total: 7 } } })
  renderSettingsSidebar({ open: false, consoleModules: {} })
  expect(await screen.findByRole('link', { name: 'API Keys' })).toHaveAttribute(
    'href',
    '/keys'
  )
  expect(get).not.toHaveBeenCalled()
})

it('loads counts when expanded and distinguishes enabled channels from all channels', async () => {
  const get = vi.spyOn(api, 'get').mockImplementation(async (url, config) => {
    const params = config?.params as {
      status?: string
      include_channel_models?: boolean
    }
    if (url === '/api/option/model_pricing/issues') {
      return { data: { success: true, data: [] } }
    }
    let total = 0
    if (url === '/api/channel') {
      total = params.status === 'enabled' ? 8 : 12
    } else if (url === '/api/models/' && params.include_channel_models) {
      total = 12345
    }
    return { data: { success: true, data: { items: [], total } } }
  })
  renderSettingsSidebar()
  const group = await screen.findByRole('button', { name: 'Channels & Models' })
  expect(get).not.toHaveBeenCalled()
  fireEvent.click(group)

  const channels = await screen.findByRole('link', {
    name: /^Channels.*All channels 12/,
  })
  expect(within(channels).getByText('Channels')).toHaveClass(
    'flex-1',
    'truncate'
  )
  expect(within(channels).getByTitle('All channels')).toHaveClass(
    'ms-auto',
    'shrink-0'
  )
  expect(
    screen.getByRole('link', {
      name: /^Channel Monitoring.*Enabled channels 8/,
    })
  ).toBeVisible()
  expect(
    screen.getByRole('link', { name: /^Model routing.*Routing pools 0/ })
  ).toBeVisible()
  expect(get).toHaveBeenCalledWith('/api/channel/routing-pools', {
    params: expect.objectContaining({ page: 1, page_size: 1 }),
  })
  expect(
    screen.getByRole('link', { name: /^Models.*All models 12,345/ })
  ).toBeVisible()
})

it('reformats the model count when the interface language changes', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { total: 12345 } },
  })
  renderSettingsSidebar({ role: ROLE.ADMIN, path: '/models/metadata' })
  await screen.findByTitle('All models')
  const previousLanguage = i18next.language
  try {
    for (const [language, total] of [
      ['en', '12,345'],
      ['zhCN', '12,345'],
      ['zhTW', '12,345'],
      ['fr', '12\u202f345'],
      ['ru', '12\u00a0345'],
      ['ja', '12,345'],
      ['vi', '12.345'],
      ['invalid_locale', new Intl.NumberFormat().format(12345)],
    ] as const) {
      await act(() => i18next.changeLanguage(language))
      expect(
        within(screen.getByRole('link', { name: /^Models/ })).getByText(total, {
          normalizer: (text) => text,
        })
      ).toBeVisible()
    }
  } finally {
    await act(() => i18next.changeLanguage(previousLanguage))
  }
})

it('keeps the collapsed menu usable when one count fails and skips hidden modules', async () => {
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/option/model_pricing/issues') {
      return {
        data: {
          success: true,
          data: [
            { model_name: 'shared-video', plugin_key: 'one' },
            { model_name: 'shared-video', plugin_key: 'two' },
          ],
        },
      }
    }
    if (url === '/api/channel') {
      return { data: { success: false, data: { total: 0 } } }
    }
    return { data: { success: true, data: { total: 1 } } }
  })
  renderSettingsSidebar({
    open: false,
    admin: { channel_monitoring: false, model_channel_matrix: false },
  })
  fireEvent.click(
    await screen.findByRole('button', { name: 'Channels & Models' })
  )
  expect(
    await screen.findByRole('menuitem', { name: /^Models.*All models 1/ })
  ).toBeVisible()
  expect(screen.getByRole('menuitem', { name: 'Channels' })).toHaveAttribute(
    'href',
    '/channels'
  )
  expect(await screen.findByTitle('Price needs attention')).toHaveTextContent(
    '1'
  )
  expect(get).toHaveBeenCalledTimes(3)
})

it('refreshes deduplicated pricing warnings on the model and plugin links after pricing and plugin changes', async () => {
  const client = new QueryClient()
  let issues = [
    { model_name: 'shared-video', plugin_key: 'one' },
    { model_name: 'shared-video', plugin_key: 'two' },
  ]
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: url === '/api/option/model_pricing/issues' ? issues : { total: 3 },
    },
  }))
  renderSettingsSidebar({ client })
  const models = await screen.findByRole('button', {
    name: 'Channels & Models',
  })
  expect(get).not.toHaveBeenCalled()
  fireEvent.click(models)
  expect(await screen.findByTitle('Price needs attention')).toHaveTextContent(
    '1'
  )
  fireEvent.click(screen.getByRole('button', { name: 'System Administration' }))
  const plugins = await screen.findByRole('link', { name: /^Task Plugins/ })
  expect(within(plugins).getByTitle('Price needs attention')).toHaveTextContent(
    '1'
  )
  issues = [...issues, { model_name: 'image', plugin_key: 'one' }]
  await act(() =>
    client.invalidateQueries({ queryKey: MODEL_PRICING_ISSUES_QUERY_KEY })
  )
  await waitFor(() => {
    const badges = screen.getAllByTitle('Price needs attention')
    expect(badges).toHaveLength(2)
    for (const badge of badges) expect(badge).toHaveTextContent('2')
  })
  issues = []
  await act(() => invalidateModelPricing(client))
  await waitFor(() =>
    expect(screen.queryByTitle('Price needs attention')).toBeNull()
  )
})

it('only requests model totals for an administrator without channel read access', async () => {
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValue({ data: { success: true, data: { total: 5 } } })
  renderSettingsSidebar({ role: ROLE.ADMIN, path: '/models/metadata' })
  expect(
    await screen.findByRole('link', { name: /^Models.*All models 5/ })
  ).toBeVisible()
  expect(get.mock.calls.map(([url]) => url)).toEqual(['/api/models/'])
})

it('shows user, redemption and plan totals only when their group opens', async () => {
  const totals: Record<string, number> = {
    '/api/user/': 1234,
    '/api/redemption/': 0,
    '/api/subscription/admin/plans': 2,
  }
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: { success: true, data: { total: totals[url] } },
  }))
  renderSettingsSidebar()
  const group = await screen.findByRole('button', {
    name: 'Users & Subscriptions',
  })
  expect(get).not.toHaveBeenCalled()
  fireEvent.click(group)
  expect(
    await screen.findByRole('link', { name: /^Users.*All users 1,234/ })
  ).toBeVisible()
  expect(
    screen.getByRole('link', { name: /^Redemption Codes.* 0/ })
  ).toBeVisible()
  expect(
    screen.getByRole('link', { name: /^Subscriptions.*Subscription Plans 2/ })
  ).toBeVisible()
  for (const url of Object.keys(totals)) {
    expect(get).toHaveBeenCalledWith(url, {
      params: expect.objectContaining({ count_only: true }),
    })
  }
})

it('updates the redemption count after a refresh without requesting restricted or hidden counts', async () => {
  let total = 7
  const get = vi.spyOn(api, 'get').mockImplementation(async () => ({
    data: { success: true, data: { total } },
  }))
  const client = new QueryClient()
  renderSettingsSidebar({
    client,
    path: '/redemption-codes',
    role: ROLE.ADMIN,
    admin: { subscription: false },
  })
  const { result } = renderHook(useRedemptions, {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>
        <RedemptionsProvider>{children}</RedemptionsProvider>
      </QueryClientProvider>
    ),
  })
  expect(
    await screen.findByRole('link', { name: /^Redemption Codes.* 7/ })
  ).toBeVisible()
  total = 6
  act(() => result.current.triggerRefresh())
  expect(
    await screen.findByRole('link', { name: /^Redemption Codes.* 6/ })
  ).toBeVisible()
  expect(screen.getByRole('link', { name: 'Users' })).toBeVisible()
  expect(get.mock.calls.map(([url]) => url)).toEqual([
    '/api/redemption/',
    '/api/redemption/',
  ])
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

it('tightens group spacing only for expanded desktop navigation', async () => {
  renderSettingsSidebar()
  const label = await screen.findByText('System Settings')
  expect(label).toHaveClass('h-8', 'md:group-data-[state=expanded]:h-6')
  const menu = screen
    .getByRole('button', { name: 'Models & Routing' })
    .closest('[data-sidebar="menu"]')
  expect(menu).toHaveClass('gap-1', 'md:group-data-[state=expanded]:gap-0.5')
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

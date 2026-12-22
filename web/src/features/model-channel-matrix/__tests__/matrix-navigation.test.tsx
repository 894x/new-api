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
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { render, renderHook, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { parseSidebarModulesAdmin } from '@/features/system-settings/maintenance/config'
import { useSidebarConfig } from '@/hooks/use-sidebar-config'
import { useSidebarData } from '@/hooks/use-sidebar-data'
import { api } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { ModelChannelMatrix } from '..'
import { matrixSearchSchema } from '../types'
import { createMatrixFixture, createMatrixQueryFixture } from './fixtures'

let queryFixture: ReturnType<typeof createMatrixQueryFixture>
afterEach(() => {
  queryFixture?.client.clear()
  useAuthStore.getState().auth.setUser(null)
  localStorage.removeItem('status')
})

test('routing views share the heading row and both matrices hide the routing user picker', async () => {
  useAuthStore
    .getState()
    .auth.setUser({ id: 1, username: 'root', role: ROLE.SUPER_ADMIN })
  queryFixture = createMatrixQueryFixture()
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    let data: unknown = { items: [], total: 0, page: 1, page_size: 12 }
    if (url.endsWith('/model-matrix')) data = createMatrixFixture()
    if (url.endsWith('/catalog')) data = { groups: {}, models: [] }
    if (url.endsWith('/routing-service-types')) data = []
    if (url.endsWith('/group-model-matrix')) {
      data = {
        groups: [],
        models: [],
        channels: [],
        available: {},
        config: {},
        revision: 'v1',
      }
    }
    return { data: { success: true, data } }
  })
  const root = createRootRoute()
  const auth = createRoute({ getParentRoute: () => root, id: '_authenticated' })
  const page = createRoute({
    getParentRoute: () => auth,
    path: 'model-channel-matrix/',
    validateSearch: matrixSearchSchema,
    component: ModelChannelMatrix,
  })
  const router = createRouter({
    routeTree: root.addChildren([auth.addChildren([page])]),
    history: createMemoryHistory({ initialEntries: ['/model-channel-matrix'] }),
  })
  await router.load()
  render(<RouterProvider router={router} />, { wrapper: queryFixture.wrapper })
  const user = userEvent.setup()
  const picker = { name: 'Select routing user' }
  expect(await screen.findByRole('combobox', picker)).toBeVisible()
  const title = screen.getByRole('heading', { name: 'Model routing' })
  expect(title.parentElement).toHaveClass('flex-auto')
  const header = title.closest('.flex-wrap')
  const views = screen.getByRole('group', { name: 'Routing view' })
  const layout = screen.getByRole('button', { name: 'Multi-panel mode' })
  expect(header).toContainElement(views)
  expect(header).toContainElement(layout)
  expect(layout.parentElement).toHaveClass('max-sm:contents')
  expect(views).toHaveClass('max-sm:order-last', 'max-sm:basis-full')
  expect(screen.queryByText(/^Each card overrides/)).not.toBeInTheDocument()
  const groups = screen.getByRole('button', { name: 'Group-model matrix' })
  await user.click(groups)
  expect(groups).toHaveAttribute('aria-pressed', 'true')
  expect(
    await screen.findByRole('combobox', { name: 'Search groups' })
  ).toBeVisible()
  expect(screen.queryByRole('combobox', picker)).not.toBeInTheDocument()
  expect(
    screen.queryByText(/^Limit the models each group/)
  ).not.toBeInTheDocument()
  expect(
    screen.queryByText(/^Channel group membership/)
  ).not.toBeInTheDocument()
  await user.click(
    screen.getByRole('button', { name: 'Channel defaults matrix' })
  )
  await screen.findByRole('table')
  expect(screen.queryByRole('combobox', picker)).not.toBeInTheDocument()
  expect(screen.queryByText(/^Limits are shared/)).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Description' }))
  expect(await screen.findByText(/^Limits are shared/)).toBeVisible()
  await user.keyboard('{Escape}')
  await user.click(screen.getByRole('button', { name: 'Routing pools' }))
  expect(await screen.findByRole('combobox', picker)).toBeVisible()
})

test('shows the standalone menu only to administrators with channel read access', () => {
  const view = renderHook(() => useSidebarData())
  expect(
    view.result.current.navGroups
      .flatMap((group) => group.items.flatMap((item) => item.items ?? []))
      .find((item) => item.url === '/model-channel-matrix')
  ).toBeUndefined()
  view.unmount()
  useAuthStore.getState().auth.setUser({
    id: 2,
    username: 'reader',
    role: ROLE.ADMIN,
    permissions: {
      admin_permissions: { channel: { read: true, write: false } },
    },
  })
  const reader = renderHook(() => useSidebarData())
  const items = reader.result.current.navGroups
    .find((group) => group.id === 'admin')
    ?.items.find((item) => item.title === 'Channels & Models')?.items
  expect(items).toEqual(
    expect.arrayContaining([
      expect.objectContaining({ url: '/channels' }),
      expect.objectContaining({ url: '/models/metadata' }),
      expect.objectContaining({
        title: 'Model routing',
        url: '/model-channel-matrix',
      }),
    ])
  )
})

test('an independent sidebar switch hides the matrix while preserving Channels', async () => {
  useAuthStore
    .getState()
    .auth.setUser({ id: 1, username: 'root', role: ROLE.SUPER_ADMIN })
  queryFixture = createMatrixQueryFixture()
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      data: {
        SidebarModulesAdmin: JSON.stringify({
          admin: { enabled: true, channel: true, model_channel_matrix: false },
        }),
      },
    },
  })
  const view = renderHook(() => useSidebarConfig(useSidebarData().navGroups), {
    wrapper: queryFixture.wrapper,
  })
  await waitFor(() =>
    expect(
      view.result.current
        .flatMap((group) => group.items.flatMap((item) => item.items ?? []))
        .find((item) => item.url === '/model-channel-matrix')
    ).toBeUndefined()
  )
  expect(
    view.result.current
      .flatMap((group) => group.items.flatMap((item) => item.items ?? []))
      .find((item) => item.url === '/channels')
  ).toBeDefined()
})

test('legacy sidebar settings enable the new menu and invalid URL filters recover to defaults', () => {
  expect(
    parseSidebarModulesAdmin(
      JSON.stringify({ admin: { enabled: true, channel: true } })
    ).admin.model_channel_matrix
  ).toBe(true)
  expect(
    matrixSearchSchema.parse({
      model_page: -1,
      channel_page: 'bad',
      status: 'unknown',
      model: 'x'.repeat(256),
    })
  ).toEqual({
    model: '',
    channel: '',
    group: '',
    status: 'enabled',
    model_page: 1,
    channel_page: 1,
  })
})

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
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { userRoutingPoolKeys, type UserRoutingPoolConfig } from '../api'
import { RoutingScopeSelect } from '../scope-select'
import { UserPoolCard } from '../user-pool-card'
import { UserRoutingWorkspace } from '../user-workspace'
import { getSettingsField } from './settings-queries'

const clients: QueryClient[] = []
beforeEach(() =>
  useAuthStore.getState().auth.setUser({ id: 1, username: 'root', role: 100 })
)
afterEach(() => {
  clients.forEach((client) => client.clear())
  useAuthStore.getState().auth.setUser(null)
})

function fixture(): UserRoutingPoolConfig {
  return {
    user_id: 42,
    username: 'acme',
    user_role: 1,
    model: 'kimi-k3',
    models: ['kimi-k3'],
    revision: 'original',
    configured: false,
    source: 'default_pool',
    mode: 'smart',
    routing_group: 'vip',
    channels: [
      {
        channel_id: 1,
        channel_name: 'Primary',
        default_priority: 10,
        model_priority: null,
        inherited_priority: 10,
        inherited_weight: 20,
        priority_override: null,
        weight_override: null,
        effective_priority: 100,
        effective_weight: 7,
        enabled: true,
        available: true,
      },
      {
        channel_id: 2,
        channel_name: 'Backup',
        default_priority: 5,
        model_priority: null,
        inherited_priority: 5,
        inherited_weight: 8,
        priority_override: null,
        weight_override: null,
        effective_priority: 0,
        effective_weight: 0,
        enabled: true,
        available: true,
      },
    ],
    pool_channels: [
      { channel_id: 1, priority: 100, weight: 7, enabled: true },
      { channel_id: 2, priority: 0, weight: 0, enabled: false },
    ],
  }
}

function mockPool(config = fixture()) {
  const state = { config }
  vi.spyOn(api, 'get').mockImplementation(async (url, options) => {
    if (url === '/api/user/42/request-policy') {
      return {
        data: {
          success: true,
          data: {
            groups: { default: ['other'], vip: ['kimi-k3'] },
            policies: [],
          },
        },
      }
    }
    if (url === '/api/user/42/routing-service-types') {
      return {
        data: { success: true, data: { bindings: [], service_types: [] } },
      }
    }
    if (url === '/api/channel/monitoring') {
      return {
        data: {
          success: true,
          data: [
            {
              channel_id: 1,
              state: 'disabled',
              buckets: [],
              cache: { hit_rate: 50, truncated: false },
            },
          ],
        },
      }
    }
    if (url === '/api/user/42/routing-monitor') {
      return {
        data: {
          success: true,
          data: {
            generated_at: Date.now(),
            legacy_enabled: false,
            coverage: 'local',
            scope: 'user',
            user_id: 42,
            partial: false,
            nodes: [
              {
                id: 'local',
                name: 'gateway-01',
                local: true,
                updated_at: Date.now(),
                routes: [],
              },
            ],
          },
        },
      }
    }
    expect(url).toBe('/api/user/42/channel-routing-overrides')
    expect((options?.params as { view: string })?.view).toBe('pool')
    const data = (options?.params as { model: string })?.model
      ? state.config
      : {
          ...state.config,
          model: '',
          key_groups: { vip: 'VIP' },
          configured_models: state.config.configured ? ['kimi-k3'] : [],
          configured_key_groups: state.config.configured
            ? { 'kimi-k3': ['vip'] }
            : {},
          model_groups: state.config.model_groups ?? { 'kimi-k3': ['vip'] },
        }
    return { data: { success: true, data } }
  })
  return state
}

test('the pool shortcut pins user, group and model without editing channel membership', async () => {
  mockPool()
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const { card } = await mountWorkspace()
  await userEvent.click(
    getSettingsField('button', { name: 'Request and response overrides' }, card)
  )
  const dialog = within(
    await screen.findByRole('dialog', {
      name: 'Request and response overrides',
    })
  )
  await userEvent.click(
    await dialog.findByRole('button', { name: 'JSON Editor' })
  )
  await userEvent.click(
    dialog.getByRole('button', { name: 'Request Header Override' })
  )
  const header = await dialog.findByRole('textbox', {
    name: 'Request Header Override',
  })
  expect(dialog.getByRole('combobox', { name: 'API group' })).toBeDisabled()
  expect(dialog.getByRole('combobox', { name: 'Model' })).toBeDisabled()
  fireEvent.input(header, { target: { value: '{"X-Test":"user"}' } })
  fireEvent.click(dialog.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(put).toHaveBeenCalledWith('/api/user/42/request-policy', {
      model: 'kimi-k3',
      routing_group: 'vip',
      revision: '',
      parameter_capabilities: {},
      param_override: {},
      header_override: { 'X-Test': 'user' },
      response_header_override: {},
      response_body_override: {},
    })
  )
})

test('user channels with inherited priorities group together and header weights preserve priority inheritance', async () => {
  const config = fixture()
  config.configured = true
  config.source = 'user'
  config.channels[1].inherited_priority = config.channels[0].inherited_priority
  mockPool(config)
  const patch = vi
    .spyOn(api, 'patch')
    .mockResolvedValue({ data: { success: true } })
  const { card } = await mountWorkspace()
  await userEvent.click(
    within(card).getByRole('button', { name: 'Edit user override' })
  )
  const group = within(card).getByRole('group', { name: 'Priority 10' })
  expect(within(group).getByText('Primary')).toBeVisible()
  expect(within(group).getByText('Backup')).toBeVisible()
  const weight = within(group).getByRole('spinbutton', {
    name: 'Weight for Primary',
  })
  expect(weight).toHaveAttribute('placeholder', '20')
  fireEvent.change(weight, { target: { value: '0' } })
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  await userEvent.click(within(card).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      '/api/user/42/channel-routing-overrides',
      expect.objectContaining({
        overrides: expect.arrayContaining([
          expect.objectContaining({
            channel_id: 1,
            priority_override: null,
            weight_override: 0,
          }),
          expect.objectContaining({
            channel_id: 2,
            priority_override: null,
            weight_override: null,
          }),
        ]),
      })
    )
  )
})

test('channel retry overrides preserve zero, custom counts and explicit inheritance without changing global settings', async () => {
  const config = fixture()
  config.configured = true
  config.source = 'user'
  config.channels[0].retry_times_override = 3
  mockPool(config)
  const patch = vi
    .spyOn(api, 'patch')
    .mockResolvedValue({ data: { success: true } })
  const { card } = await mountWorkspace()
  const retries = await getSettingsField('spinbutton', {
    name: 'Retries for Primary',
  })
  expect(retries).toHaveValue(3)
  expect(retries).toBeDisabled()
  fireEvent.click(
    within(card).getByRole('button', { name: 'Edit user override' })
  )
  fireEvent.change(
    getSettingsField('spinbutton', { name: 'Retries for Primary' }),
    { target: { value: '0' } }
  )
  fireEvent.click(within(card).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      '/api/user/42/channel-routing-overrides',
      expect.objectContaining({
        overrides: expect.arrayContaining([
          expect.objectContaining({ channel_id: 1, retry_times_override: 0 }),
        ]),
      })
    )
  )
  await waitFor(() =>
    expect(
      within(card).getByRole('button', { name: 'Edit user override' })
    ).toBeEnabled()
  )
  fireEvent.click(
    within(card).getByRole('button', { name: 'Edit user override' })
  )
  fireEvent.change(
    getSettingsField('spinbutton', { name: 'Retries for Primary' }),
    { target: { value: '' } }
  )
  fireEvent.click(within(card).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(patch).toHaveBeenLastCalledWith(
      '/api/user/42/channel-routing-overrides',
      expect.objectContaining({
        overrides: expect.arrayContaining([
          expect.objectContaining({
            channel_id: 1,
            retry_times_override: null,
          }),
        ]),
      })
    )
  )
})

test.each(['-1', '1.5', '100'])(
  'rejects invalid channel retry count %s without saving',
  async (value) => {
    mockPool()
    const patch = vi
      .spyOn(api, 'patch')
      .mockResolvedValue({ data: { success: true } })
    const { card } = await mountWorkspace()
    fireEvent.click(
      await within(card).findByRole('button', { name: 'Create user override' })
    )
    const retries = getSettingsField('spinbutton', {
      name: 'Retries for Primary',
    })
    fireEvent.change(
      getSettingsField('spinbutton', { name: 'Retries for Primary' }),
      { target: { value } }
    )
    expect(retries).toHaveAttribute('aria-invalid', 'true')
    fireEvent.click(within(card).getByRole('button', { name: 'Save' }))
    expect(
      await within(card).findByText(
        'Retry count must be an integer from 0 to 99.'
      )
    ).toBeVisible()
    expect(patch).not.toHaveBeenCalled()
  }
)

test.each([
  ['priority', 'Priority routing'],
  ['smart', 'Smart routing'],
  ['inherit', 'Inherit strategy'],
] as const)(
  'saving the user strategy %s preserves channel membership',
  async (mode, label) => {
    mockPool({
      ...fixture(),
      strategy_mode: mode === 'inherit' ? 'priority' : 'inherit',
      strategy_revision: 'strategy-original',
      strategy_user_override: mode === 'inherit',
    })
    const patch = vi
      .spyOn(api, 'patch')
      .mockResolvedValue({ data: { success: true } })
    const { card } = await mountWorkspace()
    await userEvent.click(
      getSettingsField('button', { name: 'Edit scheduling strategy' }, card)
    )
    const dialog = screen.getByRole('dialog', {
      name: 'Edit scheduling strategy',
    })
    await userEvent.click(
      within(dialog).getByRole('combobox', { name: 'Scheduling strategy' })
    )
    await userEvent.click(await screen.findByRole('option', { name: label }))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(patch).toHaveBeenCalledWith(
        '/api/user/42/channel-routing-overrides',
        {
          model: 'kimi-k3',
          routing_group: 'vip',
          strategy: {
            mode,
            revision: 'strategy-original',
          },
        }
      )
    )
    await waitFor(() =>
      expect(
        screen.queryByRole('dialog', { name: 'Edit scheduling strategy' })
      ).not.toBeInTheDocument()
    )
  }
)

test('user pool early chunk overrides save with the user, model and group while keeping inherited scheduling', async () => {
  mockPool({
    ...fixture(),
    strategy_mode: 'inherit',
    strategy_revision: 'strategy-original',
  })
  const patch = vi
    .spyOn(api, 'patch')
    .mockResolvedValue({ data: { success: true } })
  const { card } = await mountWorkspace()
  await userEvent.click(
    getSettingsField('button', { name: 'Edit scheduling strategy' }, card)
  )
  const dialog = screen.getByRole('dialog', {
    name: 'Edit scheduling strategy',
  })
  await userEvent.click(
    getSettingsField('combobox', { name: 'Early empty chunk' })
  )
  await userEvent.click(screen.getByRole('option', { name: 'Observe only' }))
  await userEvent.type(
    within(dialog).getByRole('spinbutton', { name: 'Maximum retries' }),
    '2'
  )
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      '/api/user/42/channel-routing-overrides',
      expect.objectContaining({
        model: 'kimi-k3',
        routing_group: 'vip',
        strategy: expect.objectContaining({
          mode: 'inherit',
          early_chunk: { mode: 'observe' },
          media_retry: { max_retries: 2 },
        }),
      })
    )
  )
})

test('a channel early chunk override is edited in its user-pool row and saved with membership', async () => {
  mockPool({
    ...fixture(),
    configured: true,
    source: 'user',
    strategy_revision: 'early-original',
    early_chunk: { mode: 'observe' },
  })
  const patch = vi
    .spyOn(api, 'patch')
    .mockResolvedValue({ data: { success: true } })
  const { card } = await mountWorkspace()
  const selector = await getSettingsField('combobox', {
    name: 'Early chunk for Primary',
  })
  expect(selector).toBeDisabled()
  await userEvent.click(
    within(card).getByRole('button', { name: 'Edit user override' })
  )
  await userEvent.click(
    getSettingsField('combobox', { name: 'Early chunk for Primary' })
  )
  await userEvent.click(screen.getByRole('option', { name: 'Enabled' }))
  expect(
    getSettingsField('combobox', { name: 'Early chunk for Backup' })
  ).toHaveTextContent('Inherit pool')
  await userEvent.click(within(card).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      '/api/user/42/channel-routing-overrides',
      expect.objectContaining({
        model: 'kimi-k3',
        routing_group: 'vip',
        early_chunk_revision: 'early-original',
        early_chunk: { mode: 'observe', channels: { 1: 'enabled' } },
        overrides: expect.arrayContaining([
          expect.objectContaining({ channel_id: 1 }),
        ]),
      })
    )
  )
})

test('a rejected user strategy save keeps the dialog and selected mode for correction', async () => {
  mockPool()
  vi.spyOn(api, 'patch').mockResolvedValue({
    data: { success: false, message: 'configuration changed' },
  })
  const { card } = await mountWorkspace()
  await userEvent.click(
    getSettingsField('button', { name: 'Edit scheduling strategy' }, card)
  )
  const dialog = screen.getByRole('dialog', {
    name: 'Edit scheduling strategy',
  })
  await userEvent.click(
    within(dialog).getByRole('combobox', { name: 'Scheduling strategy' })
  )
  await userEvent.click(
    await screen.findByRole('option', { name: 'Priority routing' })
  )
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
  expect(await within(dialog).findByRole('alert')).toHaveTextContent(
    'Changes were not saved.'
  )
  expect(
    within(dialog).getByRole('combobox', { name: 'Scheduling strategy' })
  ).toHaveTextContent('Priority routing')
})

test('user pool settings open service types for the current model and group while the card keeps the strategy summary', async () => {
  mockPool()
  const { card } = await mountWorkspace()
  const user = userEvent.setup()
  expect(
    within(card).getByText('Strategy: Smart routing (inherited)')
  ).toBeVisible()
  expect(
    within(card).queryByRole('button', { name: 'Edit scheduling strategy' })
  ).not.toBeInTheDocument()
  expect(
    within(card).queryByRole('button', { name: 'Service type' })
  ).not.toBeInTheDocument()
  await user.click(
    within(card).getByRole('button', { name: 'Settings: kimi-k3' })
  )
  const panel = within(
    screen.getByRole('dialog', { name: 'Settings: kimi-k3' })
  )
  expect(
    panel.getByRole('button', { name: 'Edit scheduling strategy' })
  ).toBeEnabled()
  await user.click(panel.getByRole('button', { name: 'Service type' }))
  const dialog = await screen.findByRole('dialog', {
    name: 'Routing service types',
  })
  expect(
    await within(dialog).findByRole('combobox', { name: 'kimi-k3 · vip' })
  ).toBeEnabled()
})

test('editing an existing user pool disables strategy and service changes before the first channel edit', async () => {
  mockPool({ ...fixture(), configured: true, source: 'user' })
  const { card } = await mountWorkspace()
  await userEvent.click(
    within(card).getByRole('button', { name: 'Edit user override' })
  )
  expect(
    getSettingsField('button', { name: 'Edit scheduling strategy' }, card)
  ).toBeDisabled()
  expect(
    getSettingsField('button', { name: 'Service type' }, card)
  ).toBeDisabled()
})

test('a user video pool shows real completions and active tasks directly on its channel rows', async () => {
  const model = 'doubao-seedance-2-5-260628'
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/user/42/channel-routing-overrides') {
      return {
        data: {
          success: true,
          data: { ...fixture(), model, configured: true, source: 'user' },
        },
      }
    }
    if (url === '/api/user/42/video-routing-pools') {
      return {
        data: {
          success: true,
          data: {
            start: 1800000000,
            truncated: false,
            channels: [
              {
                channel_id: 1,
                active: 2,
                average_seconds: 75,
                buckets: { 95: { successes: 3, failures: 1 } },
              },
              { channel_id: 2, active: 1, buckets: {} },
            ],
          },
        },
      }
    }
    return { data: { success: true, data: [] } }
  })
  render(
    <QueryClientProvider client={client}>
      <UserPoolCard
        userId={42}
        model={model}
        group='vip'
        groupLabel='VIP'
        onDirtyChange={vi.fn()}
      />
    </QueryClientProvider>
  )
  const history = await screen.findByRole('button', {
    name: '24-hour channel history for Primary',
  })
  expect(get).toHaveBeenCalledWith(
    '/api/user/42/video-routing-pools',
    expect.objectContaining({
      params: { model, routing_group: 'vip', history: true },
    })
  )
  expect(screen.getByText('75%')).toBeVisible()
  expect(screen.getByText('Average 75 s')).toBeVisible()
  expect(screen.getByText('In progress 2')).toBeVisible()
  expect(screen.getByText('In progress 1')).toBeVisible()
  expect(screen.queryByText('Very slow response')).not.toBeInTheDocument()
  await userEvent.click(history)
  const dialog = within(
    await screen.findByRole('dialog', { name: 'Monitoring details' })
  )
  expect(dialog.getByText('3')).toBeVisible()
  expect(dialog.getByText('Failed')).toBeVisible()
  expect(dialog.queryByText('P50 first response')).not.toBeInTheDocument()
})

test('user pool settings keep resolution shortcuts off the card and open the selected tier for that user and group', async () => {
  const user = userEvent.setup()
  const model = 'doubao-seedance-2-5-260628'
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValueOnce({
      data: { success: true, data: { ...fixture(), model } },
    })
    .mockResolvedValue({ data: { success: false, message: 'Unavailable' } })
  render(
    <QueryClientProvider client={client}>
      <UserPoolCard
        userId={42}
        model={model}
        group='vip'
        groupLabel='VIP'
        videoResolutions={['720p', '1080p']}
        onDirtyChange={vi.fn()}
      />
    </QueryClientProvider>
  )
  const card = within(screen.getByRole('region', { name: `${model} · VIP` }))
  const monitor = await card.findByRole('button', { name: 'Monitoring view' })
  expect(
    screen.queryByRole('button', { name: 'Resolution pools' })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: '1080P' })
  ).not.toBeInTheDocument()
  const name = `Settings: ${model}`
  const settings = card.getByRole('button', { name })
  const row = card
    .getByText(model)
    .closest('[data-slot="card-title"]')?.parentElement
  expect(row).toHaveClass('flex-nowrap')
  expect(row).toContainElement(monitor)
  expect(monitor.parentElement).toContainElement(settings)
  expect(settings).toHaveAttribute('aria-expanded', 'false')
  act(() => settings.focus())
  await user.keyboard('{Enter}')
  expect(settings).toHaveAttribute('aria-expanded', 'true')
  const panel = within(screen.getByRole('dialog', { name }))
  expect(panel.getByRole('button', { name: 'Resolution pools' })).toBeEnabled()
  await user.click(panel.getByRole('button', { name: '1080P' }))
  expect(
    await screen.findByRole('dialog', { name: 'Resolution pools' })
  ).toBeVisible()
  expect(get).toHaveBeenCalledWith('/api/user/42/video-routing-pools', {
    params: { model, routing_group: 'vip', resolution: '1080p' },
  })
})

test('unsaved user channel edits disable resolution pools inside settings', async () => {
  mockPool()
  const { card } = await mountWorkspace()
  const user = userEvent.setup()
  await user.click(
    within(card).getByRole('button', { name: 'Create user override' })
  )
  const settings = within(card).getByRole('button', {
    name: 'Settings: kimi-k3',
  })
  await user.click(settings)
  expect(
    screen.getByRole('button', { name: 'Resolution pools' })
  ).toBeDisabled()
  await user.keyboard('{Escape}')
  expect(settings).toHaveFocus()
})

test('user monitoring retains the same unsaved override and returns focus without changing the selected user pool', async () => {
  mockPool()
  const patch = vi
    .spyOn(api, 'patch')
    .mockResolvedValue({ data: { success: true } })
  const { card } = await mountWorkspace()
  await userEvent.click(
    await within(card).findByRole('button', { name: 'Create user override' })
  )
  const priority = getSettingsField('spinbutton', {
    name: 'Priority for Primary',
  })
  fireEvent.change(priority, { target: { value: '0' } })
  const trigger = within(card).getByRole('button', { name: 'Monitoring view' })
  await userEvent.click(trigger)
  const monitor = screen.getByRole('dialog', {
    name: 'kimi-k3 · vip · acme #42',
  })
  expect(
    getSettingsField('spinbutton', { name: 'Priority for Primary' })
  ).toHaveValue(0)
  expect(
    await within(monitor).findByLabelText('Cache hit rate: 50%')
  ).toBeVisible()
  await within(monitor).findByText(/No (?:adaptive )?routing observations/)
  expect(patch).not.toHaveBeenCalled()
  await userEvent.click(
    within(monitor).getByRole('button', { name: 'Back to card view' })
  )
  expect(trigger).toHaveFocus()
  expect(
    getSettingsField('spinbutton', { name: 'Priority for Primary' })
  ).toHaveValue(0)
  await userEvent.click(within(card).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      '/api/user/42/channel-routing-overrides',
      expect.objectContaining({
        model: 'kimi-k3',
        routing_group: 'vip',
        revision: 'original',
        reset: false,
        overrides: [
          {
            channel_id: 1,
            priority_override: 0,
            weight_override: 7,
            enabled: true,
          },
          {
            channel_id: 2,
            priority_override: 0,
            weight_override: 0,
            enabled: false,
          },
        ],
      })
    )
  )
})

function renderWorkspace() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  clients.push(client)
  const dirty = vi.fn()
  const route = createRootRoute({
    component: () => (
      <QueryClientProvider client={client}>
        <UserRoutingWorkspace userId={42} onDirtyChange={dirty} />
      </QueryClientProvider>
    ),
  })
  const router = createRouter({
    routeTree: route,
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  render(<RouterProvider router={router} />)
  return {
    client,
    dirty,
  }
}

async function mountWorkspace() {
  const workspace = renderWorkspace()
  await userEvent.click(
    await screen.findByRole('combobox', { name: 'Configuration source' })
  )
  await userEvent.click(
    await screen.findByRole('option', { name: 'All configurations' })
  )
  const card = await screen.findByRole('region', { name: 'kimi-k3 · vip' })
  await within(card).findByRole('button', {
    name: /(?:Create|Edit) user override/,
  })
  return { ...workspace, card }
}

test('defaults to user overrides and lets operators switch to all or inherited pools', async () => {
  mockPool({
    ...fixture(),
    configured: true,
    source: 'user',
    model_groups: { 'kimi-k3': ['vip', 'default'] },
  })
  renderWorkspace()
  await screen.findByRole('region', { name: 'kimi-k3 · vip' })
  const source = screen.getByRole('combobox', {
    name: 'Configuration source',
  })
  expect(source).toHaveValue('User override')
  expect(
    screen.queryByRole('region', { name: 'kimi-k3 · default' })
  ).not.toBeInTheDocument()
  expect(screen.getByText('Routing pools: 1')).toBeVisible()

  await userEvent.click(source)
  await userEvent.click(
    await screen.findByRole('option', { name: 'All configurations' })
  )
  expect(
    await screen.findByRole('region', { name: 'kimi-k3 · default' })
  ).toBeVisible()
  expect(screen.getByRole('region', { name: 'kimi-k3 · vip' })).toBeVisible()
  expect(screen.getByText('Routing pools: 2')).toBeVisible()

  await userEvent.click(source)
  await userEvent.click(
    await screen.findByRole('option', { name: 'Inherited' })
  )
  expect(
    screen.getByRole('region', { name: 'kimi-k3 · default' })
  ).toBeVisible()
  expect(
    screen.queryByRole('region', { name: 'kimi-k3 · vip' })
  ).not.toBeInTheDocument()
  expect(screen.getByText('Routing pools: 1')).toBeVisible()
})

test('no user overrides shows an empty view until all configurations are selected', async () => {
  mockPool()
  renderWorkspace()
  expect(await screen.findByText('No available routing pools')).toBeVisible()
  expect(screen.getByText('Routing pools: 0')).toBeVisible()
  expect(screen.queryByRole('region')).not.toBeInTheDocument()

  await userEvent.click(
    screen.getByRole('combobox', { name: 'Configuration source' })
  )
  await userEvent.click(
    await screen.findByRole('option', { name: 'All configurations' })
  )
  expect(
    await screen.findByRole('button', { name: 'Create user override' })
  ).toBeEnabled()
})

test('shows effective inherited priorities and weights without writing overrides', async () => {
  mockPool()
  const { card } = await mountWorkspace()
  expect(within(card).getByText('vip')).toBeVisible()
  expect(screen.queryByText('acme')).not.toBeInTheDocument()
  expect(
    screen.queryByText(
      'User pools define the full channel list. Empty user pools inherit service type or default pools.'
    )
  ).not.toBeInTheDocument()
  expect(within(card).getByText('Default routing pool')).toBeVisible()
  expect(
    within(card).getByText('Strategy: Smart routing (inherited)')
  ).toBeVisible()
  await waitFor(() =>
    expect(
      getSettingsField('spinbutton', { name: 'Priority for Primary' })
    ).toHaveValue(100)
  )
  expect(
    getSettingsField('spinbutton', { name: 'Weight for Primary' })
  ).toHaveValue(7)
  expect(
    getSettingsField('spinbutton', { name: 'Weight for Primary' })
  ).toBeDisabled()
  expect(
    getSettingsField('switch', { name: 'Enable Backup in this pool' })
  ).not.toBeChecked()
  expect(
    within(card).queryByRole('button', { name: 'Edit strategy' })
  ).not.toBeInTheDocument()
  expect(
    within(card).queryByRole('button', { name: 'Remove 1' })
  ).not.toBeInTheDocument()
  const model = screen.getByRole('combobox', { name: 'Search models' })
  await userEvent.click(model)
  await userEvent.clear(model)
  await userEvent.type(model, 'kimi')
  await userEvent.click(await screen.findByRole('option', { name: 'kimi-k3' }))
  expect(model).toHaveValue('kimi-k3')
  await userEvent.click(model)
  await userEvent.click(
    await screen.findByRole('option', { name: 'All models' })
  )
  expect(model).toHaveValue('All models')
})

test('user pools use available horizontal space with responsive grid columns that fit narrow containers', async () => {
  mockPool({
    ...fixture(),
    model_groups: { 'kimi-k3': ['vip', 'default', 'pro', 'backup'] },
  })
  const { card } = await mountWorkspace()
  const list = screen.getByRole('list', { name: 'User routing pools' })
  expect(list).toHaveClass(
    'grid',
    'grid-cols-[repeat(auto-fill,minmax(min(100%,24rem),1fr))]',
    'items-start',
    'gap-4'
  )
  expect(list).not.toHaveClass('columns-[24rem]')
  const items = within(list)
    .getAllByRole('listitem')
    .filter((item) => item.parentElement === list)
  expect(items).toHaveLength(4)
  for (const item of items) {
    expect(item).toHaveClass('min-w-0')
    expect(item).not.toHaveClass('inline-block', 'mb-4')
    expect(item.className).not.toMatch(/max-w-/)
  }
  expect(list).toContainElement(card)
})

test('creating a user snapshot preserves pool retries and excluded channels when priority and weight change', async () => {
  const config = fixture()
  config.pool_channels = config.pool_channels?.map((row) =>
    row.channel_id === 1 ? { ...row, retry_times_override: 0 } : row
  )
  mockPool(config)
  const patch = vi
    .spyOn(api, 'patch')
    .mockResolvedValue({ data: { success: true } })
  const { card, dirty } = await mountWorkspace()
  expect(
    getSettingsField('spinbutton', { name: 'Retries for Primary' })
  ).toHaveValue(0)
  expect(
    screen.queryByText(
      'Save or reset edited cards before changing filters or views.'
    )
  ).not.toBeInTheDocument()
  fireEvent.click(
    await within(card).findByRole('button', { name: 'Create user override' })
  )
  fireEvent.change(
    getSettingsField('spinbutton', { name: 'Priority for Primary' }),
    { target: { value: '0' } }
  )
  fireEvent.change(
    getSettingsField('spinbutton', { name: 'Weight for Primary' }),
    { target: { value: '0' } }
  )
  expect(screen.getByRole('combobox', { name: 'Search models' })).toBeDisabled()
  await waitFor(() => expect(dirty).toHaveBeenLastCalledWith(true))
  expect(
    screen.getByText(
      'Save or reset edited cards before changing filters or views.'
    )
  ).toBeVisible()
  fireEvent.click(within(card).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      '/api/user/42/channel-routing-overrides',
      {
        model: 'kimi-k3',
        routing_group: 'vip',
        revision: 'original',
        reset: false,
        overrides: [
          {
            channel_id: 1,
            priority_override: 0,
            weight_override: 0,
            retry_times_override: 0,
            enabled: true,
          },
          {
            channel_id: 2,
            priority_override: 0,
            weight_override: 0,
            enabled: false,
          },
        ],
      }
    )
  )
})

test('clearing a user weight explicitly restores inheritance and keeps the priority override', async () => {
  const config = fixture()
  config.configured = true
  config.source = 'user'
  config.channels[0] = {
    ...config.channels[0],
    configured: true,
    priority_override: 50,
    weight_override: 0,
  }
  config.pool_channels = config.pool_channels?.map((row) =>
    row.channel_id === 1 ? { ...row, priority: 50, weight: 0 } : row
  )
  mockPool(config)
  const patch = vi
    .spyOn(api, 'patch')
    .mockResolvedValue({ data: { success: true } })
  const { card } = await mountWorkspace()
  fireEvent.click(
    await within(card).findByRole('button', { name: 'Edit user override' })
  )
  fireEvent.change(
    getSettingsField('spinbutton', { name: 'Weight for Primary' }),
    { target: { value: '' } }
  )
  expect(
    getSettingsField('spinbutton', { name: 'Weight for Primary' })
  ).toHaveAttribute('placeholder', '20')
  fireEvent.click(within(card).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      '/api/user/42/channel-routing-overrides',
      expect.objectContaining({
        overrides: [
          {
            channel_id: 1,
            priority_override: 50,
            weight_override: null,
            enabled: true,
          },
          {
            channel_id: 2,
            priority_override: null,
            weight_override: null,
            enabled: false,
          },
        ],
      })
    )
  )
})

test('restoring inheritance requires confirmation and resets only this model and public group', async () => {
  mockPool({ ...fixture(), configured: true, source: 'user' })
  const patch = vi
    .spyOn(api, 'patch')
    .mockResolvedValue({ data: { success: true } })
  const { card } = await mountWorkspace()
  fireEvent.click(
    await within(card).findByRole('button', {
      name: 'Clear and inherit routing pool',
    })
  )
  fireEvent.click(
    within(screen.getByRole('alertdialog')).getByRole('button', {
      name: 'Cancel',
    })
  )
  expect(patch).not.toHaveBeenCalled()
  fireEvent.click(
    within(card).getByRole('button', { name: 'Clear and inherit routing pool' })
  )
  fireEvent.click(
    within(screen.getByRole('alertdialog')).getByRole('button', {
      name: 'Clear and inherit routing pool',
    })
  )
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      '/api/user/42/channel-routing-overrides',
      {
        model: 'kimi-k3',
        routing_group: 'vip',
        revision: 'original',
        reset: true,
        overrides: [],
      }
    )
  )
})

test('a rejected save preserves the draft and cancel unlocks filters without changing the server', async () => {
  mockPool()
  vi.spyOn(api, 'patch').mockRejectedValue({
    response: {
      status: 409,
      data: { success: false, message: 'configuration changed' },
    },
  })
  const { card } = await mountWorkspace()
  fireEvent.click(
    await within(card).findByRole('button', { name: 'Create user override' })
  )
  fireEvent.change(
    getSettingsField('spinbutton', { name: 'Weight for Primary' }),
    { target: { value: '123' } }
  )
  fireEvent.click(within(card).getByRole('button', { name: 'Save' }))
  expect(await within(card).findByRole('alert')).toHaveTextContent(
    'Changes were not saved'
  )
  expect(
    getSettingsField('spinbutton', { name: 'Weight for Primary' })
  ).toHaveValue(123)
  fireEvent.click(within(card).getByRole('button', { name: 'Cancel' }))
  expect(screen.getByRole('combobox', { name: 'Search models' })).toBeEnabled()
  expect(
    getSettingsField('spinbutton', { name: 'Weight for Primary' })
  ).toHaveValue(7)
})

test('read-only operators can inspect service types without channel access or permission to edit overrides', async () => {
  useAuthStore.getState().auth.setUser({
    id: 1,
    username: 'reader',
    role: 10,
    permissions: {
      admin_permissions: { user_group_config: { read: true, write: false } },
    },
  })
  mockPool()
  const { card } = await mountWorkspace()
  expect(
    await within(card).findByRole('button', { name: 'Create user override' })
  ).toBeDisabled()
  await userEvent.click(
    within(card).getByRole('button', { name: 'Settings: kimi-k3' })
  )
  const panel = within(
    screen.getByRole('dialog', { name: 'Settings: kimi-k3' })
  )
  expect(
    panel.queryByRole('button', { name: 'Resolution pools' })
  ).not.toBeInTheDocument()
  expect(
    panel.getByRole('button', { name: 'Edit scheduling strategy' })
  ).toBeDisabled()
  await userEvent.click(panel.getByRole('button', { name: 'Service type' }))
  expect(
    await screen.findByRole('combobox', { name: 'kimi-k3 · vip' })
  ).toBeDisabled()
})

test('background refresh preserves the original draft revision so concurrent edits are rejected', async () => {
  mockPool()
  const patch = vi.spyOn(api, 'patch').mockRejectedValue({
    response: {
      status: 409,
      data: { success: false, message: 'configuration changed' },
    },
  })
  const { card, client } = await mountWorkspace()
  fireEvent.click(
    await within(card).findByRole('button', { name: 'Create user override' })
  )
  fireEvent.change(
    getSettingsField('spinbutton', { name: 'Weight for Primary' }),
    { target: { value: '42' } }
  )
  act(() =>
    client.setQueryData(userRoutingPoolKeys.detail(42, 'vip', 'kimi-k3'), {
      ...fixture(),
      revision: 'changed-by-another-admin',
    })
  )
  fireEvent.click(within(card).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      '/api/user/42/channel-routing-overrides',
      expect.objectContaining({ revision: 'original' })
    )
  )
  expect(await within(card).findByRole('alert')).toBeVisible()
  expect(
    getSettingsField('spinbutton', { name: 'Weight for Primary' })
  ).toHaveValue(42)
})

test('invalid fractional weights are rejected before saving', async () => {
  mockPool()
  const patch = vi
    .spyOn(api, 'patch')
    .mockResolvedValue({ data: { success: true } })
  const { card } = await mountWorkspace()
  fireEvent.click(
    await within(card).findByRole('button', { name: 'Create user override' })
  )
  fireEvent.change(
    getSettingsField('spinbutton', { name: 'Weight for Primary' }),
    { target: { value: '1.5' } }
  )
  fireEvent.click(within(card).getByRole('button', { name: 'Save' }))
  expect(await within(card).findByRole('alert')).toBeVisible()
  expect(patch).not.toHaveBeenCalled()
})

test('a failed background refresh keeps the unsaved user priority and weight draft visible', async () => {
  mockPool()
  const { card, client } = await mountWorkspace()
  fireEvent.click(
    await within(card).findByRole('button', { name: 'Create user override' })
  )
  fireEvent.change(
    getSettingsField('spinbutton', { name: 'Weight for Primary' }),
    { target: { value: '42' } }
  )
  vi.mocked(api.get).mockRejectedValue(new Error('temporary network failure'))
  await act(async () => {
    await client.refetchQueries({
      queryKey: userRoutingPoolKeys.detail(42, 'vip', 'kimi-k3'),
      exact: true,
    })
  })
  expect(
    await within(card).findByRole('button', { name: 'Retry' })
  ).toBeVisible()
  expect(
    getSettingsField('spinbutton', { name: 'Weight for Primary' })
  ).toHaveValue(42)
  expect(within(card).getByRole('button', { name: 'Save' })).toBeEnabled()
  expect(screen.getByRole('combobox', { name: 'Search models' })).toBeDisabled()
})

test('scope search selects an authorized user and disabled scope controls cannot discard a draft', async () => {
  const operator = userEvent.setup()
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        items: [
          { id: 42, username: 'acme', role: 1 },
          { id: 43, username: 'deleted', role: 1, DeletedAt: '2026-01-01' },
        ],
      },
    },
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  const changed = vi.fn()
  const view = render(
    <QueryClientProvider client={client}>
      <RoutingScopeSelect disabled={false} onChange={changed} />
    </QueryClientProvider>
  )
  expect(
    screen.getByRole('combobox', { name: 'Select routing user' })
  ).toHaveValue('Default resource pool')
  await operator.click(
    screen.getByRole('combobox', { name: 'Select routing user' })
  )
  await operator.click(await screen.findByRole('option', { name: 'All' }))
  expect(changed).toHaveBeenCalledWith(undefined, true)
  view.rerender(
    <QueryClientProvider client={client}>
      <RoutingScopeSelect allUsers disabled={false} onChange={changed} />
    </QueryClientProvider>
  )
  await operator.click(
    screen.getByRole('combobox', { name: 'Select routing user' })
  )
  await operator.click(
    screen.getByRole('option', { name: 'Default resource pool' })
  )
  expect(changed).toHaveBeenLastCalledWith()
  await operator.click(
    screen.getByRole('combobox', { name: 'Select routing user' })
  )
  expect(
    screen.queryByRole('option', { name: 'deleted · #43' })
  ).not.toBeInTheDocument()
  await operator.click(
    await screen.findByRole('option', { name: 'acme · #42' })
  )
  expect(changed).toHaveBeenCalledWith(42)
  view.rerender(
    <QueryClientProvider client={client}>
      <RoutingScopeSelect userId={42} disabled onChange={changed} />
    </QueryClientProvider>
  )
  expect(
    screen.getByRole('combobox', { name: 'Select routing user' })
  ).toBeDisabled()
  expect(
    screen.getByRole('combobox', { name: 'Select routing user' })
  ).toHaveValue('acme · #42')
})

test('a user can add an enabled channel outside the default pool and save the complete membership', async () => {
  const config = fixture()
  config.channels.push({
    ...config.channels[0],
    channel_id: 3,
    channel_name: 'Outside default',
    inherited_priority: 12,
    inherited_weight: 30,
  })
  mockPool(config)
  const patch = vi
    .spyOn(api, 'patch')
    .mockResolvedValue({ data: { success: true } })
  const { card } = await mountWorkspace()
  await userEvent.click(
    await within(card).findByRole('button', { name: 'Create user override' })
  )
  await userEvent.click(
    within(card).getByRole('combobox', { name: 'Select channel' })
  )
  await userEvent.click(
    await screen.findByRole('option', { name: 'Outside default #3' })
  )
  await userEvent.click(within(card).getByRole('button', { name: 'Add' }))
  await userEvent.click(
    within(card).getByRole('button', { name: 'Settings: Outside default' })
  )
  expect(
    getSettingsField('spinbutton', { name: 'Priority for Outside default' })
  ).toHaveValue(12)
  await userEvent.click(within(card).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      '/api/user/42/channel-routing-overrides',
      expect.objectContaining({
        overrides: expect.arrayContaining([
          expect.objectContaining({ channel_id: 1 }),
          expect.objectContaining({ channel_id: 2 }),
          expect.objectContaining({
            channel_id: 3,
            priority_override: 12,
            weight_override: 30,
            enabled: true,
          }),
        ]),
      })
    )
  )
})

test('clearing a configured user pool confirms that the default pool will be used', async () => {
  mockPool({ ...fixture(), configured: true, source: 'user' })
  const patch = vi
    .spyOn(api, 'patch')
    .mockResolvedValue({ data: { success: true } })
  const { card } = await mountWorkspace()
  await userEvent.click(
    await within(card).findByRole('button', {
      name: 'Clear and inherit routing pool',
    })
  )
  const dialog = screen.getByRole('alertdialog')
  expect(
    within(dialog).getByText(
      'Clear this user pool and restore inherited routing for this model and public group?'
    )
  ).toBeVisible()
  expect(patch).not.toHaveBeenCalled()
  await userEvent.click(
    within(dialog).getByRole('button', {
      name: 'Clear and inherit routing pool',
    })
  )
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      '/api/user/42/channel-routing-overrides',
      expect.objectContaining({
        routing_group: 'vip',
        revision: 'original',
        reset: true,
        overrides: [],
      })
    )
  )
})

test('a nonempty user pool with every member disabled warns that requests will fail', async () => {
  mockPool({
    ...fixture(),
    configured: true,
    source: 'user',
    pool_channels: [
      { channel_id: 1, priority: 10, weight: 20, enabled: false },
    ],
    channels: [{ ...fixture().channels[0], configured: true, enabled: false }],
  })
  const { card } = await mountWorkspace()
  expect(await within(card).findByRole('alert')).toHaveTextContent(
    'This user pool has no enabled channels. Requests for this model will fail.'
  )
})

test('removing the final user member explains default fallback and saves an empty pool', async () => {
  const config = fixture()
  mockPool({
    ...config,
    configured: true,
    source: 'user',
    channels: [{ ...config.channels[0], configured: true }],
    pool_channels: [{ channel_id: 1, priority: 100, weight: 7, enabled: true }],
  })
  const patch = vi
    .spyOn(api, 'patch')
    .mockResolvedValue({ data: { success: true } })
  const { card } = await mountWorkspace()
  await userEvent.click(
    await within(card).findByRole('button', { name: 'Edit user override' })
  )
  await userEvent.click(within(card).getByRole('button', { name: 'Remove 1' }))
  const dialog = screen.getByRole('alertdialog')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Remove' }))
  expect(within(card).getByRole('status')).toHaveTextContent(
    'This user pool is empty. Saving will restore inherited routing.'
  )
  expect(within(card).queryByRole('alert')).not.toBeInTheDocument()
  await userEvent.click(within(card).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      '/api/user/42/channel-routing-overrides',
      expect.objectContaining({ routing_group: 'vip', overrides: [] })
    )
  )
})

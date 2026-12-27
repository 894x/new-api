import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { Row } from '@tanstack/react-table'
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import type {
  User,
  UserChannelRoutingConfig,
  UserGroupConfig,
} from '../../types'
import { DataTableRowActions } from '../data-table-row-actions'
import { UserGroupConfigDrawer } from '../user-group-config-drawer'
import { UsersMutateDrawer } from '../users-mutate-drawer'
import { UsersProvider, useUsers } from '../users-provider'

const { navigate } = vi.hoisted(() => ({ navigate: vi.fn() }))
vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  useNavigate: () => navigate,
}))
vi.mock('@/lib/api', () => ({
  api: { get: vi.fn(), patch: vi.fn(), put: vi.fn(), post: vi.fn() },
}))

const user: User = {
  id: 42,
  username: 'acme',
  display_name: 'Acme',
  quota: 0,
  used_quota: 0,
  request_count: 0,
  group: 'default',
  status: 1,
  role: 1,
}

const sharedConfig: UserGroupConfig = {
  user_id: 42,
  username: 'acme',
  group: 'default',
  dedicated_group_name: '企业客户-acme',
  is_dedicated_group: false,
  revision: 'revision-1',
  group_user_count: 2,
  discounts: { default: 0.8 },
  rate_limit_enabled: true,
  global_rate_limit_enabled: true,
  rate_limit: { limits: [10, 8, 1000], models: {} },
  available_group_ratios: { default: 1 },
}

const routingConfig: UserChannelRoutingConfig = {
  model: 'model-x',
  models: [],
  revision: 'routing-revision-1',
  channels: [
    {
      channel_id: 11,
      channel_name: 'Pool Alpha',
      default_priority: 100,
      model_priority: null,
      inherited_priority: 100,
      priority_override: null,
      effective_priority: 100,
      enabled: true,
      available: true,
    },
  ],
}

function renderGroupConfig() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <UsersProvider>
        <UserGroupConfigDrawer open onOpenChange={vi.fn()} user={user} />
      </UsersProvider>
    </QueryClientProvider>
  )
}

function setGroupPermissions(read: boolean, write: boolean, role = 10) {
  useAuthStore.getState().auth.setUser({
    id: 1,
    username: 'operator',
    role,
    permissions: { admin_permissions: { user_group_config: { read, write } } },
  })
}

function CurrentDialog() {
  const { open } = useUsers()
  return <output data-testid='current-dialog'>{open}</output>
}

function renderUserEditor() {
  vi.mocked(api.get).mockImplementation(async (url) => {
    if (url === '/api/user/42') {
      return { data: { success: true, data: user } }
    }
    if (url === '/api/group/') {
      return { data: { success: true, data: ['default'] } }
    }
    if (url === '/api/authz/catalog') {
      return { data: { success: true, data: { resources: [], roles: [] } } }
    }
    return {
      data: { success: true, data: { enabled: false, available: true } },
    }
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <UsersProvider>
        <CurrentDialog />
        <UsersMutateDrawer open onOpenChange={vi.fn()} currentRow={user} />
      </UsersProvider>
    </QueryClientProvider>
  )
}

describe('User group quick configuration', () => {
  it.each([
    { read: true, write: false, role: 10, targetRole: 1, visible: true },
    { read: true, write: true, role: 10, targetRole: 10, visible: false },
    { read: false, write: true, role: 10, targetRole: 1, visible: false },
    { read: true, write: true, role: 1, targetRole: 1, visible: false },
    { read: false, write: false, role: 100, targetRole: 100, visible: true },
  ])(
    'shows the row entry only to authorized managers (%j)',
    async (permission) => {
      setGroupPermissions(permission.read, permission.write, permission.role)
      const client = new QueryClient()
      render(
        <QueryClientProvider client={client}>
          <UsersProvider>
            <CurrentDialog />
            <DataTableRowActions
              row={
                {
                  original: { ...user, role: permission.targetRole },
                } as Row<User>
              }
            />
          </UsersProvider>
        </QueryClientProvider>
      )
      const menu = screen.queryByRole('button', { name: 'Open menu' })
      if (menu) await userEvent.click(menu)
      const entry = screen.queryByRole('menuitem', {
        name: 'Customer group configuration',
      })
      if (!permission.visible) {
        expect(entry).not.toBeInTheDocument()
        return
      }
      expect(entry).toBeInTheDocument()
      await userEvent.click(
        screen.getByRole('menuitem', { name: 'Customer group configuration' })
      )
      expect(screen.getByTestId('current-dialog')).toHaveTextContent(
        'group-config'
      )
    }
  )

  it.each([
    { read: false, write: false, role: 10 },
    { read: false, write: true, role: 10 },
    { read: true, write: true, role: 1 },
  ])(
    'does not fetch or open a directly mounted drawer without read access (%j)',
    (permission) => {
      setGroupPermissions(permission.read, permission.write, permission.role)
      renderGroupConfig()
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
      expect(api.get).not.toHaveBeenCalled()
    }
  )

  it('shows saved rolling limits for the requested model without editing policy', async () => {
    setGroupPermissions(true, false)
    renderGroupConfig()
    fireEvent.click(await screen.findByRole('tab', { name: 'Rate limits' }))
    fireEvent.change(
      screen.getByRole('combobox', { name: 'Check model usage' }),
      { target: { value: 'model-x' } }
    )
    fireEvent.click(screen.getByRole('button', { name: 'Check usage' }))
    expect(await screen.findByText('Used 60 · Available 30')).toBeVisible()
    expect(screen.getByText('Used 2 · Available 3')).toBeVisible()
    expect(screen.getByText('Reserved 10')).toBeVisible()
    expect(api.put).not.toHaveBeenCalled()
  })

  it('keeps every tab and preview usable while disabling mutations for a read-only manager', async () => {
    setGroupPermissions(true, false)
    vi.mocked(api.post).mockResolvedValue({
      data: { success: true, data: { 'model-x': { candidate_count: 1 } } },
    })
    renderGroupConfig()
    expect(
      await screen.findByRole('button', { name: 'Create dedicated group' })
    ).toBeDisabled()
    expect(screen.getByRole('spinbutton', { name: 'Ratio' })).toBeDisabled()
    expect(
      screen.getByRole('button', { name: 'Add ratio override' })
    ).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Model Pricing' }))
    const addPrice = screen.getByRole('button', { name: 'Add model price' })
    expect(addPrice).toHaveAttribute('aria-disabled', 'true')
    await userEvent.click(addPrice)
    expect(
      screen.queryByRole('group', { name: 'Add model price' })
    ).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save changes' })).toBeDisabled()
    fireEvent.click(screen.getByRole('tab', { name: 'Rate limits' }))
    expect(
      screen.getByRole('switch', { name: 'Enable group rate limit' })
    ).toHaveAttribute('aria-disabled', 'true')
    expect(
      screen.getByRole('spinbutton', { name: 'Max requests per period' })
    ).toBeDisabled()
    expect(
      screen.getByRole('button', { name: 'Add model rule' })
    ).toBeDisabled()
    fireEvent.click(screen.getByRole('tab', { name: 'Channels' }))
    expect(
      await screen.findByRole('button', { name: 'Manage routing pools' })
    ).toBeEnabled()
    expect(
      screen.queryByRole('button', {
        name: 'Resource channel pool filters (advanced)',
      })
    ).not.toBeInTheDocument()
    fireEvent.submit(
      screen.getByRole('form', { name: 'Customer group configuration' })
    )
    await waitFor(() => expect(api.put).not.toHaveBeenCalled())
    expect(api.patch).not.toHaveBeenCalled()
  })

  it('closes an open ratio editor and blocks saving when write permission is revoked', async () => {
    setGroupPermissions(true, true)
    renderGroupConfig()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Model Pricing' })
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Add model price' })
    )
    expect(
      screen.getByRole('group', { name: 'Add model price' })
    ).toBeInTheDocument()
    act(() => setGroupPermissions(true, false))
    expect(
      screen.queryByRole('group', { name: 'Add model price' })
    ).not.toBeInTheDocument()
    fireEvent.submit(
      screen.getByRole('form', { name: 'Customer group configuration' })
    )
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Save changes' })
      ).toBeDisabled()
    )
    expect(api.put).not.toHaveBeenCalled()
  })

  it('prevents an already-open dedicated-group confirmation after write permission is revoked', async () => {
    setGroupPermissions(true, true)
    renderGroupConfig()
    fireEvent.click(
      await screen.findByRole('button', { name: 'Create dedicated group' })
    )
    const confirmation = screen.getByRole('alertdialog')
    act(() => setGroupPermissions(true, false))
    expect(
      within(confirmation).getByRole('button', {
        name: 'Create dedicated group',
      })
    ).toBeDisabled()
    fireEvent.click(
      within(confirmation).getByRole('button', {
        name: 'Create dedicated group',
      })
    )
    expect(api.post).not.toHaveBeenCalled()
  })

  it('lets a delegated manager save group discounts and open group policies from the user editor', async () => {
    setGroupPermissions(true, true)
    vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
    const view = renderGroupConfig()
    const ratio = await screen.findByRole('spinbutton', { name: 'Ratio' })
    fireEvent.change(ratio, { target: { value: '0.6' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith(
        '/api/user/42/group-config',
        expect.objectContaining({ discounts: { default: 0.6 } })
      )
    )
    view.unmount()
    renderUserEditor()
    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/api/user/42'))
    fireEvent.click(
      screen.getByRole('button', { name: 'Configure group policies' })
    )
    expect(screen.getByTestId('current-dialog')).toHaveTextContent(
      'group-config'
    )
  })

  it('reopens with the saved group configuration while the existing query is still fresh', async () => {
    const saved = {
      ...sharedConfig,
      revision: 'revision-2',
      discounts: { default: 0.66 },
      model_discounts: { default: { 'public-custom': 0.42 } },
    }
    vi.mocked(api.put).mockResolvedValue({
      data: { success: true, data: saved },
    })
    const client = new QueryClient({
      defaultOptions: {
        queries: { retry: false, staleTime: Infinity },
        mutations: { retry: false },
      },
    })
    const onOpenChange = vi.fn()
    const view = render(
      <UserGroupConfigDrawer open onOpenChange={onOpenChange} user={user} />,
      {
        wrapper: ({ children }) => (
          <QueryClientProvider client={client}>
            <UsersProvider>{children}</UsersProvider>
          </QueryClientProvider>
        ),
      }
    )
    fireEvent.change(await screen.findByRole('spinbutton', { name: 'Ratio' }), {
      target: { value: '0.66' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
    view.unmount()
    render(
      <QueryClientProvider client={client}>
        <UsersProvider>
          <UserGroupConfigDrawer open onOpenChange={onOpenChange} user={user} />
        </UsersProvider>
      </QueryClientProvider>
    )
    expect(
      await screen.findByRole('spinbutton', { name: 'Ratio' })
    ).toHaveValue(0.66)
    expect(screen.getByText('public-custom')).toBeInTheDocument()
    expect(screen.getByText('0.42')).toBeInTheDocument()
    expect(api.get).toHaveBeenCalledTimes(1)
  })

  it('offers only published billing groups without losing older discounts on save', async () => {
    const operator = userEvent.setup()
    vi.mocked(api.get).mockResolvedValueOnce({
      data: {
        success: true,
        data: {
          ...sharedConfig,
          discounts: { '企业客户-old': 0.3 },
          model_discounts: { 'private-pool': { 'public-a': 0.5 } },
          available_group_ratios: { public: 0.25 },
        },
      },
    })
    vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
    renderGroupConfig()
    await operator.click(
      await screen.findByRole('button', { name: 'Add ratio override' })
    )
    const row = within(screen.getByRole('rowgroup', { name: 'Billing group' }))
    await operator.click(row.getByRole('combobox', { name: 'Billing group' }))
    const option = await screen.findByRole('option', { name: 'public' })
    expect(screen.getAllByRole('option')).toHaveLength(1)
    await operator.click(option)
    fireEvent.change(row.getByRole('spinbutton', { name: 'Ratio' }), {
      target: { value: '0.2' },
    })
    await operator.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith(
        '/api/user/42/group-config',
        expect.objectContaining({
          discounts: { '企业客户-old': 0.3, public: 0.2 },
          model_discounts: { 'private-pool': { 'public-a': 0.5 } },
        })
      )
    )
  })

  it('shows one editable row per discount under three shared column headers', async () => {
    const longGroup = 'kimi-k3.1 pro 自部署 pro'
    vi.mocked(api.get).mockResolvedValueOnce({
      data: {
        success: true,
        data: {
          ...sharedConfig,
          available_group_ratios: { default: 1, [longGroup]: 1 },
          discounts: { default: 0, [longGroup]: 0.42 },
        },
      },
    })
    renderGroupConfig()
    const table = within(
      await screen.findByRole('table', { name: 'Specified group discounts' })
    )
    expect(
      table.getAllByRole('columnheader').map((header) => header.textContent)
    ).toEqual(['Billing group', 'Ratio', 'Actions'])
    const rows = table.getAllByRole('row')
    expect(rows).toHaveLength(3)
    const cells = within(rows[2]).getAllByRole('cell')
    expect(cells).toHaveLength(3)
    expect(
      within(cells[0]).getByRole('combobox', { name: 'Billing group' })
    ).toHaveValue(longGroup)
    expect(
      within(cells[1]).getByRole('spinbutton', { name: 'Ratio' })
    ).toHaveValue(0.42)
    const actions = within(cells[2])
    expect(
      actions.getByRole('button', { name: `Remove ${longGroup}` })
    ).toBeEnabled()
    await userEvent.click(
      actions.getByRole('button', { name: 'Model Pricing' })
    )
    const details = table.getAllByRole('row')[3]
    expect(within(details).getByRole('cell')).toHaveAttribute('colspan', '3')
    expect(
      within(details).getByRole('button', { name: 'Add model price' })
    ).toBeEnabled()
  })

  it.each(['0.2', ''])(
    'saves a per-second override and an optional base of "%s" without converting blanks to zero',
    async (basePrice) => {
      const operator = userEvent.setup()
      const configured = {
        ...sharedConfig,
        model_discounts: { default: { movie: 0.5 } },
      }
      vi.mocked(api.get).mockImplementation(async (url) => {
        if (url === '/api/user/42/group-config/price-schema') {
          return {
            data: {
              success: true,
              data: {
                resolution: { enum: ['720P', '1080P'] },
                audio: { type: 'boolean', enum: ['false', 'true'] },
              },
            },
          }
        }
        return {
          data: {
            success: true,
            data:
              url === '/api/channel/models_enabled' ? ['movie'] : configured,
          },
        }
      })
      vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
      renderGroupConfig()
      await operator.click(
        await screen.findByRole('button', { name: 'Edit model pricing' })
      )
      const editor = within(
        screen.getByRole('group', { name: 'Edit model pricing' })
      )
      const mode = editor.getByRole('combobox', { name: 'Pricing mode' })
      expect(mode).toHaveTextContent('Ratio')
      expect(editor.queryByRole('tab')).not.toBeInTheDocument()
      await operator.click(mode)
      const list = await screen.findByRole('listbox')
      expect(
        within(list)
          .getAllByRole('option')
          .map((option) => option.textContent)
      ).toEqual([
        'Ratio',
        expect.stringMatching(/\/ request$/),
        expect.stringMatching(/\/ second$/),
        expect.stringMatching(/\/ image$/),
      ])
      await operator.click(
        within(list).getByRole('option', { name: /\/ second$/ })
      )
      const submit = editor.getByRole('button', { name: 'Apply' })
      expect(submit).toBeDisabled()
      const base = editor.getByRole('textbox', { name: /Unit price/ })
      if (basePrice) fireEvent.change(base, { target: { value: basePrice } })
      const tiers = await editor.findByRole('button', {
        name: '4 tiers · 0 priced separately',
      })
      expect(tiers).toHaveAttribute('aria-expanded', 'false')
      await operator.click(tiers)
      const tier = editor.getByRole('textbox', {
        name: 'audio: true · resolution: 1080P',
      })
      expect(tier).toHaveAttribute('placeholder', 'Inherit')
      fireEvent.change(tier, { target: { value: '0' } })
      expect(submit).toBeEnabled()
      expect(
        editor.getByRole('button', { name: '4 tiers · 1 priced separately' })
      ).toHaveAttribute('aria-expanded', 'true')
      await operator.click(mode)
      await operator.click(await screen.findByRole('option', { name: 'Ratio' }))
      expect(editor.getByRole('spinbutton', { name: 'Ratio' })).toHaveValue(0.5)
      expect(editor.queryByText(/priced separately/)).not.toBeInTheDocument()
      await operator.click(mode)
      await operator.click(
        await screen.findByRole('option', { name: /\/ second$/ })
      )
      expect(editor.getByRole('textbox', { name: /Unit price/ })).toHaveValue(
        basePrice
      )
      expect(
        await editor.findByRole('button', {
          name: '4 tiers · 1 priced separately',
        })
      ).toBeVisible()
      await operator.click(submit)
      if (!basePrice) {
        const reopen = screen.getByRole('button', {
          name: 'Edit model pricing',
        })
        expect(reopen).toHaveTextContent('Inherit')
        await operator.click(reopen)
        const saved = within(
          screen.getByRole('group', { name: 'Edit model pricing' })
        )
        expect(saved.getByRole('textbox', { name: /Unit price/ })).toHaveValue(
          ''
        )
        await operator.click(
          await saved.findByRole('button', {
            name: '4 tiers · 1 priced separately',
          })
        )
        expect(
          saved.getByRole('textbox', {
            name: 'audio: true · resolution: 1080P',
          })
        ).toHaveValue('0')
        await operator.click(saved.getByRole('button', { name: 'Apply' }))
      }
      expect(api.put).not.toHaveBeenCalled()
      await operator.click(screen.getByRole('button', { name: 'Save changes' }))
      await waitFor(() =>
        expect(api.put).toHaveBeenCalledWith(
          '/api/user/42/group-config',
          expect.objectContaining({
            discounts: { default: 0.8 },
            model_discounts: {},
            model_prices: {
              default: {
                movie: {
                  unit: 'second',
                  ...(basePrice ? { price: 0.2 } : {}),
                  tiers: [
                    {
                      when: { resolution: '1080P', audio: 'true' },
                      price: 0,
                    },
                  ],
                },
              },
            },
          })
        )
      )
    }
  )

  it('restores image prices, clears a tier to inherit and replaces the fixed price with a ratio', async () => {
    const configured = {
      ...sharedConfig,
      discounts: {},
      model_prices: {
        default: {
          image: {
            unit: 'image',
            price: 1,
            tiers: [{ when: { quality: 'high' }, price: 2 }],
          },
        },
      },
    }
    vi.mocked(api.get).mockImplementation(async (url) => {
      if (url === '/api/user/42/group-config/price-schema') {
        return {
          data: { success: true, data: { quality: { enum: ['low', 'high'] } } },
        }
      }
      return {
        data: {
          success: true,
          data: url === '/api/channel/models_enabled' ? ['image'] : configured,
        },
      }
    })
    vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
    renderGroupConfig()
    const operator = userEvent.setup()
    await operator.click(
      await screen.findByRole('button', { name: 'Edit model pricing' })
    )
    const editor = within(
      screen.getByRole('group', { name: 'Edit model pricing' })
    )
    const mode = editor.getByRole('combobox', { name: 'Pricing mode' })
    expect(mode).toHaveTextContent(/\/ image$/)
    await operator.click(
      await editor.findByRole('button', {
        name: '2 tiers · 1 priced separately',
      })
    )
    const high = editor.getByRole('textbox', { name: 'quality: high' })
    expect(high).toHaveValue('2')
    await operator.clear(high)
    expect(
      editor.getByRole('button', { name: '2 tiers · 0 priced separately' })
    ).toBeVisible()
    await operator.click(mode)
    await operator.click(await screen.findByRole('option', { name: 'Ratio' }))
    fireEvent.change(editor.getByRole('spinbutton', { name: 'Ratio' }), {
      target: { value: '0.7' },
    })
    await operator.click(editor.getByRole('button', { name: 'Apply' }))
    await operator.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith(
        '/api/user/42/group-config',
        expect.objectContaining({
          model_prices: {},
          model_discounts: { default: { image: 0.7 } },
        })
      )
    )
  })

  it('saves public model ratios under each key group and keeps edits local until the drawer is saved', async () => {
    const operator = userEvent.setup()
    const configured = {
      ...sharedConfig,
      model_discounts: {
        default: { 'public-a': 0.2 },
        vip: { 'public-a': 0.8 },
      },
    }
    vi.mocked(api.get).mockImplementation(async (url) => ({
      data: {
        success: true,
        data: url === '/api/channel/models_enabled' ? [] : configured,
      },
    }))
    vi.mocked(api.put).mockResolvedValue({
      data: { success: true, data: configured },
    })
    renderGroupConfig()
    const regular = within(
      await screen.findByRole('rowgroup', { name: 'Rules for default' })
    )
    const vip = within(screen.getByRole('rowgroup', { name: 'Rules for vip' }))
    for (const section of [regular, vip]) {
      expect(
        section.getByRole('button', { name: /Model Pricing/ })
      ).toHaveAttribute('aria-expanded', 'true')
      expect(section.getByText('public-a')).toBeVisible()
    }
    expect(vip.getByRole('spinbutton', { name: 'Ratio' })).toHaveValue(null)
    await operator.click(
      regular.getByRole('button', { name: 'Edit model pricing' })
    )
    const editor = regular.getByRole('group', { name: 'Edit model pricing' })
    expect(screen.getAllByRole('dialog')).toHaveLength(1)
    expect(
      regular.getByRole('button', { name: 'Edit model pricing' })
    ).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByRole('button', { name: 'Save changes' })).toBeDisabled()
    expect(
      within(editor).queryByRole('combobox', { name: 'Billing group' })
    ).not.toBeInTheDocument()
    await waitFor(() =>
      expect(api.get).toHaveBeenCalledWith('/api/channel/models_enabled')
    )
    const ratio = within(editor).getByRole('spinbutton', { name: 'Ratio' })
    await operator.clear(ratio)
    await operator.type(ratio, '0{Enter}')
    expect(
      regular.getByRole('button', { name: 'Edit model pricing' })
    ).toHaveAttribute('aria-expanded', 'false')
    expect(api.put).not.toHaveBeenCalled()
    await operator.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith(
        '/api/user/42/group-config',
        expect.objectContaining({
          group: 'default',
          revision: 'revision-1',
          discounts: { default: 0.8 },
          model_discounts: {
            default: { 'public-a': 0 },
            vip: { 'public-a': 0.8 },
          },
        })
      )
    )
  })

  it('cancels inline price edits without changing the group or submitting the drawer', async () => {
    const operator = userEvent.setup()
    vi.mocked(api.get).mockResolvedValueOnce({
      data: {
        success: true,
        data: {
          ...sharedConfig,
          model_discounts: { default: { movie: 0.55 } },
        },
      },
    })
    renderGroupConfig()
    const row = within(
      await screen.findByRole('rowgroup', { name: 'Rules for default' })
    )
    const toggle = row.getByRole('button', { name: 'Edit model pricing' })
    await operator.click(toggle)
    const editor = within(
      row.getByRole('group', { name: 'Edit model pricing' })
    )
    const ratio = editor.getByRole('spinbutton', { name: 'Ratio' })
    await operator.clear(ratio)
    await operator.type(ratio, '0.9')
    await operator.click(editor.getByRole('button', { name: 'Cancel' }))
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(screen.getByRole('button', { name: 'Save changes' })).toBeEnabled()
    await operator.click(toggle)
    expect(
      row.getByRole('group', { name: 'Edit model pricing' })
    ).toContainElement(row.getByDisplayValue('0.55'))
    await operator.click(toggle)
    expect(
      row.queryByRole('group', { name: 'Edit model pricing' })
    ).not.toBeInTheDocument()
    expect(api.put).not.toHaveBeenCalled()
  })

  it('removes a group with its models and keeps the next group’s model overrides when its ratio is cleared', async () => {
    vi.mocked(api.get).mockResolvedValueOnce({
      data: {
        success: true,
        data: {
          ...sharedConfig,
          discounts: { default: 0.8, 'vip.1': 0.6 },
          model_discounts: {
            default: { 'public-a': 0.2 },
            'vip.1': { 'public-b.2': 0 },
          },
        },
      },
    })
    vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
    renderGroupConfig()
    const regular = within(
      await screen.findByRole('rowgroup', { name: 'Rules for default' })
    )
    await userEvent.click(
      regular.getByRole('button', { name: /Model Pricing/ })
    )
    await userEvent.click(
      regular.getByRole('button', { name: 'Remove default' })
    )
    expect(screen.getByText('public-b.2')).toBeVisible()
    await userEvent.clear(screen.getByRole('spinbutton', { name: 'Ratio' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith(
        '/api/user/42/group-config',
        expect.objectContaining({
          discounts: {},
          model_discounts: { 'vip.1': { 'public-b.2': 0 } },
        })
      )
    )
  })

  it('enables model overrides after selecting a billing group and saves a model-only rule', async () => {
    const operator = userEvent.setup()
    vi.mocked(api.get).mockResolvedValueOnce({
      data: { success: true, data: { ...sharedConfig, discounts: {} } },
    })
    vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
    renderGroupConfig()
    await operator.click(
      await screen.findByRole('button', { name: 'Add ratio override' })
    )
    const toggle = screen.getByRole('button', { name: 'Model Pricing' })
    expect(toggle).toHaveAttribute('aria-disabled', 'true')
    await operator.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    await operator.click(
      screen.getByRole('combobox', { name: 'Billing group' })
    )
    await operator.click(await screen.findByRole('option', { name: 'default' }))
    await operator.click(toggle)
    await operator.click(
      screen.getByRole('button', { name: 'Add model price' })
    )
    expect(screen.getAllByRole('dialog')).toHaveLength(1)
    const editor = within(
      screen.getByRole('group', { name: 'Add model price' })
    )
    await operator.type(
      editor.getByRole('combobox', { name: 'Public model ID' }),
      'public-v1.2{Enter}'
    )
    await operator.click(editor.getByRole('button', { name: 'Apply' }))
    expect(toggle).toHaveTextContent(/Model Pricing\s*\(1\)/)
    await operator.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith(
        '/api/user/42/group-config',
        expect.objectContaining({
          discounts: {},
          model_discounts: { default: { 'public-v1.2': 1 } },
        })
      )
    )
  })

  it('lets a delegated group manager apply a custom model ratio without channel-list permission', async () => {
    const operator = userEvent.setup()
    setGroupPermissions(true, true)
    useAuthStore.getState().auth.setUser({
      id: 1,
      username: 'operator',
      role: 10,
      permissions: {
        admin_permissions: {
          user_group_config: { read: true, write: true },
          channel: { read: false },
        },
      },
    })
    vi.mocked(api.get).mockResolvedValueOnce({
      data: {
        success: true,
        data: { ...sharedConfig, discounts: { default: 0.8, vip: 0 } },
      },
    })
    vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
    renderGroupConfig()
    const vip = within(
      await screen.findByRole('rowgroup', { name: 'Rules for vip' })
    )
    const toggle = vip.getByRole('button', { name: 'Model Pricing' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(
      screen.queryByRole('button', { name: 'Add model price' })
    ).not.toBeInTheDocument()
    toggle.focus()
    await operator.keyboard('{Enter}')
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    await operator.click(vip.getByRole('button', { name: 'Add model price' }))
    const editor = screen.getByRole('group', { name: 'Add model price' })
    expect(
      within(editor).queryByRole('combobox', { name: 'Billing group' })
    ).not.toBeInTheDocument()
    const model = within(editor).getByRole('combobox', {
      name: 'Public model ID',
    })
    expect(within(editor).getByRole('button', { name: 'Apply' })).toBeDisabled()
    expect(
      within(editor).getByRole('spinbutton', { name: 'Ratio' })
    ).not.toBeInvalid()
    await operator.type(model, 'public-custom')
    await operator.keyboard('{Enter}')
    await operator.click(within(editor).getByRole('button', { name: 'Apply' }))
    expect(await screen.findByText('public-custom')).toBeInTheDocument()
    expect(
      screen.queryByRole('group', { name: 'Add model price' })
    ).not.toBeInTheDocument()
    expect(api.get).not.toHaveBeenCalledWith('/api/channel/models_enabled')
    expect(api.put).not.toHaveBeenCalled()
    await operator.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    await operator.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith(
        '/api/user/42/group-config',
        expect.objectContaining({
          discounts: { default: 0.8, vip: 0 },
          model_discounts: { vip: { 'public-custom': 1 } },
        })
      )
    )
  })
  beforeEach(() => {
    vi.clearAllMocks()
    useAuthStore.getState().auth.setUser({ id: 1, username: 'root', role: 100 })
    vi.mocked(api.get).mockImplementation(async (url, options) => {
      if (url === '/api/user/42/request-policy') {
        return {
          data: {
            success: true,
            data: {
              groups: { vip: ['model-x', 'model-y'], standard: ['model-x'] },
              policies: [
                {
                  model: 'model-x',
                  routing_group: 'vip',
                  revision: 'scope-1',
                  parameter_capabilities: {
                    defaults: { temperature: { max: 1 } },
                  },
                  param_override: { temperature: 0 },
                  header_override: { 'X-User': 'selected' },
                  response_header_override: { 'X-Tier': 'vip' },
                  response_body_override: { label: false },
                },
              ],
            },
          },
        }
      }
      if (url === '/api/user/42/rate-limit-usage') {
        return {
          data: {
            success: true,
            data: {
              limits: [5, 0, 100],
              requests: { rpm: 2, rpm_next: 20 },
              tokens: { tpm: 70, reserved: 10, tpm_next: 18 },
            },
          },
        }
      }
      if (url === '/api/channel/models_enabled') {
        return { data: { success: true, data: [] } }
      }
      if (url === '/api/user/42/channel-routing-overrides') {
        return {
          data: {
            success: true,
            data: {
              ...routingConfig,
              models: ['model-x', 'model-y'],
              key_groups: { default: 'Default', vip: 'VIP' },
              configured_models: ['model-x'],
              configured_key_groups: { 'model-x': ['default'] },
              routing_group: (options?.params as { routing_group: string })
                ?.routing_group,
              channels: routingConfig.channels.map((row) => ({
                ...row,
                configured: true,
              })),
            },
          },
        }
      }
      return { data: { success: true, data: sharedConfig } }
    })
  })

  it('changes API group without copying another group’s rules and confirms before discarding a draft', async () => {
    const operator = userEvent.setup()
    renderGroupConfig()
    await operator.click(await screen.findByRole('tab', { name: 'Channels' }))
    await operator.click(
      screen.getByRole('button', { name: 'Manage overrides' })
    )
    const dialog = within(
      await screen.findByRole('dialog', {
        name: 'Request and response overrides',
      })
    )
    await operator.click(
      await dialog.findByRole('button', { name: 'Response Header Override' })
    )
    await dialog.findByRole('table', { name: 'Response Header Override' })
    await operator.click(dialog.getByRole('combobox', { name: 'API group' }))
    await operator.click(
      await screen.findByRole('option', { name: 'standard' })
    )
    await operator.click(
      await dialog.findByRole('button', { name: 'JSON Editor' })
    )
    for (const name of [
      'Request Header Override',
      'Response Body Override',
      'Response Header Override',
    ]) {
      await operator.click(dialog.getByRole('button', { name }))
      expect(dialog.getByRole('textbox', { name })).toHaveValue('')
    }
    expect(dialog.getByRole('button', { name: 'Save' })).toBeDisabled()
    fireEvent.input(
      dialog.getByRole('textbox', { name: 'Response Header Override' }),
      { target: { value: '{"X-Tier":"standard"}' } }
    )
    await operator.keyboard('{Escape}')
    expect(
      await screen.findByRole('alertdialog', {
        name: 'Discard unsaved changes?',
      })
    ).toBeVisible()
    await operator.click(
      screen.getByRole('button', { name: 'Discard changes' })
    )
    expect(api.put).not.toHaveBeenCalled()
  })

  it('previews unsaved limits for the selected channel and saves the draft with all four overrides', async ({
    onTestFinished,
  }) => {
    if (!HTMLElement.prototype.getAnimations) {
      Object.defineProperty(HTMLElement.prototype, 'getAnimations', {
        configurable: true,
        value: () => [],
      })
      onTestFinished(() => {
        Reflect.deleteProperty(HTMLElement.prototype, 'getAnimations')
      })
    }
    const operator = userEvent.setup()
    const capabilities = {
      defaults: { temperature: { max: 0.75, participate_in_selection: true } },
      rules: [],
    }
    vi.mocked(api.post).mockResolvedValueOnce({
      data: {
        success: true,
        data: {
          model: { temperature: { max: 2, min: 0.1 } },
          user: capabilities.defaults,
          channels: [
            {
              channel_id: 7,
              channel_name: 'Primary',
              channel: { temperature: { max: 0.5 }, seed: { max: 3 } },
              effective: { ...capabilities.defaults, seed: { max: 3 } },
            },
            {
              channel_id: 8,
              channel_name: 'Backup',
              channel: { temperature: { max: 1 }, seed: { max: 7 } },
              effective: { ...capabilities.defaults, seed: { max: 7 } },
            },
          ],
        },
      },
    })
    vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
    renderGroupConfig()
    await operator.click(await screen.findByRole('tab', { name: 'Channels' }))
    await operator.click(
      screen.getByRole('button', { name: 'Manage overrides' })
    )
    const policy = within(
      await screen.findByRole('dialog', {
        name: 'Request and response overrides',
      })
    )
    await operator.click(
      within(
        await policy.findByRole('group', { name: 'Model capabilities' })
      ).getByRole('button', { name: 'Visual edit' })
    )
    const editor = within(
      await screen.findByRole('dialog', { name: 'User parameter capabilities' })
    )
    expect(
      within(
        editor.getByRole('group', { name: 'Request and response overrides' })
      ).getAllByRole('button')[0]
    ).toHaveAccessibleName('Model capabilities')
    await operator.click(editor.getByRole('tab', { name: 'JSON Editor' }))
    const json = editor.getByRole('textbox', {
      name: 'User parameter capabilities',
    })
    expect(JSON.parse((json as HTMLTextAreaElement).value)).toMatchObject({
      defaults: { temperature: { max: 1 } },
    })
    fireEvent.input(json, { target: { value: JSON.stringify(capabilities) } })
    await operator.click(editor.getByRole('button', { name: 'Save' }))
    await operator.click(
      await policy.findByRole('button', {
        name: 'Preview effective capabilities',
      })
    )
    const preview = within(
      await screen.findByRole('dialog', {
        name: 'Preview effective capabilities',
      })
    )
    const table = await preview.findByRole('table')
    expect(api.post).toHaveBeenCalledWith(
      '/api/user/42/request-policy/preview',
      {
        model: 'model-x',
        routing_group: 'vip',
        parameter_capabilities: capabilities,
      }
    )
    expect(api.put).not.toHaveBeenCalled()
    expect(
      within(table).getByRole('row', {
        name: /temperature Maximum 2 0\.5 0\.75 0\.75 User/,
      })
    ).toBeVisible()
    expect(
      within(table).getByRole('row', {
        name: /temperature Minimum 0\.1 .*Not set User/,
      })
    ).toBeVisible()
    expect(
      within(table).getByRole('row', { name: /seed Maximum .*3 .*3 Channel/ })
    ).toBeVisible()
    await operator.click(preview.getByRole('combobox', { name: 'Channel' }))
    await operator.click(await screen.findByRole('option', { name: /Backup/ }))
    expect(
      within(table).getByRole('row', {
        name: /temperature Maximum 2 1 0\.75 0\.75/,
      })
    ).toBeVisible()
    expect(
      within(table).getByRole('row', { name: /seed Maximum .*7 .*7 Channel/ })
    ).toBeVisible()
    await operator.click(
      preview.getByRole('tab', { name: 'Request validation' })
    )
    expect(preview.getAllByText('Rejected')).toHaveLength(2)
    fireEvent.change(
      preview.getByRole('textbox', { name: 'Request parameters' }),
      { target: { value: '{"temperature":0.75,"seed":8}' } }
    )
    await operator.click(
      preview.getByRole('button', { name: 'Validate request' })
    )
    expect(preview.getByText('seed')).toBeVisible()
    expect(preview.getAllByText('Rejected')).toHaveLength(2)
    await operator.click(
      preview.getByRole('combobox', { name: 'Validation stage' })
    )
    await operator.click(
      await screen.findByRole('option', { name: 'Channel selection' })
    )
    expect(preview.queryByText('Rejected')).not.toBeInTheDocument()
    await operator.keyboard('{Escape}')
    await operator.click(await policy.findByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith('/api/user/42/request-policy', {
        model: 'model-x',
        routing_group: 'vip',
        revision: 'scope-1',
        parameter_capabilities: capabilities,
        param_override: { temperature: 0 },
        header_override: { 'X-User': 'selected' },
        response_header_override: { 'X-Tier': 'vip' },
        response_body_override: { label: false },
      })
    )
  })

  it('keeps a scoped draft after a failed save and clears only the selected user, group and model', async () => {
    vi.mocked(api.put)
      .mockResolvedValueOnce({
        data: { success: false, message: 'Save rejected' },
      })
      .mockResolvedValueOnce({ data: { success: true } })
    renderGroupConfig()
    fireEvent.click(await screen.findByRole('tab', { name: 'Channels' }))
    fireEvent.click(screen.getByRole('button', { name: 'Manage overrides' }))
    const dialog = within(
      await screen.findByRole('dialog', {
        name: 'Request and response overrides',
      })
    )
    fireEvent.click(await dialog.findByRole('button', { name: 'JSON Editor' }))
    fireEvent.click(
      dialog.getByRole('button', { name: 'Response Header Override' })
    )
    const header = await dialog.findByRole('textbox', {
      name: 'Response Header Override',
    })
    expect(header).toHaveValue(JSON.stringify({ 'X-Tier': 'vip' }, null, 2))
    fireEvent.click(dialog.getByRole('button', { name: 'Model capabilities' }))
    expect(
      within(
        dialog.getByRole('group', { name: 'Model capabilities' })
      ).getByRole('button', { name: 'Visual edit' })
    ).toBeEnabled()
    fireEvent.click(dialog.getByRole('button', { name: 'Clear all' }))
    fireEvent.click(
      dialog.getByRole('button', { name: 'Request Header Override' })
    )
    expect(
      dialog.getByRole('textbox', { name: 'Request Header Override' })
    ).toHaveValue('')
    expect(dialog.getByRole('combobox', { name: 'API group' })).toBeDisabled()
    expect(dialog.getByRole('combobox', { name: 'Model' })).toBeDisabled()
    fireEvent.click(dialog.getByRole('button', { name: 'Save' }))
    expect(await dialog.findByText('Save rejected')).toBeVisible()
    fireEvent.click(
      dialog.getByRole('button', { name: 'Response Header Override' })
    )
    expect(
      dialog.getByRole('textbox', { name: 'Response Header Override' })
    ).toHaveValue('')
    expect(api.put).toHaveBeenCalledWith('/api/user/42/request-policy', {
      model: 'model-x',
      routing_group: 'vip',
      revision: 'scope-1',
      parameter_capabilities: {},
      param_override: {},
      response_body_override: {},
      header_override: {},
      response_header_override: {},
    })
    fireEvent.click(dialog.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(
        screen.queryByRole('dialog', { name: 'Request and response overrides' })
      ).not.toBeInTheDocument()
    )
    expect(api.patch).not.toHaveBeenCalled()
  })

  it('opens the saved overrides read-only when the operator cannot change user policies', async () => {
    setGroupPermissions(true, false)
    renderGroupConfig()
    fireEvent.click(await screen.findByRole('tab', { name: 'Channels' }))
    fireEvent.click(screen.getByRole('button', { name: 'Manage overrides' }))
    const dialog = within(
      await screen.findByRole('dialog', {
        name: 'Request and response overrides',
      })
    )
    fireEvent.click(await dialog.findByRole('button', { name: 'JSON Editor' }))
    fireEvent.click(
      dialog.getByRole('button', { name: 'Response Body Override' })
    )
    expect(
      await dialog.findByRole('textbox', { name: 'Response Body Override' })
    ).toBeDisabled()
    fireEvent.click(
      dialog.getByRole('button', { name: 'Request Header Override' })
    )
    const requestHeaders = dialog.getByRole('textbox', {
      name: 'Request Header Override',
    })
    expect(requestHeaders).toBeDisabled()
    expect(requestHeaders).toHaveValue(
      JSON.stringify({ 'X-User': 'selected' }, null, 2)
    )
    expect(
      dialog.getByRole('button', { name: 'Passthrough Template' })
    ).toBeDisabled()
    fireEvent.click(dialog.getByRole('button', { name: 'Model capabilities' }))
    expect(
      within(
        dialog.getByRole('group', { name: 'Model capabilities' })
      ).getByRole('button', { name: 'Visual edit' })
    ).toBeDisabled()
    expect(
      dialog.getByRole('button', { name: 'Preview effective capabilities' })
    ).toBeEnabled()
    fireEvent.click(
      dialog.getByRole('button', { name: 'Request Body Override' })
    )
    expect(
      within(
        dialog.getByRole('group', { name: 'Request Body Override' })
      ).getByRole('button', { name: 'Visual edit' })
    ).toBeDisabled()
    expect(dialog.getByRole('button', { name: 'Clear all' })).toBeDisabled()
    expect(dialog.getByRole('button', { name: 'Save' })).toBeDisabled()
    expect(api.put).not.toHaveBeenCalled()
  })

  it('shows shared-group impact and copies policies into a named dedicated group', async () => {
    const dedicatedConfig = {
      ...sharedConfig,
      group: '企业客户-acme',
      is_dedicated_group: true,
      revision: 'revision-2',
      group_user_count: 1,
    }
    vi.mocked(api.post).mockResolvedValue({
      data: { success: true, data: dedicatedConfig },
    })

    renderGroupConfig()

    expect(
      await screen.findByText(/Group default is used by 2 user/)
    ).toBeInTheDocument()
    fireEvent.click(
      screen.getByRole('button', { name: 'Create dedicated group' })
    )
    const confirmation = screen.getByRole('alertdialog')
    expect(within(confirmation).getByText(/企业客户-acme/)).toBeInTheDocument()
    fireEvent.click(
      within(confirmation).getByRole('button', {
        name: 'Create dedicated group',
      })
    )

    await waitFor(() =>
      expect(api.post).toHaveBeenCalledWith(
        '/api/user/42/group-config/dedicated',
        { group: 'default', revision: 'revision-1' }
      )
    )
    expect(
      await screen.findByText(/Group 企业客户-acme is used by 1 user/)
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Create dedicated group' })
    ).not.toBeInTheDocument()
  })

  it('leaves the existing group unchanged when creation is cancelled', async () => {
    renderGroupConfig()

    fireEvent.click(
      await screen.findByRole('button', { name: 'Create dedicated group' })
    )
    const confirmation = screen.getByRole('alertdialog')
    fireEvent.click(
      within(confirmation).getByRole('button', { name: 'Cancel' })
    )

    expect(api.post).not.toHaveBeenCalled()
    expect(
      screen.getByText(/Group default is used by 2 user/)
    ).toBeInTheDocument()
  })

  it('uses the routing workspace as the sole channel configuration entry', async () => {
    renderGroupConfig()
    fireEvent.click(await screen.findByRole('tab', { name: 'Channels' }))
    expect(
      await screen.findByRole('button', { name: 'Manage routing pools' })
    ).toBeEnabled()
    expect(
      screen.queryByRole('button', {
        name: 'Resource channel pool filters (advanced)',
      })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Preview channel availability' })
    ).not.toBeInTheDocument()
    expect(api.post).not.toHaveBeenCalled()
  })
  it('shows a routing summary and opens the full workspace for the selected user', async () => {
    renderGroupConfig()
    fireEvent.click(await screen.findByRole('tab', { name: 'Channels' }))
    expect(
      await screen.findByText(
        'This user has dedicated routing overrides. Manage them in the routing pool workspace.'
      )
    ).toBeVisible()
    fireEvent.click(
      screen.getByRole('button', { name: 'Manage routing pools' })
    )
    expect(navigate).toHaveBeenCalledWith({
      to: '/model-channel-matrix',
      search: { user_id: 42 },
    })
    expect(
      screen.queryByRole('spinbutton', { name: 'Priority for Pool Alpha #11' })
    ).not.toBeInTheDocument()
    expect(api.patch).not.toHaveBeenCalled()
  })

  it('retains group form drafts and disables workspace navigation until they are saved or reset', async () => {
    renderGroupConfig()
    fireEvent.change(await screen.findByRole('spinbutton', { name: 'Ratio' }), {
      target: { value: '0.5' },
    })
    fireEvent.click(screen.getByRole('tab', { name: 'Channels' }))
    expect(
      await screen.findByRole('button', { name: 'Manage routing pools' })
    ).toBeDisabled()
    fireEvent.click(screen.getByRole('tab', { name: 'Discounts' }))
    expect(screen.getByRole('spinbutton', { name: 'Ratio' })).toHaveValue(0.5)
    expect(api.patch).not.toHaveBeenCalled()
  })
  it('opens group configuration from the user editor without changing the user', async () => {
    renderUserEditor()

    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/api/user/42'))
    fireEvent.click(
      screen.getByRole('button', { name: 'Configure group policies' })
    )

    expect(screen.getByTestId('current-dialog')).toHaveTextContent(
      'group-config'
    )
    expect(api.put).not.toHaveBeenCalled()
  })

  it('saves edited user fields before opening group configuration', async () => {
    vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
    renderUserEditor()

    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/api/user/42'))
    fireEvent.change(screen.getByRole('textbox', { name: 'Remark' }), {
      target: { value: 'Enterprise account' },
    })
    fireEvent.click(
      screen.getByRole('button', { name: 'Save and configure group policies' })
    )

    await waitFor(() => expect(api.put).toHaveBeenCalled())
    expect(screen.getByTestId('current-dialog')).toHaveTextContent(
      'group-config'
    )
  })
})

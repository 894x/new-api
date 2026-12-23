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
  render,
  screen,
  fireEvent,
  waitFor,
  within,
  cleanup,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { it, expect, vi, afterEach } from 'vitest'

import { ModelMutateDrawer } from '@/features/models/components/drawers/model-mutate-drawer'
import type {
  BillingUsageSchema,
  DirectGroupModelPrice,
} from '@/features/pricing/types'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'
import {
  useSystemConfigStore,
  DEFAULT_CURRENCY_CONFIG,
} from '@/stores/system-config-store'

const name = 'shared'
const expression = 'tier("supplier", u("seconds") * 0.09)'
const row = {
  model: name,
  group: 'vip',
  price: 0.4,
  unit: 'second',
  resolution: '1080p',
} as const
const originalCurrency = useSystemConfigStore.getState().config.currency
let client: QueryClient

afterEach(() => {
  cleanup()
  client.clear()
  useAuthStore.getState().auth.reset()
  useSystemConfigStore.getState().setConfig({ currency: originalCurrency })
  vi.restoreAllMocks()
})

function renderPricing(
  currency: typeof originalCurrency = {
    ...DEFAULT_CURRENCY_CONFIG,
    quotaDisplayType: 'USD',
  },
  prices: DirectGroupModelPrice[] = [row],
  schema: BillingUsageSchema = {}
) {
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  useAuthStore.getState().auth.setUser({ id: 1, username: 'root', role: 100 })
  useSystemConfigStore.getState().setConfig({
    currency,
  })
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    const success = true
    if (url === '/api/status') {
      return {
        data: {
          success,
          data: {
            quota_display_type: currency.quotaDisplayType,
            usd_exchange_rate: currency.usdExchangeRate,
            custom_currency_exchange_rate: currency.customCurrencyExchangeRate,
            custom_currency_symbol: currency.customCurrencySymbol,
          },
        },
      }
    }
    if (url === '/api/option/model_pricing') {
      return {
        data: {
          success,
          data: {
            entries: [
              {
                model_name: name,
                version: 'base-v1',
                configured: {
                  ModelPrice: 2,
                  'billing_setting.plugin_billing_expr': { beta: expression },
                },
                effective: { ModelPrice: 2 },
                plugin_variants: [
                  {
                    plugin_key: 'beta',
                    plugin_name: 'Beta',
                    configured: expression,
                    effective: expression,
                    compatible: true,
                    usage_schema: {
                      seconds: { type: 'number', unit: 'second' },
                    },
                  },
                ],
              },
            ],
          },
        },
      }
    }
    if (url === '/api/pricing') {
      return {
        data: {
          success,
          data: [
            {
              model_name: name,
              enable_groups: ['vip'],
              quota_type: 1,
              model_price: 2,
            },
          ],
          group_ratio: { vip: 1 },
          vendors: [],
          group_model_prices: [
            row,
            { ...row, resolution: '720p', price: 0.15 },
          ],
        },
      }
    }
    if (url === '/api/option/model_pricing/groups') {
      return {
        data: {
          success,
          data: {
            version: 'group-v1',
            groups: ['vip', 'default'],
            prices,
            schema,
          },
        },
      }
    }
    if (typeof url === 'string' && url.endsWith('/cost-schema')) {
      return {
        data: {
          success,
          data: {
            mode: 'task_expr',
            usage_schema: {
              seconds: {
                type: 'number',
                unit: 'second',
                description: { en: 'Video generation unit price' },
              },
              resolution: { enum: ['720P', '1080P'] },
              audio: { type: 'boolean' },
            },
          },
        },
      }
    }
    if (url === '/api/channel/model-routing-overrides') {
      const routing = {
        model: name,
        channel_type: 1,
        default_priority: 0,
        default_weight: 100,
        priority_override: 8,
        weight_override: 23,
        rpm_override: 4,
        tpm_override: 44,
        cost_discount_override: null,
      }
      return {
        data: {
          success,
          data: [
            {
              ...routing,
              channel_id: 1,
              channel_name: 'Inherited',
              channel_status: 1,
              plugin_costs: { beta: expression },
            },
            {
              ...routing,
              channel_id: 2,
              channel_name: 'Free',
              channel_status: 2,
              cost_discount_source: 'model',
              cost_price_override: 0,
              cost_unit_override: 'per_image',
              plugin_costs: { beta: expression },
            },
            {
              ...routing,
              channel_id: 6,
              channel_name: 'Migrated',
              channel_status: 1,
              cost_unit_override: 'task_expr',
              cost_expression_override: expression,
            },
            {
              ...routing,
              channel_id: 4,
              channel_name: 'Direct',
              channel_status: 1,
              cost_unit_override: 'per_second',
              cost_price_override: 0.04,
            },
            {
              ...routing,
              channel_id: 5,
              channel_name: 'Surcharge',
              channel_status: 1,
              cost_unit_override: 'task_expr',
              cost_expression_override:
                'tier("custom", 0.12 + u("seconds") * 0.08)',
            },
            {
              ...routing,
              channel_id: 3,
              channel_name: 'Unpriced',
              channel_status: 1,
            },
          ],
        },
      }
    }
    return { data: { success, data: [], vendors: [] } }
  })
  const patch = vi.spyOn(api, 'patch').mockImplementation(async (url) => {
    if (url === '/api/channel/model-routing-overrides') {
      return { data: { success: true, data: [] } }
    }
    return {
      data: {
        success: true,
        data: { version: 'v2', groups: ['vip'], prices: [] },
      },
    }
  })
  const onOpenChange = vi.fn()
  render(
    <QueryClientProvider client={client}>
      <ModelMutateDrawer
        open
        initialSection='pricing'
        currentRow={{
          id: 0,
          model_name: name,
          name_rule: 0,
          status: 1,
          doc_enabled: 0,
          sync_official: 0,
          created_time: 1,
          updated_time: 1,
          bound_channels: [{ name: 'Inherited', type: 1 }],
          enable_groups: ['vip'],
        }}
        onOpenChange={onOpenChange}
      />
    </QueryClientProvider>
  )
  return { user: userEvent.setup(), get, patch, onOpenChange }
}

it('previews both model rates without implying a default customer group', async () => {
  renderPricing()
  const preview = await screen.findByRole('region', {
    name: 'Model square prices',
  })
  expect(await within(preview).findByText(/0\.4/)).toBeVisible()
  expect(within(preview).getByText(/0\.15/)).toBeVisible()
  expect(within(preview).getByRole('heading')).toHaveTextContent(
    /^Model square prices$/
  )
  expect(preview).not.toHaveTextContent(/default customer group/i)
})

it('keeps the pricing section focused on retail rates without a second channel table', async () => {
  renderPricing()
  expect(
    await screen.findByRole('region', { name: 'Model square prices' })
  ).toBeVisible()
  expect(screen.queryByRole('tab', { name: 'Channel costs' })).toBeNull()
  expect(screen.queryByRole('tab', { name: 'Retail prices' })).toBeNull()
  expect(
    screen.queryByRole('columnheader', { name: 'Upstream cost' })
  ).toBeNull()
})

it('aligns the resolution and amount fields with the group and unit selectors', async () => {
  const { user } = renderPricing()
  await user.click(
    await screen.findByRole('button', { name: 'Edit key group prices' })
  )
  for (const name of ['Resolution', 'Unit price (USD)']) {
    expect(await screen.findByRole('textbox', { name })).toHaveClass('h-9')
  }
})

it('edits the same key group price shown in the catalog and preserves zero across tabs', async () => {
  const { user, patch, onOpenChange } = renderPricing()
  const preview = await screen.findByRole('region', {
    name: 'Model square prices',
  })
  expect(await within(preview).findByText(/0\.4/)).toBeVisible()
  expect(screen.queryByRole('tab', { name: 'Beta' })).toBeNull()
  await user.click(
    within(preview).getByRole('button', { name: 'Edit key group prices' })
  )
  const price = await screen.findByRole('textbox', { name: 'Unit price (USD)' })
  expect(price).toHaveValue('0.4')
  expect(screen.queryByLabelText('Public model ID')).toBeNull()
  fireEvent.change(price, { target: { value: '' } })
  expect(
    screen.getByRole('button', { name: 'Save group prices' })
  ).toBeDisabled()
  fireEvent.change(price, { target: { value: '0' } })
  await user.click(screen.getByRole('button', { name: 'Close' }))
  expect(await screen.findByRole('alertdialog')).toBeVisible()
  await user.click(
    within(screen.getByRole('alertdialog')).getByRole('button', {
      name: 'Cancel',
    })
  )
  await user.click(screen.getByRole('tab', { name: 'Channels and groups' }))
  await user.click(screen.getByRole('tab', { name: 'Pricing' }))
  expect(price).toHaveValue('0')
  await user.click(screen.getByRole('button', { name: 'Save group prices' }))
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith('/api/option/model_pricing/groups', {
      model: name,
      expected_version: 'group-v1',
      prices: [{ ...row, price: 0 }],
    })
  )
  await screen.findByRole('button', { name: 'Edit key group prices' })
  await user.click(screen.getByRole('button', { name: 'Close' }))
  expect(onOpenChange).toHaveBeenCalledWith(false)
})

it('shows only channel costs and ignores plugin defaults from older servers', async () => {
  const { user, get, patch } = renderPricing()
  await screen.findByRole('region', { name: 'Model square prices' })
  expect(
    get.mock.calls.some(
      ([path]) => path === '/api/channel/model-routing-overrides'
    )
  ).toBe(false)
  await user.click(screen.getByRole('tab', { name: 'Channels and groups' }))
  const inherited = await screen.findByRole('row', { name: /Inherited/ })
  expect(inherited).toHaveTextContent('Unknown')
  expect(inherited).not.toHaveTextContent(expression)
  expect(screen.queryByText(/Plugin cost defaults/)).toBeNull()
  const migrated = screen.getByRole('row', { name: /Migrated/ })
  const summary = within(migrated).getByText('Model override · $0.09/second')
  expect(summary).toHaveClass('truncate')
  await user.hover(summary)
  expect(await screen.findByText(expression)).toBeVisible()
  await user.unhover(summary)
  expect(
    screen
      .getAllByRole('columnheader')
      .slice(0, 2)
      .map((header) => header.textContent)
  ).toEqual(['Channel', 'Upstream cost'])
  expect(
    within(inherited).getByRole('spinbutton', {
      name: 'Upstream cost discount · Inherited',
    })
  ).toHaveAttribute('placeholder', 'Unknown')
  expect(screen.getAllByRole('row', { name: /Inherited/ })).toHaveLength(1)
  expect(screen.getByRole('columnheader', { name: 'Priority' })).toBeVisible()
  expect(
    screen.getByRole('columnheader', { name: 'Upstream cost' })
  ).toBeVisible()
  expect(get).toHaveBeenCalledWith(
    '/api/channel/model-routing-overrides',
    expect.objectContaining({
      params: { model: name },
    })
  )
  const free = screen.getByRole('row', { name: /Free/ })
  expect(free).toHaveTextContent('Disabled')
  expect(free).toHaveTextContent('Model override')
  expect(
    within(free).getByRole('spinbutton', { name: 'Unit price (USD) · Free' })
  ).toHaveValue(0)
  expect(free).not.toHaveTextContent(expression)
  expect(screen.getByRole('row', { name: /Unpriced/ })).toHaveTextContent(
    'Unknown'
  )
  expect(screen.queryByRole('tab', { name: 'Beta' })).toBeNull()
  expect(patch).not.toHaveBeenCalled()
})

it('preserves unsaved channel costs across tabs and saves only the edited model and channel', async () => {
  const { user, patch } = renderPricing()
  await user.click(screen.getByRole('tab', { name: 'Channels and groups' }))
  const cost = await screen.findByRole('spinbutton', {
    name: 'Upstream cost discount · Inherited',
  })
  fireEvent.change(cost, { target: { value: '0.45' } })
  await user.click(screen.getByRole('tab', { name: 'Pricing' }))
  await user.click(screen.getByRole('button', { name: 'Close' }))
  expect(await screen.findByRole('alertdialog')).toBeVisible()
  await user.click(
    within(screen.getByRole('alertdialog')).getByRole('button', {
      name: 'Cancel',
    })
  )
  await user.click(screen.getByRole('tab', { name: 'Channels and groups' }))
  expect(
    await screen.findByRole('spinbutton', {
      name: 'Upstream cost discount · Inherited',
    })
  ).toHaveValue(0.45)
  await user.click(
    screen.getByRole('button', { name: 'Save routing overrides' })
  )
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      '/api/channel/model-routing-overrides',
      {
        overrides: [
          expect.objectContaining({
            channel_id: 1,
            model: name,
            cost_discount_override: 0.45,
            preserve_routing: true,
          }),
        ],
      },
      expect.objectContaining({ params: { model: name } })
    )
  )
  expect(patch).toHaveBeenCalledOnce()
})

it('keeps the retail draft when visiting channels without resubmitting legacy plugin prices', async () => {
  const { user, patch } = renderPricing()
  const base = await screen.findByRole('textbox', { name: 'Fixed price' })
  fireEvent.change(base, { target: { value: '3' } })
  await user.click(screen.getByRole('tab', { name: 'Channels and groups' }))
  await screen.findByRole('row', { name: /Unpriced/ })
  expect(screen.queryByRole('switch', { name: 'Upstream cost' })).toBeNull()
  await user.click(screen.getByRole('tab', { name: 'Pricing' }))
  expect(patch).not.toHaveBeenCalled()
  expect(base).toHaveValue('3')
  await user.click(screen.getByRole('button', { name: 'Save model prices' }))
  await waitFor(() =>
    expect(patch).toHaveBeenLastCalledWith('/api/option/model_pricing', {
      changes: [
        expect.objectContaining({
          expected_version: 'base-v1',
          retail_only: true,
          pricing: { ModelPrice: 3, 'billing_setting.billing_mode': 'ratio' },
        }),
      ],
    })
  )
})

it('retains the group price draft on a version conflict and reloads the saved price on request', async () => {
  const { user, patch } = renderPricing()
  patch.mockRejectedValueOnce(new Error('Price conflict'))
  await user.click(
    await screen.findByRole('button', { name: 'Edit key group prices' })
  )
  const price = await screen.findByRole('textbox', { name: 'Unit price (USD)' })
  fireEvent.change(price, { target: { value: '0.9' } })
  await user.click(screen.getByRole('button', { name: 'Save group prices' }))
  expect(await screen.findByText('Price conflict')).toHaveAttribute(
    'role',
    'alert'
  )
  expect(price).toHaveValue('0.9')
  await user.click(screen.getByRole('button', { name: 'Reload pricing' }))
  expect(price).toHaveValue('0.4')
})

it.each([
  { type: 'CNY' as const, label: 'CNY' },
  { type: 'CUSTOM' as const, label: '€' },
])(
  'edits per-second group prices in $label and preserves the resolution',
  async ({ type, label }) => {
    const { user, patch } = renderPricing({
      ...DEFAULT_CURRENCY_CONFIG,
      quotaDisplayType: type,
      usdExchangeRate: 8,
      customCurrencyExchangeRate: 8,
      customCurrencySymbol: '€',
    })
    await user.click(
      await screen.findByRole('button', { name: 'Edit key group prices' })
    )
    const price = await screen.findByRole('textbox', {
      name: `Unit price (${label})`,
    })
    expect(price).toHaveValue('3.2')
    await user.clear(price)
    await user.type(price, '2.4')
    await user.click(screen.getByRole('button', { name: 'Save group prices' }))
    await waitFor(() =>
      expect(patch).toHaveBeenCalledWith('/api/option/model_pricing/groups', {
        model: name,
        expected_version: 'group-v1',
        prices: [{ ...row, price: 0.3 }],
      })
    )
  }
)

it('edits conditional group rates in site currency without copying customer overrides', async () => {
  const { user, patch } = renderPricing(
    { ...DEFAULT_CURRENCY_CONFIG, quotaDisplayType: 'CNY', usdExchangeRate: 8 },
    [
      {
        model: name,
        group: 'vip',
        unit: 'second',
        price: 0.2,
        tiers: [{ when: { resolution: '720P', audio: 'true' }, price: 0.125 }],
      },
    ],
    {
      resolution: { enum: ['720P', '1080P'] },
      audio: { type: 'boolean', enum: ['false', 'true'] },
    }
  )
  await user.click(
    await screen.findByRole('button', { name: 'Edit key group prices' })
  )
  const mode = await screen.findByRole('combobox', { name: 'Pricing mode' })
  expect(mode).toHaveTextContent('CNY / second')
  expect(screen.queryByRole('textbox', { name: 'Resolution' })).toBeNull()
  expect(screen.getByRole('textbox', { name: 'Unit price (CNY)' })).toHaveValue(
    '1.6'
  )
  const expand = screen.getByRole('button', {
    name: '4 tiers · 1 priced separately',
  })
  await user.click(expand)
  const existing = screen.getByRole('textbox', {
    name: 'audio: true · resolution: 720P',
  })
  expect(existing).toHaveValue('1')
  await user.clear(existing)
  const free = screen.getByRole('textbox', {
    name: 'audio: false · resolution: 1080P',
  })
  await user.type(free, '0')
  await user.type(
    screen.getByRole('textbox', { name: 'audio: true · resolution: 1080P' }),
    '2.4'
  )
  await user.click(screen.getByRole('tab', { name: 'Channels and groups' }))
  await user.click(screen.getByRole('tab', { name: 'Pricing' }))
  expect(free).toHaveValue('0')
  expect(existing).toHaveValue('')
  await user.click(screen.getByRole('button', { name: 'Save group prices' }))
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith('/api/option/model_pricing/groups', {
      model: name,
      expected_version: 'group-v1',
      prices: [
        {
          model: name,
          group: 'vip',
          unit: 'second',
          price: 0.2,
          tiers: [
            { when: { audio: 'false', resolution: '1080P' }, price: 0 },
            { when: { audio: 'true', resolution: '1080P' }, price: 0.3 },
          ],
        },
      ],
    })
  )
})

it('creates an image price from an empty group and omits a cleared tier', async () => {
  const { user, patch } = renderPricing(undefined, [], {
    quality: { enum: ['low', 'high'] },
  })
  await user.click(
    await screen.findByRole('button', { name: 'Edit key group prices' })
  )
  await user.click(
    await screen.findByRole('button', { name: 'Add model price' })
  )
  await user.click(screen.getByRole('combobox', { name: 'Key group' }))
  await user.click(await screen.findByRole('option', { name: 'default' }))
  await user.click(screen.getByRole('combobox', { name: 'Pricing mode' }))
  await user.click(await screen.findByRole('option', { name: 'USD / image' }))
  const save = screen.getByRole('button', { name: 'Save group prices' })
  expect(save).toBeDisabled()
  await user.type(
    screen.getByRole('textbox', { name: 'Unit price (USD)' }),
    '0.1'
  )
  await user.click(
    screen.getByRole('button', { name: '2 tiers · 0 priced separately' })
  )
  const low = screen.getByRole('textbox', { name: 'quality: low' })
  await user.type(low, '0')
  await user.clear(low)
  await user.type(screen.getByRole('textbox', { name: 'quality: high' }), '0.2')
  await user.click(save)
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith('/api/option/model_pricing/groups', {
      model: name,
      expected_version: 'group-v1',
      prices: [
        {
          group: 'default',
          model: name,
          unit: 'image',
          price: 0.1,
          tiers: [{ when: { quality: 'high' }, price: 0.2 }],
        },
      ],
    })
  )
})

it('keeps a saved resolution row scoped to its own conditions', async () => {
  const { user, patch } = renderPricing(undefined, [row], {
    resolution: { enum: ['720P', '1080P'] },
    audio: { type: 'boolean', enum: ['false', 'true'] },
  })
  await user.click(
    await screen.findByRole('button', { name: 'Edit key group prices' })
  )
  expect(
    await screen.findByRole('textbox', { name: 'Resolution' })
  ).toHaveValue('1080p')
  await user.click(
    screen.getByRole('button', { name: '2 tiers · 0 priced separately' })
  )
  expect(screen.queryByRole('textbox', { name: /resolution: 720P/ })).toBeNull()
  await user.type(
    screen.getByRole('textbox', { name: 'audio: true · resolution: 1080P' }),
    '0.6'
  )
  await user.click(screen.getByRole('button', { name: 'Save group prices' }))
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith('/api/option/model_pricing/groups', {
      model: name,
      expected_version: 'group-v1',
      prices: [
        {
          ...row,
          tiers: [{ when: { audio: 'true', resolution: '1080P' }, price: 0.6 }],
        },
      ],
    })
  )
})

it('expands the selected channel with the existing base rate, edits a free tier and preserves routing on save', async () => {
  const { user, get, patch } = renderPricing({
    ...DEFAULT_CURRENCY_CONFIG,
    quotaDisplayType: 'CNY',
    usdExchangeRate: 7,
  })
  await user.click(screen.getByRole('tab', { name: 'Channels and groups' }))
  const trigger = await screen.findByRole('button', {
    name: 'Conditional pricing · Direct',
  })
  expect(trigger).toHaveAttribute('aria-expanded', 'false')
  expect(get.mock.calls.some(([url]) => url.endsWith('/cost-schema'))).toBe(
    false
  )
  await user.click(trigger)
  const field = await screen.findByRole('textbox', {
    name: 'audio: true · resolution: 1080P',
  })
  expect(get).toHaveBeenCalledWith(
    '/api/channel/4/cost-schema',
    expect.objectContaining({ params: { model: name } })
  )
  expect(field).toHaveAttribute('placeholder', '¥0.28')
  expect(trigger).toHaveAttribute('aria-expanded', 'true')
  expect(screen.getByRole('textbox', { name: 'Unit price (CNY)' })).toHaveValue(
    '0.28'
  )
  const unit = screen.getByRole('combobox', { name: 'Pricing mode' })
  expect(unit).toHaveTextContent('CNY / second')
  await user.click(unit)
  const list = await screen.findByRole('listbox')
  expect(
    within(list)
      .getAllByRole('option')
      .map((option) => option.textContent)
  ).toEqual(['CNY / request', 'CNY / second'])
  await user.keyboard('{Escape}')
  await user.type(field, '0.42')
  await user.type(
    screen.getByRole('textbox', { name: 'audio: false · resolution: 720P' }),
    '0'
  )
  const save = screen.getByRole('button', { name: 'Save routing overrides' })
  expect(save).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Apply' }))
  expect(trigger).toHaveAttribute('aria-expanded', 'false')
  expect(patch).not.toHaveBeenCalled()
  await user.click(trigger)
  expect(
    await screen.findByRole('textbox', {
      name: 'audio: true · resolution: 1080P',
    })
  ).toHaveValue('0.42')
  expect(
    screen.getByRole('textbox', { name: 'audio: false · resolution: 720P' })
  ).toHaveValue('0')
  await user.click(screen.getByRole('button', { name: 'Cancel' }))
  await user.click(save)
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      '/api/channel/model-routing-overrides',
      {
        overrides: [
          expect.objectContaining({
            channel_id: 4,
            model: name,
            preserve_routing: true,
            cost_unit_override: 'task_expr',
            cost_price_override: null,
            cost_discount_override: null,
            cost_expression_override: expect.stringContaining(
              'u("audio") == true && u("resolution") == "1080P"'
            ),
          }),
        ],
      },
      expect.objectContaining({ params: { model: name } })
    )
  )
  expect(patch).toHaveBeenCalledOnce()
})

it.each([
  ['Direct', '0.04', 'Per Second'],
  ['Migrated', '0.09', 'Expression'],
])(
  'opens the expression menu with the current USD cost for %s and leaves it unchanged on cancel',
  async (channel, price, originalMode) => {
    const { user, patch } = renderPricing({
      ...DEFAULT_CURRENCY_CONFIG,
      quotaDisplayType: 'CNY',
      usdExchangeRate: 7,
    })
    await user.click(screen.getByRole('tab', { name: 'Channels and groups' }))
    const mode = await screen.findByRole('combobox', {
      name: `Pricing mode · ${channel}`,
    })
    await user.click(mode)
    await user.click(await screen.findByRole('option', { name: 'Expression' }))
    const dialog = await screen.findByRole('dialog', {
      name: 'Upstream cost expression',
    })
    expect(await within(dialog).findAllByDisplayValue(price)).toHaveLength(4)
    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    expect(mode).toHaveTextContent(originalMode)
    expect(
      screen.getByRole('button', { name: 'Save routing overrides' })
    ).toBeDisabled()
    expect(patch).not.toHaveBeenCalled()
  }
)

it('opens the advanced editor for a surcharge without replacing the rule on cancel', async () => {
  const { user, patch } = renderPricing()
  await user.click(screen.getByRole('tab', { name: 'Channels and groups' }))
  await user.click(
    await screen.findByRole('button', {
      name: 'Conditional pricing · Surcharge',
    })
  )
  await user.click(
    await screen.findByRole('button', { name: 'Advanced expression' })
  )
  const editor = await screen.findByRole('dialog', {
    name: 'Upstream cost expression',
  })
  expect(await within(editor).findAllByDisplayValue('0.12')).not.toHaveLength(0)
  await user.click(within(editor).getByRole('button', { name: 'Cancel' }))
  await waitFor(() =>
    expect(
      screen.queryByRole('dialog', { name: 'Upstream cost expression' })
    ).toBeNull()
  )
  await user.click(screen.getByRole('button', { name: 'Cancel' }))
  const row = screen.getByRole('row', { name: /Surcharge/ })
  const summary = within(row).getByText('Model override · Expression')
  expect(row).not.toHaveTextContent('tier("custom"')
  await user.hover(summary)
  expect(
    await screen.findByText('tier("custom", 0.12 + u("seconds") * 0.08)')
  ).toBeVisible()
  expect(
    screen.getByRole('button', { name: 'Save routing overrides' })
  ).toBeDisabled()
  expect(patch).not.toHaveBeenCalled()
})

it('keeps a migrated channel expression and routing untouched on cancel', async () => {
  const { user, patch } = renderPricing()
  await user.click(screen.getByRole('tab', { name: 'Channels and groups' }))
  const trigger = await screen.findByRole('button', {
    name: 'Conditional pricing · Migrated',
  })
  await user.click(trigger)
  const price = await screen.findByRole('textbox', { name: 'Unit price (USD)' })
  expect(price).toHaveValue('0.09')
  await user.type(
    screen.getByRole('textbox', { name: 'audio: true · resolution: 720P' }),
    '0.12'
  )
  await user.click(screen.getByRole('tab', { name: 'Pricing' }))
  await user.click(screen.getByRole('tab', { name: 'Channels and groups' }))
  expect(
    screen.getByRole('textbox', { name: 'audio: true · resolution: 720P' })
  ).toHaveValue('0.12')
  await user.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(
    screen.getByRole('button', { name: 'Save routing overrides' })
  ).toBeDisabled()
  expect(patch).not.toHaveBeenCalled()
})
